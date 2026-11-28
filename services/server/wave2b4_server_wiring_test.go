package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	dto "github.com/prometheus/client_model/go"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
)

const (
	wave2b4ListOCIArtifacts = "/apis/opendepot.defdev.io/v1alpha1/ociartifacts"
	wave2b4ListMCPServers   = "/apis/opendepot.defdev.io/v1alpha1/mcpservers"
	wave2b4ListSchematics   = "/apis/opendepot.defdev.io/v1alpha1/schematics"
	wave2b4ListVersions     = "/apis/opendepot.defdev.io/v1alpha1/versions"
	wave2b4Namespace        = "/api/v1/namespaces"
)

// wave2b4Routes returns the method and pattern pairs mounted on the router.
func wave2b4Routes(t *testing.T, router chi.Routes) map[string]bool {
	t.Helper()

	routes := map[string]bool{}
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+route] = true

		return nil
	})
	if err != nil {
		t.Fatalf("walk routes: %v", err)
	}

	return routes
}

func wave2b4ExpectRoutes(t *testing.T, routes map[string]bool, want []string, present bool) {
	t.Helper()

	for _, route := range want {
		if routes[route] != present {
			t.Fatalf("route %q present = %v, want %v", route, routes[route], present)
		}
	}
}

func wave2b4SetFlags(t *testing.T, oci, helm, jev *bool, secret *string) {
	t.Helper()

	originalOCI := opendepotOCIEnabled
	originalHelm := opendepotHelmRepoEnabled
	originalJev := opendepotJevSuggestEnabled
	originalSecret := opendepotJevDefaultSecret
	t.Cleanup(func() {
		opendepotOCIEnabled = originalOCI
		opendepotHelmRepoEnabled = originalHelm
		opendepotJevSuggestEnabled = originalJev
		opendepotJevDefaultSecret = originalSecret
	})

	opendepotOCIEnabled = oci
	opendepotHelmRepoEnabled = helm
	opendepotJevSuggestEnabled = jev
	opendepotJevDefaultSecret = secret
}

func TestWave2bRouterOptionalRoutesDisabledByDefault(t *testing.T) {
	routes := wave2b4Routes(t, mustWave7NRouter(t, false, false, ""))

	wave2b4ExpectRoutes(t, routes, []string{
		"GET /v2",
		"GET /v2/*",
		"GET /opendepot/helm/v1/{namespace}/index.yaml",
		"HEAD /opendepot/helm/v1/{namespace}/index.yaml",
		"GET /opendepot/helm/v1/{namespace}/charts/{file}",
		"HEAD /opendepot/helm/v1/{namespace}/charts/{file}",
		"POST /opendepot/agents/v1/suggest",
		"POST /opendepot/agents/v1/handoff",
		"POST /opendepot/ui/v1/assembly/agent/advise",
		"POST /opendepot/ui/v1/assembly/agent/export",
		"GET /opendepot/ui/v1/schematics",
		"POST /opendepot/ui/v1/schematics/{namespace}/import",
	}, false)
}

func TestWave2bRouterMountsOptionalRoutesWhenEnabled(t *testing.T) {
	router, err := newServerRouter(serverRouterOptions{
		AssemblyEnabled:   true,
		OCIEnabled:        true,
		HelmRepoEnabled:   true,
		JevSuggestEnabled: true,
		JevDefaultSecret:  "default-secret",
	})
	if err != nil {
		t.Fatalf("newServerRouter: %v", err)
	}

	routes := wave2b4Routes(t, router)

	wave2b4ExpectRoutes(t, routes, []string{
		"GET /v2",
		"GET /v2/*",
		"GET /opendepot/helm/v1/{namespace}/index.yaml",
		"HEAD /opendepot/helm/v1/{namespace}/index.yaml",
		"GET /opendepot/helm/v1/{namespace}/charts/{file}",
		"HEAD /opendepot/helm/v1/{namespace}/charts/{file}",
		"POST /opendepot/agents/v1/suggest",
		"POST /opendepot/agents/v1/handoff",
		"POST /opendepot/ui/v1/assembly/agent/advise",
		"POST /opendepot/ui/v1/assembly/agent/export",
		"GET /opendepot/ui/v1/schematics",
		"GET /opendepot/ui/v1/schematics/permissions",
		"GET /opendepot/ui/v1/schematics/{namespace}/{name}",
		"GET /opendepot/ui/v1/schematics/{namespace}/{name}/export",
		"POST /opendepot/ui/v1/schematics/{namespace}",
		"PUT /opendepot/ui/v1/schematics/{namespace}/{name}",
		"DELETE /opendepot/ui/v1/schematics/{namespace}/{name}",
		"POST /opendepot/ui/v1/schematics/{namespace}/import",
		"POST /opendepot/ui/v1/schematics/{namespace}/{name}/duplicate",
	}, true)
}

