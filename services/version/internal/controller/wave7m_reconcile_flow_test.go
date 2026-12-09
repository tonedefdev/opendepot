package controller

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-logr/logr"
	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/registry"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8stypes "k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

type wave7mArchiveCounts struct {
	tarball atomic.Int32
	zipball atomic.Int32
}

func wave7mArchiveTransport(t *testing.T, archive []byte, status int) *wave7mArchiveCounts {
	t.Helper()

	counts := &wave7mArchiveCounts{}
	original := http.DefaultTransport
	http.DefaultTransport = jevRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Host == "api.github.com" && strings.Contains(req.URL.Path, "/tarball/"):
			counts.tarball.Add(1)
			header := http.Header{"Location": []string{"https://codeload.test/archive"}}
			return jevHTTPResponse(req, http.StatusFound, header, nil), nil
		case req.URL.Host == "api.github.com" && strings.Contains(req.URL.Path, "/zipball/"):
			counts.zipball.Add(1)
			header := http.Header{"Location": []string{"https://codeload.test/archive"}}
			return jevHTTPResponse(req, http.StatusFound, header, nil), nil
		case req.URL.Host == "codeload.test":
			return jevHTTPResponse(req, status, nil, archive), nil
		default:
			return jevHTTPResponse(req, http.StatusNotFound, nil, nil), nil
		}
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	return counts
}

func wave7mInlineModule(name, dir string) *opendepotv1alpha1.Version {
	version := wave6KModuleVersion(name, wave6KFileSystemConfig(dir))
	version.Spec.ModuleConfigRef.RepoOwner = "acme"
	repoURL := "https://github.com/acme/vpc"
	version.Spec.ModuleConfigRef.RepoUrl = &repoURL
	controllerutil.AddFinalizer(version, opendepotv1alpha1.OpenDepotFinalizer)

	return version
}

func wave7mReconciler(t *testing.T, objects ...client.Object) *VersionReconciler {
	t.Helper()

	reconciler := wave6KReconciler(t, objects...)
	reconciler.APIReader = reconciler.Client

	return reconciler
}

func wave7mProviderReconciler(t *testing.T, objects ...client.Object) *VersionReconciler {
	t.Helper()

	scheme := helpersCovScheme(t)

	return &VersionReconciler{
		Client: fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(objects...).
			WithStatusSubresource(&opendepotv1alpha1.Version{}, &opendepotv1alpha1.Provider{}).
			Build(),
		Scheme: scheme,
		Log:    logr.Discard(),
	}
}

func wave7mGetVersion(t *testing.T, reconciler *VersionReconciler, name string) *opendepotv1alpha1.Version {
	t.Helper()

	version := &opendepotv1alpha1.Version{}
	if err := reconciler.Get(context.Background(), k8stypes.NamespacedName{Name: name, Namespace: "default"}, version); err != nil {
		t.Fatalf("get version %s: %v", name, err)
	}

	return version
}

func wave7mSyncThenSetForceSync(t *testing.T, reconciler *VersionReconciler, version *opendepotv1alpha1.Version) *opendepotv1alpha1.Version {
	t.Helper()

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("first Reconcile: %v", err)
	}

	current := wave7mGetVersion(t, reconciler, version.Name)
	current.Spec.ForceSync = true
	if err := reconciler.Update(context.Background(), current); err != nil {
		t.Fatalf("set forceSync: %v", err)
	}

	return current
}

func TestWave7MReconcileModuleFirstSyncStoresArchive(t *testing.T) {
	dir := t.TempDir()
	counts := wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-sync-1-0-0", dir)
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	synced := wave7mGetVersion(t, reconciler, version.Name)
	if !synced.Status.Synced || synced.Status.Checksum == nil || synced.Spec.FileName == nil {
		t.Fatalf("status synced=%v checksum=%v fileName=%v, want a stored module", synced.Status.Synced, synced.Status.Checksum, synced.Spec.FileName)
	}

	if counts.zipball.Load() != 1 && counts.tarball.Load() != 1 {
		t.Fatalf("archive downloads: tarball=%d zipball=%d, want one", counts.tarball.Load(), counts.zipball.Load())
	}
}

