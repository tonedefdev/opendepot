package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/hclschema"
	"github.com/tonedefdev/opendepot/pkg/schematic"
	k8sApiErrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	schematicAPIPath           = "/apis/opendepot.defdev.io/v1alpha1"
	schematicAPIVersion        = "opendepot.defdev.io/v1alpha1"
	schematicKind              = "Schematic"
	schematicBuiltinLabel      = "opendepot.defdev.io/builtin"
	schematicBuiltinSource     = "Builtin"
	schematicOriginCanvas      = "Canvas"
	schematicOriginImport      = "Import"
	schematicOriginDuplicate   = "Duplicate"
	schematicWriteDeniedCode   = "schematic_write_denied"
	schematicBuiltinReadonly   = "builtin_readonly"
	schematicReasonDisabled    = "disabled"
	schematicReasonAnonymous   = "anonymous"
	schematicReasonBinding     = "binding_readonly"
	schematicReasonNamespace   = "namespace_not_allowed"
	schematicWildcardNamespace = "*"
	schematicStateHidden       = "Hidden"
	maxSchematicBodyBytes      = 512 << 10
)

// schematicManagementEnabled is the cluster-wide off switch for Schematic writes. --schematic-management-enabled sets it at startup.
var schematicManagementEnabled = func() *bool {
	enabled := true

	return &enabled
}()

// schematicNamespacePattern matches a Kubernetes DNS label, the only form a namespace name can take.
var schematicNamespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// schematicReferencePlurals maps the lowercase reference kind to its Kubernetes resource name.
var schematicReferencePlurals = map[string]string{
	"module":    "modules",
	"provider":  "providers",
	"skill":     "skills",
	"agent":     "agents",
	"mcpserver": "mcpservers",
}

// schematicCaller is the verified identity of a write request. An anonymous caller has no binding.
type schematicCaller struct {
	anonymous bool
	binding   *opendepotv1alpha1.GroupBinding
}

type schematicListResponse struct {
	Items []opendepotv1alpha1.Schematic `json:"items"`
}

type schematicPermissionsResponse struct {
	CanWrite           bool     `json:"canWrite"`
	WritableNamespaces []string `json:"writableNamespaces"`
	Reason             string   `json:"reason"`
}

type schematicImportRequest struct {
	Bundle         json.RawMessage   `json:"bundle"`
	NamespaceRemap map[string]string `json:"namespaceRemap,omitempty"`
}

type schematicDuplicateRequest struct {
	TargetNamespace string `json:"targetNamespace"`
	Name            string `json:"name,omitempty"`
}

type schematicErrorResponse struct {
	Code        string                                  `json:"code"`
	Reason      string                                  `json:"reason,omitempty"`
	Message     string                                  `json:"message,omitempty"`
	Diagnostics []opendepotv1alpha1.SchematicDiagnostic `json:"diagnostics,omitempty"`
	Candidates  *schematicRemapCandidates               `json:"candidates,omitempty"`
}

type schematicRemapCandidates struct {
	Namespaces []string                               `json:"namespaces"`
	References []opendepotv1alpha1.SchematicReference `json:"references"`
}

