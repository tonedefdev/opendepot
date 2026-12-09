package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	versionv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	storagetypes "github.com/tonedefdev/opendepot/pkg/storage/types"
)

const (
	testGCSBucket = "bucket"
	testGCSObject = "module.zip"
)

func ptrString(s string) *string {
	return &s
}

// newTestGCSStorage builds a GoogleCloudStorage through the production NewClient path. The
// STORAGE_EMULATOR_HOST variable makes the Google client talk to the fake server without credentials.
func newTestGCSStorage(t *testing.T, handler http.HandlerFunc) *GoogleCloudStorage {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	t.Setenv("STORAGE_EMULATOR_HOST", strings.TrimPrefix(srv.URL, "http://"))

	gcsStorage := &GoogleCloudStorage{}
	if err := gcsStorage.NewClient(context.Background()); err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	return gcsStorage
}

func testGCSInput(object string) *storagetypes.StorageObjectInput {
	filePath := object
	return &storagetypes.StorageObjectInput{
		FilePath: &filePath,
		StorageConfig: &versionv1alpha1.StorageConfig{
			GCS: &versionv1alpha1.GoogleCloudStorageConfig{Bucket: testGCSBucket},
		},
	}
}

func writeGCSNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, `{"error":{"code":404,"message":"No such object"}}`)
}

func writeGCSForbidden(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, `{"error":{"code":403,"message":"Access denied"}}`)
}

func TestGoogleCloudStorageNewClientUsesEmulator(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("STORAGE_EMULATOR_HOST", strings.TrimPrefix(srv.URL, "http://"))

	gcsStorage := &GoogleCloudStorage{}
	if err := gcsStorage.NewClient(context.Background()); err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	if gcsStorage.client == nil {
		t.Error("expected NewClient to set the storage client")
	}
}

func gcsTestCRC32C(data string) uint32 {
	return crc32.Checksum([]byte(data), crc32.MakeTable(crc32.Castagnoli))
}

func gcsTestCRC32CBase64(crc uint32) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], crc)
	return base64.StdEncoding.EncodeToString(b[:])
}

// gcsObjectHandler serves the object attributes (crc32c of payload, generation 7) on the JSON API path and the payload
// on the media path, counting media downloads so tests can assert zero-egress behavior.
func gcsObjectHandler(payload string, mediaGets *int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/storage/v1/b/" + testGCSBucket + "/o/" + testGCSObject:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"%s","bucket":"%s","generation":"7","crc32c":"%s"}`,
				testGCSObject, testGCSBucket, gcsTestCRC32CBase64(gcsTestCRC32C(payload)))
		case "/" + testGCSBucket + "/" + testGCSObject:
			*mediaGets++
			_, _ = io.WriteString(w, payload)
		default:
			writeGCSNotFound(w)
		}
	}
}

func TestGoogleCloudStorageGetObjectChecksumHashesObjectBytes(t *testing.T) {
	const payload = "gcs-archive-bytes"
	const forgedChecksum = "forged-checksum"
	var mediaGets int
	handler := gcsObjectHandler(payload, &mediaGets)
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Goog-Meta-Sha256-Checksum", forgedChecksum)
		handler(w, r)
	})

	soi := testGCSInput(testGCSObject)
	if err := gcsStorage.GetObjectChecksum(context.Background(), soi); err != nil {
		t.Fatalf("GetObjectChecksum returned error: %v", err)
	}

	sum := sha256.Sum256([]byte(payload))
	want := base64.StdEncoding.EncodeToString(sum[:])
	if soi.ObjectChecksum == nil || *soi.ObjectChecksum != want {
		t.Errorf("ObjectChecksum = %v, want the SHA-256 of the object bytes %s", soi.ObjectChecksum, want)
	}

	wantCRC := "crc32c:" + gcsTestCRC32CBase64(gcsTestCRC32C(payload))
	if soi.StorageChecksum == nil || *soi.StorageChecksum != wantCRC {
		t.Errorf("StorageChecksum = %v, want %s", soi.StorageChecksum, wantCRC)
	}

	if mediaGets != 1 {
		t.Errorf("media downloads = %d, want 1 when no expected storage checksum is recorded", mediaGets)
	}

	if !soi.FileExists {
		t.Error("expected FileExists to be true")
	}
}

