package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/schematic"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

const schematicTestAPIPrefix = "/apis/opendepot.defdev.io/v1alpha1/"

// schematicFakeAPI is an in-memory Kubernetes API for the Schematic handlers. It stores objects by plural, namespace,
// and name, assigns resourceVersions, and returns metav1.Status errors so client-go maps them to API errors.
type schematicFakeAPI struct {
	mu                sync.Mutex
	version           int
	namespaces        map[string]map[string]string
	failing           map[string]bool
	failNamespaceList bool
	objects           map[string]map[string]any
}

func newSchematicFakeAPI() *schematicFakeAPI {
	return &schematicFakeAPI{
		version:    10,
		namespaces: make(map[string]map[string]string),
		failing:    make(map[string]bool),
		objects:    make(map[string]map[string]any),
	}
}

func (f *schematicFakeAPI) nextVersion() string {
	f.version++

	return strconv.Itoa(f.version)
}

func (f *schematicFakeAPI) store(plural, namespace, name string, obj map[string]any) {
	metadata, ok := obj["metadata"].(map[string]any)
	if !ok {
		metadata = map[string]any{}
		obj["metadata"] = metadata
	}

	metadata["name"] = name
	metadata["namespace"] = namespace
	metadata["resourceVersion"] = f.nextVersion()

	f.objects[plural+"/"+namespace+"/"+name] = obj
}

func (f *schematicFakeAPI) seedObject(t *testing.T, plural, namespace, name string, value any) {
	t.Helper()

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal seed %s/%s: %v", plural, name, err)
	}

	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal seed %s/%s: %v", plural, name, err)
	}

	f.store(plural, namespace, name, obj)
}

func (f *schematicFakeAPI) resourceVersion(plural, namespace, name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()

	obj, ok := f.objects[plural+"/"+namespace+"/"+name]
	if !ok {
		return ""
	}

	return obj["metadata"].(map[string]any)["resourceVersion"].(string)
}

func (f *schematicFakeAPI) has(plural, namespace, name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	_, ok := f.objects[plural+"/"+namespace+"/"+name]

	return ok
}

func (f *schematicFakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	path := r.URL.Path
	if path == "/api/v1/namespaces" {
		if f.failNamespaceList {
			schematicTestStatus(w, http.StatusInternalServerError, metav1.StatusReasonInternalError)

			return
		}

		items := make([]map[string]any, 0, len(f.namespaces))
		for name, labels := range f.namespaces {
			items = append(items, map[string]any{"metadata": map[string]any{"name": name, "labels": labels}})
		}

		schematicTestJSON(w, http.StatusOK, map[string]any{"items": items})

		return
	}

	if name, ok := strings.CutPrefix(path, "/api/v1/namespaces/"); ok {
		if f.failing[name] {
			schematicTestStatus(w, http.StatusInternalServerError, metav1.StatusReasonInternalError)

			return
		}

		labels, ok := f.namespaces[name]
		if !ok {
			schematicTestStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound)

			return
		}

		schematicTestJSON(w, http.StatusOK, map[string]any{"metadata": map[string]any{"name": name, "labels": labels}})

		return
	}

	rest, ok := strings.CutPrefix(path, schematicTestAPIPrefix)
	if !ok {
		schematicTestStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound)

		return
	}

	var namespace, plural, name string
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) >= 3 && parts[0] == "namespaces":
		namespace, plural = parts[1], parts[2]
		if len(parts) > 3 {
			name = parts[3]
		}
	default:
		plural = parts[0]
		if len(parts) > 1 {
			name = parts[1]
		}
	}

	if namespace != "" && f.failing[namespace] {
		schematicTestStatus(w, http.StatusInternalServerError, metav1.StatusReasonInternalError)

		return
	}

	switch r.Method {
	case http.MethodGet:
		if name == "" {
			f.list(w, plural, namespace)

			return
		}

		obj, ok := f.objects[plural+"/"+namespace+"/"+name]
		if !ok {
			schematicTestStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound)

			return
		}

		schematicTestJSON(w, http.StatusOK, obj)
	case http.MethodPost:
		var obj map[string]any
		if err := json.NewDecoder(r.Body).Decode(&obj); err != nil {
			schematicTestStatus(w, http.StatusBadRequest, metav1.StatusReasonBadRequest)

			return
		}

		objName, _ := obj["metadata"].(map[string]any)["name"].(string)
		if _, exists := f.objects[plural+"/"+namespace+"/"+objName]; exists {
			schematicTestStatus(w, http.StatusConflict, metav1.StatusReasonAlreadyExists)

			return
		}

		f.store(plural, namespace, objName, obj)
		schematicTestJSON(w, http.StatusCreated, obj)
	case http.MethodPut:
		var obj map[string]any
		if err := json.NewDecoder(r.Body).Decode(&obj); err != nil {
			schematicTestStatus(w, http.StatusBadRequest, metav1.StatusReasonBadRequest)

			return
		}

		existing, exists := f.objects[plural+"/"+namespace+"/"+name]
		if !exists {
			schematicTestStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound)

			return
		}

		sent, _ := obj["metadata"].(map[string]any)["resourceVersion"].(string)
		if sent != existing["metadata"].(map[string]any)["resourceVersion"] {
			schematicTestStatus(w, http.StatusConflict, metav1.StatusReasonConflict)

			return
		}

		f.store(plural, namespace, name, obj)
		schematicTestJSON(w, http.StatusOK, obj)
	case http.MethodDelete:
		if _, exists := f.objects[plural+"/"+namespace+"/"+name]; !exists {
			schematicTestStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound)

			return
		}

		delete(f.objects, plural+"/"+namespace+"/"+name)
		schematicTestJSON(w, http.StatusOK, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Success"})
	default:
		schematicTestStatus(w, http.StatusMethodNotAllowed, metav1.StatusReasonMethodNotAllowed)
	}
}

