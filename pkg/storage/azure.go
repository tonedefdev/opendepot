package storage

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	storagetypes "github.com/tonedefdev/opendepot/pkg/storage/types"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/storage/armstorage/v3"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/sas"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/service"
)

type AzureBlobStorage struct {
	blobClient    *azblob.Client
	storageClient *armstorage.BlobContainersClient
}

// NewClients creates a new azblob.Client and armstorage.BlobContainersClient to interact with the
// Azure storage systems.
func (storage *AzureBlobStorage) NewClients(subscriptionID string, storageAccountUrl string) error {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return err
	}

	storageFactory, err := armstorage.NewClientFactory(subscriptionID, cred, nil)
	if err != nil {
		return err
	}

	blobClient, err := azblob.NewClient(storageAccountUrl, cred, nil)
	if err != nil {
		return err
	}

	storage.blobClient = blobClient
	storage.storageClient = storageFactory.NewBlobContainersClient()
	return nil
}

// GetObject retrieves the object from the Azure Blob and returns an io.Reader to stream the file from the server
func (storage *AzureBlobStorage) GetObject(ctx context.Context, soi *storagetypes.StorageObjectInput) (io.Reader, error) {
	blob, err := storage.blobClient.DownloadStream(ctx,
		*soi.ContainerName,
		*soi.FilePath,
		&azblob.DownloadStreamOptions{},
	)
	if err != nil {
		var respErr *azcore.ResponseError
		if errors.As(err, &respErr) && respErr.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return nil, err
	}

	return blob.Body, nil
}

// GetObjectChecksum reads the blob's server-stored Content-MD5 from its properties without downloading the blob. When
// soi.ExpectedStorageChecksum matches that digest, the recorded Version.Status.Checksum is trusted and no blob bytes are
// read. Otherwise the blob is streamed, conditioned on the ETag from the properties call, and the base64 encoded SHA256
// checksum of its bytes is computed. The checksum is never read from container or blob metadata because metadata is
// writable by anyone with write access to the container.
// If the container or blob cannot be found the function returns an error wrapping ErrNotFound.
func (storage *AzureBlobStorage) GetObjectChecksum(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	containerName := *soi.ContainerName
	blobName := *soi.FilePath

	blobClient := storage.blobClient.ServiceClient().NewContainerClient(containerName).NewBlobClient(blobName)
	props, err := blobClient.GetProperties(ctx, nil)
	if err != nil {
		var respErr *azcore.ResponseError
		if bloberror.HasCode(err, bloberror.ContainerNotFound, bloberror.BlobNotFound) ||
			(errors.As(err, &respErr) && respErr.StatusCode == http.StatusNotFound) {
			soi.FileExists = false
			soi.ObjectChecksum = nil
			soi.StorageChecksum = nil
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return err
	}

	soi.FileExists = true
	soi.StorageChecksum = nil
	if len(props.ContentMD5) > 0 {
		actual := "md5:" + base64.StdEncoding.EncodeToString(props.ContentMD5)
		soi.StorageChecksum = &actual
	}

	if soi.ExpectedStorageChecksum != nil && *soi.ExpectedStorageChecksum != "" && soi.StorageChecksum != nil &&
		*soi.StorageChecksum == *soi.ExpectedStorageChecksum && soi.Version != nil && soi.Version.Status.Checksum != nil {
		soi.ObjectChecksum = soi.Version.Status.Checksum
		return nil
	}

	download, err := storage.blobClient.DownloadStream(ctx,
		containerName,
		blobName,
		&azblob.DownloadStreamOptions{
			AccessConditions: &blob.AccessConditions{
				ModifiedAccessConditions: &blob.ModifiedAccessConditions{
					IfMatch: props.ETag,
				},
			},
		},
	)

	if err != nil {
		soi.FileExists = false
		soi.ObjectChecksum = nil
		soi.StorageChecksum = nil
		var respErr *azcore.ResponseError
		if bloberror.HasCode(err, bloberror.ContainerNotFound, bloberror.BlobNotFound) ||
			(errors.As(err, &respErr) && respErr.StatusCode == http.StatusNotFound) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return err
	}

	defer download.Body.Close()

	h := sha256.New()
	if _, err := io.Copy(h, download.Body); err != nil {
		soi.FileExists = false
		soi.ObjectChecksum = nil
		soi.StorageChecksum = nil
		return err
	}

	checksum := base64.StdEncoding.EncodeToString(h.Sum(nil))
	soi.ObjectChecksum = &checksum
	return nil
}

// DeleteObject deletes the Version file from the specified container.
func (storage *AzureBlobStorage) DeleteObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	_, err := storage.blobClient.DeleteBlob(ctx,
		*soi.ContainerName,
		*soi.FilePath,
		&azblob.DeleteBlobOptions{},
	)
	return err
}