func TestWave2bAssemblyGateControlsAssemblyAndSchematicRoutes(t *testing.T) {
	routes := wave2b4Routes(t, mustWave7NRouter(t, false, false, ""))
	wave2b4ExpectRoutes(t, routes, []string{
		"POST /opendepot/ui/v1/assembly/agent/advise",
		"GET /opendepot/ui/v1/schematics/permissions",
	}, false)

	routes = wave2b4Routes(t, mustWave7NRouter(t, true, false, ""))
	wave2b4ExpectRoutes(t, routes, []string{
		"POST /opendepot/ui/v1/assembly/agent/advise",
		"GET /opendepot/ui/v1/schematics/permissions",
	}, true)
}

func TestWave2bOCIDistributionRouteRejectsWrites(t *testing.T) {
	router, err := newServerRouter(serverRouterOptions{OCIEnabled: true})
	if err != nil {
		t.Fatalf("newServerRouter: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/v2/acme/artifact/blobs/uploads/", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /v2 status = %d, want %d: %s", response.Code, http.StatusMethodNotAllowed, response.Body.String())
	}
}

func TestWave2bDiscoveryAdvertisesHelmAndOCIWhenEnabled(t *testing.T) {
	yes := true
	no := false

	cases := []struct {
		name     string
		oci      *bool
		helm     *bool
		wantHelm string
		wantOCI  string
	}{
		{name: "both disabled", oci: &no, helm: &no},
		{name: "nil flags", oci: nil, helm: nil},
		{name: "both enabled", oci: &yes, helm: &yes, wantHelm: "/opendepot/helm/v1/", wantOCI: "/v2/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wave2b4SetFlags(t, tc.oci, tc.helm, nil, nil)

			request := httptest.NewRequest(http.MethodGet, "/.well-known/terraform.json", nil)
			response := httptest.NewRecorder()
			serviceDiscoveryHandler(response, request)

			var body map[string]any
			if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Fatalf("decode discovery: %v", err)
			}

			if got, _ := body["helm.v1"].(string); got != tc.wantHelm {
				t.Fatalf("helm.v1 = %q, want %q", got, tc.wantHelm)
			}

			if got, _ := body["oci.v1"].(string); got != tc.wantOCI {
				t.Fatalf("oci.v1 = %q, want %q", got, tc.wantOCI)
			}
		})
	}
}

func TestWave2bHandoffRejectsAssemblyDigestMismatch(t *testing.T) {
	handler, _ := agentHandoffTestSetup(t, jevTestDefaultSecret)
	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")

	other, err := agentassembly.Digest(agentassembly.Document{})
	if err != nil {
		t.Fatalf("digest empty document: %v", err)
	}

	request.AssemblyDigest = other
	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}

	if !strings.Contains(recorder.Body.String(), "digest_mismatch") {
		t.Fatalf("body = %s, want digest_mismatch", recorder.Body.String())
	}
}

func TestWave2bSchematicImportRejectsInvalidRemapTargetName(t *testing.T) {
	env := newSchematicTestEnv(t, false)
	token := env.token("platform")
	bundle := schematicTestBundle(t, env)

	rec := env.do(http.MethodPost, env.base+"/team/import", token, schematicTestImportBody(t, bundle, map[string]string{"acme": "Not_A_Label", "hashicorp": "team"}))
	schematicTestExpectCode(t, rec, http.StatusUnprocessableEntity, "invalid_namespace", "")
}

