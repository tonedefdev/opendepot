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
	"encoding/json"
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

// assemblyE2ELocalPort is the local port for the port-forward used by the agent assembly specs.
const assemblyE2ELocalPort = 19182

// assemblyE2EPortForward keeps a kubectl port-forward to the server Service alive until the returned cancel runs.
func assemblyE2EPortForward() context.CancelFunc {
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
				fmt.Sprintf("%d:80", assemblyE2ELocalPort),
			)
			cmd.Stdout = GinkgoWriter
			cmd.Stderr = GinkgoWriter
			_ = cmd.Run()
			time.Sleep(200 * time.Millisecond)
		}
	}()

	return cancel
}

// assemblyE2EPost sends an unauthenticated JSON POST through the port-forward and returns the status and body.
func assemblyE2EPost(path, body string) (int, string) {
	client := &http.Client{Timeout: 30 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", assemblyE2ELocalPort, path)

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
	}, 60*time.Second, 2*time.Second).Should(Succeed())

	return status, payload
}

// assemblyE2EGraph returns an agent assembly graph request. Links are JSON fragments appended to the links array.
func assemblyE2EGraph(tutorial bool, nodes, links string) string {
	return fmt.Sprintf(`{"graph":{"nodes":[%s],"links":[%s],"target":"agents-md","tutorial":%t}}`, nodes, links, tutorial)
}

// assemblyE2ENode returns an agent node JSON fragment for the given ID, entry flag, and Agent name.
func assemblyE2ENode(id string, entry bool, name string) string {
	return fmt.Sprintf(`{"id":%q,"kind":"agent","ref":{"namespace":%q,"name":%q,"version":"1.0.0"},"entry":%t,"label":%q}`,
		id, namespace, name, entry, id)
}

// assemblyE2EDelegates returns a delegates link JSON fragment.
func assemblyE2EDelegates(id, from, to string) string {
	return fmt.Sprintf(`{"id":%q,"from":%q,"to":%q,"type":"delegates","mode":"subagent","context":"task-only"}`, id, from, to)
}

var _ = Describe("Agent assembly export and advise", Label("assembly"), Ordered, func() {
	var cancelPortForward func()

	BeforeAll(func() {
		chartPath, err := utils.GetChartPath()
		ExpectWithOffset(1, err).NotTo(HaveOccurred())
		serverRepo, serverTag := utils.SplitImageRef(serverImage)

		By("installing the server with Assembly Line and anonymous auth so unauthenticated agent assembly requests reach the handlers")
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
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to install server with Assembly Line enabled")

		cancelPortForward = assemblyE2EPortForward()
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

	It("should reject an export with a delegate cycle", func() {
		body := assemblyE2EGraph(false,
			assemblyE2ENode("planner", true, "e2e-planner")+","+assemblyE2ENode("worker", false, "e2e-worker"),
			assemblyE2EDelegates("delegate-down", "planner", "worker")+","+assemblyE2EDelegates("delegate-back", "worker", "planner"),
		)

		status, payload := assemblyE2EPost("/opendepot/ui/v1/assembly/agent/export", body)
		Expect(status).To(Equal(http.StatusUnprocessableEntity), payload)
		Expect(payload).To(ContainSubstring("validation_failed"))
		Expect(payload).To(ContainSubstring("delegate_cycle"))
	})

	It("should reject an export with a retry link that exceeds the iteration limit", func() {
		retry := `{"id":"retry-worker","from":"worker","to":"planner","type":"retry","maxIterations":11,"until":"tests pass"}`
		body := assemblyE2EGraph(false,
			assemblyE2ENode("planner", true, "e2e-planner")+","+assemblyE2ENode("worker", false, "e2e-worker"),
			assemblyE2EDelegates("delegate-down", "planner", "worker")+","+retry,
		)

		status, payload := assemblyE2EPost("/opendepot/ui/v1/assembly/agent/export", body)
		Expect(status).To(Equal(http.StatusUnprocessableEntity), payload)
		Expect(payload).To(ContainSubstring("validation_failed"))
		Expect(payload).To(ContainSubstring("retry_iterations"))
	})

	It("should reject an export with a placeholder node", func() {
		placeholder := `{"id":"sample","kind":"agent","ref":{"namespace":"` + namespace + `","name":"e2e-sample","version":"1.0.0"},"entry":false,"label":"sample","placeholder":{"description":"sample agent"}}`
		body := assemblyE2EGraph(true,
			assemblyE2ENode("planner", true, "e2e-planner")+","+placeholder,
			assemblyE2EDelegates("delegate-sample", "planner", "sample"),
		)

		status, payload := assemblyE2EPost("/opendepot/ui/v1/assembly/agent/export", body)
		Expect(status).To(Equal(http.StatusUnprocessableEntity), payload)
		Expect(payload).To(ContainSubstring("validation_failed"))
		Expect(payload).To(ContainSubstring("placeholder_not_exportable"))
	})

	It("should return deterministic advice with a fallback notice when Jev is unavailable", func() {
		body := assemblyE2EGraph(false,
			assemblyE2ENode("planner", true, "e2e-planner")+","+assemblyE2ENode("worker", false, "e2e-worker"),
			assemblyE2EDelegates("delegate-down", "planner", "worker"),
		)

		status, payload := assemblyE2EPost("/opendepot/ui/v1/assembly/agent/advise", body)
		Expect(status).To(Equal(http.StatusOK), payload)

		var advice struct {
			Fallback   bool   `json:"fallback"`
			Notice     string `json:"notice"`
			Advisories []struct {
				LinkID string `json:"linkId"`
				Source string `json:"source"`
			} `json:"advisories"`
		}
		Expect(json.Unmarshal([]byte(payload), &advice)).To(Succeed())
		Expect(advice.Fallback).To(BeTrue())
		Expect(advice.Notice).To(Equal("Jev is unavailable. Advice is deterministic and based on the authored graph only."))
		Expect(advice.Advisories).To(HaveLen(1))
		Expect(advice.Advisories[0].LinkID).To(Equal("delegate-down"))
		Expect(advice.Advisories[0].Source).To(Equal("deterministic"))
	})
})