func (f *schematicFakeAPI) list(w http.ResponseWriter, plural, namespace string) {
	prefix := plural + "/"
	if namespace != "" {
		prefix += namespace + "/"
	}

	items := make([]map[string]any, 0)
	for key, obj := range f.objects {
		if strings.HasPrefix(key, prefix) {
			items = append(items, obj)
		}
	}

	schematicTestJSON(w, http.StatusOK, map[string]any{"kind": "List", "apiVersion": "v1", "items": items})
}

func schematicTestJSON(w http.ResponseWriter, status int, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func schematicTestStatus(w http.ResponseWriter, code int, reason metav1.StatusReason) {
	schematicTestJSON(w, code, metav1.Status{
		TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
		Status:   metav1.StatusFailure,
		Code:     int32(code),
		Reason:   reason,
		Message:  string(reason),
	})
}

// schematicTestEnv wires the Schematic handlers to the fake API and a test OIDC verifier.
type schematicTestEnv struct {
	t    *testing.T
	api  *schematicFakeAPI
	mux  *http.ServeMux
	base string
}

func newSchematicTestEnv(t *testing.T, anonymousAuth bool) *schematicTestEnv {
	t.Helper()

	api := newSchematicFakeAPI()
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	originalAnonymous := opendepotAnonymousAuth
	originalNamespace := opendepotServerNamespace
	originalGroupsClaim := opendepotOIDCGroupsClaim
	originalAllow := opendepotOIDCAllowClientCredentials
	originalIssuer := opendepotOIDCIssuerURL
	originalInCluster := inClusterConfig
	originalVerifier := oidcVerifier
	originalUIVerifier := oidcUIVerifier
	originalEnabled := schematicManagementEnabled
	originalLogger := logger
	t.Cleanup(func() {
		opendepotAnonymousAuth = originalAnonymous
		opendepotServerNamespace = originalNamespace
		opendepotOIDCGroupsClaim = originalGroupsClaim
		opendepotOIDCAllowClientCredentials = originalAllow
		opendepotOIDCIssuerURL = originalIssuer
		inClusterConfig = originalInCluster
		oidcVerifier = originalVerifier
		oidcUIVerifier = originalUIVerifier
		schematicManagementEnabled = originalEnabled
		logger = originalLogger
	})

	anonymous := anonymousAuth
	namespace := "opendepot-system"
	groupsClaim := "groups"
	allow := false
	issuer := agentTestIssuer
	enabled := true
	opendepotAnonymousAuth = &anonymous
	opendepotServerNamespace = &namespace
	opendepotOIDCGroupsClaim = &groupsClaim
	opendepotOIDCAllowClientCredentials = &allow
	opendepotOIDCIssuerURL = &issuer
	schematicManagementEnabled = &enabled
	oidcUIVerifier = nil
	oidcVerifier = gooidc.NewVerifier(agentTestIssuer, agentTestKeySet{}, &gooidc.Config{ClientID: "opendepot"})
	logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	inClusterConfig = func() (*rest.Config, error) {
		return &rest.Config{Host: server.URL}, nil
	}

	env := &schematicTestEnv{t: t, api: api, base: "/opendepot/ui/v1/schematics"}
	env.seed()
	env.mux = schematicTestMux()

	return env
}

func schematicTestMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /opendepot/ui/v1/schematics", HandleSchematicList)
	mux.HandleFunc("GET /opendepot/ui/v1/schematics/permissions", HandleSchematicPermissions)
	mux.HandleFunc("GET /opendepot/ui/v1/schematics/{namespace}/{name}", HandleSchematicDetail)
	mux.HandleFunc("GET /opendepot/ui/v1/schematics/{namespace}/{name}/export", HandleSchematicExport)
	mux.HandleFunc("POST /opendepot/ui/v1/schematics/{namespace}", HandleSchematicCreate)
	mux.HandleFunc("PUT /opendepot/ui/v1/schematics/{namespace}/{name}", HandleSchematicUpdate)
	mux.HandleFunc("DELETE /opendepot/ui/v1/schematics/{namespace}/{name}", HandleSchematicDelete)
	mux.HandleFunc("POST /opendepot/ui/v1/schematics/{namespace}/import", HandleSchematicImport)
	mux.HandleFunc("POST /opendepot/ui/v1/schematics/{namespace}/{name}/duplicate", HandleSchematicDuplicate)

	return mux
}

func (e *schematicTestEnv) do(method, target, token string, body []byte) *httptest.ResponseRecorder {
	e.t.Helper()

	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)

	return rec
}

func (e *schematicTestEnv) token(groups ...string) string {
	e.t.Helper()

	return agentTestBearerToken(e.t, groups)
}