type schematicLabeledObject struct {
	Metadata struct {
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
}

// schematicVisibility resolves what a caller can see. It caches namespace labels for one request.
type schematicVisibility struct {
	cs         *kubernetes.Clientset
	r          *http.Request
	binding    *opendepotv1alpha1.GroupBinding
	allAccess  bool
	namespaces map[string]map[string]string
}

func newSchematicVisibility(
	cs *kubernetes.Clientset, r *http.Request, binding *opendepotv1alpha1.GroupBinding, allAccess bool,
) *schematicVisibility {
	return &schematicVisibility{
		cs:         cs,
		r:          r,
		binding:    binding,
		allAccess:  allAccess,
		namespaces: make(map[string]map[string]string),
	}
}

func (v *schematicVisibility) namespaceLabels(namespace string) (map[string]string, error) {
	if labels, ok := v.namespaces[namespace]; ok {
		return labels, nil
	}

	labels, err := browseGetNamespaceLabels(v.cs, v.r, namespace)
	if err != nil {
		return nil, err
	}

	v.namespaces[namespace] = labels

	return labels, nil
}

// schematicVisible reports whether the caller can see the Schematic.
func (v *schematicVisibility) schematicVisible(sch *opendepotv1alpha1.Schematic) (bool, error) {
	labels, err := v.namespaceLabels(sch.Namespace)
	if err != nil {
		return false, err
	}

	pub := isPublicNamespace(labels) && isPublicResource(sch.Labels)

	return isBrowseVisible(pub, false, v.allAccess, v.binding, "schematic", sch.Name), nil
}

// referenceVisible reports whether the caller can see the resource a reference points to. Any lookup failure is
// treated as not visible so that a reference never leaks a name the caller cannot see.
func (v *schematicVisibility) referenceVisible(ref opendepotv1alpha1.SchematicReference) bool {
	kind := strings.ToLower(ref.Kind)
	plural, ok := schematicReferencePlurals[kind]
	if !ok {
		return false
	}

	var resource schematicLabeledObject
	raw, err := v.cs.RESTClient().
		Get().
		AbsPath(schematicAPIPath).
		Namespace(ref.Namespace).
		Resource(plural).
		Name(ref.Name).
		DoRaw(v.r.Context())

	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &resource); err != nil {
			return false
		}
	case k8sApiErrors.IsNotFound(err):
	default:
		logger.Warn("schematic: reference lookup failed", "kind", ref.Kind, "namespace", ref.Namespace, "name", ref.Name, "error", err)

		return false
	}

	labels, err := v.namespaceLabels(ref.Namespace)
	if err != nil {
		return false
	}

	pub := isPublicNamespace(labels) && isPublicResource(resource.Metadata.Labels)

	return isBrowseVisible(pub, false, v.allAccess, v.binding, kind, ref.Name)
}

// maskReferences returns the references with state Hidden for each reference the caller cannot see. A hidden
// reference keeps only its kind, so no name or namespace leaks.
func (v *schematicVisibility) maskReferences(refs []opendepotv1alpha1.SchematicReference) []opendepotv1alpha1.SchematicReference {
	if len(refs) == 0 {
		return refs
	}

	masked := make([]opendepotv1alpha1.SchematicReference, 0, len(refs))
	for _, ref := range refs {
		if !v.referenceVisible(ref) {
			masked = append(masked, opendepotv1alpha1.SchematicReference{Kind: ref.Kind, State: schematicStateHidden})

			continue
		}

		masked = append(masked, ref)
	}

	return masked
}

// loadVisible returns the Schematic when the caller can see it. A missing and a hidden Schematic both return 404.
func (v *schematicVisibility) loadVisible(w http.ResponseWriter, r *http.Request, namespace, name string) (*opendepotv1alpha1.Schematic, bool) {
	sch, err := getSchematic(r.Context(), v.cs, namespace, name)
	if err != nil {
		writeSchematicKubeError(w, err)

		return nil, false
	}

	visible, err := v.schematicVisible(sch)
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to resolve the namespace")

		return nil, false
	}

	if !visible {
		writeSchematicError(w, http.StatusNotFound, "not_found", "")

		return nil, false
	}

	return sch, true
}

// validationInputs returns the module contracts and scan flags that validation and export need. Module contracts are
// resolved with the caller's visibility and fail closed.
func (v *schematicVisibility) validationInputs(
	assemblyKind string, document json.RawMessage,
) (map[string]hclschema.Contract, map[string]bool, *assemblyResolutionFailure) {
	switch assemblyKind {
	case schematic.AssemblyKindTofu:
		var doc schematic.TofuDocument
		if err := json.Unmarshal(document, &doc); err != nil {
			return nil, nil, assemblyFailure(http.StatusUnprocessableEntity, "invalid_document", "the document is malformed", "document", "")
		}

		contracts := make(map[string]hclschema.Contract, len(doc.Modules))
		for index, module := range doc.Modules {
			if _, placeholder := doc.Placeholders[module.NodeID]; placeholder {
				continue
			}

			contract, failure := resolveAssemblyModule(v.cs, v.r, v.binding, v.allAccess, module, fmt.Sprintf("modules[%d]", index))
			if failure != nil {
				return nil, nil, failure
			}

			contracts[module.NodeID] = *contract
		}

		return contracts, nil, nil
	case schematic.AssemblyKindAgent:
		items, err := buildAgentCatalogItems(v.cs, v.r, "", v.binding, v.allAccess)
		if err != nil {
			return nil, nil, assemblyFailure(http.StatusInternalServerError, "internal_error", "failed to list the catalog", "", "")
		}

		resolved := make(map[string]AgentCatalogItem, len(items))
		for _, item := range items {
			resolved[agentassembly.RefKey(item.Namespace, item.Name)] = item
		}

		return nil, agentAssemblyScanFlags(resolved), nil
	}

	return nil, nil, nil
}

