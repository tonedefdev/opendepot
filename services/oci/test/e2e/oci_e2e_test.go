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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

var _ = Describe("OCI controller", Label("oci"), Ordered, func() {
	var cancelPortForward func()

	BeforeAll(func() {
		cancelPortForward = ociE2EPortForward()
	})

	AfterAll(func() {
		if cancelPortForward != nil {
			cancelPortForward()
		}
	})

	Context("admission validation", func() {
		It("rejects an OCIArtifact with no source", func() {
			manifest := `
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-no-source
  namespace: ` + namespace + `
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Generic
`
			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("exactly one of mirror, github, or build is required"))
		})

		It("rejects tagPattern combined with versionConstraints", func() {
			manifest := `
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-tag-and-constraints
  namespace: ` + namespace + `
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Helm
    mirror:
      registry: registry.example.com
      repository: charts/demo
    tagPattern: "^v[0-9]+$"
    versionConstraints: ">=1.0.0"
`
			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("tagPattern and versionConstraints are mutually exclusive"))
		})

		It("rejects platforms on a non-Image artifact", func() {
			manifest := `
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-platforms-generic
  namespace: ` + namespace + `
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Generic
    mirror:
      registry: registry.example.com
      repository: files/demo
    platforms:
    - linux/arm64
`
			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("platforms is only valid for Image"))
		})
	})

	Context("OCI Distribution read API", func() {
		It("returns 405 UNSUPPORTED for a push", func() {
			status, body := ociE2ERequest("POST", "/v2/library/e2e-push/blobs/uploads/")
			Expect(status).To(Equal(405))
			Expect(body).To(ContainSubstring("UNSUPPORTED"))
		})
	})

	Context("mirrored upstream", func() {
		BeforeEach(func() {
			if ociUpstreamRegistry == "" {
				Skip("OCI_E2E_UPSTREAM_REGISTRY is not set; mirror specs need a public HTTPS upstream registry")
			}
		})

		It("mirrors a Helm chart and marks the OCIArtifact synced", func() {
			manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-mirror-helm
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Helm
    mirror:
      registry: %s
      repository: charts/e2e-mirror
    versionConstraints: ">=0.0.0"
`, namespace, ociUpstreamRegistry)

			_, err := ociE2EApply(manifest)
			Expect(err).NotTo(HaveOccurred())

			Eventually(func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "ociartifact", "e2e-mirror-helm",
					"-n", namespace, "-o", "jsonpath={.status.synced}")
				out, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(out).To(Equal("true"))
			}, "5m", "5s").Should(Succeed())
		})
	})
})