// seed builds the namespaces, GroupBindings, reference objects, and Schematics the tests share.
func (e *schematicTestEnv) seed() {
	t := e.t
	t.Helper()

	f := e.api
	f.namespaces["opendepot-system"] = map[string]string{}
	f.namespaces["platform"] = map[string]string{labelPublic: "true"}
	f.namespaces["team"] = map[string]string{}
	f.namespaces["private"] = map[string]string{}
	f.namespaces["broken"] = map[string]string{}
	f.failing["broken"] = true

	management := false
	f.seedObject(t, "groupbindings", "opendepot-system", "platform", schematicTestBinding(
		"platform", `"platform" in groups`, nil, []string{"internal-*"}, []string{"platform", "team"},
	))
	f.seedObject(t, "groupbindings", "opendepot-system", "readonly", schematicTestBinding(
		"readonly", `"readonly" in groups`, &management, []string{"internal-*"}, nil,
	))
	f.seedObject(t, "groupbindings", "opendepot-system", "wild", schematicTestBinding(
		"wild", `"wild" in groups`, nil, nil, []string{"*"},
	))

	public := map[string]string{labelPublic: "true"}
	f.seedObject(t, "modules", "platform", "public-module", map[string]any{"metadata": map[string]any{"labels": public}})
	f.seedObject(t, "modules", "private", "secret", map[string]any{"metadata": map[string]any{}})

	e.seedSchematic("platform", "tutorial-public", public, nil, []opendepotv1alpha1.SchematicReference{
		{Kind: "Module", Namespace: "platform", Name: "public-module", Version: "1.0.0"},
		{Kind: "Module", Namespace: "private", Name: "secret", Version: "1.0.0"},
	})
	e.seedSchematic("platform", "builtin-tofu", public, &opendepotv1alpha1.SchematicOrigin{Source: schematicBuiltinSource}, nil)
	e.seedSchematic("platform", "refs-broken", public, nil, []opendepotv1alpha1.SchematicReference{
		{Kind: "Module", Namespace: "broken", Name: "missing"},
	})
	e.seedSchematic("team", "internal-tofu", nil, &opendepotv1alpha1.SchematicOrigin{Source: schematicOriginCanvas}, nil)
	e.seedSchematic("team", "hidden-tofu", nil, nil, nil)
	e.seedSchematic("broken", "tofu-broken", nil, nil, nil)
}

func (e *schematicTestEnv) seedSchematic(
	namespace, name string, labels map[string]string, origin *opendepotv1alpha1.SchematicOrigin,
	references []opendepotv1alpha1.SchematicReference,
) {
	e.t.Helper()

	sch := opendepotv1alpha1.Schematic{
		TypeMeta: metav1.TypeMeta{APIVersion: schematicAPIVersion, Kind: schematicKind},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    labels,
		},
		Spec: opendepotv1alpha1.SchematicSpec{
			AssemblyKind:  schematic.AssemblyKindTofu,
			SchemaVersion: "opendepot.schematic.v1",
			DisplayName:   "Display " + name,
			Tags:          []string{"tutorial", "tofu"},
			Tutorial:      true,
			Document:      apiextensionsv1.JSON{Raw: schematicTestDocument(e.t)},
			Origin:        origin,
		},
		Status: opendepotv1alpha1.SchematicStatus{Valid: true, References: references},
	}

	e.api.seedObject(e.t, "schematics", namespace, name, sch)
}

func schematicTestBinding(
	name, expression string, management *bool, resources, namespaces []string,
) opendepotv1alpha1.GroupBinding {
	return opendepotv1alpha1.GroupBinding{
		TypeMeta:   metav1.TypeMeta{APIVersion: schematicAPIVersion, Kind: "GroupBinding"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "opendepot-system"},
		Spec: opendepotv1alpha1.GroupBindingSpec{
			Expression:          expression,
			SchematicResources:  resources,
			SchematicManagement: management,
			SchematicNamespaces: namespaces,
		},
	}
}

// schematicTestDocument returns the Tofu tutorial document from the chart fixture.
func schematicTestDocument(t *testing.T) json.RawMessage {
	t.Helper()

	raw, err := os.ReadFile("../../chart/opendepot/files/schematics/tutorial-tofu-basics.json")
	if err != nil {
		t.Fatalf("read tutorial fixture: %v", err)
	}

	var fixture struct {
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("unmarshal tutorial fixture: %v", err)
	}

	return fixture.Document
}

// schematicTestBody builds a Schematic request body for the given namespace and name.
func schematicTestBody(t *testing.T, name, resourceVersion string) []byte {
	t.Helper()

	body := map[string]any{
		"metadata": map[string]any{"name": name, "resourceVersion": resourceVersion},
		"spec": map[string]any{
			"assemblyKind":  schematic.AssemblyKindTofu,
			"schemaVersion": "opendepot.schematic.v1",
			"displayName":   "Written " + name,
			"tutorial":      true,
			"document":      schematicTestDocument(t),
		},
	}

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal schematic body: %v", err)
	}

	return raw
}

func schematicTestDecode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()

	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}

	return value
}

func schematicTestExpectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()

	if rec.Code != want {
		t.Fatalf("status = %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
}

func schematicTestExpectCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code, reason string) {
	t.Helper()

	schematicTestExpectStatus(t, rec, status)

	got := schematicTestDecode[schematicErrorResponse](t, rec)
	if got.Code != code || got.Reason != reason {
		t.Fatalf("response code/reason = %q/%q, want %q/%q: %s", got.Code, got.Reason, code, reason, rec.Body.String())
	}
}