// schematicWriteBlockReason returns the reason no Schematic write is allowed for the caller, or an empty string.
// An unset schematicManagement on a binding means true.
func schematicWriteBlockReason(caller schematicCaller) string {
	if !*schematicManagementEnabled {
		return schematicReasonDisabled
	}

	if caller.anonymous {
		return schematicReasonAnonymous
	}

	if caller.binding != nil && caller.binding.Spec.SchematicManagement != nil && !*caller.binding.Spec.SchematicManagement {
		return schematicReasonBinding
	}

	return ""
}

// schematicNamespaceAllowed reports whether the binding allows writes in namespace. The binding's own namespace is
// always allowed, and "*" in SchematicNamespaces allows every namespace.
func schematicNamespaceAllowed(binding *opendepotv1alpha1.GroupBinding, namespace string) bool {
	if namespace == binding.Namespace {
		return true
	}

	for _, allowed := range binding.Spec.SchematicNamespaces {
		if allowed == schematicWildcardNamespace || allowed == namespace {
			return true
		}
	}

	return false
}

// schematicWriteDenial applies the Schematic write rule to a write into namespace. It returns an empty string when the
// write is allowed.
func schematicWriteDenial(caller schematicCaller, namespace string) string {
	if reason := schematicWriteBlockReason(caller); reason != "" {
		return reason
	}

	if caller.binding == nil || !schematicNamespaceAllowed(caller.binding, namespace) {
		return schematicReasonNamespace
	}

	return ""
}

// resolveSchematicCaller verifies the bearer token of a write request itself. Anonymous-auth mode never grants a
// write, so the browse read path is not reused here.
func resolveSchematicCaller(r *http.Request) schematicCaller {
	anonymous := schematicCaller{anonymous: true}
	if oidcVerifier == nil {
		return anonymous
	}

	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return anonymous
	}

	rawToken := strings.TrimPrefix(header, "Bearer ")
	idToken, err := oidcVerifier.Verify(r.Context(), rawToken)
	if err != nil && oidcUIVerifier != nil {
		idToken, err = oidcUIVerifier.Verify(r.Context(), rawToken)
	}

	if err != nil {
		if binding, verified := browseAuthClientCredentials(r.Context(), rawToken); verified {
			return schematicCaller{binding: binding}
		}

		return anonymous
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return anonymous
	}

	groups, err := extractGroupsClaim(claims, *opendepotOIDCGroupsClaim)
	if err != nil || len(groups) == 0 {
		return schematicCaller{}
	}

	cs, err := browseSAClient()
	if err != nil {
		return schematicCaller{}
	}

	binding, err := findGroupBinding(r.Context(), cs, groups)
	if err != nil {
		return schematicCaller{}
	}

	return schematicCaller{binding: binding}
}

// authorizeSchematicWrite applies the write rule to namespace and writes the denial when the write is not allowed.
func authorizeSchematicWrite(w http.ResponseWriter, r *http.Request, namespace string) (schematicCaller, bool) {
	caller := resolveSchematicCaller(r)
	if reason := schematicWriteDenial(caller, namespace); reason != "" {
		writeJSONValue(w, http.StatusForbidden, schematicErrorResponse{Code: schematicWriteDeniedCode, Reason: reason})

		return caller, false
	}

	return caller, true
}

// newSchematicReadContext resolves the caller for a read and returns its visibility.
func newSchematicReadContext(w http.ResponseWriter, r *http.Request) (*schematicVisibility, bool) {
	binding, allAccess, ok := browseAuthCheck(w, r)
	if !ok {
		return nil, false
	}

	cs, err := browseSAClient()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)

		return nil, false
	}

	return newSchematicVisibility(cs, r, binding, allAccess), true
}

// isBuiltinSchematic reports whether the Schematic is built in and therefore read-only.
func isBuiltinSchematic(sch *opendepotv1alpha1.Schematic) bool {
	if sch.Labels[schematicBuiltinLabel] == "true" {
		return true
	}

	return sch.Spec.Origin != nil && sch.Spec.Origin.Source == schematicBuiltinSource
}