func TestWave7MReconcileModuleFastPathSkipsDownload(t *testing.T) {
	dir := t.TempDir()
	counts := wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-fast-1-0-0", dir)
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("first Reconcile: %v", err)
	}

	before := counts.tarball.Load() + counts.zipball.Load()
	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("second Reconcile: %v", err)
	}

	if after := counts.tarball.Load() + counts.zipball.Load(); after != before {
		t.Fatalf("fast path downloaded again: downloads %d -> %d", before, after)
	}
}

func TestWave7MReconcileForceSyncRedownloadsArchive(t *testing.T) {
	dir := t.TempDir()
	counts := wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-force-1-0-0", dir)
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("first Reconcile: %v", err)
	}

	current := wave7mGetVersion(t, reconciler, version.Name)
	current.Spec.ForceSync = true
	if err := reconciler.Update(context.Background(), current); err != nil {
		t.Fatalf("set forceSync: %v", err)
	}

	before := counts.tarball.Load() + counts.zipball.Load()
	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("forced Reconcile: %v", err)
	}

	if after := counts.tarball.Load() + counts.zipball.Load(); after != before+1 {
		t.Fatalf("forced sync downloads %d -> %d, want one more download", before, after)
	}
}

func TestWave7MReconcileModuleZipFileNameUsesZipball(t *testing.T) {
	dir := t.TempDir()
	counts := wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-zip-1-0-0", dir)
	fileName := "vpc-zip-1-0-0.zip"
	version.Spec.FileName = &fileName
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	if counts.zipball.Load() != 1 {
		t.Fatalf("zipball downloads = %d, want 1 for a .zip FileName", counts.zipball.Load())
	}
}

func TestWave7MReconcileModuleArchiveFailureRecordsStatus(t *testing.T) {
	dir := t.TempDir()
	wave7mArchiveTransport(t, nil, http.StatusInternalServerError)
	version := wave7mInlineModule("vpc-fail-1-0-0", dir)
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err == nil {
		t.Fatal("Reconcile succeeded although the archive download failed")
	}

	failed := wave7mGetVersion(t, reconciler, version.Name)
	if !strings.Contains(failed.Status.SyncStatus, "Failed to retrieve module archive") {
		t.Fatalf("SyncStatus = %q, want a retrieval failure", failed.Status.SyncStatus)
	}
}

func TestWave7MReconcileImmutableChecksumMismatchIsRejected(t *testing.T) {
	dir := t.TempDir()
	wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-immutable-1-0-0", dir)
	immutable := true
	version.Spec.ModuleConfigRef.Immutable = &immutable
	stale := "stale-checksum"
	version.Status.Checksum = &stale
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err == nil || !strings.Contains(err.Error(), "marked immutable") {
		t.Fatalf("err = %v, want an immutable checksum error", err)
	}
}

func TestWave7MReconcileAuthenticatedModuleWithoutSecretFails(t *testing.T) {
	dir := t.TempDir()
	wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-auth-1-0-0", dir)
	version.Spec.ModuleConfigRef.GithubClientConfig = &opendepotv1alpha1.GithubClientConfig{UseAuthenticatedClient: true}
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err == nil {
		t.Fatal("Reconcile succeeded without the GitHub application secret")
	}
}

func TestWave7MPrepareModuleVersionInlineGeneratesFileName(t *testing.T) {
	version := wave6KModuleVersion("vpc-prepare-1-0-0", nil)
	version.Spec.ModuleConfigRef.Name = nil
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.prepareModuleVersion(context.Background(), wave6KRequest(version.Name), version); err != nil {
		t.Fatalf("prepareModuleVersion: %v", err)
	}

	if version.Spec.FileName == nil || !strings.HasSuffix(*version.Spec.FileName, ".zip") {
		t.Fatalf("FileName = %v, want a generated .zip name", version.Spec.FileName)
	}
}