func wave2b4MetricsCollectRoutes(overrides map[string]covGResponse) map[string]covGResponse {
	routes := wave7nCollectRoutes(map[string]covGResponse{
		wave2b4ListOCIArtifacts: {body: opendepotv1alpha1.OCIArtifactList{Items: []opendepotv1alpha1.OCIArtifact{
			{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "team"}, Status: opendepotv1alpha1.OCIArtifactStatus{Synced: true, SyncStatus: "Synced"}},
			{ObjectMeta: metav1.ObjectMeta{Name: "b", Namespace: "team"}, Status: opendepotv1alpha1.OCIArtifactStatus{SyncStatus: "Pending"}},
		}}},
		wave2b4ListMCPServers: {body: opendepotv1alpha1.MCPServerList{Items: []opendepotv1alpha1.MCPServer{
			{ObjectMeta: metav1.ObjectMeta{Name: "m", Namespace: "team"}, Status: opendepotv1alpha1.MCPServerStatus{Synced: true, SyncStatus: "Synced"}},
		}}},
		wave2b4ListSchematics: {body: opendepotv1alpha1.SchematicList{Items: []opendepotv1alpha1.Schematic{
			{ObjectMeta: metav1.ObjectMeta{Name: "s1", Namespace: "team"}, Status: opendepotv1alpha1.SchematicStatus{Valid: true}},
			{ObjectMeta: metav1.ObjectMeta{Name: "s2", Namespace: "team"}, Status: opendepotv1alpha1.SchematicStatus{Valid: false}},
			{ObjectMeta: metav1.ObjectMeta{Name: "s3", Namespace: "team"}, Status: opendepotv1alpha1.SchematicStatus{Valid: true}},
		}}},
	})

	for path, response := range overrides {
		routes[path] = response
	}

	return routes
}

func wave2b4SumSamples(t *testing.T, families []*dto.MetricFamily, name string) (float64, int) {
	t.Helper()

	family := wave7nFamily(families, name)
	if family == nil {
		t.Fatalf("metric family %s not emitted", name)
	}

	var sum float64
	for _, m := range family.GetMetric() {
		sum += m.GetGauge().GetValue()
	}

	return sum, len(family.GetMetric())
}

func TestWave2bRegistryCollectorEmitsOCIMCPAndSchematicGauges(t *testing.T) {
	covGUseCluster(t, covGAPIServer(t, wave2b4MetricsCollectRoutes(nil)))

	families := wave7nCollect(t)

	if got := wave7nSuccessValue(t, families); got != 1 {
		t.Fatalf("collection_success = %v, want 1", got)
	}

	if sum, samples := wave2b4SumSamples(t, families, "opendepot_ociartifact_count"); sum != 2 || samples != 1 {
		t.Fatalf("ociartifact count sum = %v samples = %d, want 2 and 1", sum, samples)
	}

	if sum, _ := wave2b4SumSamples(t, families, "opendepot_ociartifact_synced"); sum != 2 {
		t.Fatalf("ociartifact synced sum = %v, want 2", sum)
	}

	if sum, _ := wave2b4SumSamples(t, families, "opendepot_mcpserver_count"); sum != 1 {
		t.Fatalf("mcpserver count sum = %v, want 1", sum)
	}

	if sum, _ := wave2b4SumSamples(t, families, "opendepot_mcpserver_synced"); sum != 1 {
		t.Fatalf("mcpserver synced sum = %v, want 1", sum)
	}

	if sum, _ := wave2b4SumSamples(t, families, "opendepot_schematic_count"); sum != 3 {
		t.Fatalf("schematic count sum = %v, want 3", sum)
	}

	if sum, samples := wave2b4SumSamples(t, families, "opendepot_schematic_synced"); sum != 3 || samples != 2 {
		t.Fatalf("schematic synced sum = %v samples = %d, want 3 across 2 states", sum, samples)
	}
}

func TestWave2bRegistryCollectorListFailuresReportUnsuccessful(t *testing.T) {
	for _, path := range []string{wave2b4ListOCIArtifacts, wave2b4ListMCPServers, wave2b4ListSchematics} {
		t.Run("failure listing "+path, func(t *testing.T) {
			covGUseCluster(t, covGAPIServer(t, wave2b4MetricsCollectRoutes(map[string]covGResponse{
				path: {status: http.StatusInternalServerError, raw: `{}`},
			})))

			if got := wave7nSuccessValue(t, wave7nCollect(t)); got != 0 {
				t.Fatalf("collection_success = %v, want 0", got)
			}
		})
	}
}

