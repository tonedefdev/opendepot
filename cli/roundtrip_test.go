package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// roundTripCase is one export harness. Its golden ZIP is applied as shipped, and the registry serves the agent bodies
// from the same ZIP.
type roundTripCase struct {
	target     string
	planner    string
	worker     string
	installed  []string
	hook       string
	format     string
	denyMarker string
}

// hostRewrite sends the HCL's registry host and namespace to the loopback registry, so the exported HCL is used
// without edits.
type hostRewrite struct {
	host string
	base http.RoundTripper
}

func (h hostRewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Host = h.host
	clone.Host = h.host
	clone.URL.Path = strings.Replace(clone.URL.Path, "/opendepot/agents/v1/team/", "/opendepot/agents/v1/acme/", 1)

	return h.base.RoundTrip(clone)
}

// unzipInto extracts every file of the ZIP at zipPath into dir and returns the contents by path.
func unzipInto(t *testing.T, zipPath, dir string) map[string][]byte {
	t.Helper()
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}

	defer r.Close()
	files := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}

		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}

		target := filepath.Join(dir, f.Name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatal(err)
		}

		files[f.Name] = content
	}

	return files
}

// publishRoundTrip seeds the registry with the two agent bodies from the golden ZIP and the standard skill.
func publishRoundTrip(t *testing.T, reg *fakeRegistry, files map[string][]byte, tc roundTripCase) {
	t.Helper()
	reg.publish(t, kindAgent, "public-agent", release{version: "1.0.0", files: map[string]string{"public-agent" + filepath.Ext(tc.planner): string(files[tc.planner])}})
	reg.publish(t, kindAgent, "worker-agent", release{version: "1.0.0", files: map[string]string{"worker-agent" + filepath.Ext(tc.worker): string(files[tc.worker])}})
	reg.publish(t, kindSkill, "public-skill", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})
}

func TestRoundTripAgentAssemblyExport(t *testing.T) {
	cases := []roundTripCase{
		{
			target:     "copilot",
			planner:    ".github/agents/planner.agent.md",
			worker:     ".github/agents/worker.agent.md",
			installed:  []string{".github/agents/planner.agent.md", ".github/agents/worker.agent.md"},
			hook:       ".github/hooks/opendepot.json",
			format:     routeFormatCopilot,
			denyMarker: `"permissionDecision":"deny"`,
		},
		{
			target:     "claude",
			planner:    ".claude/agents/planner.md",
			worker:     ".claude/agents/worker.md",
			installed:  []string{".claude/agents/planner.md", ".claude/agents/worker.md"},
			hook:       ".claude/settings.json",
			format:     routeFormatClaude,
			denyMarker: `"permissionDecision":"deny"`,
		},
		{
			target:     "codex",
			planner:    ".codex/agents/planner.toml",
			worker:     ".codex/agents/worker.toml",
			installed:  []string{".codex/agents/planner.toml", ".codex/agents/worker.toml"},
			hook:       ".codex/hooks.json",
			format:     routeFormatClaude,
			denyMarker: `"permissionDecision":"deny"`,
		},
		{
			target:     "grok",
			planner:    ".grok/agents/planner.md",
			worker:     ".grok/agents/worker.md",
			installed:  []string{".grok/agents/planner.md", ".grok/agents/worker.md"},
			hook:       ".grok/hooks/opendepot.json",
			format:     routeFormatGrok,
			denyMarker: `"decision":"deny"`,
		},
		{
			target:     "antigravity",
			planner:    ".agents/agents/planner.md",
			worker:     ".agents/agents/worker.md",
			installed:  []string{".agents/agents/planner.md", ".agents/agents/worker.md"},
			hook:       ".agents/hooks.json",
			format:     routeFormatGrok,
			denyMarker: `"decision":"deny"`,
		},
		{
			target:     "agents-md",
			planner:    "planner/AGENTS.md",
			worker:     "worker/AGENTS.md",
			installed:  []string{agentsMDFile},
			format:     routeFormatText,
			denyMarker: "deny (link_undeclared)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			isolateHome(t)
			dir := t.TempDir()
			files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), dir)
			hclBefore := readFile(t, filepath.Join(dir, configFileName))

			reg := newFakeRegistry(t)
			publishRoundTrip(t, reg, files, tc)
			a := testApp(reg, dir)
			a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
			if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
				t.Fatalf("apply: %v", err)
			}

			if hclAfter := readFile(t, filepath.Join(dir, configFileName)); hclAfter != hclBefore {
				t.Fatalf("%s changed during apply", configFileName)
			}

			for _, p := range tc.installed {
				if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
					t.Fatalf("missing installed file %s: %v", p, err)
				}
			}

			if tc.hook == "" {
				for _, other := range cases {
					if other.hook == "" {
						continue
					}

					if _, err := os.Stat(filepath.Join(dir, other.hook)); !os.IsNotExist(err) {
						t.Fatalf("agents-md wrote hook file %s: %v", other.hook, err)
					}
				}
			} else if _, err := os.Stat(filepath.Join(dir, tc.hook)); err != nil {
				t.Fatalf("missing hook file %s: %v", tc.hook, err)
			}

			var assembly struct {
				Digest string `json:"digest"`
			}
			if err := json.Unmarshal(files["assembly.json"], &assembly); err != nil {
				t.Fatal(err)
			}

			stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
			a.out, a.errOut = stdout, stderr
			route := func(from, to, link string) (int, error) {
				return a.runAssemblyRoute(context.Background(), routeOptions{
					assembly: filepath.Join(dir, "assembly.json"),
					digest:   assembly.Digest,
					from:     from,
					to:       to,
					link:     link,
					state:    filepath.Join(t.TempDir(), "state.json"),
					format:   tc.format,
				})
			}

			code, err := route("planner", "worker", "delegate-worker")
			if err != nil {
				t.Fatalf("declared handoff: %v", err)
			}

			if out := stdout.String() + stderr.String(); code != 0 || out != "" {
				t.Fatalf("declared handoff: exit %d, output %q; want exit 0 and no output", code, out)
			}

			code, err = route("planner", "notes", "")
			if err != nil {
				t.Fatalf("undeclared handoff: %v", err)
			}

			if out := stdout.String() + stderr.String(); code != 2 || !strings.Contains(out, tc.denyMarker) {
				t.Fatalf("undeclared handoff: exit %d, output %q; want exit 2 with %q", code, out, tc.denyMarker)
			}
		})
	}
}