func getSchematic(ctx context.Context, cs *kubernetes.Clientset, namespace, name string) (*opendepotv1alpha1.Schematic, error) {
	raw, err := cs.RESTClient().
		Get().
		AbsPath(schematicAPIPath).
		Namespace(namespace).
		Resource("schematics").
		Name(name).
		DoRaw(ctx)
	if err != nil {
		return nil, err
	}

	var sch opendepotv1alpha1.Schematic
	if err := json.Unmarshal(raw, &sch); err != nil {
		return nil, fmt.Errorf("failed to decode schematic: %w", err)
	}

	return &sch, nil
}

func schematicNamespaceExists(ctx context.Context, cs *kubernetes.Clientset, namespace string) (bool, error) {
	_, err := cs.RESTClient().
		Get().
		AbsPath("/api/v1/namespaces/" + namespace).
		DoRaw(ctx)
	if k8sApiErrors.IsNotFound(err) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, nil
}

// schematicWritableNamespaces returns the namespaces the binding allows the caller to write Schematics in.
func schematicWritableNamespaces(r *http.Request, cs *kubernetes.Clientset, binding *opendepotv1alpha1.GroupBinding) ([]string, error) {
	allowed := map[string]bool{binding.Namespace: true}
	for _, ns := range binding.Spec.SchematicNamespaces {
		if ns != schematicWildcardNamespace {
			allowed[ns] = true

			continue
		}

		raw, err := cs.RESTClient().Get().AbsPath("/api/v1/namespaces").DoRaw(r.Context())
		if err != nil {
			return nil, fmt.Errorf("failed to list namespaces: %w", err)
		}

		var list k8sNamespaceList
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("failed to unmarshal namespace list: %w", err)
		}

		allowed = make(map[string]bool, len(list.Items)+1)
		for _, item := range list.Items {
			allowed[item.Metadata.Name] = true
		}

		allowed[binding.Namespace] = true

		break
	}

	namespaces := make([]string, 0, len(allowed))
	for ns := range allowed {
		namespaces = append(namespaces, ns)
	}

	sort.Strings(namespaces)

	return namespaces, nil
}

func writeSchematicError(w http.ResponseWriter, status int, code, message string) {
	writeJSONValue(w, status, schematicErrorResponse{Code: code, Message: message})
}

func writeSchematicBuiltinReadonly(w http.ResponseWriter) {
	writeJSONValue(w, http.StatusForbidden, schematicErrorResponse{Code: schematicBuiltinReadonly})
}

func writeSchematicKubeError(w http.ResponseWriter, err error) {
	switch {
	case k8sApiErrors.IsNotFound(err):
		writeSchematicError(w, http.StatusNotFound, "not_found", "")
	case k8sApiErrors.IsConflict(err), k8sApiErrors.IsAlreadyExists(err):
		writeSchematicError(w, http.StatusConflict, "conflict", "the Schematic was modified")
	case k8sApiErrors.IsInvalid(err):
		writeSchematicError(w, http.StatusUnprocessableEntity, "invalid_schematic", "the Schematic is invalid")
	default:
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to process the Schematic")
	}
}

// writeSchematicPackageError maps an error from pkg/schematic to a 422 response that keeps its code and diagnostics.
func writeSchematicPackageError(w http.ResponseWriter, err error) {
	code := schematic.CodeOf(err)
	if code == "" {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to process the Schematic")

		return
	}

	writeJSONValue(w, http.StatusUnprocessableEntity, schematicErrorResponse{
		Code:        code,
		Message:     err.Error(),
		Diagnostics: schematic.DiagnosticsOf(err),
	})
}

// writeSchematicBundleError maps an error from an untrusted bundle to a 422 response. An uncoded error is a malformed
// bundle, not a server fault.
func writeSchematicBundleError(w http.ResponseWriter, err error) {
	if schematic.CodeOf(err) != "" {
		writeSchematicPackageError(w, err)

		return
	}

	writeJSONValue(w, http.StatusUnprocessableEntity, schematicErrorResponse{
		Code:    schematic.CodeInvalidBundle,
		Message: "the bundle is malformed",
	})
}

