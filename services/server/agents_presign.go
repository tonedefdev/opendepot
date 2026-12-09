package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/storage"
	storageTypes "github.com/tonedefdev/opendepot/pkg/storage/types"
)

// presignAgentArchive returns a pre-signed URL for the stored archive of an agent Version. It returns an
// empty URL and a nil error when presign is not enabled, or when presign fails and FallbackToProxy is set,
// so the caller streams the bytes through the server. It returns an error when presign fails and fallback
// is not set. The caller must not redirect on error.
func presignAgentArchive(ctx context.Context, versionResource *opendepotv1alpha1.Version) (string, error) {
	agentSourceRef := versionResource.Spec.AgentSourceRef
	if agentSourceRef == nil || agentSourceRef.StorageConfig == nil || agentSourceRef.Name == nil || versionResource.Spec.FileName == nil {
		return "", nil
	}

	presignCfg := agentSourceRef.StorageConfig.Presign
	if presignCfg == nil || presignCfg.Enabled == nil || !*presignCfg.Enabled {
		return "", nil
	}

	presignedURL, err := generateAgentPresignedURL(ctx, versionResource, agentSourceRef.StorageConfig, presignCfg)
	if err == nil {
		return presignedURL, nil
	}

	if presignCfg.FallbackToProxy == nil || !*presignCfg.FallbackToProxy {
		return "", err
	}

	logger.Info("agent presign failed, falling back to proxy", "error", err, "version", versionResource.Name)

	return "", nil
}

func generateAgentPresignedURL(ctx context.Context, versionResource *opendepotv1alpha1.Version, storageConfig *opendepotv1alpha1.StorageConfig, presignCfg *opendepotv1alpha1.PresignConfig) (string, error) {
	if versionResource.Status.Checksum == nil {
		return "", fmt.Errorf("agent archive checksum unavailable for version '%s'", versionResource.Name)
	}

	name := strings.ToLower(versionResource.Spec.Type) + "-" + *versionResource.Spec.AgentSourceRef.Name
	objectKey, err := agentArchiveObjectKey(versionResource)
	if err != nil {
		return "", err
	}

	ttl := 15 * time.Minute
	if presignCfg.TTL != nil {
		ttl = presignCfg.TTL.Duration
	}

	soi := &storageTypes.StorageObjectInput{
		ExpectedStorageChecksum: versionResource.Status.StorageChecksum,
		FilePath:                &objectKey,
		ContainerName:           &name,
		StorageConfig:           storageConfig,
		PresignTTL:              ttl,
		Version:                 versionResource,
	}

	storageBackend, err := initStorageBackend(ctx, storageConfig)
	if err != nil {
		return "", fmt.Errorf("failed to init storage backend for agent presign: %w", err)
	}

	err = storageBackend.GetObjectChecksum(ctx, soi)
	if err != nil {
		return "", fmt.Errorf("failed to verify agent archive checksum before presign: %w", err)
	}

	if soi.ObjectChecksum == nil || *soi.ObjectChecksum != *versionResource.Status.Checksum {
		return "", errors.New("agent archive checksum mismatch; refusing to issue pre-signed URL")
	}

	err = storageBackend.PresignObject(ctx, soi)
	if err != nil {
		return "", fmt.Errorf("failed to presign agent archive: %w", err)
	}

	if soi.PresignedURL == nil {
		return "", errors.New("storage backend returned no pre-signed URL for agent archive")
	}

	return *soi.PresignedURL, nil
}

// agentArchiveObjectKey returns the object key the version controller writes an agent archive to. It mirrors
// getVersionFilePath in services/version/internal/controller, which prefixes an S3 key with the S3 key when set.
// Presign and the proxy stream both resolve the archive through this key.
func agentArchiveObjectKey(versionResource *opendepotv1alpha1.Version) (string, error) {
	name := strings.ToLower(versionResource.Spec.Type) + "-" + *versionResource.Spec.AgentSourceRef.Name
	fileName := *versionResource.Spec.FileName

	if s3Config := versionResource.Spec.AgentSourceRef.StorageConfig.S3; s3Config != nil && s3Config.Key != nil {
		prefix, err := storage.RemoveTrailingSlash(s3Config.Key)
		if err != nil {
			return "", fmt.Errorf("invalid S3 key for agent archive: %w", err)
		}

		return fmt.Sprintf("%s/%s/%s", *prefix, name, fileName), nil
	}

	return fmt.Sprintf("%s/%s", name, fileName), nil
}
