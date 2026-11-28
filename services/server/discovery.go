package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// serviceDiscoveryHandler serves the Terraform service-discovery document at
// /.well-known/terraform.json. It advertises the module and provider registry
// base URLs and, when OIDC is configured, the login.v1 endpoints required by
// the OpenTofu CLI login flow.
func serviceDiscoveryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	response := ServiceDiscoveryResponse{
		ModulesURL:   "/opendepot/modules/v1/",
		ProvidersURL: "/opendepot/providers/v1/",
		AgentsURL:    "/opendepot/agents/v1/",
	}

	if opendepotHelmRepoEnabled != nil && *opendepotHelmRepoEnabled {
		response.HelmV1 = "/opendepot/helm/v1/"
	}

	if opendepotOCIEnabled != nil && *opendepotOCIEnabled {
		response.OCIV1 = "/v2/"
	}

	if oidcProvider != nil {
		endpoints := oidcProvider.Endpoint()
		authzURL := endpoints.AuthURL
		tokenURL := endpoints.TokenURL

		if *opendepotOIDCAuthzURL != "" {
			authzURL = *opendepotOIDCAuthzURL
		}

		if *opendepotOIDCTokenURL != "" {
			tokenURL = *opendepotOIDCTokenURL
		}

		response.LoginV1 = &LoginV1Info{
			Client:     *opendepotOIDCClientID,
			GrantTypes: []string{"authz_code", "device_code"},
			Authz:      authzURL,
			Token:      tokenURL,
			Scopes:     []string{"openid", "profile", "email", "groups"},
			Ports:      []int{10000, 10010},
		}
	}

	json.NewEncoder(w).Encode(response)
}

// requestBaseURL derives the scheme and host of the incoming request. It honours
// TLS termination at the server, and falls back to the X-Forwarded-Proto header
// set by a reverse proxy, before defaulting to http. Only "http" and "https" are
// accepted from the header; any other value is ignored.
func requestBaseURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil {
		if fwdProto := r.Header.Get("X-Forwarded-Proto"); fwdProto == "http" || fwdProto == "https" {
			scheme = fwdProto
		} else {
			scheme = "http"
		}
	}

	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