func TestGoogleCloudStorageGetObjectChecksumZeroEgressWhenCRC32CMatches(t *testing.T) {
	const payload = "gcs-archive-bytes"
	const recorded = "recorded-sha256"
	var mediaGets int
	gcsStorage := newTestGCSStorage(t, gcsObjectHandler(payload, &mediaGets))

	expected := "crc32c:" + gcsTestCRC32CBase64(gcsTestCRC32C(payload))
	soi := testGCSInput(testGCSObject)
	soi.ExpectedStorageChecksum = &expected
	soi.Version = &versionv1alpha1.Version{Status: versionv1alpha1.VersionStatus{Checksum: ptrString(recorded)}}
	if err := gcsStorage.GetObjectChecksum(context.Background(), soi); err != nil {
		t.Fatalf("GetObjectChecksum returned error: %v", err)
	}

	if mediaGets != 0 {
		t.Errorf("media downloads = %d, want 0 when the CRC32C matches", mediaGets)
	}

	if soi.ObjectChecksum == nil || *soi.ObjectChecksum != recorded {
		t.Errorf("ObjectChecksum = %v, want recorded Version checksum %s", soi.ObjectChecksum, recorded)
	}

	if soi.StorageChecksum == nil || *soi.StorageChecksum != expected {
		t.Errorf("StorageChecksum = %v, want %s", soi.StorageChecksum, expected)
	}
}

func TestGoogleCloudStorageGetObjectChecksumReplacedObjectFallsBack(t *testing.T) {
	const original = "original-archive-bytes"
	const replaced = "replaced-archive-bytes"
	const recorded = "recorded-sha256"
	var mediaGets int
	gcsStorage := newTestGCSStorage(t, gcsObjectHandler(replaced, &mediaGets))

	expected := "crc32c:" + gcsTestCRC32CBase64(gcsTestCRC32C(original))
	soi := testGCSInput(testGCSObject)
	soi.ExpectedStorageChecksum = &expected
	soi.Version = &versionv1alpha1.Version{Status: versionv1alpha1.VersionStatus{Checksum: ptrString(recorded)}}
	if err := gcsStorage.GetObjectChecksum(context.Background(), soi); err != nil {
		t.Fatalf("GetObjectChecksum returned error: %v", err)
	}

	if mediaGets != 1 {
		t.Errorf("media downloads = %d, want 1 when the object was replaced", mediaGets)
	}

	sum := sha256.Sum256([]byte(replaced))
	want := base64.StdEncoding.EncodeToString(sum[:])
	if soi.ObjectChecksum == nil || *soi.ObjectChecksum != want {
		t.Errorf("ObjectChecksum = %v, want the SHA-256 of the replaced bytes %s", soi.ObjectChecksum, want)
	}

	wantCRC := "crc32c:" + gcsTestCRC32CBase64(gcsTestCRC32C(replaced))
	if soi.StorageChecksum == nil || *soi.StorageChecksum != wantCRC {
		t.Errorf("StorageChecksum = %v, want %s", soi.StorageChecksum, wantCRC)
	}
}

func TestGoogleCloudStorageGetObjectChecksumNotFoundWrapsErrNotFound(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSNotFound(w)
	})

	err := gcsStorage.GetObjectChecksum(context.Background(), testGCSInput(testGCSObject))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("GetObjectChecksum error = %v, want wrapped ErrNotFound", err)
	}
}

func TestGoogleCloudStorageGetObjectChecksumBackendError(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSForbidden(w)
	})

	err := gcsStorage.GetObjectChecksum(context.Background(), testGCSInput(testGCSObject))
	if err == nil {
		t.Fatal("expected error for access denied")
	}

	if errors.Is(err, ErrNotFound) {
		t.Errorf("access denied should not be reported as ErrNotFound: %v", err)
	}
}

