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
	"os/exec"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

// mcpE2ENamespace isolates the MCPServer and OCIArtifact fixtures from the other agent e2e specs.
const mcpE2ENamespace = "mcpserver-e2e"

// mcpE2EApply applies a manifest through kubectl and returns the combined output.
func mcpE2EApply(manifest string) (string, error) {
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)

	return utils.Run(cmd)
}

// mcpE2EJSONPath reads one jsonpath value from a namespaced resource.
func mcpE2EJSONPath(kind, name, jsonPath string) (string, error) {
	cmd := exec.Command("kubectl", "get", kind, name,
		"--namespace", mcpE2ENamespace,
		"-o", "jsonpath="+jsonPath,
	)

	return utils.Run(cmd)
}

var _ = Describe("MCPServer", Ordered, func() {
	BeforeAll(func() {
		cmd := exec.Command("kubectl", "create", "namespace", mcpE2ENamespace)
		_, _ = utils.Run(cmd) // ignore error if namespace already exists
	})

	AfterAll(func() {
		cmd := exec.Command("kubectl", "delete", "namespace", mcpE2ENamespace, "--ignore-not-found", "--wait=false")
		_, _ = utils.Run(cmd)
	})

	It("rejects an OCIArtifact with an unknown artifactType", func() {
		manifest := `apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: mcp-invalid-type
  namespace: ` + mcpE2ENamespace + `
spec:
  ociArtifactConfig:
    artifactType: Bogus
    mirror:
      registry: registry.example.com
      repository: team/tool
  versions: []
`
		_, err := mcpE2EApply(manifest)
		Expect(err).To(HaveOccurred(), "an OCIArtifact with an unknown artifactType must be rejected")
	})

	It("accepts an Image MCPServer that references an OCIArtifact", func() {
		manifest := `apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: mcp-image-artifact
  namespace: ` + mcpE2ENamespace + `
spec:
  ociArtifactConfig:
    artifactType: Image
    mirror:
      registry: registry.example.com
      repository: team/mcp-tool
    platforms:
      - linux/amd64
  versions: []
---
apiVersion: opendepot.defdev.io/v1alpha1
kind: MCPServer
metadata:
  name: mcp-image-server
  namespace: ` + mcpE2ENamespace + `
spec:
  mcpServerSourceConfig:
    source:
      type: Image
      image:
        ociArtifactRef:
          name: mcp-image-artifact
    transport: stdio
    entrypoint:
      command: /usr/local/bin/mcp
  versions: []
`
		output, err := mcpE2EApply(manifest)
		Expect(err).NotTo(HaveOccurred(), "Image MCPServer apply failed: %s", output)

		sourceType, err := mcpE2EJSONPath("mcpserver", "mcp-image-server", "{.spec.mcpServerSourceConfig.source.type}")
		Expect(err).NotTo(HaveOccurred())
		Expect(sourceType).To(Equal("Image"))
	})

	It("accepts a Source MCPServer and lists it in the catalog", func() {
		manifest := `apiVersion: opendepot.defdev.io/v1alpha1
kind: MCPServer
metadata:
  name: mcp-source-server
  namespace: ` + mcpE2ENamespace + `
spec:
  mcpServerSourceConfig:
    source:
      type: Source
      source:
        repoOwner: tonedefdev
        repoUrl: https://github.com/tonedefdev/opendepot
        path: examples/mcp
  versions: []
`
		output, err := mcpE2EApply(manifest)
		Expect(err).NotTo(HaveOccurred(), "Source MCPServer apply failed: %s", output)

		cmd := exec.Command("kubectl", "get", "mcpservers",
			"--namespace", mcpE2ENamespace,
			"-o", "jsonpath={.items[*].metadata.name}",
		)
		names, err := utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred())
		Expect(names).To(ContainSubstring("mcp-source-server"))
		Expect(names).To(ContainSubstring("mcp-image-server"))
	})
})
