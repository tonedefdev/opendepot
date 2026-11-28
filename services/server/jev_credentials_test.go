package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/jev"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// jevTestSecretNamespace is the namespace of the server's own Secrets.
const jevTestSecretNamespace = "opendepot-system"

// jevTestToken is the Jev token stored in the default test Secret.
const jevTestToken = "jev-secret-token-value"

// fakeJev records calls to the Jev client and returns configured results.
type fakeJev struct {
	suggestErr    error
	suggestResult *jev.SuggestResult
	suggestCalls  int
	candidates    []jev.Candidate
	shortlist     int
	tokens        []string

	linkErr     error
	linkFlags   []string
	linkCalls   int
	linkProfile []jev.AgentProfile

	retryErr    error
	retryResult *jev.RetryAdvice
	retryCalls  int
	retryInput  jev.RetryInput
}

func (f *fakeJev) Suggest(_ context.Context, token, _ string, candidates []jev.Candidate, shortlist int) (*jev.SuggestResult, error) {
	f.suggestCalls++
	f.tokens = append(f.tokens, token)
	f.candidates = candidates
	f.shortlist = shortlist

	if f.suggestErr != nil {
		return nil, f.suggestErr
	}

	if f.suggestResult != nil {
		return f.suggestResult, nil
	}

	return &jev.SuggestResult{Model: jev.Model}, nil
}

func (f *fakeJev) AdviseLink(_ context.Context, token string, from, to jev.AgentProfile) (*jev.LinkAdvice, error) {
	f.linkCalls++
	f.tokens = append(f.tokens, token)
	f.linkProfile = append(f.linkProfile, from, to)

	if f.linkErr != nil {
		return nil, f.linkErr
	}

	return &jev.LinkAdvice{
		Model:                   jev.Model,
		RecommendedMode:         agentassembly.ModeSubagent,
		RecommendedContext:      agentassembly.ContextSummary,
		ExfiltrationProbability: 0.2,
		OverlapProbability:      0.1,
		RiskFlags:               f.linkFlags,
	}, nil
}

func (f *fakeJev) AdviseRetry(_ context.Context, token string, in jev.RetryInput) (*jev.RetryAdvice, error) {
	f.retryCalls++
	f.tokens = append(f.tokens, token)
	f.retryInput = in

	if f.retryErr != nil {
		return nil, f.retryErr
	}

	if f.retryResult != nil {
		return f.retryResult, nil
	}

	return &jev.RetryAdvice{
		Model:              jev.Model,
		ProceedProbability: 0.8,
		Proceed:            true,
		RecommendedContext: agentassembly.ContextSummary,
	}, nil
}

// jevTestFixture is the catalog used by the Jev endpoint tests. It holds the base public and internal resources, a
// second public Agent, and a Skill whose only Version is blocked.
func jevTestFixture() agentCatalogTestFixture {
	fixture := agentCatalogBaseFixture()
	public := map[string]string{labelPublic: "true"}
	blockedName := "blocked-skill"

	fixture.agents = append(fixture.agents, agentCatalogResource("team", "worker-agent", public))
	fixture.versions = append(fixture.versions, agentCatalogVersion(opendepotv1alpha1.OpenDepotAgent, "team", "worker-agent", "1.0.0", true))
	fixture.skills = append(fixture.skills, agentCatalogResource("team", blockedName, public))
	fixture.versions = append(fixture.versions, opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{Name: blockedName + "-2.0.0", Namespace: "team"},
		Spec: opendepotv1alpha1.VersionSpec{
			Type:           opendepotv1alpha1.OpenDepotSkill,
			Version:        "2.0.0",
			AgentSourceRef: &opendepotv1alpha1.AgentSourceConfig{Name: &blockedName},
		},
		Status: opendepotv1alpha1.VersionStatus{
			JevAssessment: &opendepotv1alpha1.JevAssessment{Blocked: true, BlockReasons: []string{"risk"}},
		},
	})

	return fixture
}