func TestGoogleCloudStorageGetObjectChecksumDeletedBetweenAttrsAndReadWrapsErrNotFound(t *testing.T) {
	const payload = "gcs-archive-bytes"
	var mediaGets int
	handler := gcsObjectHandler(payload, &mediaGets)
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+testGCSBucket+"/"+testGCSObject {
			writeGCSNotFound(w)
			return
		}

		handler(w, r)
	})

	soi := testGCSInput(testGCSObject)
	err := gcsStorage.GetObjectChecksum(context.Background(), soi)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("GetObjectChecksum error = %v, want wrapped ErrNotFound", err)
	}

	if soi.FileExists || soi.ObjectChecksum != nil || soi.StorageChecksum != nil {
		t.Errorf("FileExists = %t, ObjectChecksum = %v, StorageChecksum = %v, want false and nil",
			soi.FileExists, soi.ObjectChecksum, soi.StorageChecksum)
	}
}

func TestGoogleCloudStorageGetObjectChecksumTruncatedBodyReturnsError(t *testing.T) {
	const payload = "gcs-archive-bytes"
	handler := gcsObjectHandler(payload, new(int))
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+testGCSBucket+"/"+testGCSObject {
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, payload[:5])
			return
		}

		handler(w, r)
	})

	soi := testGCSInput(testGCSObject)
	err := gcsStorage.GetObjectChecksum(context.Background(), soi)
	if err == nil {
		t.Fatal("expected an error for a truncated object body")
	}

	if errors.Is(err, ErrNotFound) {
		t.Errorf("truncated body should not be reported as ErrNotFound: %v", err)
	}

	if soi.FileExists || soi.ObjectChecksum != nil || soi.StorageChecksum != nil {
		t.Errorf("FileExists = %t, ObjectChecksum = %v, StorageChecksum = %v, want false and nil",
			soi.FileExists, soi.ObjectChecksum, soi.StorageChecksum)
	}
}

func TestGoogleCloudStorageGetObjectChecksumMediaBackendErrorReturnsError(t *testing.T) {
	const payload = "gcs-archive-bytes"
	handler := gcsObjectHandler(payload, new(int))
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+testGCSBucket+"/"+testGCSObject {
			writeGCSForbidden(w)
			return
		}

		handler(w, r)
	})

	soi := testGCSInput(testGCSObject)
	err := gcsStorage.GetObjectChecksum(context.Background(), soi)
	if err == nil {
		t.Fatal("expected an error for a media read failure")
	}

	if errors.Is(err, ErrNotFound) {
		t.Errorf("media read failure should not be reported as ErrNotFound: %v", err)
	}

	if soi.FileExists || soi.ObjectChecksum != nil || soi.StorageChecksum != nil {
		t.Errorf("FileExists = %t, ObjectChecksum = %v, StorageChecksum = %v, want false and nil",
			soi.FileExists, soi.ObjectChecksum, soi.StorageChecksum)
	}
}

func TestGoogleCloudStorageGetObjectStreamsMedia(t *testing.T) {
	const payload = "gcs-archive"
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+testGCSBucket+"/"+testGCSObject {
			writeGCSNotFound(w)
			return
		}

		_, _ = io.WriteString(w, payload)
	})

	reader, err := gcsStorage.GetObject(context.Background(), testGCSInput(testGCSObject))
	if err != nil {
		t.Fatalf("GetObject returned error: %v", err)
	}

	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading object: %v", err)
	}

	if string(got) != payload {
		t.Errorf("object contents = %q, want %q", got, payload)
	}
}

func TestGoogleCloudStorageGetObjectNotFoundWrapsErrNotFound(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSNotFound(w)
	})

	_, err := gcsStorage.GetObject(context.Background(), testGCSInput(testGCSObject))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("GetObject error = %v, want wrapped ErrNotFound", err)
	}
}

func TestGoogleCloudStorageGetObjectBackendError(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSForbidden(w)
	})

	_, err := gcsStorage.GetObject(context.Background(), testGCSInput(testGCSObject))
	if err == nil {
		t.Fatal("expected error for access denied")
	}

	if errors.Is(err, ErrNotFound) {
		t.Errorf("access denied should not be reported as ErrNotFound: %v", err)
	}
}

