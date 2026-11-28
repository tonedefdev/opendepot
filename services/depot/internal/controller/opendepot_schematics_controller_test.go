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
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/schematic"
)

const schematicTestNamespace = "default"

const schematicTestAgentDocument = `{"nodes":[{"id":"a","kind":"agent","ref":{"namespace":"default","name":"%s","version":"1.0.0"},"entry":true}],"links":[],"target":"copilot"}`

const schematicTestTofuDocument = `{"schemaVersion":"assembly.export.v1","variables":[],"modules":[{"nodeId":"m1","namespace":"default","name":"%s","version":"1.0.0","localName":"net","values":{},"multiplicity":{"kind":"none"}}],"providers":[]}`

func schematicTestReconciler() *SchematicReconciler {
	return &SchematicReconciler{Client: k8sClient, Scheme: scheme.Scheme, Log: logr.Discard()}
}

func reconcileSchematicTest(name string) (ctrl.Result, error) {
	return schematicTestReconciler().Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Name: name, Namespace: schematicTestNamespace},
	})
}

func createSchematicTest(name, assemblyKind string, tutorial bool, document string) *opendepotv1alpha1.Schematic {
	sch := &opendepotv1alpha1.Schematic{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: schematicTestNamespace},
		Spec: opendepotv1alpha1.SchematicSpec{
			AssemblyKind:  assemblyKind,
			SchemaVersion: "opendepot.schematic.v1",
			DisplayName:   name,
			Tutorial:      tutorial,
		},
	}
	Expect(json.Unmarshal([]byte(document), &sch.Spec.Document)).To(Succeed())
	Expect(k8sClient.Create(ctx, sch)).To(Succeed())
	DeferCleanup(func() {
		_ = k8sClient.Delete(ctx, sch)
	})

	return sch
}

func getSchematicTest(name string) *opendepotv1alpha1.Schematic {
	var sch opendepotv1alpha1.Schematic
	Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: schematicTestNamespace}, &sch)).To(Succeed())

	return &sch
}

func createSchematicAgentParent(name string) {
	agent := &opendepotv1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: schematicTestNamespace},
		Spec: opendepotv1alpha1.AgentSpec{
			AgentSourceConfig: opendepotv1alpha1.AgentSourceConfig{
				Name:      ptr.To(name),
				RepoOwner: "github",
				Path:      "agents/" + name,
				Ref:       ptr.To("main"),
			},
			Versions: []opendepotv1alpha1.AgentVersion{},
		},
	}
	Expect(k8sClient.Create(ctx, agent)).To(Succeed())
	DeferCleanup(func() {
		_ = k8sClient.Delete(ctx, agent)
	})
}

func createSchematicModuleParent(name string) {
	module := &opendepotv1alpha1.Module{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: schematicTestNamespace},
		Spec: opendepotv1alpha1.ModuleSpec{
			ModuleConfig: opendepotv1alpha1.ModuleConfig{
				Name:      ptr.To(name),
				Provider:  "aws",
				RepoOwner: "github",
			},
			Versions: []opendepotv1alpha1.ModuleVersion{},
		},
	}
	Expect(k8sClient.Create(ctx, module)).To(Succeed())
	DeferCleanup(func() {
		_ = k8sClient.Delete(ctx, module)
	})
}

func createSchematicVersionTest(name, kind, parent, version string, synced bool) {
	ver := &opendepotv1alpha1.Version{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: schematicTestNamespace,
			Labels:    map[string]string{schematicVersionLabel(kind): parent},
		},
		Spec: opendepotv1alpha1.VersionSpec{Type: kind, Version: version},
	}
	Expect(k8sClient.Create(ctx, ver)).To(Succeed())
	DeferCleanup(func() {
		_ = k8sClient.Delete(ctx, ver)
	})

	ver.Status.Synced = synced
	ver.Status.SyncStatus = "Synced"
	if !synced {
		ver.Status.SyncStatus = "Pending"
	}
	Expect(k8sClient.Status().Update(ctx, ver)).To(Succeed())
}

func getSchematicReferenceState(sch *opendepotv1alpha1.Schematic, name string) string {
	for _, ref := range sch.Status.References {
		if ref.Name == name {
			return ref.State
		}
	}

	return ""
}

