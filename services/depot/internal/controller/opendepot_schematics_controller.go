/*
Copyright 2026 Tony Owens.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/hashicorp/go-version"
	"k8s.io/apimachinery/pkg/api/equality"
	k8serr "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/schematic"
)

const (
	schematicRequeueAfter        = 10 * time.Minute
	schematicMaxDiagnostics      = 50
	schematicMaxMessageRunes     = 512
	schematicFieldManager        = "depot-schematic-controller"
	schematicReferenceIndex      = "spec.referenceKeys"
	schematicSeverityError       = "Error"
	schematicPlaceholderState    = "Placeholder"
	schematicAvailableState      = "Available"
	schematicMissingState        = "Missing"
	schematicYankedState         = "Yanked"
	schematicBlockedState        = "Blocked"
	schematicConditionReady      = "Ready"
	schematicConditionReferences = "ReferencesResolved"
)

// SchematicReconciler validates Schematic documents, computes their digest, and resolves the Modules, Providers,
// Skills, Agents, and MCPServers that they reference to Versions in the cluster.
type SchematicReconciler struct {
	client.Client
	Log    logr.Logger
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=opendepot.defdev.io,resources=schematics,verbs=get;list;watch
// +kubebuilder:rbac:groups=opendepot.defdev.io,resources=schematics/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=opendepot.defdev.io,resources=versions,verbs=get;list;watch

// Reconcile evaluates a Schematic and writes its status when the status changed.
func (r *SchematicReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var sch opendepotv1alpha1.Schematic
	if err := r.Get(ctx, req.NamespacedName, &sch); err != nil {
		if k8serr.IsNotFound(err) {
			return ctrl.Result{}, nil
		}

		return ctrl.Result{}, fmt.Errorf("get schematic %s/%s: %w", req.Namespace, req.Name, err)
	}

	status, err := r.evaluate(ctx, &sch)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("evaluate schematic %s/%s: %w", req.Namespace, req.Name, err)
	}

	if err = r.updateStatus(ctx, req.NamespacedName, status); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status of schematic %s/%s: %w", req.Namespace, req.Name, err)
	}

	r.Log.Info("reconciled schematic", "name", req.Name, "namespace", req.Namespace, "valid", status.Valid)

	return ctrl.Result{RequeueAfter: schematicRequeueAfter}, nil
}

// evaluate builds the desired status of a Schematic from its document and the Versions in the cluster.
func (r *SchematicReconciler) evaluate(ctx context.Context, sch *opendepotv1alpha1.Schematic) (opendepotv1alpha1.SchematicStatus, error) {
	document := sch.Spec.Document.Raw
	status := opendepotv1alpha1.SchematicStatus{ObservedGeneration: sch.Generation}

	if digest, err := schematic.Digest(document); err == nil {
		status.Digest = digest
	}

	diags, validationErr := schematic.ValidateDocument(sch.Spec.AssemblyKind, sch.Spec.Tutorial, document, schematic.ValidateOptions{})
	if validationErr != nil {
		diags = []opendepotv1alpha1.SchematicDiagnostic{{
			Code:     schematic.CodeOf(validationErr),
			Message:  clipSchematicMessage(validationErr.Error()),
			Severity: schematicSeverityError,
		}}
	}

	status.Diagnostics = limitSchematicDiagnostics(diags)

	resolved := false
	if validationErr == nil {
		refs, err := schematic.References(sch.Spec.AssemblyKind, document)
		if err != nil {
			return status, fmt.Errorf("list references: %w", err)
		}

		resolved = true
		for i := range refs {
			if refs[i].State == schematicPlaceholderState {
				continue
			}

			if err = r.resolveReference(ctx, &refs[i]); err != nil {
				return status, err
			}

			if refs[i].State != schematicAvailableState {
				resolved = false
			}
		}

		status.References = refs
	}

	status.Valid = !schematic.HasErrors(diags) && resolved
	status.Conditions = schematicConditions(sch.Status.Conditions, sch.Generation, status.Valid, resolved)

	return status, nil
}

// resolveReference sets the state of a non-placeholder reference from its parent and the matching Version.
func (r *SchematicReconciler) resolveReference(ctx context.Context, ref *opendepotv1alpha1.SchematicReference) error {
	parent := newSchematicParent(ref.Kind)
	if err := r.Get(ctx, types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}, parent); err != nil {
		if k8serr.IsNotFound(err) {
			ref.State = schematicMissingState
			return nil
		}

		return fmt.Errorf("get %s %s/%s: %w", ref.Kind, ref.Namespace, ref.Name, err)
	}

	var versions opendepotv1alpha1.VersionList
	if err := r.List(ctx, &versions,
		client.InNamespace(ref.Namespace),
		client.MatchingLabels{schematicVersionLabel(ref.Kind): ref.Name},
	); err != nil {
		return fmt.Errorf("list versions of %s %s/%s: %w", ref.Kind, ref.Namespace, ref.Name, err)
	}

	ref.State = schematicReferenceState(matchingSchematicVersion(versions.Items, ref))

	return nil
}

// updateStatus writes the desired status, retrying on conflict, and skips the write when nothing changed.
func (r *SchematicReconciler) updateStatus(ctx context.Context, key types.NamespacedName, desired opendepotv1alpha1.SchematicStatus) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var sch opendepotv1alpha1.Schematic
		if err := r.Get(ctx, key, &sch); err != nil {
			return err
		}

		if equality.Semantic.DeepEqual(sch.Status, desired) {
			return nil
		}

		sch.Status = desired

		return r.Status().Update(ctx, &sch, &client.SubResourceUpdateOptions{
			UpdateOptions: client.UpdateOptions{FieldManager: schematicFieldManager},
		})
	})
}

// schematicsForVersion maps a Version to the Schematics that reference its parent.
func (r *SchematicReconciler) schematicsForVersion(ctx context.Context, obj client.Object) []reconcile.Request {
	ver, ok := obj.(*opendepotv1alpha1.Version)
	if !ok {
		return nil
	}

	name := ver.Labels[schematicVersionLabel(ver.Spec.Type)]
	if name == "" {
		return nil
	}

	var schematics opendepotv1alpha1.SchematicList
	if err := r.List(ctx, &schematics, client.MatchingFields{
		schematicReferenceIndex: schematicReferenceKey(ver.Spec.Type, ver.Namespace, name),
	}); err != nil {
		r.Log.Error(err, "unable to list schematics referencing version", "version", ver.Name, "namespace", ver.Namespace)
		return nil
	}

	requests := make([]reconcile.Request, 0, len(schematics.Items))
	for _, s := range schematics.Items {
		requests = append(requests, reconcile.Request{NamespacedName: types.NamespacedName{Name: s.Name, Namespace: s.Namespace}})
	}

	return requests
}

// SetupWithManager registers the reference index, the Schematic controller, and the Version watch.
func (r *SchematicReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &opendepotv1alpha1.Schematic{},
		schematicReferenceIndex, schematicReferenceKeys); err != nil {
		return fmt.Errorf("index schematic references: %w", err)
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&opendepotv1alpha1.Schematic{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("schematic").
		Watches(&opendepotv1alpha1.Version{}, handler.EnqueueRequestsFromMapFunc(r.schematicsForVersion)).
		Complete(r)
}

// schematicReferenceKeys returns the index keys of the non-placeholder references of a Schematic.
func schematicReferenceKeys(obj client.Object) []string {
	sch, ok := obj.(*opendepotv1alpha1.Schematic)
	if !ok {
		return nil
	}

	refs, err := schematic.References(sch.Spec.AssemblyKind, sch.Spec.Document.Raw)
	if err != nil {
		return nil
	}

	keys := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.State == schematicPlaceholderState {
			continue
		}

		keys = append(keys, schematicReferenceKey(ref.Kind, ref.Namespace, ref.Name))
	}

	return keys
}

// schematicReferenceKey returns the index key of a parent resource, in the form Kind/Namespace/Name.
func schematicReferenceKey(kind, namespace, name string) string {
	return kind + "/" + namespace + "/" + name
}

// schematicVersionLabel returns the label that a Version uses to name its parent resource.
func schematicVersionLabel(kind string) string {
	return "opendepot.defdev.io/" + strings.ToLower(kind)
}

// newSchematicParent returns an empty parent object of the reference kind.
func newSchematicParent(kind string) client.Object {
	switch kind {
	case "Module":
		return &opendepotv1alpha1.Module{}
	case "Provider":
		return &opendepotv1alpha1.Provider{}
	case "Skill":
		return &opendepotv1alpha1.Skill{}
	case "Agent":
		return &opendepotv1alpha1.Agent{}
	default:
		return &opendepotv1alpha1.MCPServer{}
	}
}

// matchingSchematicVersion returns the highest Version of the reference that satisfies its version constraint. A
// non-yanked Version is preferred over a yanked one. An empty constraint matches every Version. It returns nil when
// nothing matches.
func matchingSchematicVersion(versions []opendepotv1alpha1.Version, ref *opendepotv1alpha1.SchematicReference) *opendepotv1alpha1.Version {
	var constraint version.Constraints
	if ref.Version != "" {
		parsed, err := version.NewConstraint(ref.Version)
		if err != nil {
			return nil
		}

		constraint = parsed
	}

	var best *opendepotv1alpha1.Version
	var bestVersion *version.Version
	for i := range versions {
		candidate := &versions[i]
		if candidate.Spec.Type != ref.Kind {
			continue
		}

		candidateVersion, err := version.NewVersion(candidate.Spec.Version)
		if err != nil {
			continue
		}

		if constraint != nil && !constraint.Check(candidateVersion) {
			continue
		}

		if best == nil || schematicVersionPreferred(candidate, candidateVersion, best, bestVersion) {
			best = candidate
			bestVersion = candidateVersion
		}
	}

	return best
}

// schematicVersionPreferred reports whether candidate should replace best.
func schematicVersionPreferred(candidate *opendepotv1alpha1.Version, candidateVersion *version.Version, best *opendepotv1alpha1.Version, bestVersion *version.Version) bool {
	if candidate.Spec.Yanked != best.Spec.Yanked {
		return !candidate.Spec.Yanked
	}

	return candidateVersion.GreaterThan(bestVersion)
}

// schematicReferenceState maps a matching Version to a reference state.
func schematicReferenceState(v *opendepotv1alpha1.Version) string {
	switch {
	case v == nil:
		return schematicMissingState
	case v.Spec.Yanked:
		return schematicYankedState
	case schematicVersionBlocked(v):
		return schematicBlockedState
	case !v.Status.Synced:
		return schematicYankedState
	}

	return schematicAvailableState
}

// schematicVersionBlocked reports whether a Version is blocked by a Jev assessment or a scan policy.
func schematicVersionBlocked(v *opendepotv1alpha1.Version) bool {
	if v.Status.JevAssessment != nil && v.Status.JevAssessment.Blocked {
		return true
	}

	return strings.HasPrefix(v.Status.SyncStatus, "JevBlocked:") || strings.HasPrefix(v.Status.SyncStatus, "Scan policy violation:")
}

// limitSchematicDiagnostics orders errors first and keeps at most the status limit of diagnostics.
func limitSchematicDiagnostics(diags []opendepotv1alpha1.SchematicDiagnostic) []opendepotv1alpha1.SchematicDiagnostic {
	sort.SliceStable(diags, func(i, j int) bool {
		return diags[i].Severity == schematicSeverityError && diags[j].Severity != schematicSeverityError
	})

	if len(diags) > schematicMaxDiagnostics {
		return diags[:schematicMaxDiagnostics]
	}

	return diags
}

// clipSchematicMessage shortens a message to the status limit.
func clipSchematicMessage(message string) string {
	runes := []rune(message)
	if len(runes) > schematicMaxMessageRunes {
		return string(runes[:schematicMaxMessageRunes])
	}

	return message
}

// schematicConditions sets the Ready and ReferencesResolved conditions on top of the existing conditions.
func schematicConditions(existing []metav1.Condition, generation int64, valid, resolved bool) []metav1.Condition {
	conditions := append([]metav1.Condition(nil), existing...)

	readyReason, readyMessage := "Invalid", "The document has validation errors or unresolved references"
	if valid {
		readyReason, readyMessage = "Valid", "The document is valid and all references resolve"
	}

	meta.SetStatusCondition(&conditions, metav1.Condition{
		Type:               schematicConditionReady,
		Status:             schematicConditionStatus(valid),
		ObservedGeneration: generation,
		Reason:             readyReason,
		Message:            readyMessage,
	})

	referencesReason, referencesMessage := "ReferencesUnresolved", "One or more references do not resolve to a usable Version"
	if resolved {
		referencesReason, referencesMessage = "ReferencesResolved", "All references resolve to usable Versions"
	}

	meta.SetStatusCondition(&conditions, metav1.Condition{
		Type:               schematicConditionReferences,
		Status:             schematicConditionStatus(resolved),
		ObservedGeneration: generation,
		Reason:             referencesReason,
		Message:            referencesMessage,
	})

	return conditions
}

// schematicConditionStatus converts a boolean into a condition status.
func schematicConditionStatus(ok bool) metav1.ConditionStatus {
	if ok {
		return metav1.ConditionTrue
	}

	return metav1.ConditionFalse
}
