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

		By("enabling Assembly Line and anonymous auth so an unauthenticated Schematic write reaches the authorization check")
		cmd := exec.Command("helm", "upgrade", helmReleaseName, chartPath,
			"--namespace", namespace,
			"--reuse-values",
			"--set", "server.anonymousAuth=true",
			"--set", "assembly.enabled=true",
			"--wait",
			"--timeout", "5m",
		)
		_, err = utils.Run(cmd)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to enable anonymous auth")

		cancelPortForward = schematicE2EPortForward()
	})

	AfterAll(func() {
		if cancelPortForward != nil {
			cancelPortForward()
		}

		chartPath, err := utils.GetChartPath()
		ExpectWithOffset(1, err).NotTo(HaveOccurred())

		By("restoring Assembly Line and anonymous auth to their defaults")
		cmd := exec.Command("helm", "upgrade", helmReleaseName, chartPath,
			"--namespace", namespace,
			"--reuse-values",
			"--set", "server.anonymousAuth=false",
			"--set", "assembly.enabled=false",
			"--wait",
			"--timeout", "5m",
		)
		_, err = utils.Run(cmd)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to restore Assembly Line and anonymous auth")
	})

	It("denies an anonymous Schematic create with reason anonymous", func() {
		status, body := schematicE2EPost("/opendepot/ui/v1/schematics/"+namespace, `{}`)
		Expect(status).To(Equal(http.StatusForbidden))
		Expect(body).To(ContainSubstring("schematic_write_denied"))
		Expect(body).To(ContainSubstring(`"reason":"anonymous"`))
	})
})
