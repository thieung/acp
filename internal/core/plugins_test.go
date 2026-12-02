package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thieung/acp/internal/testkit"
)

const pstackManifest = `{"id": "demo", "skills": [{"name": "herdr", "runtimes": ["claude", "codex"]}],
  "plugins": [{"name": "pstack@cursor-plugins", "runtime": "claude", "version": "1.0.0",
               "rules": ["pstack-models"]}]}`

// pluginFixture is the demo project declaring pstack@cursor-plugins with one rule, the rule in the
// control plane's rules/, and the marketplace known to Claude Code.
func pluginFixture(t *testing.T) *fixture {
	f := newFixture(t)
	f.manifest(pstackManifest)
	f.write(filepath.Join(f.cp, "rules/pstack-models.md"), "models")
	f.write(filepath.Join(f.home, ".claude/plugins/known_marketplaces.json"), `{"cursor-plugins": {}}`)
	return f
}

func (f *fixture) claudeCalls() string {
	return strings.TrimSpace(f.Read(filepath.Join(f.home, ".fake-claude-calls")))
}

func (f *fixture) registry(entries string) {
	f.write(filepath.Join(f.home, ".claude/plugins/installed_plugins.json"),
		`{"version": 2, "plugins": {"pstack@cursor-plugins": [`+entries+`]}}`)
}

func (f *fixture) syncPlugins(dry bool) *Log {
	log := NewLog("")
	NewEngine(f.root).SyncPlugins(context.Background(), f.project(), f.repo, log, dry)
	return log
}

func TestSyncPluginsInstallsWhenMissing(t *testing.T) {
	f := pluginFixture(t)
	logs := f.syncProject(SyncOpts{Native: true})
	if s := issues(logs); s != "" {
		t.Fatalf("issues: %s", s)
	}
	if got := f.claudeCalls(); got != "plugin install pstack@cursor-plugins --scope project --json" {
		t.Fatalf("claude calls: %q", got)
	}
	s := ReadPluginState(f.project().Plugins()[0], f.repo)
	if !s.OK() {
		t.Fatalf("plugin state after sync: %+v", s)
	}
	if !strings.Contains(strings.Join(logs[0].Changes, "\n"), "+ plugin pstack@cursor-plugins --scope project") {
		t.Fatalf("changes: %v", logs[0].Changes)
	}
	// The worktree gets the plugin through the mirrored settings.json, without a claude call.
	if f.realpath(filepath.Join(f.wt, ".claude/settings.json")) != filepath.Join(f.repo, ".claude/settings.json") {
		t.Fatal("the worktree does not mirror main's .claude/settings.json")
	}
	again := f.syncProject(SyncOpts{Native: true})
	if !allClean(again) {
		t.Fatalf("second sync: %s", lines(again[0]))
	}
	if got := f.claudeCalls(); strings.Count(got, "\n") != 0 {
		t.Fatalf("an enabled plugin ran claude again: %q", got)
	}
}

