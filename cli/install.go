package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/tonedefdev/opendepot/pkg/agentspec"
	"github.com/tonedefdev/opendepot/pkg/archive"
	"github.com/tonedefdev/opendepot/pkg/mcp"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
)

type applyOptions struct {
	upgrade            bool
	allowYanked        bool
	allowOlderVersions bool
	trustNewKey        bool
	noPrompt           bool
	force              bool
	dryRun             bool
}

// stagedEntry is a fully verified entry whose archive is extracted to a temporary root.
// Nothing under the project is written until every entry in the project has been staged.
type stagedEntry struct {
	entry
	pkgName          string
	version          string
	latest           string
	latestNeedsOlder bool
	pinnedKey        string
	signature        string
	zh               string
	h1               string
	root             string
	targets          []installTarget
	assessment       *opendepotv1alpha1.JevAssessment
	fallback         []unavailableCandidate
	launch           mcp.LaunchDescriptor
	vendorDir        string
	image            bool
	ociReference     string
	ociDigest        string
}

func (s *stagedEntry) bodyPath() string {
	if s.kind == kindSkill {
		return filepath.Join(s.root, "SKILL.md")
	}

	if path, err := agentspec.FindAgentEntry(s.root, s.pkgName); err == nil {
		return path
	}

	return filepath.Join(s.root, s.pkgName+".md")
}

func (a *app) path(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}

	return filepath.Join(a.dir, rel)
}

// ensureNoSymlinks refuses rel when an existing component below the project directory (or below the
// home directory for user-level targets) is a symlink, so reads, writes, and removals cannot be
// redirected outside the install tree.
func (a *app) ensureNoSymlinks(rel string) error {
	base := a.dir
	if filepath.IsAbs(rel) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}

		inHome, err := filepath.Rel(home, filepath.Clean(rel))
		if err != nil || !filepath.IsLocal(inHome) {
			return fmt.Errorf("path %s is outside the home directory", rel)
		}

		base = home
		rel = inHome
	}

	cur := base
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		if err != nil {
			return err
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to follow symlink %s", cur)
		}
	}

	return nil
}

func (a *app) confirm(question string) bool {
	fmt.Fprintf(a.out, "%s [y/N]: ", question)
	line, _ := a.in.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

// safeInstallPath reports whether a lock-recorded or resolved install path is safe to write or
// remove. Relative paths must stay inside the project. Absolute paths are only accepted for the
// user-level layouts <home>/.copilot|.claude|.grok/{skills,agents}/<name>, <home>/.agents/skills/<name>,
// <home>/.codex/agents/<name>.toml, and the user-level MCP config files <home>/.copilot/mcp-config.json,
// <home>/.claude.json, and <home>/.grok/config.toml, so a lock file cannot point removals at arbitrary locations.
func safeInstallPath(p string) bool {
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return filepath.IsLocal(clean) && clean != "." && clean != agentsMDFile
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}

	rel, err := filepath.Rel(home, clean)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}

	slashRel := filepath.ToSlash(rel)
	if slashRel == mcpUserPaths[targetCopilot] || slashRel == mcpUserPaths[targetClaude] || slashRel == mcpUserPaths[targetGrok] {
		return true
	}

	parts := strings.Split(slashRel, "/")
	if len(parts) != 3 {
		return false
	}

	switch parts[0] {
	case copilotHomeDir, claudeHomeDir, grokProjectDir:
		return parts[1] == "skills" || parts[1] == "agents"
	case agentsHomeDir:
		return parts[1] == "skills"
	case codexHomeDir:
		return parts[1] == "agents" && strings.HasSuffix(parts[2], ".toml")
	}

	return false
}

// filterAgentTargets keeps the targets that accept an agent entry's format.
func filterAgentTargets(targets []installTarget, toml bool) []installTarget {
	var kept []installTarget
	for _, t := range targets {
		if agentTargetAccepts(t.label, toml) {
			kept = append(kept, t)
		}
	}

	return kept
}

