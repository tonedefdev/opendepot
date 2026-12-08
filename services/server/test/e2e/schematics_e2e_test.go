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
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	utils "github.com/tonedefdev/opendepot/pkg/testutils"
)

// schematicE2ELocalPort is the local port for the port-forward used by the Schematic write specs.
const schematicE2ELocalPort = 19181

// schematicE2EPortForward keeps a kubectl port-forward to the server Service alive until the returned cancel runs.
func schematicE2EPortForward() context.CancelFunc {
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
				fmt.Sprintf("%d:80", schematicE2ELocalPort),
			)
			cmd.Stdout = GinkgoWriter
			cmd.Stderr = GinkgoWriter
			_ = cmd.Run()
			time.Sleep(200 * time.Millisecond)
		}
	}()

	return cancel
}

// schematicE2EPost sends an unauthenticated POST through the port-forward and returns the status and body.
func schematicE2EPost(path, body string) (int, string) {
	client := &http.Client{Timeout: 10 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", schematicE2ELocalPort, path)

	var (
		status  int
		payload string
	)
	Eventually(func() error {
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")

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
		payload = string(data)

		return nil
	}, 30*time.Second, 1*time.Second).Should(Succeed())

	return status, payload
}

var _ = Describe("Schematic write authorization", Label("schematics"), Ordered, func() {
	var cancelPortForward func()

	BeforeAll(func() {
		chartPath, err := utils.GetChartPath()
		ExpectWithOffset(1, err).NotTo(HaveOccurred())
		serverRepo, serverTag := utils.SplitImageRef(serverImage)

		By("installing the server with Assembly Line and anonymous auth so an unauthenticated Schematic write reaches the authorization check")
		args := []string{
			"upgrade", helmReleaseName, chartPath,
			"--install",
			"--create-namespace",
			"--namespace", namespace,
			"--skip-crds",
			"--set", "monitoring.enabled=false",
			"--set", "monitoring.bundled.enabled=false",
			"--set", "global.image.tag=",
			"--set", "depot.enabled=false",
			"--set", "module.enabled=false",
			"--set", "provider.enabled=false",
			"--set", "version.enabled=false",
			"--set", "scanning.enabled=false",
			"--set", "scanning.providerScanning=false",
			"--set", "server.enabled=true",
			"--set", fmt.Sprintf("server.image.repository=%s", serverRepo),
			"--set", fmt.Sprintf("server.image.tag=%s", serverTag),
			"--set", "valkey.dataStorage.enabled=false",
			"--set", "server.anonymousAuth=true",
			"--set", "assembly.enabled=true",
			"--set", "ui.baseUrl=http://opendepot.localtest.me",
			"--wait",
			"--timeout", "5m",
		}
		args = append(args, utils.CoverageHelmArgs()...)
		cmd := exec.Command("helm", args...)
		_, err = utils.Run(cmd)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to install server with anonymous auth and Assembly Line")

		cancelPortForward = schematicE2EPortForward()
	})

	AfterAll(func() {
		if cancelPortForward != nil {
			cancelPortForward()
		}

		By("uninstalling the server release")
		cmd := exec.Command("helm", "uninstall", helmReleaseName, "--namespace", namespace, "--ignore-not-found")
		_, err := utils.Run(cmd)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to uninstall server release")
	})

	It("denies an anonymous Schematic create with reason anonymous", func() {
		status, body := schematicE2EPost("/opendepot/ui/v1/schematics/"+namespace, `{}`)
		Expect(status).To(Equal(http.StatusForbidden))
		Expect(body).To(ContainSubstring("schematic_write_denied"))
		Expect(body).To(ContainSubstring(`"reason":"anonymous"`))
	})
})