// readSchematicBody reads a request body up to the bundle limit and writes the error response when it cannot.
func readSchematicBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSchematicBodyBytes+1))
	if err != nil {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "failed to read request body")

		return nil, false
	}

	if len(body) > maxSchematicBodyBytes {
		writeSchematicError(w, http.StatusRequestEntityTooLarge, "request_too_large", fmt.Sprintf("request body exceeds %d bytes", maxSchematicBodyBytes))

		return nil, false
	}

	return body, true
}

// decodeSchematicJSON decodes body strictly. Unknown fields and trailing data are rejected.
func decodeSchematicJSON(body []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		return err
	}

	return ensureJSONEOF(decoder)
}

// prepareSchematic sets the type metadata, checks the origin and validates the document. It writes the error response
// and returns false when the Schematic cannot be written.
func prepareSchematic(w http.ResponseWriter, v *schematicVisibility, sch *opendepotv1alpha1.Schematic) bool {
	sch.APIVersion = schematicAPIVersion
	sch.Kind = schematicKind
	sch.Status = opendepotv1alpha1.SchematicStatus{}

	if _, labeled := sch.Labels[schematicBuiltinLabel]; labeled {
		writeSchematicError(w, http.StatusBadRequest, "invalid_origin", "built-in Schematics cannot be written")

		return false
	}

	if sch.Spec.Origin == nil {
		sch.Spec.Origin = &opendepotv1alpha1.SchematicOrigin{}
	}

	if sch.Spec.Origin.Source == schematicBuiltinSource {
		writeSchematicError(w, http.StatusBadRequest, "invalid_origin", "built-in Schematics cannot be written")

		return false
	}

	if sch.Spec.Origin.Source == "" {
		sch.Spec.Origin.Source = schematicOriginCanvas
	}

	contracts, flagged, failure := v.validationInputs(sch.Spec.AssemblyKind, sch.Spec.Document.Raw)
	if failure != nil {
		writeSchematicError(w, failure.status, failure.diagnostic.Code, failure.diagnostic.Message)

		return false
	}

	diagnostics, err := schematic.ValidateDocument(sch.Spec.AssemblyKind, sch.Spec.Tutorial, sch.Spec.Document.Raw, schematic.ValidateOptions{
		ModuleContracts:   contracts,
		FlaggedMCPServers: flagged,
	})
	if err != nil {
		writeSchematicPackageError(w, err)

		return false
	}

	if schematic.HasErrors(diagnostics) {
		writeJSONValue(w, http.StatusUnprocessableEntity, schematicErrorResponse{
			Code:        "invalid_document",
			Diagnostics: diagnostics,
		})

		return false
	}

	return true
}

// createSchematic validates sch and creates it in its namespace.
func createSchematic(
	w http.ResponseWriter, r *http.Request, cs *kubernetes.Clientset, binding *opendepotv1alpha1.GroupBinding, sch *opendepotv1alpha1.Schematic,
) {
	v := newSchematicVisibility(cs, r, binding, false)
	if !prepareSchematic(w, v, sch) {
		return
	}

	sch.ResourceVersion = ""

	raw, err := json.Marshal(sch)
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to encode the Schematic")

		return
	}

	created, err := cs.RESTClient().
		Post().
		AbsPath(schematicAPIPath).
		Namespace(sch.Namespace).
		Resource("schematics").
		Body(raw).
		DoRaw(r.Context())
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	writeJSON(w, http.StatusCreated, created)
}

// HandleSchematicList lists the Schematics the caller can see. The kind, tag, and namespace query parameters filter the list.
func HandleSchematicList(w http.ResponseWriter, r *http.Request) {
	v, ok := newSchematicReadContext(w, r)
	if !ok {
		return
	}

	query := r.URL.Query()
	kind := query.Get("kind")
	tag := query.Get("tag")
	namespace := query.Get("namespace")

	req := v.cs.RESTClient().Get().AbsPath(schematicAPIPath)
	if namespace != "" {
		req = req.Namespace(namespace)
	}

	raw, err := req.Resource("schematics").DoRaw(r.Context())
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	var list opendepotv1alpha1.SchematicList
	if err := json.Unmarshal(raw, &list); err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to decode the Schematic list")

		return
	}

	response := schematicListResponse{Items: make([]opendepotv1alpha1.Schematic, 0, len(list.Items))}
	for i := range list.Items {
		item := &list.Items[i]
		if kind != "" && item.Spec.AssemblyKind != kind {
			continue
		}

		if tag != "" && !containsSchematicTag(item.Spec.Tags, tag) {
			continue
		}

		visible, err := v.schematicVisible(item)
		if err != nil {
			logger.Warn("schematic: omitting item with unresolvable namespace", "namespace", item.Namespace, "name", item.Name, "error", err)

			continue
		}

		if !visible {
			continue
		}

		item.Status.References = v.maskReferences(item.Status.References)
		response.Items = append(response.Items, *item)
	}

	writeJSONValue(w, http.StatusOK, response)
}

