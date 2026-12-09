package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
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

// formatCRC32C returns the GCS CRC32C value as "crc32c:<base64>" where the base64 payload is the big-endian uint32.
func formatCRC32C(crc uint32) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], crc)
	return "crc32c:" + base64.StdEncoding.EncodeToString(b[:])
}

// GetObjectChecksum reads the object's server-computed CRC32C from its attributes without downloading the object.
// When soi.ExpectedStorageChecksum matches that CRC32C, the recorded Version.Status.Checksum is trusted and no object
// bytes are read. Otherwise the object is streamed and the base64 encoded SHA256 checksum of its bytes is computed.
// The checksum is never read from object metadata because metadata is writable by anyone with write access to the bucket.
// If the object is found, it sets the soi receiver's fields 'ObjectChecksum', 'StorageChecksum', and 'FileExists'.
// If the object cannot be found the function returns an error wrapping ErrNotFound.
func (gcs *GoogleCloudStorage) GetObjectChecksum(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName)
	attrs, err := obj.Attrs(ctx)
	if err != nil {
		var apiErr *googleapi.Error
		if errors.Is(err, storage.ErrObjectNotExist) || (errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound) {
			soi.FileExists = false
			soi.ObjectChecksum = nil
			soi.StorageChecksum = nil
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return err
	}

	actual := formatCRC32C(attrs.CRC32C)
	soi.FileExists = true
	soi.StorageChecksum = &actual

	if soi.ExpectedStorageChecksum != nil && *soi.ExpectedStorageChecksum != "" && actual == *soi.ExpectedStorageChecksum &&
		soi.Version != nil && soi.Version.Status.Checksum != nil {
		soi.ObjectChecksum = soi.Version.Status.Checksum
		return nil
	}

	objReader := obj.ReadCompressed(true)
	if attrs.Generation != 0 {
		objReader = obj.If(storage.Conditions{GenerationMatch: attrs.Generation}).ReadCompressed(true)
	}

	reader, err := objReader.NewReader(ctx)
	if err != nil {
		soi.FileExists = false
		soi.ObjectChecksum = nil
		soi.StorageChecksum = nil
		var apiErr *googleapi.Error
		if errors.Is(err, storage.ErrObjectNotExist) || (errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return err
	}
	defer reader.Close()

	h := sha256.New()
	if _, err := io.Copy(h, reader); err != nil {
		soi.FileExists = false
		soi.ObjectChecksum = nil
		soi.StorageChecksum = nil
		return err
	}

	checksum := base64.StdEncoding.EncodeToString(h.Sum(nil))
	soi.ObjectChecksum = &checksum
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

// PutObject uploads the Version file to the specified GCS bucket. The SHA256 checksum is tracked on the Version status
// and no custom object metadata is written. After the upload is finalized, the server-computed CRC32C is recorded on
// soi.StorageChecksum as "crc32c:<base64>".
func (gcs *GoogleCloudStorage) PutObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	bucketName := soi.StorageConfig.GCS.Bucket
	objectName := *soi.FilePath

	bucket := gcs.client.Bucket(bucketName)
	obj := bucket.Object(objectName)
	wc := obj.NewWriter(ctx)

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

	if attrs := wc.Attrs(); attrs != nil {
		crc := formatCRC32C(attrs.CRC32C)
		soi.StorageChecksum = &crc
	}

	return nil
}
