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
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

var (
	// ociImage is the OCI controller image to deploy for e2e tests.
	ociImage = "oci-controller:e2e-test"

	// versionImage is the version controller image to deploy for e2e tests.
	versionImage = "version-controller:e2e-test"

	// serverImage is the server image to deploy for e2e tests.
	serverImage = "server:e2e-test"

	// ociUpstreamRegistry is a public HTTPS registry host that the mirror specs pull from. The production upstream
	// client only reaches public HTTPS registries that pass the SSRF dial policy, so the mirror specs are skipped
	// when this is empty.
	ociUpstreamRegistry = os.Getenv("OCI_E2E_UPSTREAM_REGISTRY")
)

const (
	// namespace where the project is deployed in.
	namespace = "opendepot-system"

	// helmReleaseName is the Helm release that owns the OCI, version, and server components.
	helmReleaseName = "opendepot"

	// ociE2ELocalPort is the local port used for kubectl port-forward to the server Service.
	ociE2ELocalPort = 19180
)

// TestE2E runs the end-to-end test suite for the OCI controller.
func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	_, _ = fmt.Fprintf(GinkgoWriter, "Starting opendepot oci e2e test suite\n")
	RunSpecs(t, "oci e2e suite")
}

// ociE2EBuild builds one image from the repository root unless its build context hash is current.
func ociE2EBuild(repoRoot, image, dockerfile string, contextPaths []string, buildArgs ...string) {
	hash, err := utils.ComputeBuildContextHash(repoRoot, contextPaths)
	ExpectWithOffset(2, err).NotTo(HaveOccurred(), "Failed to compute build hash for %s", image)

	if !utils.NeedsRebuild(image, hash) {
		By(fmt.Sprintf("%s image up-to-date, skipping build", image))

		return
	}

	args := []string{"build"}
	for _, arg := range buildArgs {
		args = append(args, "--build-arg", arg)
	}
	args = append(args, "-t", image, "--label", "opendepot.build.hash="+hash, "-f", dockerfile, ".")

	_, err = utils.RunAt(exec.Command("docker", args...), repoRoot)
	ExpectWithOffset(2, err).NotTo(HaveOccurred(), "Failed to build %s", image)
}

var _ = BeforeSuite(func() {
	err := utils.ConfigureKindCluster()
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to configure the Kind kubeconfig")

	repoRoot, err := utils.GetRepoRoot()
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to determine repo root")

	if os.Getenv("SKIP_IMAGE_BUILD") != "true" {
		By("building the OCI controller, version controller, and server images when stale")
		ociE2EBuild(repoRoot, ociImage, "services/oci/Dockerfile", []string{
			"services/oci", "api", "pkg", "go.work", "go.work.sum",
		})
		ociE2EBuild(repoRoot, versionImage, "services/version/Dockerfile", []string{
			"services/version", "api", "pkg", "go.work", "go.work.sum",
		}, "INCLUDE_TRIVY=true", "INCLUDE_TOFU=true")
		ociE2EBuild(repoRoot, serverImage, "services/server/Dockerfile", []string{
			"services/server", "api", "pkg", "go.work", "go.work.sum",
		}, "INCLUDE_TOFU=true")
	} else {
		By("SKIP_IMAGE_BUILD=true: skipping image build, using pre-built images")
	}

	By("loading the OCI controller, version controller, and server images on Kind")
	for _, image := range []string{ociImage, versionImage, serverImage} {
		ExpectWithOffset(1, utils.LoadImageToKindClusterWithName(image)).To(Succeed(), "Failed to load %s", image)
	}

	By("ensuring all chart CRDs are installed")
	allCRDsPath := filepath.Join(repoRoot, "chart", "opendepot", "crds")
	cmd := exec.Command("kubectl", "apply", "--server-side", "--force-conflicts", "-f", allCRDsPath)
	_, err = utils.Run(cmd)
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to apply chart CRDs")

	By("ensuring namespace exists")
	cmd = exec.Command("kubectl", "create", "namespace", namespace)
	_, _ = utils.Run(cmd) // ignore error if namespace already exists

	ociE2EInstall()
})