func TestSchematicListShowsOnlyGrantedSchematicsAndMasksHiddenReferences(t *testing.T) {
	env := newSchematicTestEnv(t, false)

	rec := env.do(http.MethodGet, env.base, env.token("platform"), nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	body := rec.Body.String()
	if strings.Contains(body, "hidden-tofu") {
		t.Fatalf("list leaked an ungranted Schematic: %s", body)
	}

	if strings.Contains(body, "secret") || strings.Contains(body, `"private"`) {
		t.Fatalf("list leaked a hidden reference: %s", body)
	}

	list := schematicTestDecode[schematicListResponse](t, rec)
	names := make(map[string]opendepotv1alpha1.Schematic)
	for _, item := range list.Items {
		names[item.Namespace+"/"+item.Name] = item
	}

	for _, want := range []string{"platform/tutorial-public", "platform/builtin-tofu", "team/internal-tofu"} {
		if _, ok := names[want]; !ok {
			t.Fatalf("list is missing %s: %s", want, body)
		}
	}

	if _, ok := names["team/hidden-tofu"]; ok {
		t.Fatalf("list included team/hidden-tofu")
	}

	refs := names["platform/tutorial-public"].Status.References
	if len(refs) != 2 || refs[0].State == schematicStateHidden || refs[1].State != schematicStateHidden {
		t.Fatalf("references = %+v, want one visible and one Hidden", refs)
	}

	if refs[1].Name != "" || refs[1].Namespace != "" || refs[1].Kind != "Module" {
		t.Fatalf("hidden reference leaked fields: %+v", refs[1])
	}
}

func TestSchematicListFiltersByKindTagAndNamespace(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{name: "kind", query: "?kind=Tofu", want: 4},
		{name: "unknown kind", query: "?kind=Agent", want: 0},
		{name: "tag", query: "?tag=tutorial", want: 4},
		{name: "unknown tag", query: "?tag=missing", want: 0},
		{name: "namespace", query: "?namespace=platform", want: 3},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rec := env.do(http.MethodGet, env.base+test.query, token, nil)
			schematicTestExpectStatus(t, rec, http.StatusOK)

			if got := len(schematicTestDecode[schematicListResponse](t, rec).Items); got != test.want {
				t.Fatalf("items = %d, want %d: %s", got, test.want, rec.Body.String())
			}
		})
	}
}

func TestSchematicListWithAnonymousAuthSeesEveryObject(t *testing.T) {
	env := newSchematicTestEnv(t, true)

	rec := env.do(http.MethodGet, env.base, "", nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	list := schematicTestDecode[schematicListResponse](t, rec)
	found := false
	for _, item := range list.Items {
		if item.Name == "hidden-tofu" {
			found = true
		}

		for _, ref := range item.Status.References {
			if ref.State == schematicStateHidden && item.Name != "refs-broken" {
				t.Fatalf("anonymous-auth list hid a reference: %+v", ref)
			}
		}
	}

	if !found {
		t.Fatalf("anonymous-auth list is missing team/hidden-tofu: %s", rec.Body.String())
	}
}

func TestSchematicReadRequiresBearerTokenWhenAnonymousAuthIsOff(t *testing.T) {
	env := newSchematicTestEnv(t, false)

	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base, "", nil), http.StatusUnauthorized)
	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base, "not-a-jwt", nil), http.StatusUnauthorized)
}

func TestSchematicReadFailsClosedWhenNamespaceIsUnreadable(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base, token, nil), http.StatusOK)
	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/broken/tofu-broken", token, nil), http.StatusInternalServerError)

	rec := env.do(http.MethodGet, env.base, token, nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), "tofu-broken") {
		t.Fatalf("list included a Schematic in an unreadable namespace: %s", rec.Body.String())
	}

	rec = env.do(http.MethodGet, env.base+"/platform/refs-broken", token, nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	refs := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec).Status.References
	if len(refs) != 1 || refs[0].State != schematicStateHidden || refs[0].Name != "" {
		t.Fatalf("reference in an unreadable namespace was not masked: %+v", refs)
	}
}

func TestSchematicDetailRespectsVisibility(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodGet, env.base+"/team/internal-tofu", token, nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/team/hidden-tofu", token, nil), http.StatusNotFound)
	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/team/missing", token, nil), http.StatusNotFound)

	rec = env.do(http.MethodGet, env.base+"/platform/tutorial-public", token, nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	refs := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec).Status.References
	if len(refs) != 2 || refs[1].State != schematicStateHidden || refs[1].Name != "" {
		t.Fatalf("detail references = %+v, want the second Hidden", refs)
	}
}