func schematicConditionTest(sch *opendepotv1alpha1.Schematic, condType string) *metav1.Condition {
	for i := range sch.Status.Conditions {
		if sch.Status.Conditions[i].Type == condType {
			return &sch.Status.Conditions[i]
		}
	}

	return nil
}

var _ = Describe("Schematic Controller", func() {
	Context("reconciling a Schematic", func() {
		It("marks a valid Agent Schematic with available references as valid and ready", func() {
			createSchematicAgentParent("sch-agent-ok")
			createSchematicVersionTest("sch-agent-ok-v1", opendepotv1alpha1.OpenDepotAgent, "sch-agent-ok", "1.0.0", true)
			createSchematicTest("sch-agent-ok", schematic.AssemblyKindAgent, false,
				fmt.Sprintf(schematicTestAgentDocument, "sch-agent-ok"))

			_, err := reconcileSchematicTest("sch-agent-ok")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-agent-ok")
			Expect(sch.Status.Valid).To(BeTrue())
			Expect(sch.Status.Digest).To(HavePrefix("sha256:"))
			Expect(sch.Status.ObservedGeneration).To(Equal(sch.Generation))
			Expect(sch.Status.Diagnostics).To(BeEmpty())
			Expect(getSchematicReferenceState(sch, "sch-agent-ok")).To(Equal("Available"))
			Expect(schematicConditionTest(sch, "Ready").Status).To(Equal(metav1.ConditionTrue))
			Expect(schematicConditionTest(sch, "ReferencesResolved").Status).To(Equal(metav1.ConditionTrue))
		})

		It("marks a valid Tofu Schematic with an available module as valid", func() {
			createSchematicModuleParent("sch-tofu-ok")
			createSchematicVersionTest("sch-tofu-ok-v1", opendepotv1alpha1.OpenDepotModule, "sch-tofu-ok", "1.0.0", true)
			createSchematicTest("sch-tofu-ok", schematic.AssemblyKindTofu, false,
				fmt.Sprintf(schematicTestTofuDocument, "sch-tofu-ok"))

			_, err := reconcileSchematicTest("sch-tofu-ok")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-tofu-ok")
			Expect(sch.Status.Valid).To(BeTrue())
			Expect(sch.Status.Digest).To(HavePrefix("sha256:"))
			Expect(getSchematicReferenceState(sch, "sch-tofu-ok")).To(Equal("Available"))
		})

		It("accepts placeholder nodes of a tutorial Schematic", func() {
			doc := `{"nodes":[{"id":"a","kind":"agent","ref":{"namespace":"default","name":"sch-ph-agent","version":"1.0.0"},"entry":true,"placeholder":{"description":"sample"}}],"links":[],"target":"copilot"}`
			createSchematicTest("sch-tutorial", schematic.AssemblyKindAgent, true, doc)

			_, err := reconcileSchematicTest("sch-tutorial")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-tutorial")
			Expect(sch.Status.Valid).To(BeTrue())
			Expect(getSchematicReferenceState(sch, "sch-ph-agent")).To(Equal("Placeholder"))
			Expect(schematicConditionTest(sch, "ReferencesResolved").Status).To(Equal(metav1.ConditionTrue))
		})

		It("reports a missing reference as invalid and unresolved", func() {
			doc := `{"nodes":[{"id":"a","kind":"mcpServer","ref":{"namespace":"default","name":"sch-missing-mcp","version":"1.0.0"},"entry":true}],"links":[],"target":"copilot"}`
			createSchematicTest("sch-missing", schematic.AssemblyKindAgent, false, doc)

			_, err := reconcileSchematicTest("sch-missing")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-missing")
			Expect(sch.Status.Valid).To(BeFalse())
			Expect(getSchematicReferenceState(sch, "sch-missing-mcp")).To(Equal("Missing"))
			Expect(schematicConditionTest(sch, "Ready").Status).To(Equal(metav1.ConditionFalse))
			Expect(schematicConditionTest(sch, "ReferencesResolved").Status).To(Equal(metav1.ConditionFalse))
		})

		It("reports an unsynced Version as an unusable reference", func() {
			createSchematicAgentParent("sch-unsynced")
			createSchematicVersionTest("sch-unsynced-v1", opendepotv1alpha1.OpenDepotAgent, "sch-unsynced", "1.0.0", false)
			createSchematicTest("sch-unsynced", schematic.AssemblyKindAgent, false,
				fmt.Sprintf(schematicTestAgentDocument, "sch-unsynced"))

			_, err := reconcileSchematicTest("sch-unsynced")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-unsynced")
			Expect(sch.Status.Valid).To(BeFalse())
			Expect(getSchematicReferenceState(sch, "sch-unsynced")).To(Equal("Yanked"))
		})

		It("reports a cycle of delegating agents as invalid with diagnostics", func() {
			doc := `{"nodes":[` +
				`{"id":"a","kind":"agent","ref":{"namespace":"default","name":"sch-cycle-a","version":"1.0.0"},"entry":true},` +
				`{"id":"b","kind":"agent","ref":{"namespace":"default","name":"sch-cycle-b","version":"1.0.0"},"entry":false}],` +
				`"links":[` +
				`{"id":"l1","from":"a","to":"b","type":"delegates","mode":"subagent"},` +
				`{"id":"l2","from":"b","to":"a","type":"delegates","mode":"subagent"}],` +
				`"target":"copilot"}`
			createSchematicTest("sch-cycle", schematic.AssemblyKindAgent, false, doc)

			_, err := reconcileSchematicTest("sch-cycle")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-cycle")
			Expect(sch.Status.Valid).To(BeFalse())
			Expect(sch.Status.Diagnostics).NotTo(BeEmpty())
			Expect(sch.Status.Diagnostics[0].Severity).To(Equal("Error"))
		})

		It("caps diagnostics at fifty", func() {
			nodes := make([]string, 0, 60)
			for i := range 60 {
				nodes = append(nodes, fmt.Sprintf(`{"id":"n%d","kind":"agent","ref":{"namespace":"default","name":"sch-cap-%d","version":"1.0.0"},"placeholder":{}}`, i, i))
			}
			doc := `{"nodes":[` + strings.Join(nodes, ",") + `],"links":[],"target":"copilot"}`
			createSchematicTest("sch-cap", schematic.AssemblyKindAgent, false, doc)

			_, err := reconcileSchematicTest("sch-cap")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-cap")
			Expect(sch.Status.Valid).To(BeFalse())
			Expect(sch.Status.Diagnostics).To(HaveLen(schematicMaxDiagnostics))
		})

		It("reports a malformed document as a single diagnostic", func() {
			createSchematicTest("sch-malformed", schematic.AssemblyKindAgent, false, `{"nodes":"oops"}`)

			_, err := reconcileSchematicTest("sch-malformed")
			Expect(err).NotTo(HaveOccurred())

			sch := getSchematicTest("sch-malformed")
			Expect(sch.Status.Valid).To(BeFalse())
			Expect(sch.Status.Diagnostics).To(HaveLen(1))
			Expect(sch.Status.Diagnostics[0].Code).NotTo(BeEmpty())
		})

		It("requeues every ten minutes and leaves an unchanged status alone", func() {
			createSchematicAgentParent("sch-idem")
			createSchematicVersionTest("sch-idem-v1", opendepotv1alpha1.OpenDepotAgent, "sch-idem", "1.0.0", true)
			createSchematicTest("sch-idem", schematic.AssemblyKindAgent, false,
				fmt.Sprintf(schematicTestAgentDocument, "sch-idem"))

			result, err := reconcileSchematicTest("sch-idem")
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(schematicRequeueAfter))

			before := getSchematicTest("sch-idem")
			result, err = reconcileSchematicTest("sch-idem")
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(schematicRequeueAfter))

			after := getSchematicTest("sch-idem")
			Expect(after.ResourceVersion).To(Equal(before.ResourceVersion))
		})

		It("returns no error for a Schematic that does not exist", func() {
			result, err := reconcileSchematicTest("sch-does-not-exist")
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeZero())
		})
	})

	Context("re-reconciling on Version changes", func() {
		It("flips a reference to Yanked and then to Blocked when its Version changes", func() {
			mgr, err := ctrl.NewManager(cfg, ctrl.Options{
				Scheme:                 scheme.Scheme,
				Metrics:                metricsserver.Options{BindAddress: "0"},
				HealthProbeBindAddress: "0",
			})
			Expect(err).NotTo(HaveOccurred())
			Expect((&SchematicReconciler{
				Client: mgr.GetClient(),
				Scheme: mgr.GetScheme(),
				Log:    logr.Discard(),
			}).SetupWithManager(mgr)).To(Succeed())

			mgrCtx, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer GinkgoRecover()
				defer close(done)
				_ = mgr.Start(mgrCtx)
			}()
			DeferCleanup(func() {
				cancel()
				<-done
			})

			createSchematicAgentParent("sch-watch")
			createSchematicVersionTest("sch-watch-v1", opendepotv1alpha1.OpenDepotAgent, "sch-watch", "1.0.0", true)
			createSchematicTest("sch-watch", schematic.AssemblyKindAgent, false,
				fmt.Sprintf(schematicTestAgentDocument, "sch-watch"))

			Eventually(func() bool {
				return getSchematicTest("sch-watch").Status.Valid
			}).Should(BeTrue())

			var ver opendepotv1alpha1.Version
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "sch-watch-v1", Namespace: schematicTestNamespace}, &ver)).To(Succeed())
			ver.Spec.Yanked = true
			Expect(k8sClient.Update(ctx, &ver)).To(Succeed())

			Eventually(func() string {
				return getSchematicReferenceState(getSchematicTest("sch-watch"), "sch-watch")
			}).Should(Equal("Yanked"))
			Expect(getSchematicTest("sch-watch").Status.Valid).To(BeFalse())

			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "sch-watch-v1", Namespace: schematicTestNamespace}, &ver)).To(Succeed())
			ver.Spec.Yanked = false
			Expect(k8sClient.Update(ctx, &ver)).To(Succeed())

			Eventually(func() bool {
				return getSchematicTest("sch-watch").Status.Valid
			}).Should(BeTrue())

			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "sch-watch-v1", Namespace: schematicTestNamespace}, &ver)).To(Succeed())
			ver.Status.JevAssessment = &opendepotv1alpha1.JevAssessment{Blocked: true, EvaluatedAt: "2026-01-01T00:00:00Z"}
			Expect(k8sClient.Status().Update(ctx, &ver)).To(Succeed())

			Eventually(func() string {
				return getSchematicReferenceState(getSchematicTest("sch-watch"), "sch-watch")
			}).Should(Equal("Blocked"))
			Expect(getSchematicTest("sch-watch").Status.Valid).To(BeFalse())
		})
	})

	Context("resolving helper functions", func() {
		It("maps a Version to the schematics that reference it", func() {
			r := schematicTestReconciler()
			Expect(r.schematicsForVersion(ctx, &opendepotv1alpha1.Schematic{})).To(BeNil())
			Expect(r.schematicsForVersion(ctx, &opendepotv1alpha1.Version{
				Spec: opendepotv1alpha1.VersionSpec{Type: opendepotv1alpha1.OpenDepotAgent},
			})).To(BeNil())
		})

		It("returns nil when a Schematic index key cannot be built", func() {
			Expect(schematicReferenceKeys(&opendepotv1alpha1.Version{})).To(BeNil())

			sch := &opendepotv1alpha1.Schematic{Spec: opendepotv1alpha1.SchematicSpec{AssemblyKind: "Unknown"}}
			Expect(json.Unmarshal([]byte(`{"nodes":[]}`), &sch.Spec.Document)).To(Succeed())
			Expect(schematicReferenceKeys(sch)).To(BeNil())
		})

		It("keeps the highest non-yanked Version that satisfies the constraint", func() {
			versions := []opendepotv1alpha1.Version{
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "1.0.0"}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "1.2.0"}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "1.3.0", Yanked: true}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "2.0.0"}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "not-a-version"}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Agent", Version: "1.5.0"}},
			}

			ref := &opendepotv1alpha1.SchematicReference{Kind: "Skill", Name: "s", Version: "~> 1.0"}
			best := matchingSchematicVersion(versions, ref)
			Expect(best).NotTo(BeNil())
			Expect(best.Spec.Version).To(Equal("1.2.0"))

			ref.Version = ""
			best = matchingSchematicVersion(versions, ref)
			Expect(best.Spec.Version).To(Equal("2.0.0"))

			ref.Version = "~> 9.0"
			Expect(matchingSchematicVersion(versions, ref)).To(BeNil())

			ref.Version = "not a constraint"
			Expect(matchingSchematicVersion(versions, ref)).To(BeNil())
		})

		It("prefers a non-yanked Version over a yanked one of a higher number", func() {
			versions := []opendepotv1alpha1.Version{
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "2.0.0", Yanked: true}},
				{Spec: opendepotv1alpha1.VersionSpec{Type: "Skill", Version: "1.0.0"}},
			}

			best := matchingSchematicVersion(versions, &opendepotv1alpha1.SchematicReference{Kind: "Skill", Name: "s"})
			Expect(best.Spec.Version).To(Equal("1.0.0"))
		})

		It("classifies Versions as blocked, yanked, available, or missing", func() {
			Expect(schematicReferenceState(nil)).To(Equal("Missing"))
			Expect(schematicReferenceState(&opendepotv1alpha1.Version{
				Spec: opendepotv1alpha1.VersionSpec{Yanked: true},
			})).To(Equal("Yanked"))
			Expect(schematicReferenceState(&opendepotv1alpha1.Version{
				Status: opendepotv1alpha1.VersionStatus{
					Synced:        true,
					JevAssessment: &opendepotv1alpha1.JevAssessment{Blocked: true},
				},
			})).To(Equal("Blocked"))
			Expect(schematicReferenceState(&opendepotv1alpha1.Version{
				Status: opendepotv1alpha1.VersionStatus{Synced: true, SyncStatus: "Scan policy violation: high"},
			})).To(Equal("Blocked"))
			Expect(schematicReferenceState(&opendepotv1alpha1.Version{
				Status: opendepotv1alpha1.VersionStatus{Synced: true, SyncStatus: "JevBlocked: injection"},
			})).To(Equal("Blocked"))
			Expect(schematicReferenceState(&opendepotv1alpha1.Version{
				Status: opendepotv1alpha1.VersionStatus{Synced: true, SyncStatus: "Synced"},
			})).To(Equal("Available"))
		})

		It("orders errors first and caps diagnostics", func() {
			diags := make([]opendepotv1alpha1.SchematicDiagnostic, 0, 55)
			for i := range 55 {
				severity := "Warning"
				if i%2 == 1 {
					severity = schematicSeverityError
				}
				diags = append(diags, opendepotv1alpha1.SchematicDiagnostic{Code: "c", Message: "m", Severity: severity})
			}

			limited := limitSchematicDiagnostics(diags)
			Expect(limited).To(HaveLen(schematicMaxDiagnostics))
			Expect(limited[0].Severity).To(Equal(schematicSeverityError))
		})

		It("clips long messages to the status limit", func() {
			long := strings.Repeat("é", schematicMaxMessageRunes+10)
			clipped := clipSchematicMessage(long)
			Expect([]rune(clipped)).To(HaveLen(schematicMaxMessageRunes))
			Expect(clipSchematicMessage("short")).To(Equal("short"))
		})

		It("builds parent objects and labels for each reference kind", func() {
			Expect(newSchematicParent("Module")).To(BeAssignableToTypeOf(&opendepotv1alpha1.Module{}))
			Expect(newSchematicParent("Provider")).To(BeAssignableToTypeOf(&opendepotv1alpha1.Provider{}))
			Expect(newSchematicParent("Skill")).To(BeAssignableToTypeOf(&opendepotv1alpha1.Skill{}))
			Expect(newSchematicParent("Agent")).To(BeAssignableToTypeOf(&opendepotv1alpha1.Agent{}))
			Expect(newSchematicParent("MCPServer")).To(BeAssignableToTypeOf(&opendepotv1alpha1.MCPServer{}))
			Expect(schematicVersionLabel("MCPServer")).To(Equal("opendepot.defdev.io/mcpserver"))
		})

		It("sets conditions from validity and resolution", func() {
			conditions := schematicConditions(nil, 3, false, false)
			Expect(conditions).To(HaveLen(2))
			Expect(conditions[0].Status).To(Equal(metav1.ConditionFalse))
			Expect(conditions[0].ObservedGeneration).To(Equal(int64(3)))
			Expect(conditions[1].Reason).To(Equal("ReferencesUnresolved"))

			conditions = schematicConditions(conditions, 4, true, true)
			Expect(conditions).To(HaveLen(2))
			Expect(conditions[0].Status).To(Equal(metav1.ConditionTrue))
			Expect(conditions[1].Reason).To(Equal("ReferencesResolved"))
		})
	})
})