func TestWave7MPrepareModuleVersionMissingConfigRefErrors(t *testing.T) {
	version := wave6KModuleVersion("vpc-prepare-2-0-0", nil)
	version.Spec.ModuleConfigRef = nil
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.prepareModuleVersion(context.Background(), wave6KRequest(version.Name), version); err == nil {
		t.Fatal("prepareModuleVersion accepted a version without moduleConfigRef")
	}
}

func TestWave7MPrepareModuleVersionUsesModuleCRVersionRef(t *testing.T) {
	module := &opendepotv1alpha1.Module{
		ObjectMeta: metav1.ObjectMeta{Name: "vpc", Namespace: "default"},
		Spec: opendepotv1alpha1.ModuleSpec{
			ModuleConfig: opendepotv1alpha1.ModuleConfig{Provider: "aws", RepoOwner: "acme"},
		},
	}
	fileName := "vpc-1.0.0.zip"
	module.Status.ModuleVersionRefs = map[string]*opendepotv1alpha1.ModuleVersion{
		"1.0.0": {FileName: &fileName},
	}

	moduleName := "vpc"
	version := wave6KModuleVersion("vpc-prepare-3-0-0", nil)
	version.Spec.ModuleConfigRef.Name = &moduleName
	reconciler := wave7mReconciler(t, module, version)

	if _, err := reconciler.prepareModuleVersion(context.Background(), wave6KRequest(version.Name), version); err != nil {
		t.Fatalf("prepareModuleVersion: %v", err)
	}

	if version.Spec.FileName == nil || *version.Spec.FileName != fileName {
		t.Fatalf("FileName = %v, want %s from the Module CR", version.Spec.FileName, fileName)
	}

	if version.Spec.ModuleConfigRef.Provider != "aws" {
		t.Fatalf("Provider = %q, want the Module CR provider", version.Spec.ModuleConfigRef.Provider)
	}
}

func TestWave7MPrepareModuleVersionMissingModuleCRFallsBackToInline(t *testing.T) {
	moduleName := "absent-module"
	version := wave6KModuleVersion("vpc-prepare-4-0-0", nil)
	version.Spec.ModuleConfigRef.Name = &moduleName
	reconciler := wave7mReconciler(t, version)

	if _, err := reconciler.prepareModuleVersion(context.Background(), wave6KRequest(version.Name), version); err != nil {
		t.Fatalf("prepareModuleVersion: %v", err)
	}

	if version.Spec.FileName == nil {
		t.Fatal("inline fallback did not generate a FileName")
	}
}

func TestWave7MPrepareProviderVersionDefaultsNameFromLabel(t *testing.T) {
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "aws-1-0-0",
			Namespace: "default",
			Labels:    map[string]string{"opendepot.defdev.io/provider": "aws"},
		},
		Spec: opendepotv1alpha1.VersionSpec{
			Type:              opendepotv1alpha1.OpenDepotProvider,
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{},
		},
	}

	reconciler := wave7mReconciler(t, version)
	if _, err := reconciler.prepareProviderVersion(version); err != nil {
		t.Fatalf("prepareProviderVersion: %v", err)
	}

	if version.Spec.ProviderConfigRef.Name == nil || *version.Spec.ProviderConfigRef.Name != "aws" {
		t.Fatalf("ProviderConfigRef.Name = %v, want the label value", version.Spec.ProviderConfigRef.Name)
	}
}

func TestWave7MPrepareProviderVersionRequiresNameOrLabel(t *testing.T) {
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: "aws-2-0-0", Namespace: "default"},
		Spec: opendepotv1alpha1.VersionSpec{
			Type:              opendepotv1alpha1.OpenDepotProvider,
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{},
		},
	}

	reconciler := wave7mReconciler(t, version)
	if _, err := reconciler.prepareProviderVersion(version); err == nil {
		t.Fatal("prepareProviderVersion accepted a provider version with no name or label")
	}
}