func containsSchematicTag(tags []string, tag string) bool {
	for _, candidate := range tags {
		if candidate == tag {
			return true
		}
	}

	return false
}

// HandleSchematicPermissions reports whether the caller can write Schematics and in which namespaces.
func HandleSchematicPermissions(w http.ResponseWriter, r *http.Request) {
	caller := resolveSchematicCaller(r)
	response := schematicPermissionsResponse{WritableNamespaces: []string{}}

	reason := schematicWriteBlockReason(caller)
	if reason == "" && caller.binding == nil {
		reason = schematicReasonNamespace
	}

	if reason == "" {
		cs, err := browseSAClient()
		if err != nil {
			writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

			return
		}

		namespaces, err := schematicWritableNamespaces(r, cs, caller.binding)
		if err != nil {
			writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to list the writable namespaces")

			return
		}

		response.WritableNamespaces = namespaces
	}

	response.CanWrite = reason == ""
	response.Reason = reason

	writeJSONValue(w, http.StatusOK, response)
}

// HandleSchematicDetail returns one Schematic the caller can see.
func HandleSchematicDetail(w http.ResponseWriter, r *http.Request) {
	v, ok := newSchematicReadContext(w, r)
	if !ok {
		return
	}

	sch, ok := v.loadVisible(w, r, r.PathValue("namespace"), r.PathValue("name"))
	if !ok {
		return
	}

	sch.Status.References = v.maskReferences(sch.Status.References)

	writeJSONValue(w, http.StatusOK, sch)
}

// HandleSchematicExport returns a portable SchematicBundle for one Schematic the caller can see.
func HandleSchematicExport(w http.ResponseWriter, r *http.Request) {
	v, ok := newSchematicReadContext(w, r)
	if !ok {
		return
	}

	sch, ok := v.loadVisible(w, r, r.PathValue("namespace"), r.PathValue("name"))
	if !ok {
		return
	}

	contracts, flagged, failure := v.validationInputs(sch.Spec.AssemblyKind, sch.Spec.Document.Raw)
	if failure != nil {
		writeSchematicError(w, failure.status, failure.diagnostic.Code, failure.diagnostic.Message)

		return
	}

	bundle, err := schematic.ExportBundle(schematic.ExportInput{
		Name:         sch.Name,
		DisplayName:  sch.Spec.DisplayName,
		Description:  sch.Spec.Description,
		Tags:         sch.Spec.Tags,
		AssemblyKind: sch.Spec.AssemblyKind,
		Tutorial:     sch.Spec.Tutorial,
		Document:     sch.Spec.Document.Raw,
		ExportedFrom: schematic.ExportedFrom{
			Host:       r.Host,
			Namespace:  sch.Namespace,
			Name:       sch.Name,
			Generation: sch.Generation,
		},
		ExportedAt:        time.Now().UTC(),
		ModuleContracts:   contracts,
		FlaggedMCPServers: flagged,
	})
	if err != nil {
		writeSchematicPackageError(w, err)

		return
	}

	w.Header().Set("Content-Type", schematic.MediaType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.schematic.json"`, sch.Name))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(bundle)
}

// HandleSchematicCreate creates a Schematic in the namespace from the path.
func HandleSchematicCreate(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	caller, ok := authorizeSchematicWrite(w, r, namespace)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

		return
	}

	body, ok := readSchematicBody(w, r)
	if !ok {
		return
	}

	var sch opendepotv1alpha1.Schematic
	if err := decodeSchematicJSON(body, &sch); err != nil {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "request body is malformed")

		return
	}

	if sch.Namespace != "" && sch.Namespace != namespace {
		writeSchematicError(w, http.StatusBadRequest, "namespace_mismatch", "metadata.namespace must match the path")

		return
	}

	sch.Namespace = namespace

	createSchematic(w, r, cs, caller.binding, &sch)
}

