package agentassembly

import (
	"regexp"
	"slices"
	"testing"
	"time"
)

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func TestDigestFormat(t *testing.T) {
	digest, err := Digest(baseDoc())
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	if !digestPattern.MatchString(digest) {
		t.Fatalf("digest %q does not match sha256:<64 hex>", digest)
	}
}

func TestDigestIgnoresOrdering(t *testing.T) {
	doc := baseDoc()
	addAgent(&doc, testExtra)
	doc.Links = append(doc.Links, Link{ID: "tool-two", From: testWorker, To: testGitHub, Type: LinkCalls,
		Tools: []string{"get_issue", testTool}})
	findLink(&doc, "calls-github").Tools = []string{testTool, "get_issue"}

	want := mustDigest(t, doc)

	shuffled := doc
	shuffled.Nodes = slices.Clone(doc.Nodes)
	slices.Reverse(shuffled.Nodes)
	shuffled.Links = slices.Clone(doc.Links)
	slices.Reverse(shuffled.Links)
	for i := range shuffled.Links {
		shuffled.Links[i].Tools = slices.Clone(shuffled.Links[i].Tools)
		slices.Reverse(shuffled.Links[i].Tools)
	}

	if got := mustDigest(t, shuffled); got != want {
		t.Fatalf("digest changed with ordering: %s != %s", got, want)
	}
}

func TestDigestIgnoresNilAndEmptySlices(t *testing.T) {
	doc := baseDoc()
	doc.Links = slices.Clone(doc.Links)
	doc.Links[0].Tools = []string{}

	empty := baseDoc()
	if mustDigest(t, doc) != mustDigest(t, empty) {
		t.Fatal("empty and nil slices must produce the same digest")
	}

	noNodes := Document{Target: TargetCopilot, Links: []Link{}}
	nilNodes := Document{Target: TargetCopilot}
	if mustDigest(t, noNodes) != mustDigest(t, nilNodes) {
		t.Fatal("nil and empty node lists must produce the same digest")
	}
}

func TestDigestChangesWithContent(t *testing.T) {
	want := mustDigest(t, baseDoc())

	changes := map[string]func(d *Document){
		"entry":          func(d *Document) { findNode(d, testWorker).Entry = true },
		"max iterations": func(d *Document) { findLink(d, testRetryID).MaxIterations = 4 },
		"until":          func(d *Document) { findLink(d, testRetryID).Until = "reviews pass" },
		"tools":          func(d *Document) { findLink(d, "calls-github").Tools = []string{"other"} },
		"target":         func(d *Document) { d.Target = TargetClaude },
		"tutorial":       func(d *Document) { d.Tutorial = true },
		"mode":           func(d *Document) { findLink(d, testDelegate).Mode = ModeHandoff },
		"context":        func(d *Document) { findLink(d, testDelegate).Context = ContextTaskOnly },
		"outputs": func(d *Document) {
			findLink(d, testDelegate).Outputs = []string{"findings"}
		},
		"group": func(d *Document) { findLink(d, testDelegate).Group = testGroup },
	}

	for name, mutate := range changes {
		doc := baseDoc()
		mutate(&doc)

		if mustDigest(t, doc) == want {
			t.Errorf("digest did not change with %s", name)
		}
	}
}

func TestDigestIgnoresLabelDecisionAndLinkID(t *testing.T) {
	want := mustDigest(t, baseDoc())

	doc := baseDoc()
	findNode(&doc, testWorker).Label = "Other"
	findNode(&doc, testGitHub).Label = "GitHub (UI)"
	findLink(&doc, testDelegate).Decision = &Decision{
		DecidedBy:     DecidedByJev,
		Model:         "gpt-6-luna",
		Probabilities: Probabilities{Subagent: 0.8, Handoff: 0.1, Parallel: 0.1},
		Confidence:    0.8,
		DecidedAt:     time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
	}

	for i := range doc.Links {
		doc.Links[i].ID = "ui-" + doc.Links[i].ID + "-7f3a"
	}

	if got := mustDigest(t, doc); got != want {
		t.Fatalf("label, decision, and link ID must not change the digest: %s != %s", got, want)
	}
}

func TestCanonicalLinkID(t *testing.T) {
	l := Link{ID: "anything", From: testPlanner, To: testWorker, Type: LinkDelegates}

	if got, want := CanonicalLinkID(l), "delegates:planner:worker"; got != want {
		t.Fatalf("CanonicalLinkID = %q, want %q", got, want)
	}
}

func mustDigest(t *testing.T, doc Document) string {

	t.Helper()

	digest, err := Digest(doc)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	return digest
}