func TestWave7MPatchProviderResolvedRepoSetsEmptyStatus(t *testing.T) {
	providerName := "aws"
	provider := &opendepotv1alpha1.Provider{ObjectMeta: metav1.ObjectMeta{Name: "aws", Namespace: "default"}}
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: "aws-3-0-0", Namespace: "default"},
		Spec: opendepotv1alpha1.VersionSpec{
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{Name: &providerName},
		},
	}
	reconciler := wave7mProviderReconciler(t, provider, version)

	if err := reconciler.patchProviderResolvedRepo(context.Background(), version, "https://github.com/acme/terraform-provider-aws"); err != nil {
		t.Fatalf("patchProviderResolvedRepo: %v", err)
	}

	patched := &opendepotv1alpha1.Provider{}
	if err := reconciler.Get(context.Background(), k8stypes.NamespacedName{Name: "aws", Namespace: "default"}, patched); err != nil {
		t.Fatalf("get provider: %v", err)
	}

	if patched.Status.ResolvedSourceRepository != "https://github.com/acme/terraform-provider-aws" {
		t.Fatalf("ResolvedSourceRepository = %q, want the repo URL", patched.Status.ResolvedSourceRepository)
	}
}

func TestWave7MPatchProviderResolvedRepoKeepsExistingStatus(t *testing.T) {
	providerName := "aws"
	provider := &opendepotv1alpha1.Provider{
		ObjectMeta: metav1.ObjectMeta{Name: "aws", Namespace: "default"},
		Status:     opendepotv1alpha1.ProviderStatus{ResolvedSourceRepository: "https://github.com/original/repo"},
	}
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: "aws-4-0-0", Namespace: "default"},
		Spec: opendepotv1alpha1.VersionSpec{
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{Name: &providerName},
		},
	}
	reconciler := wave7mProviderReconciler(t, provider, version)

	if err := reconciler.patchProviderResolvedRepo(context.Background(), version, "https://github.com/acme/other"); err != nil {
		t.Fatalf("patchProviderResolvedRepo: %v", err)
	}

	kept := &opendepotv1alpha1.Provider{}
	if err := reconciler.Get(context.Background(), k8stypes.NamespacedName{Name: "aws", Namespace: "default"}, kept); err != nil {
		t.Fatalf("get provider: %v", err)
	}

	if kept.Status.ResolvedSourceRepository != "https://github.com/original/repo" {
		t.Fatalf("ResolvedSourceRepository = %q, want the original value kept", kept.Status.ResolvedSourceRepository)
	}
}

func TestWave7MPatchProviderResolvedRepoSkipsWithoutRepoOrProvider(t *testing.T) {
	providerName := "missing"
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: "aws-5-0-0", Namespace: "default"},
		Spec: opendepotv1alpha1.VersionSpec{
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{Name: &providerName},
		},
	}
	reconciler := wave7mProviderReconciler(t, version)

	if err := reconciler.patchProviderResolvedRepo(context.Background(), version, ""); err != nil {
		t.Fatalf("empty repo URL: %v", err)
	}

	if err := reconciler.patchProviderResolvedRepo(context.Background(), version, "https://github.com/acme/x"); err != nil {
		t.Fatalf("missing provider: %v", err)
	}
}

type wave7mProviderUpstream struct {
	body []byte
}