// HandleSchematicUpdate replaces a Schematic. metadata.resourceVersion must name the current version, so a stale
// write returns 409. Built-in Schematics are read-only.
func HandleSchematicUpdate(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	name := r.PathValue("name")
	caller, ok := authorizeSchematicWrite(w, r, namespace)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

		return
	}

	existing, err := getSchematic(r.Context(), cs, namespace, name)
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	if isBuiltinSchematic(existing) {
		writeSchematicBuiltinReadonly(w)

		return
	}

	body, ok := readSchematicBody(w, r)
	if !ok {
		return
	}

	var sch opendepotv1alpha1.Schematic
	if err := decodeSchematicJSON(body, &sch); err != nil {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "request body is malformed")

		return
	}

	if sch.Name != "" && sch.Name != name {
		writeSchematicError(w, http.StatusBadRequest, "name_mismatch", "metadata.name must match the path")

		return
	}

	if sch.Namespace != "" && sch.Namespace != namespace {
		writeSchematicError(w, http.StatusBadRequest, "namespace_mismatch", "metadata.namespace must match the path")

		return
	}

	if sch.ResourceVersion == "" {
		writeSchematicError(w, http.StatusBadRequest, "resource_version_required", "metadata.resourceVersion is required")

		return
	}

	if sch.ResourceVersion != existing.ResourceVersion {
		writeSchematicError(w, http.StatusConflict, "conflict", "the Schematic was modified")

		return
	}

	if sch.Spec.Origin == nil {
		sch.Spec.Origin = existing.Spec.Origin
	}

	sch.Name = name
	sch.Namespace = namespace

	v := newSchematicVisibility(cs, r, caller.binding, false)
	if !prepareSchematic(w, v, &sch) {
		return
	}

	raw, err := json.Marshal(sch)
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to encode the Schematic")

		return
	}

	updated, err := cs.RESTClient().
		Put().
		AbsPath(schematicAPIPath).
		Namespace(namespace).
		Resource("schematics").
		Name(name).
		Body(raw).
		DoRaw(r.Context())
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	writeJSON(w, http.StatusOK, updated)
}

// HandleSchematicDelete deletes a Schematic. Built-in Schematics are read-only.
func HandleSchematicDelete(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	name := r.PathValue("name")
	if _, ok := authorizeSchematicWrite(w, r, namespace); !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

		return
	}

	existing, err := getSchematic(r.Context(), cs, namespace, name)
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	if isBuiltinSchematic(existing) {
		writeSchematicBuiltinReadonly(w)

		return
	}

	_, err = cs.RESTClient().
		Delete().
		AbsPath(schematicAPIPath).
		Namespace(namespace).
		Resource("schematics").
		Name(name).
		DoRaw(r.Context())
	if err != nil {
		writeSchematicKubeError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleSchematicImport creates a Schematic from an untrusted bundle. A namespace that does not exist must be remapped
// first. Without a remap, the response lists the remap candidates and nothing is created.
func HandleSchematicImport(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	caller, ok := authorizeSchematicWrite(w, r, namespace)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

		return
	}

	body, ok := readSchematicBody(w, r)
	if !ok {
		return
	}

	var request schematicImportRequest
	if err := decodeSchematicJSON(body, &request); err != nil {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "request body is malformed")

		return
	}

	if len(request.Bundle) == 0 {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "bundle is required")

		return
	}

	bundle, err := schematic.ParseAndValidateBundle(request.Bundle, schematic.ImportOptions{})
	if err != nil {
		writeSchematicBundleError(w, err)

		return
	}

	importedDigest := bundle.Digest

	if !checkSchematicRemap(w, r, cs, bundle, request.NamespaceRemap) {
		return
	}

	if len(request.NamespaceRemap) > 0 {
		if err := bundle.Remap(request.NamespaceRemap); err != nil {
			writeSchematicBundleError(w, err)

			return
		}
	}

	sch := opendepotv1alpha1.Schematic{
		ObjectMeta: metav1.ObjectMeta{
			Name:      bundle.Metadata.Name,
			Namespace: namespace,
		},
		Spec: opendepotv1alpha1.SchematicSpec{
			AssemblyKind:  bundle.AssemblyKind,
			SchemaVersion: bundle.SchemaVersion,
			DisplayName:   bundle.Metadata.DisplayName,
			Description:   bundle.Metadata.Description,
			Tags:          bundle.Metadata.Tags,
			Tutorial:      bundle.Tutorial,
			Origin: &opendepotv1alpha1.SchematicOrigin{
				Source:         schematicOriginImport,
				ImportedDigest: importedDigest,
				ImportedAt:     &metav1.Time{Time: time.Now().UTC()},
			},
		},
	}

	if err := json.Unmarshal(bundle.Document, &sch.Spec.Document); err != nil {
		writeSchematicError(w, http.StatusUnprocessableEntity, "invalid_document", "bundle document is malformed")

		return
	}

	createSchematic(w, r, cs, caller.binding, &sch)
}