func TestSchematicPermissionsUsesTheWriteRule(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	defaultNamespaces := []string{"opendepot-system", "platform", "team"}

	tests := []struct {
		name       string
		token      string
		disabled   bool
		canWrite   bool
		reason     string
		namespaces []string
	}{
		{name: "default binding", token: env.token("platform"), canWrite: true, namespaces: defaultNamespaces},
		{name: "wildcard binding", token: env.token("wild"), canWrite: true, namespaces: []string{"broken", "opendepot-system", "platform", "private", "team"}},
		{name: "read-only binding", token: env.token("readonly"), reason: schematicReasonBinding, namespaces: []string{}},
		{name: "no binding", token: env.token("nobody"), reason: schematicReasonNamespace, namespaces: []string{}},
		{name: "anonymous", reason: schematicReasonAnonymous, namespaces: []string{}},
		{name: "invalid token", token: "not-a-jwt", reason: schematicReasonAnonymous, namespaces: []string{}},
		{name: "disabled", token: env.token("platform"), disabled: true, reason: schematicReasonDisabled, namespaces: []string{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			enabled := !test.disabled
			*schematicManagementEnabled = enabled

			rec := env.do(http.MethodGet, env.base+"/permissions", test.token, nil)
			schematicTestExpectStatus(t, rec, http.StatusOK)

			got := schematicTestDecode[schematicPermissionsResponse](t, rec)
			if got.CanWrite != test.canWrite || got.Reason != test.reason {
				t.Fatalf("permissions = %+v, want canWrite=%v reason=%q", got, test.canWrite, test.reason)
			}

			if strings.Join(got.WritableNamespaces, ",") != strings.Join(test.namespaces, ",") {
				t.Fatalf("writableNamespaces = %v, want %v", got.WritableNamespaces, test.namespaces)
			}

			*schematicManagementEnabled = true
		})
	}
}

func TestSchematicPermissionsReportsNamespaceListFailure(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	env.api.failNamespaceList = true

	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/permissions", env.token("wild"), nil), http.StatusInternalServerError)
}

func TestSchematicWriteRuleDenialsAndAllowances(t *testing.T) {
	env := newSchematicTestEnv(t, true)

	tests := []struct {
		name     string
		token    string
		target   string
		disabled bool
		status   int
		code     string
		reason   string
	}{
		{name: "disabled cluster switch", token: env.token("platform"), target: "team", disabled: true, status: http.StatusForbidden, code: schematicWriteDeniedCode, reason: schematicReasonDisabled},
		{name: "anonymous even with anonymous-auth", target: "team", status: http.StatusForbidden, code: schematicWriteDeniedCode, reason: schematicReasonAnonymous},
		{name: "binding read-only", token: env.token("readonly"), target: "opendepot-system", status: http.StatusForbidden, code: schematicWriteDeniedCode, reason: schematicReasonBinding},
		{name: "namespace not listed", token: env.token("platform"), target: "private", status: http.StatusForbidden, code: schematicWriteDeniedCode, reason: schematicReasonNamespace},
		{name: "no binding matches", token: env.token("nobody"), target: "team", status: http.StatusForbidden, code: schematicWriteDeniedCode, reason: schematicReasonNamespace},
		{name: "binding namespace allowed by default", token: env.token("platform"), target: "opendepot-system", status: http.StatusCreated},
		{name: "listed namespace allowed", token: env.token("platform"), target: "team", status: http.StatusCreated},
		{name: "wildcard allows any namespace", token: env.token("wild"), target: "private", status: http.StatusCreated},
	}

	for i, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			*schematicManagementEnabled = !test.disabled
			defer func() { *schematicManagementEnabled = true }()

			name := "created-" + strconv.Itoa(i)
			rec := env.do(http.MethodPost, env.base+"/"+test.target, test.token, schematicTestBody(t, name, ""))
			if test.code != "" {
				schematicTestExpectCode(t, rec, test.status, test.code, test.reason)

				return
			}

			schematicTestExpectStatus(t, rec, test.status)
		})
	}
}

func TestSchematicUpdateAndDeleteEnforceTheWriteRule(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodPut, env.base+"/private/secret-schematic", token, schematicTestBody(t, "secret-schematic", "1"))
	schematicTestExpectCode(t, rec, http.StatusForbidden, schematicWriteDeniedCode, schematicReasonNamespace)

	rec = env.do(http.MethodDelete, env.base+"/team/internal-tofu", env.token("readonly"), nil)
	schematicTestExpectCode(t, rec, http.StatusForbidden, schematicWriteDeniedCode, schematicReasonBinding)

	rec = env.do(http.MethodDelete, env.base+"/private/secret-schematic", token, nil)
	schematicTestExpectCode(t, rec, http.StatusForbidden, schematicWriteDeniedCode, schematicReasonNamespace)
}