func wave7mMockProviderUpstream(t *testing.T, body []byte) *wave7mProviderUpstream {
	t.Helper()

	upstream := &wave7mProviderUpstream{body: body}
	original := http.DefaultTransport
	http.DefaultTransport = jevRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "providers.test" {
			return jevHTTPResponse(req, http.StatusOK, nil, upstream.body), nil
		}

		return jevHTTPResponse(req, http.StatusNotFound, nil, nil), nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	originalLookup := lookupProviderDownload
	lookupProviderDownload = func(_ context.Context, _, _, _, _, _, _ string) (*registry.ProviderDownload, error) {
		sum := sha256.Sum256(upstream.body)

		return &registry.ProviderDownload{
			DownloadURL: "https://providers.test/terraform-provider-null.zip",
			Filename:    "terraform-provider-null.zip",
			Shasum:      hex.EncodeToString(sum[:]),
		}, nil
	}
	t.Cleanup(func() { lookupProviderDownload = originalLookup })

	return upstream
}

func wave7mProviderFlowReconciler(t *testing.T, objects ...client.Object) *VersionReconciler {
	t.Helper()

	reconciler := wave7mProviderReconciler(t, objects...)
	reconciler.APIReader = reconciler.Client
	reconciler.downloadSem = make(chan struct{}, 1)

	return reconciler
}

func wave7mImmutableProviderVersion(name, dir string, immutable *bool) *opendepotv1alpha1.Version {
	providerName := "null"
	version := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: opendepotv1alpha1.VersionSpec{
			Type:            opendepotv1alpha1.OpenDepotProvider,
			Version:         "3.2.4",
			OperatingSystem: "linux",
			Architecture:    "arm64",
			ProviderConfigRef: &opendepotv1alpha1.ProviderConfig{
				Name:          &providerName,
				Immutable:     immutable,
				StorageConfig: wave6KFileSystemConfig(dir),
			},
		},
	}
	controllerutil.AddFinalizer(version, opendepotv1alpha1.OpenDepotFinalizer)

	return version
}

func wave7mProviderChecksum(body []byte) string {
	sum := sha256.Sum256(body)

	return base64.StdEncoding.EncodeToString(sum[:])
}

func wave7mStoredProviderBytes(t *testing.T, version *opendepotv1alpha1.Version) []byte {
	t.Helper()

	filePath, err := getVersionFilePath(version)
	if err != nil {
		t.Fatalf("getVersionFilePath: %v", err)
	}

	stored, err := os.ReadFile(*filePath)
	if err != nil {
		t.Fatalf("read stored provider archive: %v", err)
	}

	return stored
}

func TestWave7MReconcileProviderImmutableFirstSyncRecordsChecksum(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-first-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	synced := wave7mGetVersion(t, reconciler, version.Name)
	if !synced.Status.Synced || synced.Status.Checksum == nil || *synced.Status.Checksum != wave7mProviderChecksum(archive) {
		t.Fatalf("synced=%v checksum=%v, want a synced immutable provider with the archive checksum", synced.Status.Synced, synced.Status.Checksum)
	}
}

func TestWave7MReconcileProviderImmutableForceSyncRejectsChangedArchive(t *testing.T) {
	original := []byte("provider archive v1")
	upstream := wave7mMockProviderUpstream(t, original)
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-reject-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)
	current := wave7mSyncThenSetForceSync(t, reconciler, version)
	originalChecksum := *current.Status.Checksum

	upstream.body = []byte("provider archive v2")
	_, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name))
	if err == nil || !strings.Contains(err.Error(), "version is marked immutable") {
		t.Fatalf("Reconcile error = %v, want an immutable rejection", err)
	}

	rejected := wave7mGetVersion(t, reconciler, version.Name)
	if rejected.Status.Synced {
		t.Fatal("Synced = true after an immutable rejection, want false")
	}

	if rejected.Status.Checksum == nil || *rejected.Status.Checksum != originalChecksum {
		t.Fatalf("checksum = %v, want the original checksum kept", rejected.Status.Checksum)
	}

	if stored := wave7mStoredProviderBytes(t, rejected); string(stored) != string(original) {
		t.Fatalf("stored archive = %q, want the original bytes kept", stored)
	}
}