// agentTargetAccepts reports whether an agent entry of the given format can install to the target. A TOML entry
// is a Codex agent, so it installs only to codex. A Markdown entry never installs to codex, and agents-md would
// write the raw Markdown body into AGENTS.md. A custom path copies the entry file verbatim and accepts any format.
func agentTargetAccepts(label string, toml bool) bool {
	switch label {
	case targetCustom:
		return true
	case targetCodex:
		return toml
	case targetGrok:
		return !toml
	default:
		return !toml
	}
}

func readOptional(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return content, err
}

// sourceError names the source entry that failed. Its detail goes on the lines below, indented.
type sourceError struct {
	source string
	err    error
}

func (e *sourceError) Error() string {
	return e.source + "\n  " + strings.ReplaceAll(e.err.Error(), "\n", "\n  ")
}

func (e *sourceError) Unwrap() error {
	return e.err
}

// chooseVersion reuses the locked version when the lock matches the constraint and --upgrade is not set. A locked
// version that is unavailable is an error here and is never re-resolved, so --allow-older-versions does not
// bypass it. Otherwise it selects a version from the registry response.
func chooseVersion(e entry, resp agentVersionsResponse, prev *lockEntry, opts applyOptions) (versionChoice, error) {
	if prev != nil && !opts.upgrade && prev.Constraints == e.constraint {
		for _, v := range resp.Versions {
			if v.Version != prev.Version {
				continue
			}

			if v.Blocked {
				return versionChoice{}, &blockedVersionError{version: v.Version, reasons: v.BlockReasons, locked: true}
			}

			if v.Yanked && !opts.allowYanked {
				return versionChoice{}, fmt.Errorf("locked version %s is yanked; re-run with --allow-yanked or --upgrade", v.Version)
			}

			return versionChoice{version: prev.Version}, nil
		}

		for _, c := range resp.UnavailableCandidates {
			if c.Version == "" || c.Version != prev.Version {
				continue
			}

			if c.Status == statusBlocked {
				return versionChoice{}, &blockedVersionError{version: c.Version, reasons: c.Reasons, locked: true}
			}

			return versionChoice{}, fmt.Errorf("locked version %s %s; re-run with --upgrade to choose another", c.Version, candidatePhrase(c.Status))
		}
	}

	return selectVersion(resp.Versions, resp.UnavailableCandidates, e.constraint, opts.allowYanked, opts.allowOlderVersions)
}