func TestSchematicCreateValidatesAndStampsOrigin(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodPost, env.base+"/team", token, schematicTestBody(t, "new-tofu", "999"))
	schematicTestExpectStatus(t, rec, http.StatusCreated)

	created := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec)
	if created.Spec.Origin == nil || created.Spec.Origin.Source != schematicOriginCanvas {
		t.Fatalf("origin = %+v, want Canvas", created.Spec.Origin)
	}

	if created.ResourceVersion == "999" {
		t.Fatalf("client resourceVersion was forwarded on create")
	}

	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/team", token, schematicTestBody(t, "new-tofu", "")), http.StatusConflict, "conflict", "")

	builtin := json.RawMessage(`{"metadata":{"name":"x","labels":{"opendepot.defdev.io/builtin":"true"}},"spec":{"assemblyKind":"Tofu","schemaVersion":"opendepot.schematic.v1","displayName":"x","document":{}}}`)
	rec = env.do(http.MethodPost, env.base+"/team", token, builtin)
	schematicTestExpectCode(t, rec, http.StatusBadRequest, "invalid_origin", "")

	spoofed := json.RawMessage(`{"metadata":{"name":"x"},"spec":{"assemblyKind":"Tofu","schemaVersion":"opendepot.schematic.v1","displayName":"x","origin":{"source":"Builtin"},"document":{}}}`)
	rec = env.do(http.MethodPost, env.base+"/team", token, spoofed)
	schematicTestExpectCode(t, rec, http.StatusBadRequest, "invalid_origin", "")

	mismatch := json.RawMessage(`{"metadata":{"name":"x","namespace":"platform"},"spec":{}}`)
	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/team", token, mismatch), http.StatusBadRequest, "namespace_mismatch", "")

	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/team", token, []byte(`{"metadata":{"name":"x"},"bogus":1}`)), http.StatusBadRequest, "invalid_request", "")
	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/team", token, []byte(`{"metadata":{"name":"x"}} {}`)), http.StatusBadRequest, "invalid_request", "")

	badKind := json.RawMessage(`{"metadata":{"name":"bad-kind"},"spec":{"assemblyKind":"Bogus","schemaVersion":"opendepot.schematic.v1","displayName":"x","document":{}}}`)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team", token, badKind), http.StatusUnprocessableEntity)

	empty := json.RawMessage(`{"metadata":{"name":"empty"},"spec":{"assemblyKind":"Tofu","schemaVersion":"opendepot.schematic.v1","displayName":"x","document":{}}}`)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team", token, empty), http.StatusUnprocessableEntity)

	missingModule := strings.Replace(string(schematicTestBody(t, "unknown-module", "")), `"tutorial":true`, `"tutorial":false`, 1)
	var withoutPlaceholders map[string]any
	if err := json.Unmarshal([]byte(missingModule), &withoutPlaceholders); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}

	document := withoutPlaceholders["spec"].(map[string]any)["document"].(map[string]any)
	delete(document, "placeholders")

	raw, err := json.Marshal(withoutPlaceholders)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}

	if rec := env.do(http.MethodPost, env.base+"/team", token, raw); rec.Code == http.StatusCreated {
		t.Fatalf("a module that is not in the cluster was accepted: %s", rec.Body.String())
	}

	tooLarge := bytes.Repeat([]byte(" "), maxSchematicBodyBytes+1)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team", token, tooLarge), http.StatusRequestEntityTooLarge)
}

func TestSchematicUpdateRequiresCurrentResourceVersion(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	current := env.api.resourceVersion("schematics", "team", "internal-tofu")

	schematicTestExpectCode(t, env.do(http.MethodPut, env.base+"/team/internal-tofu", token, schematicTestBody(t, "internal-tofu", "")), http.StatusBadRequest, "resource_version_required", "")
	schematicTestExpectCode(t, env.do(http.MethodPut, env.base+"/team/internal-tofu", token, schematicTestBody(t, "internal-tofu", "1")), http.StatusConflict, "conflict", "")
	schematicTestExpectCode(t, env.do(http.MethodPut, env.base+"/team/internal-tofu", token, schematicTestBody(t, "other", current)), http.StatusBadRequest, "name_mismatch", "")

	mismatch := json.RawMessage(`{"metadata":{"name":"internal-tofu","namespace":"platform","resourceVersion":"` + current + `"},"spec":{}}`)
	schematicTestExpectCode(t, env.do(http.MethodPut, env.base+"/team/internal-tofu", token, mismatch), http.StatusBadRequest, "namespace_mismatch", "")
	schematicTestExpectStatus(t, env.do(http.MethodPut, env.base+"/team/internal-tofu", token, []byte(`{"bogus":1}`)), http.StatusBadRequest)
	schematicTestExpectStatus(t, env.do(http.MethodPut, env.base+"/team/missing", token, schematicTestBody(t, "missing", "1")), http.StatusNotFound)

	rec := env.do(http.MethodPut, env.base+"/team/internal-tofu", token, schematicTestBody(t, "internal-tofu", current))
	schematicTestExpectStatus(t, rec, http.StatusOK)

	updated := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec)
	if updated.Spec.DisplayName != "Written internal-tofu" {
		t.Fatalf("displayName = %q, want the written value", updated.Spec.DisplayName)
	}

	if updated.Spec.Origin == nil || updated.Spec.Origin.Source != schematicOriginCanvas {
		t.Fatalf("origin = %+v, want the existing Canvas origin preserved", updated.Spec.Origin)
	}
}

func TestSchematicUpdateAndDeleteRejectBuiltinSchematics(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	current := env.api.resourceVersion("schematics", "platform", "builtin-tofu")

	schematicTestExpectCode(t, env.do(http.MethodPut, env.base+"/platform/builtin-tofu", token, schematicTestBody(t, "builtin-tofu", current)), http.StatusForbidden, schematicBuiltinReadonly, "")
	schematicTestExpectCode(t, env.do(http.MethodDelete, env.base+"/platform/builtin-tofu", token, nil), http.StatusForbidden, schematicBuiltinReadonly, "")
	schematicTestExpectStatus(t, env.do(http.MethodDelete, env.base+"/platform/missing", token, nil), http.StatusNotFound)
}

func TestSchematicDeleteRemovesGrantedSchematic(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodDelete, env.base+"/team/internal-tofu", token, nil)
	schematicTestExpectStatus(t, rec, http.StatusNoContent)

	if env.api.has("schematics", "team", "internal-tofu") {
		t.Fatalf("schematic still exists after delete")
	}
}

