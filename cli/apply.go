package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// plannedHook is one project hook file that apply writes after the installs.
type plannedHook struct {
	harness string
	writer  hookWriter
	content []byte
	changed bool
}

// planHooks builds the hook file for each hook block before the first write, so an invalid hook stops apply before
// anything is installed. A hook needs a writer for its harness, and an agent or agent_skill installed for it.
func (a *app) planHooks(hooks []hookEntry, staged []*stagedEntry) ([]plannedHook, error) {
	var plans []plannedHook
	for _, h := range hooks {
		w, ok := hookWriters[h.harness]
		if !ok {
			return nil, fmt.Errorf("hook %q has no writer in this release of opendepot; remove the hook block for %s", h.harness, h.harness)
		}

		if !hasHarnessInstall(staged, h.harness) {
			return nil, fmt.Errorf("hook %q has no agent or agent_skill installed for %s; add %s to the opendepot targets", h.harness, h.harness, h.harness)
		}

		command, err := a.routeCommand(configFileName, w.format, w.runDir)
		if err != nil {
			return nil, fmt.Errorf("hook %q: %w", h.harness, err)
		}

		if err := a.ensureNoSymlinks(w.path); err != nil {
			return nil, err
		}

		existing, err := readOptional(a.path(w.path))
		if err != nil {
			return nil, err
		}

		content, err := w.merge(existing, []string{command})
		if err != nil {
			return nil, fmt.Errorf("hook %q: %w", h.harness, err)
		}

		plans = append(plans, plannedHook{harness: h.harness, writer: w, content: content, changed: !bytes.Equal(existing, content)})
	}

	return plans, nil
}

// hasHarnessInstall reports whether a staged agent or agent_skill installs to the harness.
func hasHarnessInstall(staged []*stagedEntry, harness string) bool {
	for _, s := range staged {
		if s.kind == kindMCP {
			continue
		}

		for _, t := range s.targets {
			if t.label == harness {
				return true
			}
		}
	}

	return false
}

// writeHooks writes the planned hook files. A file whose content is already current is left alone, so a re-apply does
// not touch it.
func (a *app) writeHooks(plans []plannedHook) error {
	st := newStyler(a.out)
	for _, p := range plans {
		if !p.changed {
			continue
		}

		if err := a.ensureNoSymlinks(p.writer.path); err != nil {
			return err
		}

		if err := os.MkdirAll(filepath.Dir(a.path(p.writer.path)), 0o755); err != nil {
			return err
		}

		if err := writeFileNoFollow(a.path(p.writer.path), p.content, 0o644); err != nil {
			return fmt.Errorf("write hook %s: %w", p.writer.path, err)
		}

		fmt.Fprintf(a.out, "%s Wrote %s hook → %s\n", st.paint(ansiGreen, "✓"), p.harness, p.writer.path)
		if p.writer.notice != "" {
			fmt.Fprintf(a.out, "  %s\n", p.writer.notice)
		}
	}

	return nil
}