// checkSchematicRemap confirms every namespace the bundle uses exists or is remapped to one that exists. It writes the
// remap candidates and returns false when a namespace is missing.
func checkSchematicRemap(
	w http.ResponseWriter, r *http.Request, cs *kubernetes.Clientset, bundle *schematic.Bundle, remap map[string]string,
) bool {
	namespaces, err := schematic.Namespaces(bundle.AssemblyKind, bundle.Document)
	if err != nil {
		writeSchematicBundleError(w, err)

		return false
	}

	for _, target := range remap {
		if !schematicNamespacePattern.MatchString(target) {
			writeSchematicError(w, http.StatusUnprocessableEntity, "invalid_namespace", "a remap target is not a valid namespace name")

			return false
		}
	}

	missing := make(map[string]bool)
	missingNamespaces := make([]string, 0)
	for _, ns := range namespaces {
		if _, mapped := remap[ns]; mapped {
			continue
		}

		exists, err := schematicNamespaceExists(r.Context(), cs, ns)
		if err != nil {
			writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to resolve the namespace")

			return false
		}

		if !exists {
			missing[ns] = true
			missingNamespaces = append(missingNamespaces, ns)
		}
	}

	for _, target := range remap {
		exists, err := schematicNamespaceExists(r.Context(), cs, target)
		if err != nil {
			writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to resolve the namespace")

			return false
		}

		if !exists {
			writeSchematicError(w, http.StatusUnprocessableEntity, "remap_target_missing", "a remap target namespace does not exist")

			return false
		}
	}

	if len(missingNamespaces) == 0 {
		return true
	}

	references, err := schematic.References(bundle.AssemblyKind, bundle.Document)
	if err != nil {
		writeSchematicBundleError(w, err)

		return false
	}

	candidates := make([]opendepotv1alpha1.SchematicReference, 0, len(references))
	for _, ref := range references {
		if missing[ref.Namespace] {
			candidates = append(candidates, ref)
		}
	}

	writeJSONValue(w, http.StatusUnprocessableEntity, schematicErrorResponse{
		Code: "remap_required",
		Candidates: &schematicRemapCandidates{
			Namespaces: missingNamespaces,
			References: candidates,
		},
	})

	return false
}

// HandleSchematicDuplicate copies a Schematic the caller can see, including a built-in one, into a writable target
// namespace. The copy is never built-in.
func HandleSchematicDuplicate(w http.ResponseWriter, r *http.Request) {
	sourceNamespace := r.PathValue("namespace")
	sourceName := r.PathValue("name")

	body, ok := readSchematicBody(w, r)
	if !ok {
		return
	}

	var request schematicDuplicateRequest
	if err := decodeSchematicJSON(body, &request); err != nil || request.TargetNamespace == "" {
		writeSchematicError(w, http.StatusBadRequest, "invalid_request", "targetNamespace is required")

		return
	}

	caller, ok := authorizeSchematicWrite(w, r, request.TargetNamespace)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeSchematicError(w, http.StatusInternalServerError, "internal_error", "failed to create the service account client")

		return
	}

	v := newSchematicVisibility(cs, r, caller.binding, false)
	source, ok := v.loadVisible(w, r, sourceNamespace, sourceName)
	if !ok {
		return
	}

	name := request.Name
	if name == "" {
		name = sourceName
	}

	sch := opendepotv1alpha1.Schematic{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: request.TargetNamespace,
		},
		Spec: source.Spec,
	}
	sch.Spec.Origin = &opendepotv1alpha1.SchematicOrigin{Source: schematicOriginDuplicate}

	createSchematic(w, r, cs, caller.binding, &sch)
}
