package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/tonedefdev/opendepot/pkg/archive"
)

const testNamespace = "acme"

type release struct {
	version   string
	yanked    bool
	blocked   bool
	assessed  bool
	protocols []string
	files     map[string]string
}

type fakeRegistry struct {
	server     *httptest.Server
	host       string
	token      string
	signer     *openpgp.Entity
	advertised *openpgp.Entity
	packages   map[string][]fakeVersion
	files      map[string][]byte
	shasums    map[string]string
	sums       map[string][]byte
	sigs       map[string][]byte
	armored    string
}

type fakeVersion struct {
	version      string
	yanked       bool
	blocked      bool
	assessed     bool
	protocols    []string
	filename     string
	ociReference string
	ociDigest    string
}

func newTestKey(t *testing.T, name string) *openpgp.Entity {
	t.Helper()
	config := &packet.Config{Time: func() time.Time { return time.Now().Add(-2 * time.Hour) }}
	e, err := openpgp.NewEntity(name, "", name+"@example.invalid", config)
	if err != nil {
		t.Fatal(err)
	}

	return e
}

func fingerprintOf(e *openpgp.Entity) string {
	return fmt.Sprintf("%X", e.PrimaryKey.Fingerprint[:])
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	key := newTestKey(t, "OpenDepot Test Signer")
	f := &fakeRegistry{
		signer:     key,
		advertised: key,
		token:      "test-token",
		packages:   map[string][]fakeVersion{},
		files:      map[string][]byte{},
		shasums:    map[string]string{},
		sums:       map[string][]byte{},
		sigs:       map[string][]byte{},
	}

	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	f.host = strings.TrimPrefix(f.server.URL, "http://")
	return f
}