func wave2b4BrowseRoutes(ociItems []opendepotv1alpha1.OCIArtifact, mcpItems []opendepotv1alpha1.MCPServer, versions []opendepotv1alpha1.Version) map[string]covGResponse {
	routes := map[string]covGResponse{
		wave2b4Namespace: {body: map[string]any{"items": []map[string]any{
			{"metadata": map[string]any{"name": "team", "labels": map[string]string{labelPublic: "true"}}},
		}}},
		"/api/v1/namespaces/team":                                     {body: map[string]any{"metadata": map[string]any{"name": "team", "labels": map[string]string{labelPublic: "true"}}}},
		wave2b4ListVersions:                                           {body: opendepotv1alpha1.VersionList{Items: versions}},
		wave2b4ListOCIArtifacts:                                       {body: opendepotv1alpha1.OCIArtifactList{Items: ociItems}},
		wave2b4ListMCPServers:                                         {body: opendepotv1alpha1.MCPServerList{Items: mcpItems}},
		"/apis/opendepot.defdev.io/v1alpha1/modules":                  {body: opendepotv1alpha1.ModuleList{}},
		"/apis/opendepot.defdev.io/v1alpha1/providers":                {body: opendepotv1alpha1.ProviderList{}},
		"/apis/opendepot.defdev.io/v1alpha1/skills":                   {body: opendepotv1alpha1.SkillList{}},
		"/apis/opendepot.defdev.io/v1alpha1/agents":                   {body: opendepotv1alpha1.AgentList{}},
		"/apis/opendepot.defdev.io/v1alpha1/depots":                   {body: opendepotv1alpha1.DepotList{}},
		"/apis/opendepot.defdev.io/v1alpha1/namespaces/team/versions": {body: opendepotv1alpha1.VersionList{Items: versions}},
	}

	for _, o := range ociItems {
		routes["/apis/opendepot.defdev.io/v1alpha1/namespaces/"+o.Namespace+"/ociartifacts/"+o.Name] = covGResponse{body: o}
	}

	for _, m := range mcpItems {
		routes["/apis/opendepot.defdev.io/v1alpha1/namespaces/"+m.Namespace+"/mcpservers/"+m.Name] = covGResponse{body: m}
	}

	return routes
}

func wave2b4OCIFixture() (opendepotv1alpha1.OCIArtifact, opendepotv1alpha1.Version) {
	latest := "1.0.0"
	artifact := opendepotv1alpha1.OCIArtifact{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "chart",
			Namespace: "team",
			Labels:    map[string]string{labelPublic: "true"},
		},
		Spec: opendepotv1alpha1.OCIArtifactSpec{
			OCIArtifactConfig: opendepotv1alpha1.OCIArtifactConfig{ArtifactType: "helm"},
		},
		Status: opendepotv1alpha1.OCIArtifactStatus{Synced: true, SyncStatus: "Synced", LatestVersion: &latest},
	}

	signed := true
	version := opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "chart-1-0-0",
			Namespace: "team",
			OwnerReferences: []metav1.OwnerReference{
				{Kind: "OCIArtifact", Name: "chart"},
			},
		},
		Status: opendepotv1alpha1.VersionStatus{
			OCIManifest: &opendepotv1alpha1.OCIManifestStatus{
				Digest:            "sha256:abc",
				SignatureVerified: &signed,
				TagDrift:          true,
				Platforms:         []string{"linux/amd64"},
			},
			HelmChart: &opendepotv1alpha1.HelmChartMetadata{Name: "chart"},
		},
	}

	return artifact, version
}

func wave2b4MCPFixture() opendepotv1alpha1.MCPServer {
	latest := "2.0.0"

	return opendepotv1alpha1.MCPServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "tools",
			Namespace: "team",
			Labels:    map[string]string{labelPublic: "true"},
		},
		Status: opendepotv1alpha1.MCPServerStatus{Synced: true, SyncStatus: "Synced", LatestVersion: &latest},
	}
}