func TestSchematicExportReturnsPortableBundle(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodGet, env.base+"/team/internal-tofu/export", token, nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	if got := rec.Header().Get("Content-Type"); got != schematic.MediaType {
		t.Fatalf("content type = %q, want %q", got, schematic.MediaType)
	}

	bundle, err := schematic.ParseAndValidateBundle(rec.Body.Bytes(), schematic.ImportOptions{})
	if err != nil {
		t.Fatalf("exported bundle does not validate: %v", err)
	}

	if bundle.Digest == "" {
		t.Fatalf("exported bundle has no digest")
	}

	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/team/hidden-tofu/export", token, nil), http.StatusNotFound)
	schematicTestExpectStatus(t, env.do(http.MethodGet, env.base+"/broken/tofu-broken/export", token, nil), http.StatusInternalServerError)
}

// schematicTestBundle exports the team Schematic and returns the bundle as a raw JSON object.
func schematicTestBundle(t *testing.T, env *schematicTestEnv) json.RawMessage {
	t.Helper()

	rec := env.do(http.MethodGet, env.base+"/team/internal-tofu/export", env.token("platform"), nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	return json.RawMessage(rec.Body.Bytes())
}

func schematicTestImportBody(t *testing.T, bundle json.RawMessage, remap map[string]string) []byte {
	t.Helper()

	body := map[string]any{"bundle": bundle}
	if remap != nil {
		body["namespaceRemap"] = remap
	}

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal import body: %v", err)
	}

	return raw
}

func TestSchematicImportRemapsNamespacesAndRecordsOrigin(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	bundle := schematicTestBundle(t, env)

	rec := env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, nil))
	schematicTestExpectStatus(t, rec, http.StatusUnprocessableEntity)

	candidates := schematicTestDecode[schematicErrorResponse](t, rec)
	if candidates.Code != "remap_required" || candidates.Candidates == nil || !strings.Contains(strings.Join(candidates.Candidates.Namespaces, ","), "acme") {
		t.Fatalf("remap candidates = %+v", candidates)
	}

	if len(candidates.Candidates.References) == 0 {
		t.Fatalf("remap candidates have no references: %s", rec.Body.String())
	}

	// A module namespace cannot move without an authoritative contract for the new namespace, so the success path
	// keeps the module namespace, provides it, and remaps only the provider namespace.
	env.api.namespaces["acme"] = map[string]string{}
	remap := map[string]string{"hashicorp": "team"}
	rec = env.do(http.MethodPost, env.base+"/platform/import", token, schematicTestImportBody(t, bundle, remap))
	schematicTestExpectStatus(t, rec, http.StatusCreated)

	imported := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec)
	if imported.Spec.Origin == nil || imported.Spec.Origin.Source != schematicOriginImport {
		t.Fatalf("origin = %+v, want Import", imported.Spec.Origin)
	}

	if imported.Spec.Origin.ImportedDigest == "" || imported.Spec.Origin.ImportedAt == nil {
		t.Fatalf("origin = %+v, want importedDigest and importedAt", imported.Spec.Origin)
	}
}

func TestSchematicImportRejectsUntrustedInput(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	bundle := schematicTestBundle(t, env)
	remap := map[string]string{"acme": "team", "hashicorp": "team"}

	tampered := bytes.Replace(bundle, []byte(`"bucket_names"`), []byte(`"tampered_names"`), 1)
	if bytes.Equal(tampered, bundle) {
		t.Fatalf("fixture bundle does not contain the expected text")
	}

	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, tampered, remap)), http.StatusUnprocessableEntity)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, []byte(`{"bundle":"not-a-bundle"}`)), http.StatusUnprocessableEntity)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, []byte(`{}`)), http.StatusBadRequest)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, []byte(`{"bundle":{},"extra":1}`)), http.StatusBadRequest)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, map[string]string{"acme": "missing-ns", "hashicorp": "team"})), http.StatusUnprocessableEntity)

	oversized := bytes.Repeat([]byte(" "), maxSchematicBodyBytes+1)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, oversized), http.StatusRequestEntityTooLarge)

	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/private/import", env.token("platform"), schematicTestImportBody(t, bundle, remap)), http.StatusForbidden, schematicWriteDeniedCode, schematicReasonNamespace)
}

func TestSchematicImportReportsNamespaceLookupFailure(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	bundle := schematicTestBundle(t, env)

	env.api.failing["acme"] = true
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, nil)), http.StatusInternalServerError)

	env.api.failing["acme"] = false
	env.api.failing["hashicorp"] = true
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, nil)), http.StatusInternalServerError)
}

func TestSchematicImportRejectsMissingRemapTarget(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	bundle := schematicTestBundle(t, env)

	rec := env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, map[string]string{"acme": "missing", "hashicorp": "team"}))
	schematicTestExpectCode(t, rec, http.StatusUnprocessableEntity, "remap_target_missing", "")

	env.api.failing["team"] = true
	rec = env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, map[string]string{"acme": "team", "hashicorp": "team"}))
	schematicTestExpectStatus(t, rec, http.StatusInternalServerError)
}

