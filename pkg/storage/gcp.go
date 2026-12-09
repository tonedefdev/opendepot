package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	storagetypes "github.com/tonedefdev/opendepot/pkg/storage/types"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

type GoogleCloudStorage struct {
	client *storage.Client
}

// NewClient initializes a new Google Cloud Storage client using Application Default Credentials.
func (gcs *GoogleCloudStorage) NewClient(ctx context.Context) error {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return err
	}
	gcs.client = client
	return nil
}

// GetObjectChecksum streams the object from GCS and computes the base64 encoded SHA256 checksum of its bytes.
// If the object is found, it sets the soi receiver's field 'ObjectChecksum' and 'FileExists'. The checksum is never
// read from object metadata because metadata is writable by anyone with write access to the bucket.
// If the object cannot be found the function returns an error wrapping ErrNotFound.
func (gcs *GoogleCloudStorage) GetObjectChecksum(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName).ReadCompressed(true)
	reader, err := obj.NewReader(ctx)
	if err != nil {
		var apiErr *googleapi.Error
		if errors.Is(err, storage.ErrObjectNotExist) || (errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return err
	}
	defer reader.Close()

	h := sha256.New()
	if _, err := io.Copy(h, reader); err != nil {
		return err
	}

	checksum := base64.StdEncoding.EncodeToString(h.Sum(nil))
	soi.ObjectChecksum = &checksum
	soi.FileExists = true
	return nil
}

// GetObject retrieves the object from Google Cloud Storage and returns an io.Reader to stream the file.
func (gcs *GoogleCloudStorage) GetObject(ctx context.Context, soi *storagetypes.StorageObjectInput) (io.Reader, error) {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName)
	reader, err := obj.NewReader(ctx)
	if err != nil {
		var apiErr *googleapi.Error
		if errors.Is(err, storage.ErrObjectNotExist) || (errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return nil, err
	}

	return reader, nil
}

// DeleteObject deletes the Version file from the specified GCS bucket.
func (gcs *GoogleCloudStorage) DeleteObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName)
	if err := obj.Delete(ctx); err != nil {
		var apiErr *googleapi.Error
		if errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound {
			// Object doesn't exist, treat as success
			return nil
		}
		return err
	}

	return nil
}

// PresignObject generates a time-limited signed URL for the GCS object and sets it on soi.PresignedURL.
func (gcs *GoogleCloudStorage) PresignObject(_ context.Context, soi *storagetypes.StorageObjectInput) error {
	ttl := soi.PresignTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}

	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	signedURL, err := gcs.client.Bucket(bucketName).SignedURL(objectName, &storage.SignedURLOptions{
		Method:  "GET",
		Expires: time.Now().Add(ttl),
	})
	if err != nil {
		return fmt.Errorf("gcs: failed to generate signed URL: %w", err)
	}

	soi.PresignedURL = &signedURL
	return nil
}

// PutObject uploads the Version file to the specified GCS bucket with its computed base64 encoded SHA256 checksum
// stored in the object metadata.
func (gcs *GoogleCloudStorage) PutObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName)
	wc := obj.NewWriter(ctx)

	// Set object metadata with checksum
	wc.Metadata = map[string]string{
		"sha256-checksum": *soi.ArchiveChecksum,
	}

	if strings.HasSuffix(*soi.FilePath, ".zip") {
		wc.ContentType = "application/zip"
	} else {
		wc.ContentType = "application/x-tar"
	}

	// Write the file bytes
	if soi.FileReader != nil {
		n, err := io.Copy(wc, soi.FileReader)
		if err != nil {
			wc.Close()
			return err
		}
		soi.BytesWritten = n
	} else {
		n, err := wc.Write(soi.FileBytes)
		if err != nil {
			wc.Close()
			return err
		}
		soi.BytesWritten = int64(n)
	}

	// Close the writer to finalize the upload
	if err := wc.Close(); err != nil {
		soi.BytesWritten = 0
		return err
	}

	return nil
}
