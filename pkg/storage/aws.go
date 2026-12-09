package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	storagetypes "github.com/tonedefdev/opendepot/pkg/storage/types"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type AmazonS3Storage struct {
	client *s3.Client
}

// NewClient initializes a new AWS S3 storage client.
func (storage *AmazonS3Storage) NewClient(ctx context.Context, region string) error {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return fmt.Errorf("unable to load SDK config: %w", err)
	}

	usePathStyle, _ := strconv.ParseBool(os.Getenv("OPENDEPOT_S3_USE_PATH_STYLE"))
	storage.client = s3.NewFromConfig(cfg, func(options *s3.Options) {
		options.UsePathStyle = usePathStyle
	})

	return nil
}

// GetObject retrieves the object from S3 and returns an io.Reader to stream the file from the server
func (storage *AmazonS3Storage) GetObject(ctx context.Context, soi *storagetypes.StorageObjectInput) (io.Reader, error) {
	resp, err := storage.client.GetObject(ctx, &s3.GetObjectInput{
		ChecksumMode: types.ChecksumModeEnabled,
		Bucket:       &soi.StorageConfig.S3.Bucket,
		Key:          soi.FilePath,
	})

	if err != nil {
		var noSuchKey *types.NoSuchKey

		if errors.As(err, &noSuchKey) {
			return nil, fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return nil, err
	}

	return resp.Body, nil
}

// GetObjectChecksum retrieves the object metadata from the bucket and sets the sha256 checksum on the soi receiver's field 'ObjectChecksum'.
// If the object exists the function sets the soi receiver's field 'FileExists' to true, even when the object has no
// checksum. In that case 'ObjectChecksum' is nil.
// If the key cannot be found the function returns an error wrapping ErrNotFound.
func (storage *AmazonS3Storage) GetObjectChecksum(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	resp, err := storage.client.HeadObject(ctx, &s3.HeadObjectInput{
		ChecksumMode: types.ChecksumModeEnabled,
		Bucket:       &soi.StorageConfig.S3.Bucket,
		Key:          soi.FilePath,
	})

	if err != nil {
		var notFound *types.NotFound
		var noSuchKey *types.NoSuchKey

		if errors.As(err, &notFound) || errors.As(err, &noSuchKey) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return err
	}

	soi.FileExists = true
	soi.ObjectChecksum = nil
	if resp.ChecksumSHA256 != nil && *resp.ChecksumSHA256 != "" {
		soi.ObjectChecksum = resp.ChecksumSHA256
	}

	return nil
}

// DeleteObject deletes the Version file from the specified bucket.
func (storage *AmazonS3Storage) DeleteObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	_, err := storage.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: &soi.StorageConfig.S3.Bucket,
		Key:    soi.FilePath,
	})

	if err != nil {
		return err
	}

	return nil
}

// PresignObject generates a time-limited pre-signed URL for the S3 object and sets it on soi.PresignedURL.
func (storage *AmazonS3Storage) PresignObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	ttl := soi.PresignTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}

	presignClient := s3.NewPresignClient(storage.client)
	result, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &soi.StorageConfig.S3.Bucket,
		Key:    soi.FilePath,
	}, s3.WithPresignExpires(ttl))

	if err != nil {
		return fmt.Errorf("s3: failed to generate presigned URL: %w", err)
	}

	soi.PresignedURL = &result.URL
	return nil
}

// PutObject puts the Version file in the specified bucket with its computed base64 encoded SHA256 checksum.
func (storage *AmazonS3Storage) PutObject(ctx context.Context, soi *storagetypes.StorageObjectInput) error {
	var body io.ReadSeeker
	if soi.FileReader != nil {
		body = soi.FileReader
		if n, err := soi.FileReader.Seek(0, io.SeekEnd); err == nil {
			soi.BytesWritten = n
			_, _ = soi.FileReader.Seek(0, io.SeekStart)
		}
	} else {
		body = bytes.NewReader(soi.FileBytes)
		soi.BytesWritten = int64(len(soi.FileBytes))
	}

	_, err := storage.client.PutObject(ctx, &s3.PutObjectInput{
		ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
		ChecksumSHA256:    soi.ArchiveChecksum,
		Bucket:            &soi.StorageConfig.S3.Bucket,
		Key:               soi.FilePath,
		Body:              body,
	})
	if err != nil {
		soi.BytesWritten = 0
		return err
	}

	return nil
}