func TestGoogleCloudStorageDeleteObject(t *testing.T) {
	var gotMethod string
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		w.WriteHeader(http.StatusNoContent)
	})

	if err := gcsStorage.DeleteObject(context.Background(), testGCSInput(testGCSObject)); err != nil {
		t.Fatalf("DeleteObject returned error: %v", err)
	}

	if gotMethod != http.MethodDelete {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
}

func TestGoogleCloudStorageDeleteObjectMissingIsNoop(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSNotFound(w)
	})

	if err := gcsStorage.DeleteObject(context.Background(), testGCSInput(testGCSObject)); err != nil {
		t.Errorf("DeleteObject on missing object returned error: %v", err)
	}
}

func TestGoogleCloudStorageDeleteObjectBackendError(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSForbidden(w)
	})

	if err := gcsStorage.DeleteObject(context.Background(), testGCSInput(testGCSObject)); err == nil {
		t.Error("expected error for access denied")
	}
}

func TestGoogleCloudStoragePutObjectSetsChecksumMetadata(t *testing.T) {
	tests := []struct {
		name        string
		object      string
		contentType string
	}{
		{name: "zip archive", object: "module.zip", contentType: "application/zip"},
		{name: "tar archive", object: "module.tar", contentType: "application/x-tar"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotBody string
			gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				gotBody = string(body)
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"name":"%s","crc32c":"%s"}`, tt.object, gcsTestCRC32CBase64(gcsTestCRC32C("payload-bytes")))
			})

			checksum := "checksum-value"
			soi := testGCSInput(tt.object)
			soi.ArchiveChecksum = &checksum
			soi.FileBytes = []byte("payload-bytes")
			if err := gcsStorage.PutObject(context.Background(), soi); err != nil {
				t.Fatalf("PutObject returned error: %v", err)
			}

			if strings.Contains(gotBody, "sha256-checksum") || strings.Contains(gotBody, "checksum-value") {
				t.Errorf("upload must not write sha256 checksum metadata")
			}

			wantCRC := "crc32c:" + gcsTestCRC32CBase64(gcsTestCRC32C("payload-bytes"))
			if soi.StorageChecksum == nil || *soi.StorageChecksum != wantCRC {
				t.Errorf("StorageChecksum = %v, want %s", soi.StorageChecksum, wantCRC)
			}

			if !strings.Contains(gotBody, tt.contentType) {
				t.Errorf("upload is missing content type %q", tt.contentType)
			}

			if soi.BytesWritten != int64(len("payload-bytes")) {
				t.Errorf("BytesWritten = %d, want %d", soi.BytesWritten, len("payload-bytes"))
			}
		})
	}
}

func TestGoogleCloudStoragePutObjectFromReader(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"`+testGCSObject+`"}`)
	})

	checksum := "checksum-value"
	soi := testGCSInput(testGCSObject)
	soi.ArchiveChecksum = &checksum
	soi.FileReader = strings.NewReader("streamed-payload")
	if err := gcsStorage.PutObject(context.Background(), soi); err != nil {
		t.Fatalf("PutObject returned error: %v", err)
	}

	if soi.BytesWritten != int64(len("streamed-payload")) {
		t.Errorf("BytesWritten = %d, want %d", soi.BytesWritten, len("streamed-payload"))
	}
}

func TestGoogleCloudStoragePutObjectBackendErrorResetsBytesWritten(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSForbidden(w)
	})

	checksum := "checksum-value"
	soi := testGCSInput(testGCSObject)
	soi.ArchiveChecksum = &checksum
	soi.FileBytes = []byte("payload-bytes")
	if err := gcsStorage.PutObject(context.Background(), soi); err == nil {
		t.Fatal("expected error for access denied")
	}

	if soi.BytesWritten != 0 {
		t.Errorf("BytesWritten = %d, want 0 after failed upload", soi.BytesWritten)
	}
}

func TestGoogleCloudStoragePresignObjectWithoutSigningCredentials(t *testing.T) {
	gcsStorage := newTestGCSStorage(t, func(w http.ResponseWriter, _ *http.Request) {
		writeGCSNotFound(w)
	})

	soi := testGCSInput(testGCSObject)
	if err := gcsStorage.PresignObject(context.Background(), soi); err == nil {
		t.Error("expected error when no signing credentials are configured")
	}
}
