package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/agentspec"
	"sigs.k8s.io/yaml"
)

const testSource = "registry.example.com/acme/lint"

const shippedSkillPath = "../docs/guides/opendepot-cli/SKILL.md"

type skillFrontmatter struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// parseSkillFrontmatter decodes the YAML between the opening and closing --- fences of a SKILL.md.
func parseSkillFrontmatter(content string) (skillFrontmatter, error) {
	var fm skillFrontmatter
	const fence = "---\n"
	if !strings.HasPrefix(content, fence) {
		return fm, errors.New("missing opening --- fence")
	}

	rest := content[len(fence):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return fm, errors.New("missing closing --- fence")
	}

	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		return fm, fmt.Errorf("frontmatter is not valid YAML: %w", err)
	}

	return fm, nil
}

func TestShippedSkillFrontmatterIsValid(t *testing.T) {
	content, err := os.ReadFile(shippedSkillPath)
	if err != nil {
		t.Fatalf("read %s: %v", shippedSkillPath, err)
	}

	fm, err := parseSkillFrontmatter(string(content))
	if err != nil {
		t.Fatalf("%s: %v", shippedSkillPath, err)
	}

	if want := filepath.Base(filepath.Dir(shippedSkillPath)); fm.Name != want {
		t.Fatalf("name = %q, want %q", fm.Name, want)
	}

	if strings.TrimSpace(fm.Description) == "" {
		t.Fatal("description is empty")
	}

	if len(fm.Description) > agentspec.MaxDescriptionLength {
		t.Fatalf("description is %d bytes, limit is %d", len(fm.Description), agentspec.MaxDescriptionLength)
	}

	if !strings.Contains(fm.Description, "opendepot suggest") {
		t.Fatalf("description does not tell agents to run opendepot suggest:\n%s", fm.Description)
	}
}

func TestSkillFrontmatterRejectsUnquotedColon(t *testing.T) {
	broken := "---\nname: opendepot-cli\ndescription: Use when: a task needs a skill\n---\n\n# OpenDepot CLI\n"
	if _, err := parseSkillFrontmatter(broken); err == nil {
		t.Fatal("expected an unquoted ': ' in description to fail YAML parsing")
	}

	quoted := strings.Replace(broken, "description: Use when: a task needs a skill", `description: "Use when: a task needs a skill"`, 1)
	fm, err := parseSkillFrontmatter(quoted)
	if err != nil {
		t.Fatalf("quoted description failed to parse: %v", err)
	}

	if fm.Description != "Use when: a task needs a skill" {
		t.Fatalf("description = %q", fm.Description)
	}
}

func TestSkillFrontmatterRequiresFences(t *testing.T) {
	if _, err := parseSkillFrontmatter("name: opendepot-cli\n"); err == nil {
		t.Fatal("expected a missing opening fence to fail")
	}

	if _, err := parseSkillFrontmatter("---\nname: opendepot-cli\n"); err == nil {
		t.Fatal("expected a missing closing fence to fail")
	}
}

func TestAgentsMDMarkersIdempotent(t *testing.T) {
	desired := map[string]string{testSource: canonicalInner("body\n")}
	content := "# Project\n\nUser notes.\n"

	first, err := planAgentsMD(content, desired, nil, false)
	if err != nil {
		t.Fatalf("first plan: %v", err)
	}

	if !strings.HasPrefix(first, content) {
		t.Fatalf("existing content was not preserved:\n%s", first)
	}

	if !strings.Contains(first, agentsBeginPrefix+testSource+agentsMarkerSufx) {
		t.Fatalf("missing begin marker:\n%s", first)
	}

	recorded := map[string]string{}
	h, err := hashBlock(canonicalInner("body\n"))
	if err != nil {
		t.Fatal(err)
	}

	recorded[testSource] = h
	second, err := planAgentsMD(first, desired, recorded, false)
	if err != nil {
		t.Fatalf("second plan: %v", err)
	}

	if second != first {
		t.Fatalf("re-plan changed unchanged content:\n%s\n---\n%s", first, second)
	}

	updated, err := planAgentsMD(first, map[string]string{testSource: canonicalInner("new\n")}, recorded, false)
	if err != nil {
		t.Fatalf("update plan: %v", err)
	}

	if strings.Count(updated, agentsBeginPrefix) != 1 || !strings.Contains(updated, "new\n") || strings.Contains(updated, "body\n") {
		t.Fatalf("block was not updated in place:\n%s", updated)
	}
}

func TestAgentsMDHandEditRequiresForce(t *testing.T) {
	desired := map[string]string{testSource: canonicalInner("body\n")}
	recorded := map[string]string{}
	h, err := hashBlock(canonicalInner("body\n"))
	if err != nil {
		t.Fatal(err)
	}

	recorded[testSource] = h
	first, err := planAgentsMD("", desired, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	edited := strings.Replace(first, "body\n", "hand edit\n", 1)
	if _, err := planAgentsMD(edited, desired, recorded, false); err == nil {
		t.Fatal("expected hand-edited block to fail without force")
	}

	forced, err := planAgentsMD(edited, desired, recorded, true)
	if err != nil {
		t.Fatalf("forced plan: %v", err)
	}

	if !strings.Contains(forced, "body\n") || strings.Contains(forced, "hand edit") {
		t.Fatalf("forced plan did not restore the block:\n%s", forced)
	}
}

func TestAgentsMDRemovesRecordedBlock(t *testing.T) {
	h, err := hashBlock(canonicalInner("body\n"))
	if err != nil {
		t.Fatal(err)
	}

	first, err := planAgentsMD("keep\n", map[string]string{testSource: canonicalInner("body\n")}, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	removed, err := planAgentsMD(first, nil, map[string]string{testSource: h}, false)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(removed, agentsBeginPrefix) || !strings.Contains(removed, "keep") {
		t.Fatalf("block was not removed cleanly:\n%s", removed)
	}
}

func TestAgentsMDUnbalancedMarkersFail(t *testing.T) {
	content := agentsBeginPrefix + testSource + agentsMarkerSufx + "\nbody\n"
	if _, err := planAgentsMD(content, nil, nil, false); err == nil {
		t.Fatal("expected unbalanced markers to fail")
	}
}