func TestWave2bBrowseListIncludesOCIArtifactAndMCPServerCards(t *testing.T) {
	artifact, version := wave2b4OCIFixture()
	mcp := wave2b4MCPFixture()
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes([]opendepotv1alpha1.OCIArtifact{artifact}, []opendepotv1alpha1.MCPServer{mcp}, []opendepotv1alpha1.Version{version})))

	for _, kind := range []string{"", "ociartifact", "mcpserver"} {
		t.Run("kind="+kind, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources?kind="+kind, nil)
			response := httptest.NewRecorder()
			handleBrowseResources(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}

			var list BrowseResourceList
			if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
				t.Fatalf("decode list: %v", err)
			}

			kinds := map[string]BrowseResource{}
			for _, item := range list.Items {
				kinds[item.Kind] = item
			}

			if kind != "mcpserver" {
				if _, ok := kinds["ociartifact"]; !ok {
					t.Fatalf("ociartifact card missing from %+v", list.Items)
				}
			}

			if kind != "ociartifact" {
				if _, ok := kinds["mcpserver"]; !ok {
					t.Fatalf("mcpserver card missing from %+v", list.Items)
				}
			}
		})
	}
}

func TestWave2bBrowseListFiltersOCIArtifactAndMCPServerByKind(t *testing.T) {
	artifact, version := wave2b4OCIFixture()
	mcp := wave2b4MCPFixture()
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes([]opendepotv1alpha1.OCIArtifact{artifact}, []opendepotv1alpha1.MCPServer{mcp}, []opendepotv1alpha1.Version{version})))

	request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources?kind=ociartifact", nil)
	response := httptest.NewRecorder()
	handleBrowseResources(response, request)

	var list BrowseResourceList
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}

	for _, item := range list.Items {
		if item.Kind != "ociartifact" {
			t.Fatalf("kind filter returned %q", item.Kind)
		}
	}
}

func TestWave2bBrowseOCIArtifactCardCarriesUsageMetadata(t *testing.T) {
	artifact, version := wave2b4OCIFixture()
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes([]opendepotv1alpha1.OCIArtifact{artifact}, nil, []opendepotv1alpha1.Version{version})))

	router := chi.NewRouter()
	router.Get("/opendepot/ui/v1/resources/{namespace}/{kind}/{name}", handleBrowseResourceDetail)

	request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources/team/ociartifact/chart", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}

	var detail BrowseResourceDetail
	if err := json.NewDecoder(response.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}

	if detail.Kind != "ociartifact" || detail.ArtifactType != "helm" || detail.LatestVersion != "1.0.0" {
		t.Fatalf("card = %+v", detail.BrowseResource)
	}

	if detail.Digest != "sha256:abc" || detail.SignatureVerified == nil || !*detail.SignatureVerified || !detail.TagDrift {
		t.Fatalf("usage fields = %+v", detail.BrowseResource)
	}

	if len(detail.ArtifactPlatforms) != 1 || detail.HelmChart == nil {
		t.Fatalf("platforms/helm = %+v", detail.BrowseResource)
	}
}

func TestWave2bBrowseMCPServerDetailReturnsCard(t *testing.T) {
	mcp := wave2b4MCPFixture()
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes(nil, []opendepotv1alpha1.MCPServer{mcp}, nil)))

	router := chi.NewRouter()
	router.Get("/opendepot/ui/v1/resources/{namespace}/{kind}/{name}", handleBrowseResourceDetail)

	request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources/team/mcpserver/tools", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}

	var detail BrowseResourceDetail
	if err := json.NewDecoder(response.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}

	if detail.Kind != agentMCPServerPrefix || detail.LatestVersion != "2.0.0" {
		t.Fatalf("card = %+v", detail.BrowseResource)
	}
}