// stage runs the install verification chain for one entry. It fails before any write on mismatch.
func (a *app) stage(ctx context.Context, regs *registries, tmp string, e entry, targets []installTarget, prev *lockEntry, opts applyOptions) (*stagedEntry, error) {
	src, err := parseSource(e.source)
	if err != nil {
		return nil, err
	}

	reg, err := regs.get(ctx, src.host)
	if err != nil {
		return nil, err
	}

	resp, err := reg.versions(ctx, src, e.kind)
	if err != nil {
		return nil, err
	}

	choice, err := chooseVersion(e, resp, prev, opts)
	if err != nil {
		return nil, err
	}

	chosen := choice.version

	// latest ignores the lock file so the plan can point out a newer remote version. It uses the same decision
	// as apply --upgrade without --allow-older-versions, so the hint never names a version apply would refuse.
	latest, latestNeedsOlder := "", false
	latestChoice, latestErr := selectVersion(resp.Versions, resp.UnavailableCandidates, e.constraint, opts.allowYanked, false)
	var refused *fallbackRefusedError
	switch {
	case latestErr == nil:
		latest = latestChoice.version
	case errors.As(latestErr, &refused):
		latest = refused.chosen
		latestNeedsOlder = true
	}

	meta, err := reg.download(ctx, src, e.kind, chosen)
	if err != nil {
		return nil, err
	}

	if meta.Yanked && !opts.allowYanked {
		return nil, fmt.Errorf("version %s is yanked; re-run with -allow-yanked to install it", chosen)
	}

	if meta.Assessment != nil && meta.Assessment.Blocked {
		return nil, &blockedVersionError{version: chosen, reasons: meta.Assessment.BlockReasons}
	}

	if err := checkProtocols(meta.Protocols); err != nil {
		return nil, err
	}

	if meta.Kind != e.kind.singular() || meta.Name != src.name || meta.Version != chosen {
		return nil, fmt.Errorf("registry metadata does not describe %s@%s", src.name, chosen)
	}

	if e.kind == kindMCP && meta.OCIDigest != "" {
		launch, err := imageLaunch(meta.OCIReference, meta.OCIDigest)
		if err != nil {
			return nil, err
		}

		if prev != nil && prev.Version == chosen && prev.OCIDigest != "" && prev.OCIDigest != meta.OCIDigest {
			return nil, fmt.Errorf("image digest %s does not match the oci_digest recorded in the lock file", meta.OCIDigest)
		}

		return &stagedEntry{
			entry:            e,
			pkgName:          src.name,
			version:          chosen,
			latest:           latest,
			latestNeedsOlder: latestNeedsOlder,
			targets:          targets,
			assessment:       meta.Assessment,
			fallback:         choice.skipped,
			launch:           launch,
			image:            true,
			ociReference:     meta.OCIReference,
			ociDigest:        meta.OCIDigest,
		}, nil
	}

	if meta.SigningKeys == nil {
		return nil, fmt.Errorf("registry advertised no signing keys")
	}

	sumsURL, err := reg.resolve(meta.ShasumsURL)
	if err != nil {
		return nil, err
	}

	sums, err := a.get(ctx, sumsURL, src.host)
	if err != nil {
		return nil, fmt.Errorf("fetch SHA256SUMS: %w", err)
	}

	sigURL, err := reg.resolve(meta.ShasumsSignatureURL)
	if err != nil {
		return nil, err
	}

	sig, err := a.get(ctx, sigURL, src.host)
	if err != nil {
		return nil, fmt.Errorf("fetch SHA256SUMS.sig: %w", err)
	}

	armored := make([]string, 0, len(meta.SigningKeys.GPGPublicKeys))
	for _, k := range meta.SigningKeys.GPGPublicKeys {
		armored = append(armored, k.ASCIIArmor)
	}

	signer, err := verifySHA256SUMS(sums, sig, armored)
	if err != nil {
		return nil, err
	}

	sigHash, err := signatureHash(sig)
	if err != nil {
		return nil, err
	}

	prevPin := ""
	if prev != nil {
		prevPin = prev.SigningKey
	}

	pinned, err := decideSigningKey(e.signingKey, prevPin, signer, opts.trustNewKey, opts.noPrompt, a.confirm)
	if err != nil {
		return nil, err
	}

	signedZH, err := findSHA256SUM(sums, meta.Filename)
	if err != nil {
		return nil, err
	}

	if signedZH != strings.ToLower(meta.Shasum) {
		return nil, fmt.Errorf("download metadata shasum does not match SHA256SUMS")
	}

	archiveURL, err := reg.resolve(meta.DownloadURL)
	if err != nil {
		return nil, err
	}

	data, err := a.fetch(ctx, archiveURL, src.host, maxArchiveBytes)
	if err != nil {
		return nil, fmt.Errorf("download archive: %w", err)
	}

	zh := archive.SHA256Hex(data)
	if zh != signedZH {
		return nil, fmt.Errorf("archive SHA-256 %s does not match signed SHA256SUMS", zh)
	}

	sameVersion := prev != nil && prev.Version == chosen
	if sameVersion && prev.hash("zh:") != "zh:"+zh {
		return nil, fmt.Errorf("archive does not match the zh: hash recorded in the lock file")
	}

	if sameVersion && pinned == prev.SigningKey && prev.Signature != sigHash {
		return nil, fmt.Errorf("SHA256SUMS signature does not match the signature_hash recorded in the lock file")
	}

	root, err := os.MkdirTemp(tmp, "entry-")
	if err != nil {
		return nil, err
	}

	if err := archive.ExtractToDir(data, root); err != nil {
		return nil, fmt.Errorf("extract archive: %w", err)
	}

	h1, err := dirHashTree(root)
	if err != nil {
		return nil, err
	}

	if sameVersion && prev.hash("h1:") != h1 {
		return nil, fmt.Errorf("extracted tree does not match the h1: hash recorded in the lock file")
	}

	staged := &stagedEntry{
		entry:            e,
		pkgName:          src.name,
		version:          chosen,
		latest:           latest,
		latestNeedsOlder: latestNeedsOlder,
		pinnedKey:        pinned,
		signature:        sigHash,
		zh:               "zh:" + zh,
		h1:               h1,
		root:             root,
		targets:          targets,
		fallback:         choice.skipped,
	}

	if staged.kind == kindMCP {
		staged.vendorDir = mcpVendorDir(src, chosen)
		staged.launch, err = readMCPLaunch(root, staged.vendorDir)
		if err != nil {
			return nil, err
		}

		staged.assessment = meta.Assessment
		return staged, nil
	}

	if staged.kind == kindAgent {
		entryPath, err := agentspec.FindAgentEntry(root, src.name)
		if err != nil {
			return nil, err
		}

		staged.targets = filterAgentTargets(targets, filepath.Ext(entryPath) == ".toml")
		if len(staged.targets) == 0 {
			return nil, fmt.Errorf("no install target accepts this agent: a TOML agent installs only to codex, and a Markdown agent installs to copilot, claude, or agents-md; add a matching target or a path on the entry")
		}
	}

	if _, err := os.Stat(staged.bodyPath()); err != nil {
		return nil, fmt.Errorf("archive has no %s", filepath.Base(staged.bodyPath()))
	}

	staged.assessment = meta.Assessment
	return staged, nil
}