func TestSyncPluginsEnablesWhenDisabled(t *testing.T) {
	f := pluginFixture(t)
	f.registry(`{"scope": "project", "projectPath": "` + f.repo + `", "version": "1.0.0"}`)
	f.write(filepath.Join(f.repo, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": false}}`)
	log := f.syncPlugins(false)
	if len(log.Issues) > 0 {
		t.Fatalf("issues: %v", log.Issues)
	}
	if got := f.claudeCalls(); got != "plugin enable pstack@cursor-plugins --scope project --json" {
		t.Fatalf("claude calls: %q", got)
	}
	if s := ReadPluginState(f.project().Plugins()[0], f.repo); !s.Enabled {
		t.Fatal("plugin not enabled")
	}
}

func TestSyncPluginsEnabledIsANoOp(t *testing.T) {
	f := pluginFixture(t)
	f.registry(`{"scope": "project", "projectPath": "` + f.repo + `", "version": "1.0.0"}`)
	f.write(filepath.Join(f.repo, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": true}}`)
	log := f.syncPlugins(false)
	if !clean(log) || f.claudeCalls() != "" {
		t.Fatalf("enabled plugin: %s; calls %q", lines(log), f.claudeCalls())
	}
	if len(log.OK) != 1 || log.OK[0] != "plugin pstack@cursor-plugins 1.0.0" {
		t.Fatalf("ok: %v", log.OK)
	}
}

func TestSyncPluginsDryRunOnlyReports(t *testing.T) {
	f := pluginFixture(t)
	before := testkit.Fingerprint(f.repo, f.home, f.wt)
	logs := f.syncProject(SyncOpts{Native: true, Dry: true})
	if f.claudeCalls() != "" {
		t.Fatalf("dry run ran claude: %q", f.claudeCalls())
	}
	changes := strings.Join(logs[0].Changes, "\n")
	for _, want := range []string{"+ plugin pstack@cursor-plugins --scope project", "+ .claude/rules/pstack-models.md"} {
		if !strings.Contains(changes, want) {
			t.Fatalf("dry run does not report %q:\n%s", want, changes)
		}
	}
	after := testkit.Fingerprint(f.repo, f.home, f.wt)
	for p, v := range after {
		if before[p] != v {
			t.Fatalf("dry run changed %s", p)
		}
	}
	if len(before) != len(after) {
		t.Fatal("dry run added or removed files")
	}
}

func TestSyncPluginsLinksAndDropsRules(t *testing.T) {
	f := pluginFixture(t)
	log := f.link(f.repo, LinkOpts{})
	if len(log.Issues) > 0 {
		t.Fatalf("issues: %v", log.Issues)
	}
	dest := filepath.Join(f.repo, ".claude/rules/pstack-models.md")
	if target, _ := os.Readlink(dest); target != filepath.Join(f.cp, "rules/pstack-models.md") {
		t.Fatalf("%s -> %q", dest, target)
	}
	if !clean(f.link(f.repo, LinkOpts{})) {
		t.Fatal("second link pass not clean")
	}
	// The tracked team.md stays; a rule the manifest drops loses its link.
	f.manifest(`{"id": "demo", "plugins": [{"name": "pstack@cursor-plugins"}]}`)
	log = f.link(f.repo, LinkOpts{})
	if f.Exists(dest) || !strings.Contains(strings.Join(log.Changes, "\n"), "- .claude/rules/pstack-models.md") {
		t.Fatalf("dropped rule still linked: %s", lines(log))
	}
	if !f.Exists(filepath.Join(f.repo, ".claude/rules/team.md")) {
		t.Fatal("tracked rule removed")
	}
}

func TestSyncPluginsRuleMissingOrRealFile(t *testing.T) {
	f := pluginFixture(t)
	os.Remove(filepath.Join(f.cp, "rules/pstack-models.md"))
	log := f.link(f.repo, LinkOpts{Dry: true})
	if !strings.Contains(strings.Join(log.Issues, "\n"), "rule 'pstack-models' of plugin pstack@cursor-plugins is missing") {
		t.Fatalf("issues: %v", log.Issues)
	}
	f.write(filepath.Join(f.cp, "rules/pstack-models.md"), "models")
	f.write(filepath.Join(f.repo, ".claude/rules/pstack-models.md"), "own copy")
	log = f.link(f.repo, LinkOpts{})
	if !strings.Contains(strings.Join(log.Issues, "\n"), "is a real file; left alone") ||
		f.Read(filepath.Join(f.repo, ".claude/rules/pstack-models.md")) != "own copy" {
		t.Fatalf("real file: %s", lines(log))
	}
}

func TestSyncPluginsReportsDriftAndUserScope(t *testing.T) {
	f := pluginFixture(t)
	f.registry(`{"scope": "project", "projectPath": "` + f.repo + `", "version": "0.9.0"},
		{"scope": "user", "version": "0.9.0"}`)
	f.write(filepath.Join(f.repo, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": true}}`)
	f.write(filepath.Join(f.home, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": true}}`)
	log := f.syncPlugins(false)
	if f.claudeCalls() != "" {
		t.Fatalf("drift ran claude: %q", f.claudeCalls())
	}
	got := strings.Join(log.Changes, "\n")
	for _, want := range []string{"installed 0.9.0, manifest pins 1.0.0",
		"`claude plugin disable pstack@cursor-plugins --scope user`"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestSyncPluginsWithoutClaudeOrMarketplace(t *testing.T) {
	f := pluginFixture(t)
	t.Setenv("ACP_CLAUDE", filepath.Join(f.base, "bin/no-such-claude"))
	logs := f.syncProject(SyncOpts{Native: true})
	if s := issues(logs); !strings.Contains(s, "the Claude Code CLI `claude` is not on PATH") {
		t.Fatalf("issues: %s", s)
	}
	// The rest of the sync still ran.
	if !f.isLink(filepath.Join(f.repo, ".claude/skills/herdr")) || !f.isLink(filepath.Join(f.repo, ".claude/rules/pstack-models.md")) {
		t.Fatal("a missing claude stopped the rest of the sync")
	}

	t.Setenv("ACP_CLAUDE", f.Claude)
	f.write(filepath.Join(f.home, ".claude/plugins/known_marketplaces.json"), `{"other": {}}`)
	log := f.syncPlugins(false)
	if s := strings.Join(log.Issues, "\n"); !strings.Contains(s, "marketplace 'cursor-plugins' is not added") {
		t.Fatalf("issues: %s", s)
	}
	if f.claudeCalls() != "" {
		t.Fatalf("claude ran without the marketplace: %q", f.claudeCalls())
	}

	// claude's own failure (marketplace unknown to claude) is an issue with its message.
	f.manifest(`{"id": "demo", "plugins": [{"name": "pstack@nowhere"}]}`)
	os.Remove(filepath.Join(f.home, ".claude/plugins/known_marketplaces.json"))
	log = f.syncPlugins(false)
	if s := strings.Join(log.Issues, "\n"); !strings.Contains(s, "`claude plugin install pstack@nowhere` failed (exit 1)") ||
		!strings.Contains(s, "not found") {
		t.Fatalf("issues: %s", s)
	}
}

func TestSyncPluginsUnsupportedRuntime(t *testing.T) {
	f := pluginFixture(t)
	f.manifest(`{"id": "demo", "plugins": [{"name": "pstack@cursor-plugins", "runtime": "codex", "rules": ["pstack-models"]}]}`)
	log := f.syncPlugins(false)
	if s := strings.Join(log.Issues, "\n"); !strings.Contains(s, "runtime 'codex' is not supported") {
		t.Fatalf("issues: %s", s)
	}
	if f.claudeCalls() != "" {
		t.Fatal("unsupported plugin ran claude")
	}
}

func TestStatusNotHealthyWhilePluginMissing(t *testing.T) {
	f := pluginFixture(t)
	f.manifest(`{"id": "demo", "skills": [{"name": "herdr", "runtimes": ["claude", "codex"]}],
  "plugins": [{"name": "pstack@cursor-plugins", "version": "1.0.0", "rules": ["pstack-models"]}]}`)
	e := NewEngine(f.root)
	// Link personal skills and worktrees first, so only the plugin can keep status red.
	e.SyncProject(context.Background(), f.project(), SyncOpts{})
	os.Remove(filepath.Join(f.repo, ".claude/rules/pstack-models.md"))
	info := e.ProjectStatus(f.project())
	notes := strings.Join(info.Strings("notes"), "\n")
	if info.Bool("healthy") || !strings.Contains(notes, "+ plugin pstack@cursor-plugins --scope project") ||
		!strings.Contains(notes, "+ .claude/rules/pstack-models.md") {
		t.Fatalf("status with a missing plugin: healthy=%v notes:\n%s", info.Bool("healthy"), notes)
	}
	if personal := info.Object("personal"); fmtAny(personal, "linked") != fmtAny(personal, "total") {
		t.Fatalf("an unlinked rule counts as a missing personal skill: %v", personal)
	}
	// Installed but disabled is not green either.
	f.registry(`{"scope": "project", "projectPath": "` + f.repo + `", "version": "1.0.0"}`)
	f.link(f.repo, LinkOpts{})
	info = e.ProjectStatus(f.project())
	if notes := strings.Join(info.Strings("notes"), "\n"); info.Bool("healthy") ||
		!strings.Contains(notes, "+ plugin pstack@cursor-plugins: enable --scope project") {
		t.Fatalf("status with a disabled plugin: notes:\n%s", notes)
	}
	// Enabled, at the pin, rules linked: green.
	f.write(filepath.Join(f.repo, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": true}}`)
	e.SyncProject(context.Background(), f.project(), SyncOpts{})
	info = e.ProjectStatus(f.project())
	if !info.Bool("healthy") {
		t.Fatalf("status with the plugin enabled: notes:\n%s", strings.Join(info.Strings("notes"), "\n"))
	}
	pl := info.Array("plugins")
	if len(pl) != 1 || !pl[0].(*Object).Bool("ok") {
		t.Fatalf("plugins: %v", pl)
	}
}

func fmtAny(o *Object, key string) any { v, _ := o.Get(key); return v }

// A .claude/rules folder that is a symlink acp did not make is never written through, but a
// declared rule missing behind it is an issue for sync and keeps status red.
func TestSyncPluginsLinkedRulesFolderCannotHideMissingRule(t *testing.T) {
	f := pluginFixture(t)
	f.registry(`{"scope": "project", "projectPath": "` + f.repo + `", "version": "1.0.0"}`)
	f.write(filepath.Join(f.repo, ".claude/settings.json"), `{"enabledPlugins": {"pstack@cursor-plugins": true}}`)
	e := NewEngine(f.root)
	if s := issues(e.SyncProject(context.Background(), f.project(), SyncOpts{Native: true})); s != "" {
		t.Fatalf("first sync: %s", s)
	}
	if !e.ProjectStatus(f.project()).Bool("healthy") {
		t.Fatal("status not healthy after the first sync")
	}
	// Move .claude/rules outside the checkout without the rule and link it back.
	elsewhere := filepath.Join(f.base, "elsewhere-rules")
	if err := os.Rename(filepath.Join(f.repo, ".claude/rules"), elsewhere); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(elsewhere, "pstack-models.md"))
	f.symlink(elsewhere, filepath.Join(f.repo, ".claude/rules"))

	logs := e.SyncProject(context.Background(), f.project(), SyncOpts{Native: true})
	want := "parent .claude/rules is a symlink acp does not manage; cannot link rule pstack-models"
	if s := issues(logs); !strings.Contains(s, want) {
		t.Fatalf("sync issues: %q", s)
	}
	if f.Exists(filepath.Join(elsewhere, "pstack-models.md")) {
		t.Fatal("acp wrote through the linked rules folder")
	}
	info := e.ProjectStatus(f.project())
	if notes := strings.Join(info.Strings("notes"), "\n"); info.Bool("healthy") || !strings.Contains(notes, want) {
		t.Fatalf("status: healthy=%v notes:\n%s", info.Bool("healthy"), notes)
	}
	// The rule reached through the link is fine.
	f.symlink(filepath.Join(f.cp, "rules/pstack-models.md"), filepath.Join(elsewhere, "pstack-models.md"))
	if s := issues(e.SyncProject(context.Background(), f.project(), SyncOpts{Native: true})); s != "" {
		t.Fatalf("sync with the rule behind the link: %s", s)
	}
	if !e.ProjectStatus(f.project()).Bool("healthy") {
		t.Fatalf("status with the rule behind the link: %v", e.ProjectStatus(f.project()).Strings("notes"))
	}
}