// publish adds releases of a package and re-signs SHA256SUMS over every archive.
func (f *fakeRegistry) publish(t *testing.T, kind entryKind, name string, releases ...release) {
	t.Helper()
	key := kind.plural() + "/" + name
	for _, r := range releases {
		filename := fmt.Sprintf("%s-%s.tar.gz", name, r.version)
		dir := t.TempDir()
		for p, content := range r.files {
			if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		var buf bytes.Buffer
		if err := archive.WriteDeterministicTarGz(dir, &buf); err != nil {
			t.Fatal(err)
		}

		f.files[filename] = buf.Bytes()
		f.shasums[filename] = archive.SHA256Hex(buf.Bytes())
		protocols := r.protocols
		if len(protocols) == 0 {
			protocols = []string{"1.0"}
		}

		f.packages[key] = append(f.packages[key], fakeVersion{version: r.version, yanked: r.yanked, blocked: r.blocked, assessed: r.assessed, protocols: protocols, filename: filename})
	}

	f.resign(t)
}

// publishImage adds a release that the registry serves as an OCI image reference with no archive.
func (f *fakeRegistry) publishImage(name, version, reference, digest string) {
	key := kindMCP.plural() + "/" + name
	f.packages[key] = append(f.packages[key], fakeVersion{version: version, protocols: []string{"1.0"}, ociReference: reference, ociDigest: digest})
}

func (f *fakeRegistry) resign(t *testing.T) {
	t.Helper()
	f.signFiles(t, time.Now().Add(-time.Hour), false)
}

// resignAt re-signs every release with the signature creation time set to when.
func (f *fakeRegistry) resignAt(t *testing.T, when time.Time) {
	t.Helper()
	f.signFiles(t, when, true)
}

// signFiles signs each release's SHA256SUMS line. Unchanged releases keep their signature unless force is set,
// as the registry serves stable per-version sums.
func (f *fakeRegistry) signFiles(t *testing.T, when time.Time, force bool) {
	t.Helper()
	f.armored = armoredPublicKey(t, f.advertised)
	config := &packet.Config{Time: func() time.Time { return when }}
	for filename, hash := range f.shasums {
		line := fmt.Appendf(nil, "%s  %s\n", hash, filename)
		if prev, ok := f.sums[filename]; ok && !force && bytes.Equal(prev, line) {
			continue
		}

		var sig bytes.Buffer
		if err := openpgp.DetachSign(&sig, f.signer, bytes.NewReader(line), config); err != nil {
			t.Fatal(err)
		}

		f.sums[filename] = line
		f.sigs[filename] = sig.Bytes()
	}
}

// tamperSums changes every served SHA256SUMS so signature verification fails.
func (f *fakeRegistry) tamperSums() {
	for n := range f.sums {
		f.sums[n] = append(f.sums[n], ' ')
	}
}

// rotate signs future SHA256SUMS with a new key and advertises it.
func (f *fakeRegistry) rotate(t *testing.T, key *openpgp.Entity) {
	t.Helper()
	f.signer = key
	f.advertised = key
	f.resignAt(t, time.Now())
}

func armoredPublicKey(t *testing.T, e *openpgp.Entity) string {
	t.Helper()
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := e.Serialize(w); err != nil {
		t.Fatal(err)
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.String()
}

func writeServedFile(w http.ResponseWriter, content []byte) {
	if content == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	_, _ = w.Write(content)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fakeAssessment(v fakeVersion) any {
	if !v.blocked && !v.assessed {
		return nil
	}

	if !v.blocked {
		return map[string]any{"evaluatedAt": "2026-10-09T00:00:00Z", "riskLevel": "Low", "riskScore": 0.1, "needsReview": false, "blocked": false}
	}

	return map[string]any{
		"evaluatedAt":  "2026-10-09T00:00:00Z",
		"riskLevel":    "High",
		"riskScore":    0.8,
		"needsReview":  false,
		"blocked":      true,
		"blockReasons": []string{"risk score 0.8 above 0.5"},
	}
}

func (f *fakeRegistry) serve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	const agentsPrefix = "/opendepot/agents/v1/"
	switch {
	case p == "/.well-known/terraform.json":
		writeJSON(w, map[string]any{
			"agents.v1": "/opendepot/agents/v1/",
			"login.v1": map[string]any{
				"client":      "opendepot-cli",
				"grant_types": []string{"authorization_code"},
				"authz":       "/login/authorize",
				"token":       "/login/token",
				"scopes":      []string{"openid"},
				"ports":       []int{0},
			},
		})
	case strings.HasPrefix(p, "/opendepot/modules/v1/SHA256SUMS/"):
		writeServedFile(w, f.sums[strings.TrimPrefix(p, "/opendepot/modules/v1/SHA256SUMS/")])
	case strings.HasPrefix(p, "/opendepot/modules/v1/SHA256SUMS.sig/"):
		writeServedFile(w, f.sigs[strings.TrimPrefix(p, "/opendepot/modules/v1/SHA256SUMS.sig/")])
	case strings.HasPrefix(p, "/opendepot/modules/v1/download/"):
		data, ok := f.files[strings.TrimPrefix(p, "/opendepot/modules/v1/download/")]
		if !ok {
			http.NotFound(w, r)
			return
		}

		_, _ = w.Write(data)
	case strings.HasPrefix(p, agentsPrefix):
		parts := strings.Split(strings.TrimPrefix(p, agentsPrefix), "/")
		if len(parts) < 4 || parts[0] != testNamespace {
			http.NotFound(w, r)
			return
		}

		key := parts[1] + "/" + parts[2]
		versions := f.packages[key]
		if parts[3] == "versions" && len(parts) == 4 {
			var list []map[string]any
			for _, v := range versions {
				entry := map[string]any{"version": v.version, "yanked": v.yanked, "blocked": v.blocked}
				if v.blocked {
					entry["blockReasons"] = []string{"risk score 0.8 above 0.5"}
				}

				list = append(list, entry)
			}

			writeJSON(w, map[string]any{"versions": list})
			return
		}

		if len(parts) == 5 && parts[4] == "archive" {
			if r.Header.Get("Authorization") != "Bearer "+f.token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			for _, v := range versions {
				if v.version == parts[3] {
					http.Redirect(w, r, "/opendepot/modules/v1/download/"+v.filename, http.StatusFound)
					return
				}
			}

			http.NotFound(w, r)
			return
		}

		if len(parts) != 5 || parts[4] != "download" {
			http.NotFound(w, r)
			return
		}

		for _, v := range versions {
			if v.version != parts[3] {
				continue
			}

			kind := kindAgent
			switch parts[1] {
			case "skills":
				kind = kindSkill
			case "mcpservers":
				kind = kindMCP
			}

			if v.ociDigest != "" {
				writeJSON(w, map[string]any{
					"protocols":    v.protocols,
					"kind":         kind.singular(),
					"name":         parts[2],
					"version":      v.version,
					"ociReference": v.ociReference,
					"ociDigest":    v.ociDigest,
				})
				return
			}

			writeJSON(w, map[string]any{
				"protocols":             v.protocols,
				"kind":                  kind.singular(),
				"name":                  parts[2],
				"version":               v.version,
				"yanked":                v.yanked,
				"assessment":            fakeAssessment(v),
				"filename":              v.filename,
				"download_url":          fmt.Sprintf("/opendepot/agents/v1/%s/%s/%s/%s/archive", testNamespace, kind.plural(), parts[2], v.version),
				"shasum":                f.shasums[v.filename],
				"shasums_url":           fmt.Sprintf("/opendepot/modules/v1/SHA256SUMS/%s", v.filename),
				"shasums_signature_url": fmt.Sprintf("/opendepot/modules/v1/SHA256SUMS.sig/%s", v.filename),
				"signing_keys": map[string]any{
					"gpg_public_keys": []map[string]any{{
						"key_id":      fingerprintOf(f.advertised),
						"ascii_armor": f.armored,
					}},
				},
			})
			return
		}

		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

func installEntryFixture(t *testing.T, project string, installed string) (*stagedEntry, string) {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h1, err := dirHashTree(src)
	if err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(project, "skills", "review")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dst, "SKILL.md"), []byte(installed), 0o644); err != nil {
		t.Fatal(err)
	}

	return &stagedEntry{entry: entry{kind: kindSkill}, root: src, h1: h1}, filepath.Join("skills", "review")
}

func TestInstallEntryRefusesLocallyEditedSkillWithoutForce(t *testing.T) {
	project := t.TempDir()
	recorded := "recorded\n"
	a := &app{dir: project}
	recordedHash, err := installedSkillHash(t, project, recorded)
	if err != nil {
		t.Fatal(err)
	}

	s, rel := installEntryFixture(t, project, "edited by hand\n")
	target := installTarget{label: "copilot", path: rel}
	err = a.installEntry(s, target, recordedHash, false)
	if err == nil || !strings.Contains(err.Error(), rel) {
		t.Fatalf("installEntry() without --force did not refuse the edited skill: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(project, rel, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "edited by hand\n" {
		t.Fatalf("installEntry() overwrote the edited skill without --force: %q", got)
	}
}

func TestInstallEntryRefusesUnrecordedFileWithoutForce(t *testing.T) {
	project := t.TempDir()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "reviewer.md"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rel := filepath.Join("agents", "reviewer.md")
	if err := os.MkdirAll(filepath.Join(project, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(project, rel), []byte("unrecorded\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := &stagedEntry{entry: entry{kind: kindAgent}, pkgName: "reviewer", root: src}
	a := &app{dir: project}
	err := a.installEntry(s, installTarget{label: "copilot", path: rel}, "", false)
	if err == nil || !strings.Contains(err.Error(), rel) {
		t.Fatalf("installEntry() without --force did not refuse the unrecorded file: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(project, rel))
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "unrecorded\n" {
		t.Fatalf("installEntry() overwrote the unrecorded file without --force: %q", got)
	}
}

func TestInstallEntryOverwritesLocallyEditedSkillWithForce(t *testing.T) {
	project := t.TempDir()
	recordedHash, err := installedSkillHash(t, project, "recorded\n")
	if err != nil {
		t.Fatal(err)
	}

	s, rel := installEntryFixture(t, project, "edited by hand\n")
	a := &app{dir: project}
	if err := a.installEntry(s, installTarget{label: "copilot", path: rel}, recordedHash, true); err != nil {
		t.Fatalf("installEntry() with --force: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(project, rel, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "staged\n" {
		t.Fatalf("installEntry() with --force did not overwrite the skill: %q", got)
	}
}

func TestInstallEntryOverwritesUnmodifiedSkillWithoutForce(t *testing.T) {
	project := t.TempDir()
	recordedHash, err := installedSkillHash(t, project, "recorded\n")
	if err != nil {
		t.Fatal(err)
	}

	s, rel := installEntryFixture(t, project, "recorded\n")
	a := &app{dir: project}
	if err := a.installEntry(s, installTarget{label: "copilot", path: rel}, recordedHash, false); err != nil {
		t.Fatalf("installEntry() for an unmodified skill: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(project, rel, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "staged\n" {
		t.Fatalf("installEntry() did not update the unmodified skill: %q", got)
	}
}

// installedSkillHash returns the directory hash of a skill installed with content, which apply records as the locked
// hash for that target.
func installedSkillHash(t *testing.T, project, content string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		return "", err
	}

	return dirHashTree(dir)
}

func TestFetchOmitsAuthorizationOnCrossHostRedirect(t *testing.T) {
	const token = "registry-token"
	targetAuth := make(chan string, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetAuth <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte("archive"))
	}))
	t.Cleanup(target.Close)

	registryAuth := make(chan string, 1)
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		registryAuth <- r.Header.Get("Authorization")

		// The redirect target is on a different hostname, so the client must not forward credentials.
		location := strings.Replace(target.URL, "127.0.0.1", "localhost", 1) + "/archive.tar.gz"
		http.Redirect(w, r, location, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(registry.Close)

	a := &app{
		httpClient: registry.Client(),
		scheme:     "http",
		tokenFor:   func(string) string { return token },
	}

	authHost := strings.TrimPrefix(registry.URL, "http://")
	body, err := a.fetch(context.Background(), registry.URL+"/opendepot/agents/v1/acme/demo/1.0.0/archive", authHost, maxMetadataBytes)
	if err != nil {
		t.Fatal(err)
	}

	if string(body) != "archive" {
		t.Fatalf("body = %q, want %q", body, "archive")
	}

	if got := <-registryAuth; got != "Bearer "+token {
		t.Fatalf("registry Authorization = %q, want %q", got, "Bearer "+token)
	}

	if got := <-targetAuth; got != "" {
		t.Fatalf("redirect target Authorization = %q, want none", got)
	}
}