// installEntry writes one staged entry to a non-AGENTS.md target. An existing target whose content differs from the
// hash apply last recorded is refused unless force is set.
func (a *app) installEntry(s *stagedEntry, t installTarget, locked string, force bool) error {
	if err := a.ensureNoSymlinks(t.path); err != nil {
		return err
	}

	dst := a.path(t.path)
	if s.kind == kindSkill {
		hash, err := dirHashTree(dst)
		if err == nil && hash == s.h1 {
			return nil
		}

		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}

		if err == nil {
			if err := refuseLocalEdit(t.path, hash, locked, force); err != nil {
				return err
			}
		}

		if err := os.RemoveAll(dst); err != nil {
			return err
		}

		return copyTree(s.root, dst)
	}

	want, err := hashFile(s.bodyPath())
	if err != nil {
		return err
	}

	hash, err := hashFile(dst)
	if err == nil && hash == want {
		return nil
	}

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if err == nil {
		if err := refuseLocalEdit(t.path, hash, locked, force); err != nil {
			return err
		}
	}

	return copyFile(s.bodyPath(), dst, 0o644)
}

// refuseLocalEdit refuses to overwrite an installed target whose hash differs from the hash apply last recorded.
func refuseLocalEdit(path, cur, locked string, force bool) error {
	if cur == locked || force {
		return nil
	}

	return fmt.Errorf("%s was edited locally and would be overwritten; re-run with --force to overwrite it", path)
}

// installClaim is the content that one staged entry writes to an install path.
type installClaim struct {
	source string
	hash   string
}

// claimInstallPath records the content that a staged entry writes to an install path. Two entries may share a
// path only when their content is identical, which is deduplicated. Different content is an error, so one entry
// cannot silently overwrite another.
func claimInstallPath(claims map[string]installClaim, s *stagedEntry, rel string) error {
	hash := s.h1
	if s.kind != kindSkill {
		var err error
		hash, err = hashFile(s.bodyPath())
		if err != nil {
			return err
		}
	}

	key := filepath.Clean(rel)
	if prev, ok := claims[key]; ok {
		if prev.hash != hash {
			return fmt.Errorf("%s: %s is also written by %s with different content", s.source, rel, prev.source)
		}

		return nil
	}

	claims[key] = installClaim{source: s.source, hash: hash}
	return nil
}