func TestWave7MReconcileProviderImmutableForceSyncUnchangedArchiveSucceeds(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-same-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)
	wave7mSyncThenSetForceSync(t, reconciler, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("forced Reconcile with unchanged archive: %v", err)
	}

	resynced := wave7mGetVersion(t, reconciler, version.Name)
	if !resynced.Status.Synced || resynced.Status.Checksum == nil || *resynced.Status.Checksum != wave7mProviderChecksum(archive) {
		t.Fatalf("synced=%v checksum=%v, want a synced immutable provider", resynced.Status.Synced, resynced.Status.Checksum)
	}

	if resynced.Spec.ForceSync {
		t.Fatal("ForceSync still set after a successful sync")
	}
}

func TestWave7MReconcileProviderMutableForceSyncOverwritesChangedArchive(t *testing.T) {
	original := []byte("provider archive v1")
	upstream := wave7mMockProviderUpstream(t, original)
	immutable := false
	version := wave7mImmutableProviderVersion("null-mutable-overwrite-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)
	wave7mSyncThenSetForceSync(t, reconciler, version)

	updated := []byte("provider archive v2")
	upstream.body = updated
	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("forced Reconcile: %v", err)
	}

	overwritten := wave7mGetVersion(t, reconciler, version.Name)
	if overwritten.Status.Checksum == nil || *overwritten.Status.Checksum != wave7mProviderChecksum(updated) {
		t.Fatalf("checksum = %v, want the updated archive checksum", overwritten.Status.Checksum)
	}

	if stored := wave7mStoredProviderBytes(t, overwritten); string(stored) != string(updated) {
		t.Fatalf("stored archive = %q, want the updated bytes", stored)
	}
}

func TestWave7MReconcileProviderImmutableNilChecksumRejectsExistingArchive(t *testing.T) {
	stored := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, []byte("provider archive v2"))
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-nil-status-3-2-4", t.TempDir(), &immutable)
	fileName := "terraform-provider-null-nil-status.zip"
	version.Spec.FileName = &fileName

	filePath, err := getVersionFilePath(version)
	if err != nil {
		t.Fatalf("getVersionFilePath: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(*filePath), 0o755); err != nil {
		t.Fatalf("create storage directory: %v", err)
	}

	if err := os.WriteFile(*filePath, stored, 0o600); err != nil {
		t.Fatalf("seed stored provider archive: %v", err)
	}

	reconciler := wave7mProviderFlowReconciler(t, version)
	_, err = reconciler.Reconcile(context.Background(), wave6KRequest(version.Name))
	if err == nil || !strings.Contains(err.Error(), "marked immutable") {
		t.Fatalf("Reconcile error = %v, want an immutable rejection", err)
	}

	rejected := wave7mGetVersion(t, reconciler, version.Name)
	if rejected.Status.Synced {
		t.Fatal("Synced = true after an immutable rejection, want false")
	}

	if got := wave7mStoredProviderBytes(t, rejected); string(got) != string(stored) {
		t.Fatalf("stored archive = %q, want the existing bytes left untouched", got)
	}
}

func wave7mFakeS3(t *testing.T, headChecksum string) *atomic.Int32 {
	t.Helper()

	puts := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			if headChecksum != "" {
				w.Header().Set("x-amz-checksum-sha256", headChecksum)
			}

			w.WriteHeader(http.StatusOK)
		case http.MethodPut:
			puts.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	t.Setenv("AWS_ENDPOINT_URL", srv.URL)
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret-key")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("OPENDEPOT_S3_USE_PATH_STYLE", "true")

	return puts
}

func wave7mS3StorageConfig() *opendepotv1alpha1.StorageConfig {
	return &opendepotv1alpha1.StorageConfig{
		S3: &opendepotv1alpha1.AmazonS3Config{Bucket: "opendepot", Region: "us-east-1"},
	}
}

