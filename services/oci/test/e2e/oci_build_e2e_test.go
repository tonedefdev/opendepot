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
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

// ociBuildsNamespace is where the chart renders the build namespace and the ValidatingAdmissionPolicy binding.
const ociBuildsNamespace = "opendepot-builds"

// ociBuildKitImage is the pinned BuildKit image from chart/opendepot/values.yaml. The build admission policy only allows this reference.
const ociBuildKitImage = "moby/buildkit:v0.35.1-rootless@sha256:7d02292556e66feea6d2d89b7ec143503b57e4f59a4efc6b7ece8547e4d3e5be"

// ociBuildE2EOwner is a GitHub owner that the happy-path build spec builds from. It must be in allowedRepoOwners.
var ociBuildE2EOwner = os.Getenv("OCI_BUILD_E2E_REPO_OWNER")

var _ = Describe("oci-builds", Label("oci-builds"), Ordered, func() {
	BeforeAll(func() {
		repoRoot, err := utils.GetRepoRoot()
		Expect(err).NotTo(HaveOccurred())

		valuesPath := filepath.Join(repoRoot, "services", "oci", "test", "e2e", "values-oci-builds-e2e.yaml")
		_, err = os.Stat(valuesPath)
		Expect(err).NotTo(HaveOccurred())

		ociE2EInstall("-f", valuesPath)
	})

	Context("build admission validation", func() {
		It("rejects a build on a non-Image artifact", func() {
			manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-build-helm
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Helm
    build:
      repoOwner: opendepot-e2e
`, namespace)

			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("build is only valid for Image"))
		})

		It("rejects a contextPath that escapes the repository", func() {
			manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-build-context-escape
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Image
    build:
      repoOwner: opendepot-e2e
      contextPath: "../x"
`, namespace)

			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("contextPath must be a relative path without dot segments"))
		})

		It("rejects a reserved BUILDKIT_ build argument", func() {
			manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-build-reserved-arg
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Image
    build:
      repoOwner: opendepot-e2e
      buildArgs:
      - name: BUILDKIT_INLINE_CACHE
        value: "1"
`, namespace)

			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("reserved build argument"))
		})
	})

	Context("build pod admission policy", func() {
		It("denies a privileged build pod", func() {
			manifest := fmt.Sprintf(`
apiVersion: v1
kind: Pod
metadata:
  name: e2e-privileged-build
  namespace: %s
spec:
  serviceAccountName: opendepot-build
  automountServiceAccountToken: false
  containers:
  - name: buildkit
    image: %s
    resources:
      limits:
        cpu: "1"
        memory: 1Gi
        ephemeral-storage: 1Gi
    securityContext:
      privileged: true
      runAsUser: 1000
      readOnlyRootFilesystem: true
      capabilities:
        drop: ["ALL"]
      seccompProfile:
        type: Unconfined
      appArmorProfile:
        type: Unconfined
`, ociBuildsNamespace, ociBuildKitImage)

			output, err := ociE2EApply(manifest)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("privileged containers are not allowed in build pods"))
		})

		It("denies an ephemeral container on a build pod", func() {
			manifest := fmt.Sprintf(`
apiVersion: v1
kind: Pod
metadata:
  name: e2e-ephemeral-build
  namespace: %s
spec:
  serviceAccountName: opendepot-build
  automountServiceAccountToken: false
  containers:
  - name: buildkit
    image: %s
    resources:
      limits:
        cpu: "1"
        memory: 1Gi
        ephemeral-storage: 1Gi
    securityContext:
      runAsUser: 1000
      readOnlyRootFilesystem: true
      capabilities:
        drop: ["ALL"]
      seccompProfile:
        type: Unconfined
      appArmorProfile:
        type: Unconfined
`, ociBuildsNamespace, ociBuildKitImage)

			_, err := ociE2EApply(manifest)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() {
				cmd := exec.Command("kubectl", "delete", "pod", "e2e-ephemeral-build",
					"-n", ociBuildsNamespace, "--ignore-not-found", "--wait=false")
				_, _ = utils.Run(cmd)
			})

			patch := fmt.Sprintf(`{"spec":{"ephemeralContainers":[{"name":"debug","image":%q}]}}`, ociBuildKitImage)
			cmd := exec.Command("kubectl", "patch", "pod", "e2e-ephemeral-build",
				"-n", ociBuildsNamespace, "--subresource=ephemeralcontainers", "--type=merge", "-p", patch)
			output, err := utils.Run(cmd)
			Expect(err).To(HaveOccurred())
			Expect(output).To(ContainSubstring("ephemeral containers are not allowed in build pods"))
		})
	})

	Context("happy-path build", func() {
		BeforeEach(func() {
			if ociBuildE2EOwner == "" {
				Skip("OCI_BUILD_E2E_REPO_OWNER is not set; the happy-path build needs a GitHub owner that is in allowedRepoOwners")
			}
		})

		It("builds an Image from the GitHub source and marks the OCIArtifact synced", func() {
			manifest := fmt.Sprintf(`
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: e2e-build-happy
  namespace: %s
spec:
  versions: []
  ociArtifactConfig:
    artifactType: Image
    platforms:
    - linux/amd64
    build:
      repoOwner: %s
`, namespace, ociBuildE2EOwner)

			_, err := ociE2EApply(manifest)
			Expect(err).NotTo(HaveOccurred())

			Eventually(func(g Gomega) {
				cmd := exec.Command("kubectl", "get", "ociartifact", "e2e-build-happy",
					"-n", namespace, "-o", "jsonpath={.status.synced}")
				out, err := utils.Run(cmd)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(out).To(Equal("true"))
			}, "15m", "10s").Should(Succeed())
		})
	})
})