// installedHash returns the hash recorded for an installed target.
func (a *app) installedHash(kind entryKind, rel string) (string, error) {
	if kind == kindSkill {
		return dirHashTree(a.path(rel))
	}

	return hashFile(a.path(rel))
}

func (a *app) applyProject(ctx context.Context, opts applyOptions) error {
	if err := a.ensureNoSymlinks(configFileName); err != nil {
		return err
	}

	proj, err := loadConfig(a.path(configFileName))
	if err != nil {
		return err
	}

	if err := a.ensureNoSymlinks(lockFileName); err != nil {
		return err
	}

	prev, err := loadLock(a.path(lockFileName))
	if err != nil {
		return err
	}

	tmp, err := os.MkdirTemp("", "opendepot-apply-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	regs := a.newRegistries()
	var staged []*stagedEntry
	all := append(append([]entry{}, proj.entries...), proj.mcpServers...)
	for _, e := range all {
		if e.kind != kindMCP && e.path == "" && e.scope == scopeUser && slices.Contains(proj.targets, targetAgentsMD) {
			fmt.Fprintf(a.out, "notice: %s: agents-md is project-only and is skipped for scope = \"user\"\n", e.source)
		}

		targets, err := proj.installTargets(e)
		if err != nil {
			return err
		}

		if len(targets) == 0 {
			continue
		}

		var prevEntry *lockEntry
		if le, ok := prev.find(e.source); ok {
			prevEntry = &le
		}

		s, err := a.stage(ctx, regs, tmp, e, targets, prevEntry, opts)
		if err != nil {
			return &sourceError{source: e.source, err: err}
		}

		if s.assessment != nil {
			a.printAssessment(s)
		}

		if len(s.fallback) > 0 {
			printFallbackWarning(a.out, s.source, s.version, s.fallback)
		}

		staged = append(staged, s)
	}

	// Plan every AGENTS.md change and every stale removal before the first write.
	desired := map[string]string{}
	recorded := map[string]string{}
	newPaths := map[string]bool{}
	claims := map[string]installClaim{}
	for _, s := range staged {
		for _, t := range s.targets {
			if t.label == targetAgentsMD {
				body, err := os.ReadFile(s.bodyPath())
				if err != nil {
					return err
				}

				desired[s.source] = canonicalInner(string(body))
				continue
			}

			if s.kind != kindMCP {
				if err := claimInstallPath(claims, s, t.path); err != nil {
					return err
				}
			}

			newPaths[filepath.Clean(t.path)] = true
		}

		if s.kind == kindMCP && !s.image {
			newPaths[filepath.Clean(s.vendorDir)] = true
		}
	}

	var stale []string
	for _, group := range []struct {
		kind    entryKind
		entries []lockEntry
	}{{kindSkill, prev.Skills}, {kindAgent, prev.Agents}, {kindMCP, prev.MCPServers}} {
		for _, e := range group.entries {
			for _, in := range e.Installed {
				if in.Target == targetAgentsMD {
					recorded[e.Source] = in.Hash
					continue
				}

				if !safeInstallPath(in.Path) {
					return fmt.Errorf("lock file records unsafe path %q", in.Path)
				}

				if group.kind == kindMCP && in.Target != targetVendor {
					continue
				}

				if !newPaths[filepath.Clean(in.Path)] {
					stale = append(stale, filepath.Clean(in.Path))
				}
			}
		}
	}

	if err := a.ensureNoSymlinks(agentsMDFile); err != nil {
		return err
	}

	existing, err := readOptional(a.path(agentsMDFile))
	if err != nil {
		return err
	}

	agentsContent, err := planAgentsMD(string(existing), desired, recorded, opts.force)
	if err != nil {
		return err
	}

	for _, s := range staged {
		for _, t := range s.targets {
			if t.label == targetAgentsMD {
				continue
			}

			if !safeInstallPath(t.path) {
				return fmt.Errorf("%s: unsafe install path %q", s.source, t.path)
			}
		}
	}

	hookPlans, err := a.planHooks(proj.hooks, staged)
	if err != nil {
		return err
	}

	if opts.dryRun {
		return a.printPlan(staged, prev, existing, agentsContent, stale, opts.force)
	}

	if err := a.checkOverwrites(staged, prev, opts.force); err != nil {
		return err
	}

	for _, s := range staged {
		if s.kind == kindMCP {
			continue
		}

		le, locked := prev.find(s.source)
		for _, t := range s.targets {
			if t.label == targetAgentsMD {
				continue
			}

			if s.kind == kindSkill {
				changes, err := a.skillChanges(s, t)
				if err != nil {
					return fmt.Errorf("%s: install to %s: %w", s.source, t.path, err)
				}

				if hasFileChanges(changes) {
					fmt.Fprintf(a.out, "  %s  %s\n", s.source, t.path)
					a.printSkillTree(changes)
				}
			}

			if err := a.installEntry(s, t, lockedInstalledHash(le, locked, t.label), opts.force); err != nil {
				return fmt.Errorf("%s: install to %s: %w", s.source, t.path, err)
			}
		}
	}

	if err := a.installMCP(staged, prev); err != nil {
		return err
	}

	for _, p := range stale {
		if err := a.ensureNoSymlinks(p); err != nil {
			return err
		}

		if err := os.RemoveAll(a.path(p)); err != nil {
			return fmt.Errorf("remove stale %s: %w", p, err)
		}
	}

	if agentsContent != string(existing) {
		if err := a.ensureNoSymlinks(agentsMDFile); err != nil {
			return err
		}

		if err := writeFileNoFollow(a.path(agentsMDFile), []byte(agentsContent), 0o644); err != nil {
			return err
		}
	}

	if err := a.writeHooks(hookPlans); err != nil {
		return err
	}

	agentsBlocks, err := parseAgentsBlocks(agentsContent)
	if err != nil {
		return err
	}

	lock := &lockFile{}
	for _, s := range staged {
		if s.kind == kindMCP {
			le, err := a.mcpLockEntry(s)
			if err != nil {
				return fmt.Errorf("%s: %w", s.source, err)
			}

			lock.MCPServers = append(lock.MCPServers, le)
			labels := make([]string, 0, len(le.Installed))
			for _, in := range le.Installed {
				labels = append(labels, in.Target)
			}

			st := newStyler(a.out)
			fmt.Fprintf(a.out, "%s Installed %s@%s → %s\n", st.paint(ansiGreen, "✓"), s.source, s.version, strings.Join(labels, ", "))
			continue
		}

		le := lockEntry{
			Source:      s.source,
			Version:     s.version,
			Constraints: s.constraint,
			SigningKey:  s.pinnedKey,
			Signature:   s.signature,
			Hashes:      []string{s.h1, s.zh},
		}

		sort.Strings(le.Hashes)
		for _, t := range s.targets {
			var hash string
			if t.label == targetAgentsMD {
				hash, err = blockHash(agentsBlocks, s.source)
			} else {
				hash, err = a.installedHash(s.kind, t.path)
			}

			if err != nil {
				return err
			}

			le.Installed = append(le.Installed, lockInstalled{Target: t.label, Path: t.path, Hash: hash})
		}

		if s.kind == kindSkill {
			lock.Skills = append(lock.Skills, le)
		} else {
			lock.Agents = append(lock.Agents, le)
		}

		labels := make([]string, 0, len(s.targets))
		for _, t := range s.targets {
			labels = append(labels, t.label)
		}

		st := newStyler(a.out)
		fmt.Fprintf(a.out, "%s Installed %s@%s → %s\n", st.paint(ansiGreen, "✓"), s.source, s.version, strings.Join(labels, ", "))
	}

	rendered := renderLock(lock)
	existingLock, err := readOptional(a.path(lockFileName))
	if err != nil {
		return err
	}

	if string(existingLock) == string(rendered) {
		return nil
	}

	if err := a.ensureNoSymlinks(lockFileName); err != nil {
		return err
	}

	return writeFileNoFollow(a.path(lockFileName), rendered, 0o644)
}

func blockHash(blocks []agentsBlock, source string) (string, error) {
	for _, b := range blocks {
		if b.source == source {
			return hashBlock(b.inner)
		}
	}

	return "", fmt.Errorf("AGENTS.md has no block for %s", source)
}

// verifyProject checks installed targets against the lock file without touching the network.
func (a *app) verifyProject() error {
	if err := a.ensureNoSymlinks(lockFileName); err != nil {
		return err
	}

	lock, err := loadLock(a.path(lockFileName))
	if err != nil {
		return err
	}

	if _, err := os.Stat(a.path(lockFileName)); err != nil {
		return fmt.Errorf("read %s: %w", lockFileName, err)
	}

	if err := a.ensureNoSymlinks(agentsMDFile); err != nil {
		return err
	}

	agentsContent, err := readOptional(a.path(agentsMDFile))
	if err != nil {
		return err
	}

	blocks, err := parseAgentsBlocks(string(agentsContent))
	if err != nil {
		return err
	}

	var failures []string
	checked := 0
	check := func(kind entryKind, e lockEntry) {
		for _, in := range e.Installed {
			checked++
			if in.Target == targetAgentsMD {
				hash, err := blockHash(blocks, e.Source)
				switch {
				case err != nil:
					failures = append(failures, fmt.Sprintf("%s: AGENTS.md block is missing", e.Source))
				case hash != in.Hash:
					failures = append(failures, fmt.Sprintf("%s: AGENTS.md block was edited by hand", e.Source))
				}

				continue
			}

			if !safeInstallPath(in.Path) {
				failures = append(failures, fmt.Sprintf("%s: unsafe path %q in lock file", e.Source, in.Path))
				continue
			}

			hash, err := a.installedHash(kind, in.Path)
			switch {
			case err != nil:
				failures = append(failures, fmt.Sprintf("%s: %s is missing or unreadable", e.Source, in.Path))
			case hash != in.Hash:
				failures = append(failures, fmt.Sprintf("%s: %s has been modified", e.Source, in.Path))
			}
		}
	}

	for _, e := range lock.Skills {
		check(kindSkill, e)
	}

	for _, e := range lock.Agents {
		check(kindAgent, e)
	}

	for _, e := range lock.MCPServers {
		n, fails := a.verifyMCP(e)
		checked += n
		failures = append(failures, fails...)
	}

	if len(failures) > 0 {
		return fmt.Errorf("verification failed:\n  %s", strings.Join(failures, "\n  "))
	}

	fmt.Fprintf(a.out, "verified %d installed target(s) against %s\n", checked, lockFileName)
	return nil
}

// validatePath runs the local agentspec checks on a SKILL.md, a directory containing one, or an agent file.
func validatePath(out io.Writer, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	target := path
	if info.IsDir() {
		target = filepath.Join(path, "SKILL.md")
	}

	content, err := os.ReadFile(target)
	if err != nil {
		return err
	}

	parse := agentspec.ParseAgent
	if strings.EqualFold(filepath.Base(target), "SKILL.md") {
		parse = agentspec.Parse
	}

	res, err := parse(target, content)
	for _, f := range res.Findings {
		fmt.Fprintf(out, "%s: %s: %s\n", f.Severity, target, f.Title)
	}

	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%s is valid\n", target)
	return nil
}
