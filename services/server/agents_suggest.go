package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/tonedefdev/opendepot/pkg/jev"
)

// agentSuggestMaxBodyBytes bounds the suggest request body. A task of MaxTaskBytes can grow to several times its size
// once it is JSON-escaped, so the limit is larger than the task limit.
const agentSuggestMaxBodyBytes = 16 << 10

// agentSuggestAnyKind is the kind that ranks every catalog kind.
const agentSuggestAnyKind = "any"

type agentSuggestRequest struct {
	Task string `json:"task"`
	Kind string `json:"kind"`
}

type agentSuggestion struct {
	AgentCatalogItem
	Fits   float64 `json:"fits"`
	Reason string  `json:"reason"`
}

type agentSuggestResponse struct {
	Model            string            `json:"model"`
	NamedProbability float64           `json:"namedProbability"`
	Suggestions      []agentSuggestion `json:"suggestions"`
}

type agentAPIError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// HandleSuggest ranks the available Skills, Agents, and MCP servers that the caller can see against a task. Blocked,
// rejected, and unassessed items are never sent to Jev or returned. The task text is never logged.
func (h *jevAgentHandler) HandleSuggest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	r.Body = http.MaxBytesReader(w, r.Body, agentSuggestMaxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request agentSuggestRequest
	if err := decoder.Decode(&request); err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			writeAgentAPIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "suggest request is too large")

			return
		}

		writeAgentAPIError(w, http.StatusBadRequest, "invalid_request", "suggest request is invalid")

		return
	}

	if err := ensureJSONEOF(decoder); err != nil {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_request", "suggest request contains trailing data")

		return
	}

	task := strings.TrimSpace(request.Task)
	if task == "" {
		writeAgentAPIError(w, http.StatusBadRequest, "task_required", "task is required")

		return
	}

	if len(task) > jev.MaxTaskBytes {
		writeAgentAPIError(w, http.StatusBadRequest, "task_too_large", "task exceeds the 2048 byte limit")

		return
	}

	if !agentSuggestKindAllowed(request.Kind) {
		writeAgentAPIError(w, http.StatusBadRequest, "invalid_kind", "kind must be one of skill, agent, mcpserver, or any")

		return
	}

	binding, allAccess, ok := browseAuthCheck(w, r)
	if !ok {
		return
	}

	clientset, err := browseSAClient()
	if err != nil {
		logger.Error("suggest: failed to create service account client", "error", err)
		writeAgentAPIError(w, http.StatusInternalServerError, "internal_error", "internal server error")

		return
	}

	items, err := buildAgentCatalogItems(clientset, r, "", binding, allAccess)
	if err != nil {
		logger.Error("suggest: failed to build agent catalog", "error", err)
		writeAgentAPIError(w, http.StatusInternalServerError, "catalog_unavailable", "agent catalog could not be read")

		return
	}

	pool := agentSuggestPool(items, request.Kind)
	response := agentSuggestResponse{Model: jev.Model, Suggestions: []agentSuggestion{}}
	if len(pool) == 0 {
		writeJSONValue(w, http.StatusOK, response)

		return
	}

	token, err := resolveJevToken(r.Context(), clientset, binding, h.defaultSecretName)
	if err != nil {
		writeAgentAPIError(w, http.StatusServiceUnavailable, ErrJevUnavailable.Error(), "Jev is not configured for this caller")

		return
	}

	candidates := make([]jev.Candidate, len(pool))
	for index, item := range pool {
		candidates[index] = jev.Candidate{Kind: item.Kind, Name: item.Name, Description: item.Description}
	}

	result, err := h.jev.Suggest(r.Context(), token, task, candidates, jev.DefaultShortlist)
	if err != nil {
		logger.Info("suggest: jev ranking failed", "model", jev.Model)
		writeAgentAPIError(w, http.StatusServiceUnavailable, ErrJevUnavailable.Error(), "Jev could not rank the catalog")

		return
	}

	response.Model = result.Model
	if response.Model == "" {
		response.Model = jev.Model
	}
	response.NamedProbability = result.NamedProbability

	ids := make([]string, 0, len(result.Suggestions))
	for _, suggestion := range result.Suggestions {
		if suggestion.Index < 0 || suggestion.Index >= len(pool) {
			continue
		}

		item := pool[suggestion.Index]
		response.Suggestions = append(response.Suggestions, agentSuggestion{
			AgentCatalogItem: item,
			Fits:             suggestion.Fits,
			Reason:           suggestion.Reason,
		})
		ids = append(ids, item.Kind+"/"+item.Namespace+"/"+item.Name)
	}

	logger.Info("suggest: ranked catalog items", "model", response.Model, "items", strings.Join(ids, ","))
	writeJSONValue(w, http.StatusOK, response)
}

// agentSuggestKindAllowed reports whether kind is a catalog kind or any.
func agentSuggestKindAllowed(kind string) bool {
	switch kind {
	case agentCatalogKindSkill, agentCatalogKindAgent, agentCatalogKindMCPServer, agentSuggestAnyKind:
		return true
	}

	return false
}

// agentSuggestPool returns the available items of the kind that Jev may rank, in catalog order. It holds at most
// jev.MaxCandidates items.
func agentSuggestPool(items []AgentCatalogItem, kind string) []AgentCatalogItem {
	pool := make([]AgentCatalogItem, 0, min(len(items), jev.MaxCandidates))
	for _, item := range items {
		if len(pool) == jev.MaxCandidates {
			break
		}

		if item.Status != AgentAvailabilityAvailable {
			continue
		}

		if kind != agentSuggestAnyKind && item.Kind != kind {
			continue
		}

		pool = append(pool, item)
	}

	return pool
}

// writeAgentAPIError writes the JSON error shape of the agent endpoints.
func writeAgentAPIError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSONValue(w, status, agentAPIError{Error: code, Message: message})
}