// jevTestAPI serves the server namespace's Secrets from secrets, a map of Secret name to data. Every other path is
// served by the catalog fake for fixture.
func jevTestAPI(t *testing.T, secrets map[string]map[string]string, fixture agentCatalogTestFixture) *httptest.Server {
	t.Helper()

	inner := agentCatalogTestServer(t, fixture)
	target, err := url.Parse(inner.URL)
	if err != nil {
		t.Fatalf("parse inner API URL: %v", err)
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	prefix := "/api/v1/namespaces/" + jevTestSecretNamespace + "/secrets/"

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok {
			proxy.ServeHTTP(w, r)

			return
		}

		data, found := secrets[name]
		if !found {
			http.NotFound(w, r)

			return
		}

		encoded := make(map[string]string, len(data))
		for key, value := range data {
			encoded[key] = base64.StdEncoding.EncodeToString([]byte(value))
		}

		payload, err := json.Marshal(map[string]any{
			"metadata": map[string]any{"name": name, "namespace": jevTestSecretNamespace},
			"data":     encoded,
		})
		if err != nil {
			http.Error(w, "marshal failed", http.StatusInternalServerError)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(api.Close)

	return api
}

// jevTestClientset returns a clientset for the fake API server.
func jevTestClientset(t *testing.T, api *httptest.Server) *kubernetes.Clientset {
	t.Helper()

	cs, err := kubernetes.NewForConfig(&rest.Config{Host: api.URL})
	if err != nil {
		t.Fatalf("new clientset: %v", err)
	}

	return cs
}

// jevTestCaptureLogs redirects the server logger to a buffer for the duration of the test.
func jevTestCaptureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	original := logger
	logger = slog.New(slog.NewJSONHandler(&buf, nil))
	t.Cleanup(func() { logger = original })

	return &buf
}

// jevTestDefaultSecret is the Secret read for callers without a binding reference.
var jevTestDefaultSecret = map[string]map[string]string{
	"jev-default": {defaultJevSecretKey: jevTestToken},
}

func TestResolveJevTokenFromBindingReference(t *testing.T) {
	cases := []struct {
		name    string
		ref     *corev1.SecretKeySelector
		secrets map[string]map[string]string
		want    string
		wantErr error
	}{
		{
			name:    "binding reference with explicit key",
			ref:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "team-jev"}, Key: "token"},
			secrets: map[string]map[string]string{"team-jev": {"token": "team-token"}},
			want:    "team-token",
		},
		{
			name:    "binding reference without key uses the default key",
			ref:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "team-jev"}},
			secrets: map[string]map[string]string{"team-jev": {defaultJevSecretKey: "team-token"}},
			want:    "team-token",
		},
		{
			name:    "binding reference to a missing Secret is unavailable",
			ref:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "missing"}},
			secrets: map[string]map[string]string{},
			wantErr: ErrJevUnavailable,
		},
		{
			name:    "binding reference with a missing key is unavailable",
			ref:     &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "team-jev"}, Key: "absent"},
			secrets: map[string]map[string]string{"team-jev": {"token": "team-token"}},
			wantErr: ErrJevUnavailable,
		},
		{
			name:    "blank binding reference falls back to the default Secret",
			ref:     &corev1.SecretKeySelector{},
			secrets: jevTestDefaultSecret,
			want:    jevTestToken,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := jevTestAPI(t, tc.secrets, agentCatalogTestFixture{})
			browseAgentTestSetup(t, api, true, false)

			binding := &opendepotv1alpha1.GroupBinding{
				ObjectMeta: metav1.ObjectMeta{Name: "team"},
				Spec:       opendepotv1alpha1.GroupBindingSpec{JevSecretRef: tc.ref},
			}

			token, err := resolveJevToken(context.Background(), jevTestClientset(t, api), binding, "jev-default")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}

			if token != tc.want {
				t.Fatalf("token = %q, want %q", token, tc.want)
			}
		})
	}
}