func TestWave2bBrowseVisibilityHonoursGroupBindingResources(t *testing.T) {
	binding := &opendepotv1alpha1.GroupBinding{Spec: opendepotv1alpha1.GroupBindingSpec{
		OCIArtifactResources: []string{"chart*"},
	}}

	cases := []struct {
		name      string
		pub       bool
		publicOny bool
		allAccess bool
		binding   *opendepotv1alpha1.GroupBinding
		resource  string
		want      bool
	}{
		{name: "all access sees anything", allAccess: true, resource: "other", want: true},
		{name: "public resource visible to public caller", pub: true, publicOny: true, resource: "other", want: true},
		{name: "no binding hides private artifact", resource: "chart", want: false},
		{name: "binding pattern grants artifact", binding: binding, resource: "chart-a", want: true},
		{name: "binding pattern miss hides artifact", binding: binding, resource: "tools", want: false},
		{name: "malformed pattern is skipped", binding: &opendepotv1alpha1.GroupBinding{Spec: opendepotv1alpha1.GroupBindingSpec{OCIArtifactResources: []string{"["}}}, resource: "chart", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := browseOCIArtifactVisible(tc.pub, tc.publicOny, tc.allAccess, tc.binding, tc.resource); got != tc.want {
				t.Fatalf("visible = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWave2bBrowseMCPServerDetailNotFoundWhenHidden(t *testing.T) {
	mcp := wave2b4MCPFixture()
	mcp.Labels = nil
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes(nil, []opendepotv1alpha1.MCPServer{mcp}, nil)))

	originalAnonymous := opendepotAnonymousAuth
	anonymous := false
	opendepotAnonymousAuth = &anonymous
	t.Cleanup(func() { opendepotAnonymousAuth = originalAnonymous })

	router := chi.NewRouter()
	router.Get("/opendepot/ui/v1/resources/{namespace}/{kind}/{name}", handleBrowseResourceDetail)

	request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources/team/mcpserver/tools", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code == http.StatusOK {
		t.Fatalf("unlabelled MCPServer returned 200 to a public-only caller: %s", response.Body.String())
	}
}

func TestApplyMCPServerVersionUsage(t *testing.T) {
	card := BrowseResource{Transport: "stdio"}

	applyMCPServerVersionUsage(&card, opendepotv1alpha1.Version{})
	if card.Transport != "stdio" || card.Runnable || card.PackageDigest != "" || card.ArtifactPlatforms != nil {
		t.Fatalf("nil MCP metadata must leave the card unchanged, got %+v", card)
	}

	version := opendepotv1alpha1.Version{Status: opendepotv1alpha1.VersionStatus{MCPMetadata: &opendepotv1alpha1.MCPMetadata{
		Transport:     "http",
		PackageDigest: "sha256:pkg",
		Platforms:     []string{"linux/amd64"},
	}}}

	applyMCPServerVersionUsage(&card, version)
	if card.Transport != "http" || card.PackageDigest != "sha256:pkg" || len(card.ArtifactPlatforms) != 1 || card.ArtifactPlatforms[0] != "linux/amd64" {
		t.Fatalf("MCP metadata not applied, got %+v", card)
	}

	version.Status.MCPMetadata.Transport = ""
	applyMCPServerVersionUsage(&card, version)
	if card.Transport != "http" {
		t.Fatalf("empty transport must not overwrite the card transport, got %q", card.Transport)
	}
}

func TestWave2bBrowseOCIAndMCPListErrorsReturn500(t *testing.T) {
	artifact, version := wave2b4OCIFixture()
	mcp := wave2b4MCPFixture()

	cases := map[string]func(map[string]covGResponse){
		"oci unmarshal": func(routes map[string]covGResponse) {
			routes[wave2b4ListOCIArtifacts] = covGResponse{raw: "{not json"}
		},
		"mcp list": func(routes map[string]covGResponse) {
			routes[wave2b4ListMCPServers] = covGResponse{status: http.StatusInternalServerError}
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			routes := wave2b4BrowseRoutes([]opendepotv1alpha1.OCIArtifact{artifact}, []opendepotv1alpha1.MCPServer{mcp}, []opendepotv1alpha1.Version{version})
			mutate(routes)
			covGUseCluster(t, covGAPIServer(t, routes))

			request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources", nil)
			response := httptest.NewRecorder()
			handleBrowseResources(response, request)

			if response.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestWave2bBrowseOCIArtifactNamespaceFilter(t *testing.T) {
	artifact, version := wave2b4OCIFixture()
	covGUseCluster(t, covGAPIServer(t, wave2b4BrowseRoutes([]opendepotv1alpha1.OCIArtifact{artifact}, nil, []opendepotv1alpha1.Version{version})))

	request := httptest.NewRequest(http.MethodGet, "/opendepot/ui/v1/resources?kind=ociartifact&namespace=other", nil)
	response := httptest.NewRecorder()
	handleBrowseResources(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}

	var list BrowseResourceList
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}

	if len(list.Items) != 0 {
		t.Fatalf("namespace filter must exclude team artifacts, got %+v", list.Items)
	}
}