func TestSchematicDuplicateCopiesVisibleSchematicsIncludingBuiltin(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	rec := env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{"targetNamespace":"team","name":"copy-of-builtin"}`))
	schematicTestExpectStatus(t, rec, http.StatusCreated)

	copied := schematicTestDecode[opendepotv1alpha1.Schematic](t, rec)
	if copied.Spec.Origin == nil || copied.Spec.Origin.Source != schematicOriginDuplicate {
		t.Fatalf("origin = %+v, want Duplicate", copied.Spec.Origin)
	}

	if _, builtin := copied.Labels[schematicBuiltinLabel]; builtin {
		t.Fatalf("duplicate carries the built-in label")
	}

	rec = env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{"targetNamespace":"team"}`))
	schematicTestExpectStatus(t, rec, http.StatusCreated)

	if !env.api.has("schematics", "team", "builtin-tofu") {
		t.Fatalf("duplicate without a name did not keep the source name")
	}

	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{"targetNamespace":"team"}`)), http.StatusConflict, "conflict", "")
	schematicTestExpectCode(t, env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{"targetNamespace":"private"}`)), http.StatusForbidden, schematicWriteDeniedCode, schematicReasonNamespace)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{}`)), http.StatusBadRequest)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/platform/builtin-tofu/duplicate", token, []byte(`{"bogus":1}`)), http.StatusBadRequest)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/hidden-tofu/duplicate", token, []byte(`{"targetNamespace":"team"}`)), http.StatusNotFound)
	schematicTestExpectStatus(t, env.do(http.MethodPost, env.base+"/team/missing/duplicate", token, []byte(`{"targetNamespace":"team"}`)), http.StatusNotFound)
}

func TestSchematicResolveCallerAcceptsUIVerifierFallback(t *testing.T) {
	env := newSchematicTestEnv(t, false)

	oidcVerifier = gooidc.NewVerifier(agentTestIssuer, agentTestKeySet{}, &gooidc.Config{ClientID: "other-client"})
	oidcUIVerifier = gooidc.NewVerifier(agentTestIssuer, agentTestKeySet{}, &gooidc.Config{ClientID: "opendepot"})

	rec := env.do(http.MethodGet, env.base+"/permissions", env.token("platform"), nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	if got := schematicTestDecode[schematicPermissionsResponse](t, rec); !got.CanWrite {
		t.Fatalf("permissions = %+v, want canWrite", got)
	}
}

func TestSchematicResolveCallerWithoutOIDCIsAnonymous(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	oidcVerifier = nil

	rec := env.do(http.MethodGet, env.base+"/permissions", env.token("platform"), nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	if got := schematicTestDecode[schematicPermissionsResponse](t, rec); got.Reason != schematicReasonAnonymous {
		t.Fatalf("reason = %q, want anonymous", got.Reason)
	}
}

func TestSchematicResolveCallerWithoutGroupsIsNotAllowed(t *testing.T) {
	env := newSchematicTestEnv(t, false)

	rec := env.do(http.MethodGet, env.base+"/permissions", env.token(), nil)
	schematicTestExpectStatus(t, rec, http.StatusOK)

	if got := schematicTestDecode[schematicPermissionsResponse](t, rec); got.Reason != schematicReasonNamespace {
		t.Fatalf("reason = %q, want namespace_not_allowed", got.Reason)
	}
}

func TestSchematicWriteDenialOrdering(t *testing.T) {
	enabled := true
	*schematicManagementEnabled = enabled

	binding := &opendepotv1alpha1.GroupBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "b", Namespace: "opendepot-system"},
		Spec:       opendepotv1alpha1.GroupBindingSpec{SchematicNamespaces: []string{"team"}},
	}

	if reason := schematicWriteDenial(schematicCaller{binding: binding}, "team"); reason != "" {
		t.Fatalf("listed namespace denied: %s", reason)
	}

	if reason := schematicWriteDenial(schematicCaller{binding: binding}, "private"); reason != schematicReasonNamespace {
		t.Fatalf("unlisted namespace reason = %q", reason)
	}

	if reason := schematicWriteDenial(schematicCaller{binding: binding}, "opendepot-system"); reason != "" {
		t.Fatalf("binding namespace denied: %s", reason)
	}

	if reason := schematicWriteDenial(schematicCaller{}, "opendepot-system"); reason != schematicReasonNamespace {
		t.Fatalf("authenticated caller without binding reason = %q", reason)
	}

	*schematicManagementEnabled = false
	defer func() { *schematicManagementEnabled = true }()

	if reason := schematicWriteDenial(schematicCaller{anonymous: true}, "team"); reason != schematicReasonDisabled {
		t.Fatalf("disabled should take precedence, got %q", reason)
	}
}

func TestSchematicWritesFailWhenServiceAccountClientIsUnavailable(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")

	calls := 0
	original := inClusterConfig
	inClusterConfig = func() (*rest.Config, error) {
		calls++
		if calls > 1 {
			return nil, errors.New("no service account")
		}

		return original()
	}

	tests := []struct {
		name   string
		method string
		target string
		body   []byte
	}{
		{name: "create", method: http.MethodPost, target: env.base + "/platform", body: schematicTestBody(t, "sa-create", "")},
		{name: "update", method: http.MethodPut, target: env.base + "/platform/tutorial-public", body: schematicTestBody(t, "tutorial-public", "16")},
		{name: "delete", method: http.MethodDelete, target: env.base + "/platform/tutorial-public"},
		{name: "import", method: http.MethodPost, target: env.base + "/platform/import", body: []byte(`{"bundle":{}}`)},
		{name: "duplicate", method: http.MethodPost, target: env.base + "/platform/tutorial-public/duplicate", body: []byte(`{"targetNamespace":"platform"}`)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls = 0

			rec := env.do(test.method, test.target, token, test.body)
			schematicTestExpectStatus(t, rec, http.StatusInternalServerError)
		})
	}
}
