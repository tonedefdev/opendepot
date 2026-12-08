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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// depotOCIApply applies an OCIArtifact manifest and returns the combined kubectl output.
func depotOCIApply(manifest string) (string, error) {
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)

	out, err := cmd.CombinedOutput()

	return string(out), err
}

var _ = Describe("OCI version selection admission", Label("oci-discovery"), func() {
	It("rejects tagPattern combined with versionConstraints", func() {
		manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-depot-tag-and-constraints
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Helm
    mirror:
      registry: registry.example.com
      repository: charts/demo
    tagPattern: "^v[0-9]+$"
    versionConstraints: ">=1.0.0"
`, namespace)

		output, err := depotOCIApply(manifest)
		Expect(err).To(HaveOccurred())
		Expect(output).To(ContainSubstring("tagPattern and versionConstraints are mutually exclusive"))
	})

	It("accepts tagPattern on its own", func() {
		manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-depot-tag-pattern
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Helm
    mirror:
      registry: registry.example.com
      repository: charts/demo
    tagPattern: "^v[0-9]+$"
`, namespace)

		output, err := depotOCIApply(manifest)
		Expect(err).NotTo(HaveOccurred(), output)

		cmd := exec.Command("kubectl", "delete", "ociartifact", "e2e-depot-tag-pattern",
			"-n", namespace, "--ignore-not-found")
		_, _ = cmd.CombinedOutput()
	})
})