func TestWave7MReconcileProviderImmutableExistingMatchingObjectSkipsPut(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	puts := wave7mFakeS3(t, wave7mProviderChecksum(archive))
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-s3-match-3-2-4", t.TempDir(), &immutable)
	version.Spec.ProviderConfigRef.StorageConfig = wave7mS3StorageConfig()
	reconciler := wave7mProviderFlowReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	if got := puts.Load(); got != 0 {
		t.Fatalf("PUT count = %d, want 0 when the stored object matches the archive", got)
	}

	synced := wave7mGetVersion(t, reconciler, version.Name)
	if !synced.Status.Synced || synced.Status.Checksum == nil || *synced.Status.Checksum != wave7mProviderChecksum(archive) {
		t.Fatalf("synced=%v checksum=%v, want a synced immutable provider with the archive checksum", synced.Status.Synced, synced.Status.Checksum)
	}
}

func TestWave7MReconcileProviderImmutableUnverifiableExistingObjectIsRefused(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	puts := wave7mFakeS3(t, "")
	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-s3-unverifiable-3-2-4", t.TempDir(), &immutable)
	version.Spec.ProviderConfigRef.StorageConfig = wave7mS3StorageConfig()
	reconciler := wave7mProviderFlowReconciler(t, version)

	_, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name))
	if err == nil || !strings.Contains(err.Error(), "marked immutable") || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("Reconcile error = %v, want an immutable rejection reporting a missing checksum", err)
	}

	if got := puts.Load(); got != 0 {
		t.Fatalf("PUT count = %d, want 0 when the stored object cannot be verified", got)
	}
}

func TestWave7MFetchProviderArchiveRejectsEmptyShasum(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	wave7mMockProviderUpstream(t, []byte("provider archive v1"))
	originalLookup := lookupProviderDownload
	lookupProviderDownload = func(_ context.Context, _, _, _, _, _, _ string) (*registry.ProviderDownload, error) {
		return &registry.ProviderDownload{
			DownloadURL: "https://providers.test/terraform-provider-null.zip",
			Filename:    "terraform-provider-null.zip",
		}, nil
	}
	t.Cleanup(func() { lookupProviderDownload = originalLookup })

	immutable := true
	version := wave7mImmutableProviderVersion("null-empty-shasum-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)

	_, _, _, _, err := reconciler.fetchProviderArchive(context.Background(), version)
	if err == nil || !strings.Contains(err.Error(), "missing required shasum") {
		t.Fatalf("fetchProviderArchive error = %v, want a missing shasum rejection", err)
	}

	leftovers, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("read temp directory: %v", err)
	}

	if len(leftovers) != 0 {
		t.Fatalf("temp directory has %d leftover file(s) after rejection, want none", len(leftovers))
	}
}

func TestWave7MFetchModuleArchiveAuthenticatedWithoutSecretErrors(t *testing.T) {
	version := wave6KModuleVersion("vpc-fetch-1-0-0", nil)
	version.Spec.ModuleConfigRef.GithubClientConfig = &opendepotv1alpha1.GithubClientConfig{UseAuthenticatedClient: true}
	reconciler := wave7mReconciler(t, version)

	if _, _, err := reconciler.fetchModuleArchive(context.Background(), version); err == nil {
		t.Fatal("fetchModuleArchive succeeded without the application secret")
	}
}

func TestWave7MFetchModuleArchiveDownloadsTarball(t *testing.T) {
	wave7mArchiveTransport(t, moduleTestArchive(t), http.StatusOK)
	version := wave7mInlineModule("vpc-fetch-2-0-0", t.TempDir())
	reconciler := wave7mReconciler(t, version)

	archive, checksum, err := reconciler.fetchModuleArchive(context.Background(), version)
	if err != nil {
		t.Fatalf("fetchModuleArchive: %v", err)
	}

	if len(archive) == 0 || checksum == nil {
		t.Fatalf("fetchModuleArchive returned %d bytes, checksum=%v", len(archive), checksum)
	}
}

