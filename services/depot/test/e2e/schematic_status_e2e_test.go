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

package e2e

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

// schematicStatusApply applies a manifest from stdin with kubectl.
func schematicStatusApply(manifest string) {
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)
	_, err := utils.Run(cmd)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
}

// schematicStatusField returns a jsonpath field from a namespaced resource.
func schematicStatusField(resource, name, jsonPath string) (string, error) {
	cmd := exec.Command("kubectl", "get", resource, name,
		"-n", namespace,
		"-o", fmt.Sprintf("jsonpath=%s", jsonPath),
	)

	return utils.Run(cmd)
}

// schematicStatusDelete removes the test resources and ignores ones that are already gone.
func schematicStatusDelete() {
	for _, args := range [][]string{
		{"schematic", schematicStatusCRName},
		{"agent", schematicStatusAgentCRName},
		{"version", schematicStatusVersionCRName},
	} {
		cmd := exec.Command("kubectl", "delete", args[0], args[1],
			"-n", namespace, "--ignore-not-found")
		_, _ = utils.Run(cmd)
	}
}

const (
	schematicStatusCRName        = "schematic-status-e2e"
	schematicStatusAgentCRName   = "schematic-status-e2e-agent"
	schematicStatusAgentVersion  = "0.9.0"
	schematicStatusVersionCRName = "schematic-status-e2e-agent-0-9-0"
)

var _ = Describe("Schematic status reconciliation", Label("schematics"), Ordered, func() {
	schematicManifest := fmt.Sprintf(`apiVersion: opendepot.defdev.io/v1alpha1
kind: Schematic
metadata:
  name: %s
  namespace: %s
spec:
  assemblyKind: Agent
  schemaVersion: opendepot.schematic.v1
  displayName: Schematic status e2e
  description: Schematic that references an Agent for status reconciliation
  document:
    nodes:
    - id: main
      kind: agent
      ref:
        namespace: %s
        name: %s
        version: "%s"
      entry: true
      label: Main
    links: []
    target: agents-md
    tutorial: false
`, schematicStatusCRName, namespace, namespace, schematicStatusAgentCRName, schematicStatusAgentVersion)

	agentManifest := fmt.Sprintf(`apiVersion: opendepot.defdev.io/v1alpha1
kind: Agent
metadata:
  name: %s
  namespace: %s
spec:
  agentSourceConfig:
    name: code-review
    repoOwner: tonedefdev
    repoUrl: https://github.com/tonedefdev/opendepot
    path: .github/agents
    tagPrefix: opendepot-
    githubClientConfig:
      useAuthenticatedClient: true
    storageConfig:
      fileSystem:
        directoryPath: /data/modules
  versions:
  - version: "%s"
`, schematicStatusAgentCRName, namespace, schematicStatusAgentVersion)

	// versionManifest is the Version that the agent controller creates from agentManifest. The agent controller is not
	// deployed in the depot e2e suite, so the Version is applied directly with the same labels and agentSourceRef.
	versionManifest := fmt.Sprintf(`apiVersion: opendepot.defdev.io/v1alpha1
kind: Version
metadata:
  name: %s
  namespace: %s
  labels:
    opendepot.defdev.io/agent: %s
    opendepot.defdev.io/namespace: %s
spec:
  type: Agent
  version: "%s"
  agentSourceRef:
    name: code-review
    repoOwner: tonedefdev
    repoUrl: https://github.com/tonedefdev/opendepot
    path: .github/agents
    tagPrefix: opendepot-
    githubClientConfig:
      useAuthenticatedClient: true
    storageConfig:
      fileSystem:
        directoryPath: /data/modules
`, schematicStatusVersionCRName, namespace, schematicStatusAgentCRName, namespace, schematicStatusAgentVersion)

	BeforeAll(func() {
		By("cleaning up any Schematic, Agent, and Version from previous runs")
		schematicStatusDelete()
	})

	AfterAll(func() {
		By("cleaning up the Schematic, Agent, and Version")
		schematicStatusDelete()
	})

	It("should report Missing and valid=false when the referenced Agent does not exist", func() {
		By("applying a Schematic that references an Agent that has not been created")
		schematicStatusApply(schematicManifest)

		By("verifying the reference is Missing and the Schematic is invalid")
		Eventually(func(g Gomega) {
			state, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.references[0].state}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(state).To(Equal("Missing"))

			valid, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.valid}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(valid).To(Equal("false"))
		}, 2*time.Minute, 5*time.Second).Should(Succeed())

		By("verifying status.digest is populated from the document")
		digest, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.digest}")
		Expect(err).NotTo(HaveOccurred())
		Expect(digest).To(HavePrefix("sha256:"))
	})

	It("should report Available and valid=true when a synced Agent Version exists", func() {
		By("creating the Agent that the Schematic references")
		schematicStatusApply(agentManifest)

		By("creating the Agent Version that the agent controller would create for the Agent")
		schematicStatusApply(versionManifest)

		By("marking the Agent Version synced (scanning is disabled in the depot e2e suite)")
		patchCmd := exec.Command("kubectl", "patch", "version", schematicStatusVersionCRName,
			"-n", namespace,
			"--subresource", "status",
			"--type", "merge",
			"-p", `{"status":{"synced":true,"syncStatus":"Synced"}}`,
		)
		_, err := utils.Run(patchCmd)
		Expect(err).NotTo(HaveOccurred())

		By("waiting for the Agent Version to sync")
		Eventually(func(g Gomega) {
			synced, err := schematicStatusField("version", schematicStatusVersionCRName, "{.status.synced}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(synced).To(Equal("true"))
		}, 2*time.Minute, 10*time.Second).Should(Succeed())

		By("verifying the reference is Available and the Schematic is valid")
		Eventually(func(g Gomega) {
			state, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.references[0].state}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(state).To(Equal("Available"))

			valid, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.valid}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(valid).To(Equal("true"))
		}, 2*time.Minute, 5*time.Second).Should(Succeed())
	})

	It("should report Yanked and valid=false when the referenced Version is yanked", func() {
		By("yanking the Agent Version")
		cmd := exec.Command("kubectl", "patch", "version", schematicStatusVersionCRName,
			"-n", namespace,
			"--type", "merge",
			"-p", `{"spec":{"yanked":true}}`,
		)
		_, err := utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred())

		By("verifying the reference is Yanked and the Schematic is invalid")
		Eventually(func(g Gomega) {
			state, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.references[0].state}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(state).To(Equal("Yanked"))

			valid, err := schematicStatusField("schematic", schematicStatusCRName, "{.status.valid}")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(valid).To(Equal("false"))
		}, 2*time.Minute, 5*time.Second).Should(Succeed())
	})
})