func TestResolveJevTokenDefaultSecret(t *testing.T) {
	cases := []struct {
		name          string
		binding       *opendepotv1alpha1.GroupBinding
		defaultSecret string
		secrets       map[string]map[string]string
		nilClient     bool
		want          string
		wantErr       error
	}{
		{
			name:          "nil binding uses the default Secret",
			defaultSecret: "jev-default",
			secrets:       jevTestDefaultSecret,
			want:          jevTestToken,
		},
		{
			name:          "binding without a reference uses the default Secret",
			binding:       &opendepotv1alpha1.GroupBinding{ObjectMeta: metav1.ObjectMeta{Name: "team"}},
			defaultSecret: "jev-default",
			secrets:       jevTestDefaultSecret,
			want:          jevTestToken,
		},
		{
			name:    "no binding and no default is unavailable",
			secrets: jevTestDefaultSecret,
			wantErr: ErrJevUnavailable,
		},
		{
			name:          "missing default Secret is unavailable",
			defaultSecret: "absent",
			secrets:       jevTestDefaultSecret,
			wantErr:       ErrJevUnavailable,
		},
		{
			name:          "empty token is unavailable",
			defaultSecret: "jev-default",
			secrets:       map[string]map[string]string{"jev-default": {defaultJevSecretKey: "   "}},
			wantErr:       ErrJevUnavailable,
		},
		{
			name:          "nil clientset is unavailable",
			defaultSecret: "jev-default",
			secrets:       jevTestDefaultSecret,
			nilClient:     true,
			wantErr:       ErrJevUnavailable,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := jevTestAPI(t, tc.secrets, agentCatalogTestFixture{})
			browseAgentTestSetup(t, api, true, false)

			var cs *kubernetes.Clientset
			if !tc.nilClient {
				cs = jevTestClientset(t, api)
			}

			token, err := resolveJevToken(context.Background(), cs, tc.binding, tc.defaultSecret)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}

			if token != tc.want {
				t.Fatalf("token = %q, want %q", token, tc.want)
			}
		})
	}
}

func TestResolveJevTokenReadsOnlyServerNamespace(t *testing.T) {
	api := jevTestAPI(t, jevTestDefaultSecret, agentCatalogTestFixture{})
	browseAgentTestSetup(t, api, true, false)

	otherNamespace := "other-namespace"
	original := opendepotServerNamespace
	opendepotServerNamespace = &otherNamespace
	t.Cleanup(func() { opendepotServerNamespace = original })

	_, err := resolveJevToken(context.Background(), jevTestClientset(t, api), nil, "jev-default")
	if !errors.Is(err, ErrJevUnavailable) {
		t.Fatalf("error = %v, want %v", err, ErrJevUnavailable)
	}
}

func TestResolveJevTokenNeverLogsToken(t *testing.T) {
	logs := jevTestCaptureLogs(t)
	api := jevTestAPI(t, map[string]map[string]string{"jev-default": {defaultJevSecretKey: jevTestToken}}, agentCatalogTestFixture{})
	browseAgentTestSetup(t, api, true, false)

	binding := &opendepotv1alpha1.GroupBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "team"},
		Spec:       opendepotv1alpha1.GroupBindingSpec{JevSecretRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "missing"}}},
	}

	if _, err := resolveJevToken(context.Background(), jevTestClientset(t, api), binding, "jev-default"); !errors.Is(err, ErrJevUnavailable) {
		t.Fatalf("error = %v, want %v", err, ErrJevUnavailable)
	}

	if _, err := resolveJevToken(context.Background(), jevTestClientset(t, api), nil, "jev-default"); err != nil {
		t.Fatalf("resolveJevToken() error = %v", err)
	}

	if strings.Contains(logs.String(), jevTestToken) {
		t.Fatalf("logs contain the Jev token: %s", logs.String())
	}
}

func TestNewJevAgentHandlerStoresDependencies(t *testing.T) {
	client := &fakeJev{}
	handler := newJevAgentHandler(client, "jev-default")

	if handler.jev != client || handler.defaultSecretName != "jev-default" {
		t.Fatalf("handler = %+v, want the supplied client and default Secret", handler)
	}
}