// PresignObject generates a time-limited SAS URL for the Azure blob and sets it on soi.PresignedURL.
func (storage *AzureBlobStorage) PresignObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	ttl := soi.PresignTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}

	containerName := *soi.ContainerName
	now := time.Now().UTC()
	expiry := now.Add(ttl)

	svcClient := storage.blobClient.ServiceClient()
	startStr := now.Format(sas.TimeFormat)
	expiryStr := expiry.Format(sas.TimeFormat)
	udKey, err := svcClient.GetUserDelegationCredential(ctx, service.KeyInfo{
		Start:  &startStr,
		Expiry: &expiryStr,
	}, nil)
	if err != nil {
		return fmt.Errorf("azure: failed to get user delegation credential: %w", err)
	}

	perms := sas.BlobPermissions{Read: true}
	sasValues := sas.BlobSignatureValues{
		Protocol:      sas.ProtocolHTTPS,
		StartTime:     now,
		ExpiryTime:    expiry,
		Permissions:   perms.String(),
		ContainerName: containerName,
		BlobName:      *soi.FilePath,
	}

	queryParams, err := sasValues.SignWithUserDelegation(udKey)
	if err != nil {
		return fmt.Errorf("azure: failed to sign SAS values: %w", err)
	}

	blobURL := storage.blobClient.ServiceClient().NewContainerClient(containerName).NewBlobClient(*soi.FilePath).URL()
	sasURL := blobURL + "?" + queryParams.Encode()
	soi.PresignedURL = &sasURL
	return nil
}

// PutObject puts the Version file in the specified container. The MD5 digest of the blob's bytes is sent as the blob's
// Content-MD5 property. Azure stores that property without validating the uploaded bytes against it, and
// GetObjectChecksum reads it back for zero-egress change detection. The resulting "md5:<base64>" digest is recorded on
// soi.StorageChecksum. No custom container or blob metadata is written.
func (storage *AzureBlobStorage) PutObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	ctr, err := storage.storageClient.Create(ctx,
		soi.StorageConfig.AzureStorage.ResourceGroup,
		soi.StorageConfig.AzureStorage.AccountName,
		*soi.ContainerName,
		armstorage.BlobContainer{}, nil)

	if err != nil {
		return err
	}

	var md5Sum []byte
	if soi.FileReader != nil {
		if n, seekErr := soi.FileReader.Seek(0, io.SeekEnd); seekErr == nil {
			soi.BytesWritten = n
			_, _ = soi.FileReader.Seek(0, io.SeekStart)
		}

		hasher := md5.New()
		if _, err := io.Copy(hasher, soi.FileReader); err != nil {
			return err
		}

		md5Sum = hasher.Sum(nil)
		if _, err := soi.FileReader.Seek(0, io.SeekStart); err != nil {
			return err
		}

		streamOptions := &azblob.UploadStreamOptions{
			Concurrency: 10,
			HTTPHeaders: &blob.HTTPHeaders{BlobContentMD5: md5Sum},
		}
		_, err = storage.blobClient.UploadStream(ctx, *ctr.Name, *soi.FilePath, soi.FileReader, streamOptions)
	} else {
		soi.BytesWritten = int64(len(soi.FileBytes))
		sum := md5.Sum(soi.FileBytes)
		md5Sum = sum[:]
		bufferOptions := &azblob.UploadBufferOptions{
			Concurrency: 10,
			HTTPHeaders: &blob.HTTPHeaders{BlobContentMD5: md5Sum},
		}
		_, err = storage.blobClient.UploadBuffer(ctx, *ctr.Name, *soi.FilePath, soi.FileBytes, bufferOptions)
	}

	if err != nil {
		soi.BytesWritten = 0
		return err
	}

	md5Str := "md5:" + base64.StdEncoding.EncodeToString(md5Sum)
	soi.StorageChecksum = &md5Str
	return nil
}