var _ = AfterSuite(func() {
	if !utils.KindClusterConfigured() {
		return
	}

	ExpectWithOffset(1, utils.CollectCoverage(namespace)).To(Succeed())

	By("uninstalling Helm release to clean up OCI e2e resources")
	cmd := exec.Command("helm", "uninstall", helmReleaseName,
		"--namespace", namespace,
		"--ignore-not-found",
	)
	_, _ = utils.Run(cmd)
})

// ociE2EInstall upgrades the chart with the OCI controller enabled. extraArgs are appended after the base set, so
// callers such as the oci-builds specs can layer a values file or extra --set flags on top.
func ociE2EInstall(extraArgs ...string) {
	chartPath, err := utils.GetChartPath()
	ExpectWithOffset(1, err).NotTo(HaveOccurred())

	ociRepo, ociTag := utils.SplitImageRef(ociImage)
	versionRepo, versionTag := utils.SplitImageRef(versionImage)
	serverRepo, serverTag := utils.SplitImageRef(serverImage)

	args := []string{
		"upgrade", helmReleaseName, chartPath,
		"--install",
		"--create-namespace",
		"--namespace", namespace,
		"--skip-crds",
		"--set", "monitoring.enabled=false",
		"--set", "monitoring.bundled.enabled=false",
		"--set", "depot.enabled=false",
		"--set", "module.enabled=false",
		"--set", "provider.enabled=false",
		"--set", "oci.enabled=true",
		"--set", "oci.image.repository=" + ociRepo,
		"--set", "oci.image.tag=" + ociTag,
		"--set", "version.image.repository=" + versionRepo,
		"--set", "version.image.tag=" + versionTag,
		"--set", "server.anonymousAuth=true",
		"--set", "server.image.repository=" + serverRepo,
		"--set", "server.image.tag=" + serverTag,
		"--set", "storage.filesystem.enabled=true",
		"--set", "storage.filesystem.hostPath=/data/modules",
		"--set", "scanning.cache.accessMode=ReadWriteOnce",
		"--wait",
		"--timeout", "10m",
	}
	if ociUpstreamRegistry != "" {
		args = append(args, "--set", "oci.allowedRegistries[0]="+ociUpstreamRegistry)
	}

	args = append(args, extraArgs...)
	args = append(args, utils.CoverageHelmArgs()...)

	_, err = utils.Run(exec.Command("helm", args...))
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to helm upgrade the OCI controller release")
}

// ociE2EApply applies a manifest through kubectl and returns the combined output.
func ociE2EApply(manifest string) (string, error) {
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)

	return utils.Run(cmd)
}

// ociE2EPortForward keeps a kubectl port-forward to the server Service alive until the returned cancel runs.
func ociE2EPortForward() context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}

			cmd := exec.CommandContext(ctx, "kubectl", "port-forward",
				"-n", namespace,
				"svc/server",
				fmt.Sprintf("%d:80", ociE2ELocalPort),
			)
			cmd.Stdout = GinkgoWriter
			cmd.Stderr = GinkgoWriter
			_ = cmd.Run()
			time.Sleep(200 * time.Millisecond)
		}
	}()

	return cancel
}

// ociE2ERequest sends one request through the port-forward and returns the status and body.
func ociE2ERequest(method, path string) (int, string) {
	client := &http.Client{Timeout: 10 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", ociE2ELocalPort, path)

	var (
		status int
		body   string
	)
	Eventually(func() error {
		req, err := http.NewRequest(method, url, nil)
		if err != nil {
			return err
		}

		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}

		status = resp.StatusCode
		body = string(data)

		return nil
	}, 30*time.Second, 1*time.Second).Should(Succeed())

	return status, body
}
