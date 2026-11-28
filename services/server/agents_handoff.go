package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/jev"
)

// agentHandoffRequest is the body of the agents handoff endpoint. Summary is sent to Jev for retry links only. It is
// never stored or logged.
type agentHandoffRequest struct {
	AssemblyDigest string                 `json:"assemblyDigest"`
	Graph          agentassembly.Document `json:"graph"`
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	LinkID         string                 `json:"linkId"`
	Iteration      int                    `json:"iteration"`
	Summary        string                 `json:"summary,omitempty"`
}

// agentHandoffResponse is the decision returned to the agent runtime. Fallback is true when the saved decision was
// used instead of a live Jev decision. Code and Reason are set only when the deterministic policy denies the handoff.
type agentHandoffResponse struct {
	Proceed            bool    `json:"proceed"`
	Probability        float64 `json:"probability"`
	RecommendedContext string  `json:"recommendedContext"`
	Model              string  `json:"model"`
	Fallback           bool    `json:"fallback"`
	Code               string  `json:"code,omitempty"`
	Reason             string  `json:"reason,omitempty"`
}

// HandleHandoff serves POST /opendepot/agents/v1/handoff. The deterministic route policy runs first, and Jev never
// overrides a deny. An allowed retry link asks Jev for a runtime decision. When Jev is unavailable, the saved decision
// is returned with fallback set.
func (h *jevAgentHandler) HandleHandoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	r.Body = http.MaxBytesReader(w, r.Body, *opendepotAssemblyMaxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request agentHandoffRequest
	if err := decoder.Decode(&request); err != nil {
		status := http.StatusBadRequest
		code := "invalid_request"
		if strings.Contains(err.Error(), "request body too large") {
			status = http.StatusRequestEntityTooLarge
			code = "request_too_large"
		}

		writeAgentAPIError(w, status, code, "Handoff request is invalid")

		return
	}

	if err := ensureJSONEOF(decoder); err != nil {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_request", "Handoff request contains trailing data")

		return
	}

	if request.AssemblyDigest == "" || request.LinkID == "" {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_request", "assemblyDigest and linkId are required")

		return
	}

	if request.Iteration < 0 {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_iteration", "iteration must not be negative")

		return
	}

	if len(request.Summary) > jev.MaxSummaryBytes {
		writeAgentAPIError(w, http.StatusBadRequest, "summary_too_large", "summary must not exceed 4 KiB")

		return
	}

	if len(request.Graph.Nodes) > *opendepotAssemblyMaxNodes {
		writeAgentAPIError(w, http.StatusRequestEntityTooLarge, "too_many_nodes", "Assembly exceeds the node limit")

		return
	}

	digest, err := agentassembly.Digest(request.Graph)
	if err != nil {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_request", "Assembly graph cannot be canonicalized")

		return
	}

	if digest != request.AssemblyDigest {
		writeAgentAPIError(w, http.StatusBadRequest, "digest_mismatch", "assemblyDigest does not match the graph")

		return
	}

	binding, _, ok := browseAuthCheck(w, r)
	if !ok {
		return
	}

	manifest := agentassembly.AssemblyManifest{Digest: request.AssemblyDigest, Graph: request.Graph}
	routeReq := agentassembly.RouteRequest{From: request.From, To: request.To, LinkID: request.LinkID}
	state := agentassembly.RouteState{agentassembly.RouteKey(request.AssemblyDigest, request.LinkID): request.Iteration}
	decision := agentassembly.Route(manifest, routeReq, state)
	if !decision.Allowed {
		logger.Info("handoff denied", "link", request.LinkID, "code", decision.Code)
		writeJSONValue(w, http.StatusOK, agentHandoffResponse{
			Proceed:            false,
			RecommendedContext: agentassembly.ContextTaskOnly,
			Code:               decision.Code,
			Reason:             decision.Reason,
		})

		return
	}

	link, _ := agentHandoffLink(request.Graph, decision.LinkID)
	if decision.LinkType == agentassembly.LinkRetry {
		if advice, ok := h.retryAdvice(r.Context(), binding, link, decision.Iteration, request.Summary); ok {
			writeJSONValue(w, http.StatusOK, agentHandoffResponse{
				Proceed:            advice.Proceed,
				Probability:        advice.ProceedProbability,
				RecommendedContext: advice.RecommendedContext,
				Model:              advice.Model,
			})

			return
		}
	}

	logger.Info("handoff uses saved decision", "link", link.ID)
	writeJSONValue(w, http.StatusOK, agentHandoffSavedResponse(link))
}

// retryAdvice asks Jev for the runtime decision of a retry link. It reports false when Jev is unavailable.
func (h *jevAgentHandler) retryAdvice(ctx context.Context, binding *opendepotv1alpha1.GroupBinding, link agentassembly.Link, iteration int, summary string) (*jev.RetryAdvice, bool) {
	cs, err := browseSAClient()
	if err != nil {
		return nil, false
	}

	token, err := resolveJevToken(ctx, cs, binding, h.defaultSecretName)
	if err != nil {
		return nil, false
	}

	advice, err := h.jev.AdviseRetry(ctx, token, jev.RetryInput{Until: link.Until, Iteration: iteration, Summary: summary})
	if err != nil {
		logger.Info("jev: retry advice unavailable; using saved decision", "link", link.ID)

		return nil, false
	}

	logger.Info("jev: retry advice", "model", advice.Model, "link", link.ID)

	return advice, true
}

// agentHandoffSavedResponse returns the saved decision of a link. The policy already allowed the handoff, so Proceed is
// true. Probability is the saved confidence.
func agentHandoffSavedResponse(link agentassembly.Link) agentHandoffResponse {
	response := agentHandoffResponse{
		Proceed:            true,
		RecommendedContext: link.Context,
		Fallback:           true,
	}
	if response.RecommendedContext == "" {
		response.RecommendedContext = agentassembly.ContextTaskOnly
	}

	if link.Decision != nil {
		response.Probability = link.Decision.Confidence
		response.Model = link.Decision.Model
	}

	return response
}

// agentHandoffLink returns the link with the given ID.
func agentHandoffLink(graph agentassembly.Document, linkID string) (agentassembly.Link, bool) {
	for _, link := range graph.Links {
		if link.ID == linkID {
			return link, true
		}
	}

	return agentassembly.Link{}, false
}