func TestWave7MFetchProviderArchiveRejectsShasumMismatch(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	originalLookup := lookupProviderDownload
	lookupProviderDownload = func(_ context.Context, _, _, _, _, _, _ string) (*registry.ProviderDownload, error) {
		sum := sha256.Sum256([]byte("different provider archive"))

		return &registry.ProviderDownload{
			DownloadURL: "https://providers.test/terraform-provider-null.zip",
			Filename:    "terraform-provider-null.zip",
			Shasum:      hex.EncodeToString(sum[:]),
		}, nil
	}
	t.Cleanup(func() { lookupProviderDownload = originalLookup })

	immutable := true
	version := wave7mImmutableProviderVersion("null-shasum-mismatch-3-2-4", t.TempDir(), &immutable)
	reconciler := wave7mProviderFlowReconciler(t, version)

	_, _, _, _, err := reconciler.fetchProviderArchive(context.Background(), version)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("fetchProviderArchive error = %v, want a checksum mismatch rejection", err)
	}

	leftovers, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("read temp directory: %v", err)
	}

	if len(leftovers) != 0 {
		t.Fatalf("temp directory has %d leftover file(s) after mismatch, want none", len(leftovers))
	}
}

func TestWave7MReconcileProviderImmutableNilStatusStorageErrorFailsWithoutPut(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AWS_ENDPOINT_URL", srv.URL)
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret-key")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("OPENDEPOT_S3_USE_PATH_STYLE", "true")

	immutable := true
	version := wave7mImmutableProviderVersion("null-immutable-storage-error-3-2-4", t.TempDir(), &immutable)
	version.Spec.ProviderConfigRef.StorageConfig = wave7mS3StorageConfig()
	reconciler := wave7mProviderFlowReconciler(t, version)

	_, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name))
	if err == nil {
		t.Fatal("Reconcile succeeded despite a non-NotFound storage error on the nil-status immutable pre-check")
	}

	if strings.Contains(err.Error(), "marked immutable") {
		t.Fatalf("Reconcile error = %v, want the storage error surfaced rather than an immutable rejection", err)
	}

	if synced := wave7mGetVersion(t, reconciler, version.Name); synced.Status.Synced {
		t.Fatal("Synced = true after a storage pre-check failure, want false")
	}
}

func TestWave7MReconcileProviderPersistsStorageChecksumFromGCSPut(t *testing.T) {
	archive := []byte("provider archive v1")
	wave7mMockProviderUpstream(t, archive)
	crc := crc32.Checksum(archive, crc32.MakeTable(crc32.Castagnoli))
	var crcBytes [4]byte
	binary.BigEndian.PutUint32(crcBytes[:], crc)
	wantStorageChecksum := "crc32c:" + base64.StdEncoding.EncodeToString(crcBytes[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/upload/storage/v1/b/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"module.zip","bucket":"opendepot","crc32c":"%s"}`,
				base64.StdEncoding.EncodeToString(crcBytes[:]))
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("STORAGE_EMULATOR_HOST", strings.TrimPrefix(srv.URL, "http://"))

	version := wave7mImmutableProviderVersion("null-gcs-checksum-3-2-4", t.TempDir(), nil)
	version.Spec.ProviderConfigRef.StorageConfig = &opendepotv1alpha1.StorageConfig{
		GCS: &opendepotv1alpha1.GoogleCloudStorageConfig{Bucket: "opendepot"},
	}
	reconciler := wave7mProviderFlowReconciler(t, version)

	if _, err := reconciler.Reconcile(context.Background(), wave6KRequest(version.Name)); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	synced := wave7mGetVersion(t, reconciler, version.Name)
	if synced.Status.StorageChecksum == nil || *synced.Status.StorageChecksum != wantStorageChecksum {
		t.Fatalf("StorageChecksum = %v, want %s persisted from the GCS put", synced.Status.StorageChecksum, wantStorageChecksum)
	}
}
