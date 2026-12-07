package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// entryFixture gives the main checkout runtime configs whose hooks sort after them
// (.claude/skills, .codex/hooks, .agentkit) as well as before (.claude/hooks).
func entryFixture(t *testing.T) (*fixture, []string, []string) {
	f := newFixture(t)
	f.native()
	files := map[string]string{
		".claude/settings.json":           `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"node \"${CLAUDE_PROJECT_DIR}/.claude/hooks/session-init.cjs\""}]}]}}`,
		".claude/hooks/session-init.cjs":  "require('../../.agentkit/adapters/claude.cjs')",
		".claude/scripts/run.sh":          "x",
		".claude/skills/zz-last/SKILL.md": "---\nname: zz-last\n---\n",
		".codex/config.toml":              "[features]\ncodex_hooks = true\n",
		".codex/hooks.json":               `{"hooks":{"SessionStart":[{"command":"node .codex/hooks/run.cjs"}]}}`,
		".codex/hooks/run.cjs":            "x",
		".agentkit/adapters/claude.cjs":   "x",
	}
	for rel, body := range files {
		f.write(filepath.Join(f.repo, rel), body)
	}
	entries := []string{".claude/settings.json", ".codex/config.toml", ".codex/hooks.json"}
	deps := []string{".claude/hooks/session-init.cjs", ".claude/scripts", ".claude/skills/zz-last",
		".claude/skills/ak-cook", ".claude/agents", ".claude/skills/herdr", ".codex/hooks/run.cjs",
		".agentkit/adapters/claude.cjs"}
	return f, entries, deps
}

// checkEntryPointsLast fails when an entry point exists in dir while any path it depends on does
// not: a session starting there would run a hook that is not linked yet.
func checkEntryPointsLast(t *testing.T, dir string, entries, deps []string) {
	t.Helper()
	for _, e := range entries {
		if _, err := os.Lstat(filepath.Join(dir, e)); err != nil {
			continue
		}
		for _, d := range deps {
			if !exists(filepath.Join(dir, d)) {
				t.Errorf("%s exists before %s", e, d)
			}
		}
	}
}

// Fault runs before every filesystem step, so the check sees every state a session starting in
// the worktree could see, and every state a run stopped part way (hook timeout, crash) leaves.
func TestEntryPointsAreLinkedAfterEverythingElse(t *testing.T) {
	f, entries, deps := entryFixture(t)
	e := NewEngine(f.root)
	e.Fault = func(string) error {
		checkEntryPointsLast(t, f.wt, entries, deps)
		return nil
	}
	log := f.linkWith(e, f.wt, LinkOpts{})
	if len(log.Issues) > 0 {
		t.Fatalf("issues: %v", log.Issues)
	}
	for _, rel := range append(entries, deps...) {
		if !exists(filepath.Join(f.wt, rel)) {
			t.Errorf("%s was not linked", rel)
		}
	}
	// The log lists the entry points last too, so `acp link --check` reads in the same order.
	n := len(log.Changes)
	if n < len(entries) {
		t.Fatalf("changes: %v", log.Changes)
	}
	for _, line := range log.Changes[n-len(entries):] {
		rel := strings.TrimPrefix(line, "+ ")
		if !IsEntryPoint(rel) {
			t.Errorf("change %q comes after an entry point: %v", line, log.Changes)
		}
	}
	if again := f.link(f.wt, LinkOpts{}); !clean(again) {
		t.Fatalf("second link is not in sync: %s", lines(again))
	}
}

// Replacing a stale entry-point link swaps it in one rename: the old link is still in place when
// the new one takes over, and no temporary link is left behind.
func TestEntryPointReplaceIsAtomic(t *testing.T) {
	f, _, _ := entryFixture(t)
	// main's settings.json is a link to a versioned file; the worktree links the resolved file.
	mainSettings := filepath.Join(f.repo, ".claude/settings.json")
	f.write(filepath.Join(f.repo, ".claude/settings.v1.json"), "{}")
	os.Remove(mainSettings)
	f.symlink(filepath.Join(f.repo, ".claude/settings.v1.json"), mainSettings)
	f.link(f.wt, LinkOpts{})
	settings := filepath.Join(f.wt, ".claude/settings.json")
	if f.realpath(settings) != f.realpath(filepath.Join(f.repo, ".claude/settings.v1.json")) {
		t.Fatalf("setup: settings.json -> %s", f.realpath(settings))
	}
	// main moves to v2 and drops v1: the worktree's link is now stale and acp replaces it.
	f.write(filepath.Join(f.repo, ".claude/settings.v2.json"), "{}")
	os.Remove(mainSettings)
	f.symlink(filepath.Join(f.repo, ".claude/settings.v2.json"), mainSettings)
	os.Remove(filepath.Join(f.repo, ".claude/settings.v1.json"))
	e := NewEngine(f.root)
	renames := 0
	e.renameLink = func(oldpath, newpath string) error {
		renames++
		if newpath == settings && !lstatIsLink(newpath) {
			t.Error("settings.json went missing before the new link took its place")
		}
		return os.Rename(oldpath, newpath)
	}
	log := f.linkWith(e, f.wt, LinkOpts{})
	if len(log.Issues) > 0 {
		t.Fatalf("issues: %v", log.Issues)
	}
	if renames != 1 {
		t.Fatalf("renames = %d, want 1: %s", renames, lines(log))
	}
	if got := f.realpath(settings); got != f.realpath(mainSettings) {
		t.Fatalf("settings.json -> %s", got)
	}
	for _, name := range sortedNames(filepath.Join(f.wt, ".claude")) {
		if strings.Contains(name, ".acp-tmp-") {
			t.Fatalf("temporary link left behind: %s", name)
		}
	}
}
