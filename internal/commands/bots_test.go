package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/thieung/acp/internal/testkit"
)

// botHomes makes Orca-style bot homes under ~/.orca/bots: scout (claude), verifier (codex) and an
// empty group folder without bot.json, each with the files Orca owns.
func botHomes(t *testing.T, f *testkit.Fixture) (scout, verifier, group string) {
	t.Helper()
	bots := filepath.Join(f.Home, ".orca/bots")
	scout, verifier, group = filepath.Join(bots, "scout"), filepath.Join(bots, "verifier"), filepath.Join(bots, "group-x")
	for home, agent := range map[string]string{scout: "claude", verifier: "codex"} {
		f.Write(filepath.Join(home, "bot.json"), `{"name": "`+filepath.Base(home)+`", "agent": "`+agent+`"}`)
		f.Write(filepath.Join(home, "AGENTS.md"), "# bot\n")
		f.Write(filepath.Join(home, "CLAUDE.md"), "@AGENTS.md\n")
	}
	os.MkdirAll(group, 0o755)
	return scout, verifier, group
}

func botSource(f *testkit.Fixture) string {
	return filepath.Join(f.CP, "runtime/bot-skills/engineer-beta")
}

// botSkill checks that dest is the skill acp makes from src: a real folder with a real copy of
// SKILL.md (Orca links only real folders, Codex skips a symlinked SKILL.md), every other entry
// linked into src, and acp's marker naming src.
func botSkill(t *testing.T, f *testkit.Fixture, dest, src string) {
	t.Helper()
	if !f.IsDir(dest) {
		t.Fatalf("%s is not a real folder", dest)
	}
	md := filepath.Join(dest, "SKILL.md")
	if f.IsLink(md) || f.Read(md) != f.Read(filepath.Join(src, "SKILL.md")) {
		t.Fatalf("%s is not a copy of %s/SKILL.md", md, src)
	}
	if !strings.Contains(f.Read(filepath.Join(dest, ".acp-bot-skill.json")), `"source": "`+src+`"`) {
		t.Fatalf("%s has no marker naming %s", dest, src)
	}
	entries, _ := os.ReadDir(src)
	for _, en := range entries {
		if en.Name() == "SKILL.md" {
			continue
		}
		if got, _ := os.Readlink(filepath.Join(dest, en.Name())); got != filepath.Join(src, en.Name()) {
			t.Fatalf("%s/%s -> %q, want a link into %s", dest, en.Name(), got, src)
		}
	}
}

func TestBotsAddPreviewsThenInstallsSkillsOnlyAndLinksEachRuntime(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, group := botHomes(t, f)
	owned := testkit.Fingerprint(filepath.Join(scout, "bot.json"), filepath.Join(scout, "AGENTS.md"),
		filepath.Join(verifier, "bot.json"), filepath.Join(verifier, "CLAUDE.md"))

	r := mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots"))
	if !strings.Contains(r.stdout, "+ discover ~/.orca/bots") || !strings.Contains(r.stdout, "preview") {
		t.Fatalf("preview:\n%s", r.stdout)
	}
	if f.Exists(filepath.Join(f.CP, "bot-homes.json")) || f.Exists(botSource(f)) {
		t.Fatal("the preview wrote something")
	}

	r = mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	cfg := readMap(t, filepath.Join(f.CP, "bot-homes.json"))
	if d, _ := cfg["discover"].([]any); len(d) != 1 || d[0] != "~/.orca/bots" {
		t.Fatalf("bot-homes.json: %v", cfg)
	}
	calls := f.Read(filepath.Join(botSource(f), ".ak-calls"))
	if strings.Count(calls, "kit init engineer") != 2 {
		t.Fatalf("want one ak kit init per target in the source folder, got:\n%s\n%s", calls, r.stdout)
	}
	botSkill(t, f, filepath.Join(scout, "skills/ak-cook"), filepath.Join(botSource(f), ".claude/skills/ak-cook"))
	botSkill(t, f, filepath.Join(verifier, "skills/ak-cook"), filepath.Join(botSource(f), ".agents/skills/ak-cook"))
	for _, home := range []string{scout, verifier} {
		for _, p := range []string{".claude", ".agents", ".codex", ".agentkit", "skills/planner.md"} {
			if f.Exists(filepath.Join(home, p)) {
				t.Fatalf("%s has %s; bot homes get skills only", home, p)
			}
		}
	}
	if f.Exists(filepath.Join(group, "skills")) {
		t.Fatal("a folder without bot.json got skills")
	}
	after := testkit.Fingerprint(filepath.Join(scout, "bot.json"), filepath.Join(scout, "AGENTS.md"),
		filepath.Join(verifier, "bot.json"), filepath.Join(verifier, "CLAUDE.md"))
	for p, sum := range owned {
		if after[p] != sum {
			t.Fatalf("%s changed", p)
		}
	}
	// A second sync has nothing to do.
	r = mustOK(t, acp(t, f, "", "bots", "sync"))
	if strings.Contains(r.stdout, "change(s)") {
		t.Fatalf("second sync changed something:\n%s", r.stdout)
	}
}

func TestBotsSyncAddsRefreshesAndRemovesOnlyItsOwnSkills(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	src := filepath.Join(botSource(f), ".claude/skills")
	home := filepath.Join(scout, "skills")

	// A new kit skill arrives with its other files linked; things acp did not make stay as they are.
	f.Write(filepath.Join(src, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\nv1\n")
	f.Write(filepath.Join(src, "ak-plan/references/flow.md"), "flow")
	f.Write(filepath.Join(src, "ak-ship/SKILL.md"), "---\nname: ak-ship\n---\n")
	f.Write(filepath.Join(home, "ak-ship/SKILL.md"), "my own copy")
	f.Write(filepath.Join(home, "notes/SKILL.md"), "the bot's own skill")
	elsewhere := filepath.Join(f.Base, "elsewhere/ak-help")
	f.Write(filepath.Join(elsewhere, "SKILL.md"), "x")
	f.Symlink(elsewhere, filepath.Join(home, "ak-help"))
	keep := func() map[string]string {
		return testkit.Fingerprint(filepath.Join(home, "ak-ship"), filepath.Join(home, "notes"), filepath.Join(home, "ak-help"))
	}
	before := keep()

	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "skills/ak-ship is a folder acp did not make; left alone") {
		t.Fatalf("want exit 1 and the real folder reported:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(home, "ak-plan"), filepath.Join(src, "ak-plan"))
	for p, sum := range keep() {
		if before[p] != sum {
			t.Fatalf("%s changed", p)
		}
	}
	os.RemoveAll(filepath.Join(home, "ak-ship"))

	// A new SKILL.md in the source is copied again; one changed by hand is reported and kept.
	f.Write(filepath.Join(src, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\nv2\n")
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !strings.Contains(r.stdout, "~ scout: ak-plan") {
		t.Fatalf("refresh:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(home, "ak-plan"), filepath.Join(src, "ak-plan"))
	f.Write(filepath.Join(home, "ak-plan/SKILL.md"), "edited by hand")
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "has a SKILL.md changed by hand") ||
		f.Read(filepath.Join(home, "ak-plan/SKILL.md")) != "edited by hand" {
		t.Fatalf("hand edit:\n%s", r.stdout)
	}
	os.RemoveAll(filepath.Join(home, "ak-plan"))

	// A link is never acp's, even one into the bot source named like the skill: the wanted name is
	// blocked with the way out and the link stays. Once it is removed, sync makes acp's folder. A
	// skill the kit dropped stays and is reported while skills ("all") still selects it, and goes
	// once bot-homes.json excludes it.
	os.RemoveAll(filepath.Join(home, "ak-cook"))
	old := filepath.Join(f.CP, "runtime/bot-skills/engineer-stable/.claude/skills/ak-cook")
	f.Write(filepath.Join(old, "SKILL.md"), "old")
	f.Symlink(old, filepath.Join(home, "ak-cook"))
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "ak-cook is a link acp did not make (to get acp's copy: rm "+filepath.Join(home, "ak-cook")+", then acp bots sync); left alone") ||
		!f.IsLink(filepath.Join(home, "ak-cook")) {
		t.Fatalf("a link into the bot source must be blocked:\n%s", r.stdout)
	}
	os.Remove(filepath.Join(home, "ak-cook"))
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	botSkill(t, f, filepath.Join(home, "ak-cook"), filepath.Join(src, "ak-cook"))
	os.RemoveAll(filepath.Join(src, "ak-plan"))
	plan := testkit.Fingerprint(filepath.Join(home, "ak-plan"))
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || strings.Contains(r.stdout, "- scout: ak-plan") || !strings.Contains(r.stdout,
		"scout: ak-plan is selected but the engineer source install for claude-code does not have it; kept (drop it from skills or add it to exclude to remove it)") {
		t.Fatalf("a skill the kit dropped while still selected:\n%s", r.stdout)
	}
	sameTree(t, plan, filepath.Join(home, "ak-plan"))
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-plan"]}}`)
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !strings.Contains(r.stdout, "- scout: ak-plan") || f.Exists(filepath.Join(home, "ak-plan")) {
		t.Fatalf("the excluded skill is still there:\n%s", r.stdout)
	}

	// A selection narrows the skills; the excluded real folder stops counting as blocked, and a
	// Claude-only skill (ak-team) is no problem for the codex bot.
	os.RemoveAll(filepath.Join(home, "ak-ship"))
	f.Write(filepath.Join(home, "ak-ship/SKILL.md"), "my own copy")
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": ["ak-cook", "ak-ship", "ak-team"], "exclude": ["ak-ship"]}}`)
	f.Write(filepath.Join(src, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\n")
	f.Write(filepath.Join(src, "ak-team/SKILL.md"), "---\nname: ak-team\n---\n")
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if f.Exists(filepath.Join(home, "ak-plan")) || !f.IsDir(filepath.Join(home, "ak-cook")) ||
		!f.IsDir(filepath.Join(home, "ak-team")) || f.Exists(filepath.Join(verifier, "skills/ak-team")) {
		t.Fatalf("selection not applied:\n%s", r.stdout)
	}
	// A skill acp made that someone put a file into stays when the selection drops it.
	f.Write(filepath.Join(home, "ak-team/mine.md"), "mine")
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": ["ak-cook", "ak-typo"]}}`)
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "ak-typo is not in the engineer kit") ||
		!strings.Contains(r.stdout, "has mine.md, which acp did not make") || !f.Exists(filepath.Join(home, "ak-team/mine.md")) {
		t.Fatalf("an unknown skill and a foreign file must be reported:\n%s", r.stdout)
	}
}

func TestBotsStatusDoctorAndScanReportDriftUntilSyncAll(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)

	code, data := acpJSON(t, f, "bots")
	if code != 0 {
		t.Fatalf("bots status exit %d", code)
	}
	bh := data["bot_homes"].(map[string]any)
	homes := bh["homes"].([]any)
	if len(homes) != 2 || bh["healthy"] != false {
		t.Fatalf("bot_homes: %v", bh)
	}
	if targets := bh["targets"].([]any); len(targets) != 2 {
		t.Fatalf("targets %v", targets)
	}

	r := acp(t, f, "", "doctor")
	if r.code != 1 || !strings.Contains(r.stdout, "BOT HOMES") || !strings.Contains(r.stdout, "fix: acp bots sync") {
		t.Fatalf("doctor:\n%s", r.stdout)
	}
	_, scan := acpJSON(t, f, "scan", "--module", "hooks")
	codes := map[string]string{}
	for _, it := range scan["findings"].([]any) {
		fd := it.(map[string]any)
		cmd := ""
		if fix, ok := fd["fix"].(map[string]any); ok {
			cmd = fix["command"].(string)
		}
		codes[fd["code"].(string)] = cmd
	}
	if codes["bot_source_outdated"] != "acp bots sync" {
		t.Fatalf("scan findings: %v", codes)
	}
	if f.Exists(botSource(f)) || f.Exists(filepath.Join(scout, "skills")) {
		t.Fatal("status, doctor or scan wrote something")
	}

	mustOK(t, acp(t, f, "", "sync", "--all"))
	if !f.IsDir(filepath.Join(scout, "skills/ak-cook")) || !f.IsDir(filepath.Join(verifier, "skills/ak-cook")) {
		t.Fatal("sync --all did not fill the bot homes")
	}
	if r := acp(t, f, "", "doctor"); r.code != 0 {
		t.Fatalf("doctor after sync --all:\n%s", r.stdout)
	}

	// A skill that goes missing is drift again.
	os.RemoveAll(filepath.Join(scout, "skills/ak-cook"))
	if r := acp(t, f, "", "doctor"); r.code != 1 || !strings.Contains(r.stdout, "+ add ak-cook") {
		t.Fatalf("doctor with a missing link:\n%s", r.stdout)
	}
	_, scan = acpJSON(t, f, "scan", "--module", "hooks")
	found := false
	for _, it := range scan["findings"].([]any) {
		fd := it.(map[string]any)
		if fd["code"] == "bot_links_drift" && fd["params"].(map[string]any)["home"] == scout {
			found = fd["fix"].(map[string]any)["preview"] == "acp bots sync --dry-run"
		}
	}
	if !found {
		t.Fatalf("no bot_links_drift for %s: %v", scout, scan["findings"])
	}
}

func TestBotsRemoveSkipsADiscoveredHomeAndTakesItsLinksOut(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	f.Write(filepath.Join(scout, "skills/notes/SKILL.md"), "the bot's own skill")
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))

	r := mustOK(t, acp(t, f, "", "bots", "remove", scout))
	if !strings.Contains(r.stdout, "+ skip ~/.orca/bots/scout") || !f.IsDir(filepath.Join(scout, "skills/ak-cook")) {
		t.Fatalf("preview:\n%s", r.stdout)
	}
	mustOK(t, acp(t, f, "", "bots", "remove", scout, "--apply"))
	if f.Exists(filepath.Join(scout, "skills/ak-cook")) || !f.Exists(filepath.Join(scout, "skills/notes/SKILL.md")) {
		t.Fatal("remove must take out acp's links and only those")
	}
	if !f.IsDir(filepath.Join(verifier, "skills/ak-cook")) {
		t.Fatal("remove touched another home")
	}
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if f.Exists(filepath.Join(scout, "skills/ak-cook")) {
		t.Fatalf("a skipped home was linked again:\n%s", r.stdout)
	}
	// Adding it back clears the skip.
	mustOK(t, acp(t, f, "", "bots", "add", scout, "--apply"))
	botSkill(t, f, filepath.Join(scout, "skills/ak-cook"), filepath.Join(botSource(f), ".claude/skills/ak-cook"))
}

func TestBotsRefuseWhatIsNotABotHomeAndSymlinkedSkillFolders(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, group := botHomes(t, f)
	if r := acp(t, f, "", "bots", "add", group, "--apply"); r.code == 0 || !strings.Contains(r.stderr, "no bot.json") {
		t.Fatalf("add without bot.json: %d %s", r.code, r.stderr)
	}
	shared := filepath.Join(f.Base, "shared-skills")
	os.MkdirAll(shared, 0o755)
	f.Symlink(shared, filepath.Join(scout, "skills"))
	r := acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply")
	if r.code != 1 || !strings.Contains(r.stdout, "is a symlink; acp does not write through it") {
		t.Fatalf("symlinked skills folder:\n%s", r.stdout)
	}
	if entries, _ := os.ReadDir(shared); len(entries) != 0 {
		t.Fatal("acp wrote through the symlinked skills folder")
	}
}

func TestUpgradePinsAndRefreshesTheBotSource(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	// No project uses the kit: the bot source alone keeps it in the pin.
	os.Remove(filepath.Join(f.CP, "projects/demo.json"))
	f.Overlay(map[string]string{})
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)
	mustOK(t, acp(t, f, "", "upgrade", "--skip-binary", "--version", "3.0.0-beta.40"))
	if v := pinOf(t, f, "beta", "engineer"); v != "3.0.0-beta.40" {
		t.Fatalf("pin %v", v)
	}
	manifest := readMap(t, filepath.Join(botSource(f), ".agentkit/adapters/claude-code/engineer/.agentkit/install-manifest.json"))
	if v := manifest["provenance"].(map[string]any)["registry_version"]; v != "3.0.0-beta.40" {
		t.Fatalf("source at %v", v)
	}
	if !f.IsDir(filepath.Join(scout, "skills/ak-cook")) {
		t.Fatal("upgrade did not fill the bot home")
	}
}

// antigravityHome makes an Orca bot home whose bot.json says antigravity, with a skill Orca linked
// into its .agents/skills (Antigravity's own skills folder) that acp must leave alone.
func antigravityHome(t *testing.T, f *testkit.Fixture) (home, orcaSkill string) {
	t.Helper()
	home = filepath.Join(f.Home, ".orca/bots/reviewer")
	f.Write(filepath.Join(home, "bot.json"), `{"name": "reviewer", "agent": "antigravity"}`)
	f.Write(filepath.Join(home, "AGENTS.md"), "# bot\n")
	lib := filepath.Join(f.Base, "library/autoreview")
	f.Write(filepath.Join(lib, "SKILL.md"), "---\nname: autoreview\n---\n")
	orcaSkill = filepath.Join(home, ".agents/skills/autoreview")
	f.Symlink(lib, orcaSkill)
	return home, orcaSkill
}

// botHomeJSON is one home of `acp bots --json`.
func botHomeJSON(t *testing.T, data map[string]any, name string) map[string]any {
	t.Helper()
	for _, it := range data["bot_homes"].(map[string]any)["homes"].([]any) {
		if h := it.(map[string]any); h["name"] == name {
			return h
		}
	}
	t.Fatalf("no home %s in %v", name, data["bot_homes"])
	return nil
}

func TestBotsAntigravityHomeGetsCodexSkillsInItsAgentsFolder(t *testing.T) {
	f := testkit.NewParallel(t)
	botHomes(t, f)
	home, orcaSkill := antigravityHome(t, f)
	folder := filepath.Join(home, ".agents/skills")
	src := filepath.Join(botSource(f), ".agents/skills")

	// The preview names the home and its agent and writes nothing.
	r := mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots"))
	if !strings.Contains(r.stdout, "home ~/.orca/bots/reviewer antigravity") {
		t.Fatalf("preview:\n%s", r.stdout)
	}
	if f.Exists(filepath.Join(folder, "ak-cook")) || f.Exists(botSource(f)) {
		t.Fatal("the preview wrote something")
	}

	r = mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	if strings.Contains(r.stdout, "is not claude") {
		t.Fatalf("antigravity reported as unsupported:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(folder, "ak-cook"), filepath.Join(src, "ak-cook"))
	for _, p := range []string{"skills", ".claude", ".codex", ".agentkit"} {
		if f.Exists(filepath.Join(home, p)) {
			t.Fatalf("%s has %s; an antigravity home gets .agents/skills only", home, p)
		}
	}
	if got, _ := os.Readlink(orcaSkill); got != filepath.Join(f.Base, "library/autoreview") {
		t.Fatalf("Orca's skill link changed: %q", got)
	}

	code, data := acpJSON(t, f, "bots")
	h := botHomeJSON(t, data, "reviewer")
	if code != 0 || h["runtime"] != "antigravity" || h["skills_folder"] != folder || h["problem"] != nil ||
		h["ok"] != true || h["wanted"].(float64) == 0 || h["linked"] != h["wanted"] || data["bot_homes"].(map[string]any)["healthy"] != true {
		t.Fatalf("bots --json after sync: %v", h)
	}
	r = mustOK(t, acp(t, f, "", "bots"))
	if !strings.Contains(r.stdout, "reviewer  antigravity  1/1") || strings.Contains(r.stdout, "! ") {
		t.Fatalf("bots status:\n%s", r.stdout)
	}
	if r := mustOK(t, acp(t, f, "", "bots", "sync")); strings.Contains(r.stdout, "change(s)") {
		t.Fatalf("second sync changed something:\n%s", r.stdout)
	}
}

func TestBotsAntigravityDriftIsReportedAndSynced(t *testing.T) {
	f := testkit.NewParallel(t)
	home, orcaSkill := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	folder := filepath.Join(home, ".agents/skills")
	src := filepath.Join(botSource(f), ".agents/skills")

	// Missing: a skill the kit has that the home lacks.
	f.Write(filepath.Join(src, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\n")
	f.Write(filepath.Join(src, "ak-plan/references/flow.md"), "flow")
	// Extra: a skill acp made that the kit dropped (kept and reported while skills is "all"), and a
	// wanted name held by a link acp did not make.
	f.Write(filepath.Join(src, "ak-old/SKILL.md"), "---\nname: ak-old\n---\n")
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	os.RemoveAll(filepath.Join(src, "ak-old"))
	// Wrong source: acp's folder whose marker names another copy of the skill (here the Claude Code
	// one), as when the home was synced from another source.
	marker := filepath.Join(folder, "ak-cook/.acp-bot-skill.json")
	f.Write(marker, strings.Replace(f.Read(marker), filepath.Join(src, "ak-cook"), filepath.Join(botSource(f), ".claude/skills/ak-cook"), 1))
	f.Write(filepath.Join(src, "ak-ship/SKILL.md"), "---\nname: ak-ship\n---\n")
	elsewhere := filepath.Join(f.Base, "elsewhere/ak-ship")
	f.Write(filepath.Join(elsewhere, "SKILL.md"), "x")
	f.Symlink(elsewhere, filepath.Join(folder, "ak-ship"))
	os.RemoveAll(filepath.Join(folder, "ak-plan"))

	before := testkit.Fingerprint(home)
	oldSkill := testkit.Fingerprint(filepath.Join(folder, "ak-old"))
	code, data := acpJSON(t, f, "bots")
	h := botHomeJSON(t, data, "reviewer")
	list := func(k string) string { return fmt.Sprint(h[k]) }
	if code != 0 || h["ok"] != false || list("missing") != "[ak-plan]" || list("outdated") != "[ak-cook]" ||
		list("stale") != "[]" || list("unsourced") != "[ak-old]" || list("blocked") != "[ak-ship]" || h["linked"].(float64) != 0 || h["wanted"].(float64) != 3 {
		t.Fatalf("drift: %v", h)
	}
	r := mustOK(t, acp(t, f, "", "bots"))
	for _, want := range []string{"reviewer  antigravity  0/3", "+ add ak-plan", "~ refresh ak-cook",
		"! ak-old is selected but the engineer source does not have it; kept (drop it from skills or add it to exclude to remove it)",
		"! .agents/skills/ak-ship holds something acp did not make"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("bots status lacks %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "remove acp's ak-old") {
		t.Fatalf("bots status plans to remove a selected skill:\n%s", r.stdout)
	}
	code, data = acpJSON(t, f, "bots", "sync", "--dry-run", "--offline")
	if code != 1 || botHomeJSON(t, data, "reviewer")["ok"] != false {
		t.Fatalf("dry run: %d %v", code, data)
	}
	after := testkit.Fingerprint(home)
	for p, sum := range before {
		if after[p] != sum {
			t.Fatalf("status or the dry run changed %s", p)
		}
	}
	if len(after) != len(before) {
		t.Fatal("status or the dry run added a file")
	}

	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "ak-ship is a link acp did not make (to get acp's copy: rm ") {
		t.Fatalf("sync with a foreign link:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(folder, "ak-plan"), filepath.Join(src, "ak-plan"))
	botSkill(t, f, filepath.Join(folder, "ak-cook"), filepath.Join(src, "ak-cook"))
	if !strings.Contains(r.stdout, "reviewer: ak-old is selected but the engineer source install for codex does not have it; kept") ||
		strings.Contains(r.stdout, "- reviewer: ak-old") || !f.IsLink(filepath.Join(folder, "ak-ship")) || !f.IsLink(orcaSkill) {
		t.Fatalf("after sync:\n%s", r.stdout)
	}
	sameTree(t, oldSkill, filepath.Join(folder, "ak-old"))

	// Once bot-homes.json excludes it, the skill the kit dropped goes.
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-old"]}}`)
	r = acp(t, f, "", "bots", "sync", "--offline")
	if !strings.Contains(r.stdout, "- reviewer: ak-old") || f.Exists(filepath.Join(folder, "ak-old")) || !f.IsLink(orcaSkill) {
		t.Fatalf("after excluding ak-old:\n%s", r.stdout)
	}
}

func TestBotsRemoveTakesAcpSkillsOutOfAnAntigravityHome(t *testing.T) {
	f := testkit.NewParallel(t)
	home, orcaSkill := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	acpSkill := filepath.Join(home, ".agents/skills/ak-cook")

	code, data := acpJSON(t, f, "bots", "remove", home)
	if code != 0 || fmt.Sprint(data["unlinked"]) != "["+acpSkill+"]" || data["applied"] != false || !f.IsDir(acpSkill) {
		t.Fatalf("preview: %d %v", code, data)
	}
	mustOK(t, acp(t, f, "", "bots", "remove", home, "--apply"))
	if f.Exists(acpSkill) || !f.IsLink(orcaSkill) {
		t.Fatal("remove must take out acp's skills and only those")
	}
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if f.Exists(acpSkill) {
		t.Fatal("a skipped home got skills again")
	}
}

func TestBotsLeaveUnknownAgentsAndSymlinkedAgentsFoldersAlone(t *testing.T) {
	f := testkit.NewParallel(t)
	home, _ := antigravityHome(t, f)
	other := filepath.Join(f.Home, ".orca/bots/oddbot")
	f.Write(filepath.Join(other, "bot.json"), `{"name": "oddbot", "agent": "gemini"}`)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)
	// An .agents folder that is a link elsewhere: acp must not write through it.
	shared := filepath.Join(f.Base, "shared-agents")
	os.MkdirAll(shared, 0o755)
	os.RemoveAll(filepath.Join(home, ".agents"))
	f.Symlink(shared, filepath.Join(home, ".agents"))

	code, data := acpJSON(t, f, "bots")
	odd, rev := botHomeJSON(t, data, "oddbot"), botHomeJSON(t, data, "reviewer")
	if code != 0 || odd["runtime"] != "" || odd["problem"] != `bot.json agent "gemini" is not claude, codex or antigravity` ||
		rev["problem"] != ".agents is a symlink; acp does not write through it" {
		t.Fatalf("bots --json: %v\n%v", odd, rev)
	}
	r := mustOK(t, acp(t, f, "", "bots"))
	if !strings.Contains(r.stdout, "oddbot    gemini       -") || !strings.Contains(r.stdout, `! bot.json agent "gemini" is not claude, codex or antigravity`) {
		t.Fatalf("bots status:\n%s", r.stdout)
	}
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	if f.Exists(filepath.Join(other, "skills")) || f.Exists(filepath.Join(other, ".agents")) {
		t.Fatal("acp wrote into a home whose agent it does not know")
	}
	if entries, _ := os.ReadDir(shared); len(entries) != 0 {
		t.Fatal("acp wrote through the symlinked .agents folder")
	}
}

// sameTree fails when a fingerprint taken before differs from now: a file changed, went or came.
func sameTree(t *testing.T, before map[string]string, dirs ...string) {
	t.Helper()
	after := testkit.Fingerprint(dirs...)
	for p, sum := range before {
		if after[p] != sum {
			t.Fatalf("%s changed: %q -> %q", p, sum, after[p])
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Fatalf("%s appeared", p)
		}
	}
}

// A link in a home's skills folder is never acp's, wherever it points: an alias to a cached skill,
// or a wanted name whose link leaves the source through a linked folder inside it, is the user's.
// Neither sync nor remove touches them.
func TestBotsKeepLinksIntoTheBotSourceThatAcpDidNotMake(t *testing.T) {
	f := testkit.NewParallel(t)
	home, orcaSkill := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	folder := filepath.Join(home, ".agents/skills")
	src := filepath.Join(botSource(f), ".agents/skills")

	alias := filepath.Join(folder, "my-review-shortcut")
	f.Symlink(filepath.Join(src, "ak-cook"), alias)
	outside := filepath.Join(f.Base, "outside")
	f.Write(filepath.Join(outside, "ak-cook/SKILL.md"), "my own ak-cook")
	f.Symlink(outside, filepath.Join(src, "vendor"))
	cook := filepath.Join(folder, "ak-cook")
	os.RemoveAll(cook)
	f.Symlink(filepath.Join(src, "vendor/ak-cook"), cook)
	before := testkit.Fingerprint(alias, cook, orcaSkill)

	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "ak-cook is a link acp did not make (to get acp's copy: rm "+cook+", then acp bots sync); left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, alias, cook, orcaSkill)
	if f.Read(filepath.Join(cook, "SKILL.md")) != "my own ak-cook" {
		t.Fatal("the user's ak-cook was replaced")
	}

	code, data := acpJSON(t, f, "bots", "remove", home, "--apply")
	if code != 0 || fmt.Sprint(data["unlinked"]) != "[]" {
		t.Fatalf("remove: %d %v", code, data)
	}
	sameTree(t, before, alias, cook, orcaSkill)
}

// --dry-run belongs to bots sync; with --apply on add or remove it is a contradiction, refused
// before anything is written.
func TestBotsAddAndRemoveRefuseApplyWithDryRun(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	bots := filepath.Join(f.Home, ".orca/bots")
	before := testkit.Fingerprint(bots, f.CP)

	r := acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply", "--dry-run")
	if r.code != 2 || !strings.Contains(r.stderr, "--apply and --dry-run contradict each other") {
		t.Fatalf("add --apply --dry-run: %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	sameTree(t, before, bots, f.CP)

	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	if !f.IsDir(filepath.Join(home, ".agents/skills/ak-cook")) {
		t.Fatal("add --apply did not sync")
	}
	before = testkit.Fingerprint(bots, f.CP)
	for _, target := range []string{home, scout, verifier} {
		r = acp(t, f, "", "bots", "remove", target, "--apply", "--dry-run")
		if r.code != 2 || !strings.Contains(r.stderr, "--apply and --dry-run contradict each other") {
			t.Fatalf("remove --apply --dry-run: %d\n%s\n%s", r.code, r.stdout, r.stderr)
		}
	}
	sameTree(t, before, bots, f.CP)
}

// A home whose source has no skills for it (only the Claude Code copy exists for an antigravity
// home), or whose source refresh failed in this run, keeps the skills it has: acp reports the
// source and removes nothing until a usable source exists.
func TestBotsKeepHomeSkillsWhileTheirSourceIsUnusable(t *testing.T) {
	f := testkit.NewParallel(t)
	home, _ := antigravityHome(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)
	claudeCopy := filepath.Join(botSource(f), ".claude/skills/ak-cook")
	f.Write(filepath.Join(claudeCopy, "SKILL.md"), "---\nname: ak-cook\n---\n")
	old := filepath.Join(home, ".agents/skills/ak-cook")
	f.Symlink(claudeCopy, old)
	before := testkit.Fingerprint(home)

	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "reviewer"); code != 0 || fmt.Sprint(h["stale"]) != "[]" {
		t.Fatalf("status plans to remove a skill with no replacement: %v", h)
	}
	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, "has no skills for codex") || strings.Contains(r.stdout, "- reviewer: ak-cook") {
		t.Fatalf("sync without a codex source:\n%s", r.stdout)
	}
	sameTree(t, before, home)

	// The refresh fails before the homes are reconciled: claude, codex and antigravity homes alike
	// keep the skills acp made.
	g := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, g)
	home, _ = antigravityHome(t, g)
	mustOK(t, acp(t, g, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	homes := []string{scout, verifier, home}
	for _, p := range []string{".claude/skills", ".agents/skills", ".agentkit/adapters"} {
		os.RemoveAll(filepath.Join(botSource(g), p))
	}
	g.Write(filepath.Join(botSource(g), ".agentkit/BROKEN"), "")
	before = testkit.Fingerprint(homes...)
	r = acp(t, g, "", "bots", "sync")
	if r.code != 1 || !strings.Contains(r.stdout, "install blocked by .agentkit/BROKEN") ||
		strings.Count(r.stdout, "did not refresh; the home's skills are left as they are") != 3 {
		t.Fatalf("sync with a failing refresh:\n%s", r.stdout)
	}
	sameTree(t, before, homes...)
	for _, p := range []string{filepath.Join(scout, "skills/ak-cook"), filepath.Join(verifier, "skills/ak-cook"), filepath.Join(home, ".agents/skills/ak-cook")} {
		if !g.IsDir(p) {
			t.Fatalf("%s is gone", p)
		}
	}
}

// acp never writes through a symlinked .agents/skills, even inside a real .agents folder.
func TestBotsRefuseASymlinkedAgentsSkillsFolderInARealAgentsFolder(t *testing.T) {
	f := testkit.NewParallel(t)
	home, _ := antigravityHome(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)
	shared := filepath.Join(f.Base, "shared-skills")
	os.MkdirAll(shared, 0o755)
	os.RemoveAll(filepath.Join(home, ".agents/skills"))
	f.Symlink(shared, filepath.Join(home, ".agents/skills"))
	before := testkit.Fingerprint(home)

	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "reviewer"); code != 0 || h["problem"] != ".agents/skills is a symlink; acp does not write through it" {
		t.Fatalf("bots --json: %v", h)
	}
	r := acp(t, f, "", "bots", "sync")
	if r.code != 1 || !strings.Contains(r.stdout, ".agents/skills is a symlink; acp does not write through it; left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, home)
	if entries, _ := os.ReadDir(shared); len(entries) != 0 {
		t.Fatal("acp wrote through the symlinked .agents/skills")
	}
}

// A link into the bot source is never acp's, whatever its name. Excluded, it stays, is not stale and
// gets a note naming it; wanted, it is blocked with the way out. Neither sync nor remove touches it.
func TestBotsKeepALinkIntoTheBotSourceWhetherItsNameIsExcludedOrWanted(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	src := filepath.Join(botSource(f), ".claude/skills")
	f.Write(filepath.Join(src, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\n")
	cook, plan := filepath.Join(scout, "skills/ak-cook"), filepath.Join(scout, "skills/ak-plan")
	os.RemoveAll(cook)
	f.Symlink(filepath.Join(src, "ak-cook"), cook)
	f.Symlink(filepath.Join(src, "ak-plan"), plan)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-cook"]}}`)
	before, kept := testkit.Fingerprint(cook, plan, src), testkit.Fingerprint(cook, src)

	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "scout"); code != 0 || fmt.Sprint(h["stale"]) != "[]" || fmt.Sprint(h["blocked"]) != "[ak-plan]" {
		t.Fatalf("bots --json: %v", h)
	}
	code, data = acpJSON(t, f, "bots", "sync", "--offline")
	logs := fmt.Sprint(data["logs"])
	if code != 1 || !strings.Contains(logs, cook+" is a link into the bot source that acp did not make; kept (rm it if unwanted)") ||
		!strings.Contains(logs, plan+" is a link acp did not make (to get acp's copy: rm "+plan+", then acp bots sync); left alone") ||
		strings.Contains(logs, "- scout: ak-cook") {
		t.Fatalf("sync: %d %s", code, logs)
	}
	sameTree(t, before, cook, plan, src)

	// With the wanted name freed, the excluded link is all that is left: it is noted in the status
	// table and in --json, and the home stays ok and healthy.
	os.Remove(plan)
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	code, data = acpJSON(t, f, "bots")
	h := botHomeJSON(t, data, "scout")
	if code != 0 || h["ok"] != true || fmt.Sprint(h["kept"]) != "[ak-cook]" || fmt.Sprint(h["stale"]) != "[]" ||
		data["bot_homes"].(map[string]any)["healthy"] != true {
		t.Fatalf("bots --json with a kept link: %v", h)
	}
	keys := "[agent blocked explicit kept leftover linked missing name ok outdated path problem runtime skills_folder stale unsourced wanted]"
	for _, name := range []string{"scout", "verifier"} {
		var got []string
		for k := range botHomeJSON(t, data, name) {
			got = append(got, k)
		}
		sort.Strings(got)
		if fmt.Sprint(got) != keys {
			t.Fatalf("%s row keys: %v", name, got)
		}
	}
	r := mustOK(t, acp(t, f, "", "bots"))
	if !strings.Contains(r.stdout, "i skills/ak-cook is a link into the bot source that acp did not make; kept (rm it if unwanted)") ||
		!strings.Contains(r.stdout, "scout     claude  1/1") || strings.Contains(r.stdout, "fix: acp bots sync") {
		t.Fatalf("bots status with a kept link:\n%s", r.stdout)
	}
	sameTree(t, kept, cook, src)

	code, data = acpJSON(t, f, "bots", "remove", scout, "--apply")
	if code != 0 || fmt.Sprint(data["unlinked"]) != "["+plan+"]" {
		t.Fatalf("remove: %d %v", code, data)
	}
	sameTree(t, kept, cook, src)
}

// A source that cannot be refreshed because the lock has no pin for it leaves claude, codex and
// antigravity homes as they are, even when the selection changed.
func TestBotsSyncWithoutAPinLeavesEveryHomeAlone(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	f.Write(filepath.Join(f.CP, "agentkit-releases.lock.json"), `{"schemaVersion": 2, "channels": {"beta": {}}}`)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-cook"]}}`)
	homes := []string{scout, verifier, home}
	before := testkit.Fingerprint(homes...)

	r := acp(t, f, "", "bots", "sync")
	if r.code != 1 || !strings.Contains(r.stdout, "no beta/engineer pin") ||
		strings.Count(r.stdout, "did not refresh; the home's skills are left as they are") != 3 {
		t.Fatalf("sync without a pin:\n%s", r.stdout)
	}
	sameTree(t, before, homes...)
}

// Inside acp's skill folder acp owns a link only when its target is exactly <marker source>/<name>.
// Its own links into another source are refreshed; a user's link through an alias under the
// bot-skills folder is reported and kept by sync and remove.
func TestBotsOwnOnlyTheExactLinksInsideTheirSkillFolders(t *testing.T) {
	f := testkit.NewParallel(t)
	_, verifier, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	src := filepath.Join(botSource(f), ".agents/skills/ak-cook")
	f.Write(filepath.Join(src, "references/flow.md"), "flow")
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))

	// acp's folder made from another channel's source: its links there are acp's.
	vcook := filepath.Join(verifier, "skills/ak-cook")
	stable := filepath.Join(f.CP, "runtime/bot-skills/engineer-stable/.agents/skills/ak-cook")
	marker := filepath.Join(vcook, ".acp-bot-skill.json")
	f.Write(marker, strings.Replace(f.Read(marker), src, stable, 1))
	os.Remove(filepath.Join(vcook, "references"))
	f.Symlink(filepath.Join(stable, "references"), filepath.Join(vcook, "references"))
	f.Symlink(filepath.Join(stable, "old.md"), filepath.Join(vcook, "old.md"))
	r := mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	botSkill(t, f, vcook, src)
	if f.Exists(filepath.Join(vcook, "old.md")) || f.IsLink(filepath.Join(vcook, "old.md")) {
		t.Fatalf("acp's link into the old source stayed:\n%s", r.stdout)
	}

	// The user's link through an alias under runtime/bot-skills.
	folder := filepath.Join(home, ".agents/skills")
	refs := filepath.Join(folder, "ak-cook/references")
	mine := filepath.Join(f.Base, "my-skills")
	f.Write(filepath.Join(mine, "references/notes.md"), "mine")
	alias := filepath.Join(f.CP, "runtime/bot-skills/mine")
	f.Symlink(mine, alias)
	os.Remove(refs)
	f.Symlink(filepath.Join(alias, "references"), refs)
	before := testkit.Fingerprint(folder, mine, alias)

	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, filepath.Join(folder, "ak-cook")+" has references, which acp did not make; left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, folder, mine, alias)
	r = acp(t, f, "", "bots", "remove", home, "--apply")
	if r.code == 0 || !strings.Contains(r.stderr, "has references, which acp did not make; left alone") {
		t.Fatalf("remove: %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	sameTree(t, before, folder, mine, alias)
}

// A home whose source did not refresh in this run is not ok: its row has the problem.
func TestBotsHomeRowIsNotOkWhenItsSourceDidNotRefresh(t *testing.T) {
	f := testkit.NewParallel(t)
	botHomes(t, f)
	antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	// The source needs a reinstall, which fails.
	os.RemoveAll(filepath.Join(botSource(f), ".agentkit/adapters"))
	f.Write(filepath.Join(botSource(f), ".agentkit/BROKEN"), "")

	code, data := acpJSON(t, f, "bots", "sync")
	if code != 1 || data["bot_homes"].(map[string]any)["healthy"] != false {
		t.Fatalf("sync: %d %v", code, data["bot_homes"])
	}
	for name, target := range map[string]string{"scout": "claude-code", "verifier": "codex", "reviewer": "codex"} {
		h := botHomeJSON(t, data, name)
		if h["ok"] != false || h["problem"] != "the engineer source install for "+target+" did not refresh" {
			t.Fatalf("%s: %v", name, h)
		}
	}
}

// SKILL.md is acp's only while it is a regular file whose hash is the marker's. A SKILL.md replaced
// by a link to <marker source>/SKILL.md, once the source changed, is kept by sync and remove.
func TestBotsKeepASkillMDLinkedIntoTheSource(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	src := filepath.Join(botSource(f), ".claude/skills/ak-cook")
	f.Write(filepath.Join(src, "SKILL.md"), "---\nname: ak-cook\n---\nnew\n")
	cook := filepath.Join(scout, "skills/ak-cook")
	os.Remove(filepath.Join(cook, "SKILL.md"))
	f.Symlink(filepath.Join(src, "SKILL.md"), filepath.Join(cook, "SKILL.md"))
	before := testkit.Fingerprint(cook, src)

	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, cook+" has a SKILL.md changed by hand; left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, cook, src)
	r = acp(t, f, "", "bots", "remove", scout, "--apply")
	if r.code == 0 || !strings.Contains(r.stderr, "has SKILL.md, which acp did not make; left alone") {
		t.Fatalf("remove: %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	sameTree(t, before, cook, src)
}

// A marker without a SKILL.md digest is not acp's, so a folder with it (here with a SKILL.md that is
// a folder) is kept by sync and remove.
func TestBotsKeepAFolderWhoseMarkerHasNoDigest(t *testing.T) {
	f := testkit.NewParallel(t)
	_, verifier, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	vcook := filepath.Join(verifier, "skills/ak-cook")
	vsrc := filepath.Join(botSource(f), ".agents/skills/ak-cook")
	f.Write(filepath.Join(vcook, ".acp-bot-skill.json"), `{"schemaVersion": 1, "source": "`+vsrc+`"}`)
	os.Remove(filepath.Join(vcook, "SKILL.md"))
	os.MkdirAll(filepath.Join(vcook, "SKILL.md"), 0o755)
	before := testkit.Fingerprint(vcook, vsrc)

	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, vcook+" is a folder acp did not make; left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, vcook, vsrc)
	code, data := acpJSON(t, f, "bots", "remove", verifier, "--apply")
	if code != 0 || fmt.Sprint(data["unlinked"]) != "[]" {
		t.Fatalf("remove: %d %v", code, data)
	}
	sameTree(t, before, vcook, vsrc)
}

// A nested link is acp's only when its raw target is exactly <marker source>/<name>: a link that
// reaches the same path through a linked folder and .. is the user's and stays, while a dangling
// link with acp's exact target is still acp's and is cleaned up.
func TestBotsOwnANestedLinkByItsExactTarget(t *testing.T) {
	f := testkit.NewParallel(t)
	_, verifier, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	src := filepath.Join(botSource(f), ".agents/skills/ak-cook")
	f.Write(filepath.Join(src, "references/flow.md"), "flow")
	mine := filepath.Join(f.Base, "my-skills")
	f.Write(filepath.Join(mine, "references/notes.md"), "mine")
	os.MkdirAll(filepath.Join(mine, "inner"), 0o755)
	f.Symlink(filepath.Join(mine, "inner"), filepath.Join(src, "alias"))
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))

	// acp's own link whose target is gone: sync and remove clean it up.
	vcook := filepath.Join(verifier, "skills/ak-cook")
	gone := filepath.Join(vcook, "gone.md")
	f.Symlink(filepath.Join(src, "gone.md"), gone)
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if f.IsLink(gone) {
		t.Fatal("sync kept acp's dangling link")
	}
	f.Symlink(filepath.Join(src, "gone.md"), gone)
	mustOK(t, acp(t, f, "", "bots", "remove", verifier, "--apply"))
	if f.Exists(vcook) || f.IsLink(gone) {
		t.Fatal("remove kept acp's folder with its dangling link")
	}

	folder := filepath.Join(home, ".agents/skills")
	refs := filepath.Join(folder, "ak-cook/references")
	os.Remove(refs)
	f.Symlink(src+"/alias/../references", refs)
	before := testkit.Fingerprint(folder, mine, src)
	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || !strings.Contains(r.stdout, filepath.Join(folder, "ak-cook")+" has references, which acp did not make; left alone") {
		t.Fatalf("sync:\n%s", r.stdout)
	}
	sameTree(t, before, folder, mine, src)
	r = acp(t, f, "", "bots", "remove", home, "--apply")
	if r.code == 0 || !strings.Contains(r.stderr, "has references, which acp did not make; left alone") {
		t.Fatalf("remove: %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	sameTree(t, before, folder, mine, src)
}

// With no source for the home's runtime, an excluded link into the bot source is still noted as
// kept, as it is when the source exists.
func TestBotsNoteAKeptLinkWhileTheSourceIsMissing(t *testing.T) {
	f := testkit.NewParallel(t)
	home, _ := antigravityHome(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-cook"]}}`)
	claudeCopy := filepath.Join(botSource(f), ".claude/skills/ak-cook")
	f.Write(filepath.Join(claudeCopy, "SKILL.md"), "---\nname: ak-cook\n---\n")
	link := filepath.Join(home, ".agents/skills/ak-cook")
	f.Symlink(claudeCopy, link)
	before := testkit.Fingerprint(home)

	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "reviewer"); code != 0 || fmt.Sprint(h["kept"]) != "[ak-cook]" || fmt.Sprint(h["stale"]) != "[]" {
		t.Fatalf("bots --json: %v", h)
	}
	sameTree(t, before, home)
}

// The kept note compares the link's target and the bot source in their resolved form: with
// ACP_ROOT given through an alias (as /tmp is for /private/tmp), an excluded link written through
// that alias, even a dangling one, is still listed as kept. The note is informational only.
func TestBotsNoteAKeptLinkThroughAnAliasedRoot(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	alias := filepath.Join(f.Base, "cp-alias")
	f.Symlink(f.CP, alias)
	f.Setenv("ACP_ROOT", alias)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-cook"]}}`)
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline")) // takes acp's ak-cook out of both homes
	viaAlias := filepath.Join(alias, "runtime/bot-skills/engineer-beta/.claude/skills")
	cook, gone := filepath.Join(scout, "skills/ak-cook"), filepath.Join(scout, "skills/ak-gone")
	f.Symlink(filepath.Join(viaAlias, "ak-cook"), cook)
	f.Symlink(filepath.Join(viaAlias, "ak-gone"), gone)
	before := testkit.Fingerprint(filepath.Join(scout, "skills"))

	code, data := acpJSON(t, f, "bots")
	h := botHomeJSON(t, data, "scout")
	if code != 0 || fmt.Sprint(h["kept"]) != "[ak-cook ak-gone]" || fmt.Sprint(h["stale"]) != "[]" || h["ok"] != true ||
		data["bot_homes"].(map[string]any)["healthy"] != true {
		t.Fatalf("bots --json through an aliased root: %v\n%v", h, data["bot_homes"])
	}
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	sameTree(t, before, filepath.Join(scout, "skills"))
}

// The kept note follows a link's target as the system does, from the raw os.Readlink string: a
// target that goes through a link and then ".." ends where that link points, not where the path
// reads. A link that only reads as inside the bot source is not listed (and still not touched).
func TestBotsDoNotNoteALinkThatOnlyReadsAsInsideTheBotSource(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	csrc := filepath.Join(botSource(f), ".claude/skills")
	outside := filepath.Join(f.Base, "outside")
	f.Write(filepath.Join(outside, "ak-out/SKILL.md"), "---\nname: ak-out\n---\n")
	os.MkdirAll(filepath.Join(outside, "deep"), 0o755)
	f.Symlink(filepath.Join(outside, "deep"), filepath.Join(csrc, "hop"))
	out := filepath.Join(scout, "skills/ak-out")
	if err := os.Symlink(csrc+"/hop/../ak-out", out); err != nil { // reads as <source>/ak-out
		t.Fatal(err)
	}
	if f.Read(filepath.Join(out, "SKILL.md")) != f.Read(filepath.Join(outside, "ak-out/SKILL.md")) {
		t.Fatal("the link must reach the folder outside the bot source")
	}
	before := testkit.Fingerprint(out)
	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "scout"); code != 0 || fmt.Sprint(h["kept"]) != "[]" || h["ok"] != true {
		t.Fatalf("a link out of the bot source was noted as kept: %v", h)
	}
	r := mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if strings.Contains(r.stdout, "ak-out is a link into the bot source") {
		t.Fatalf("sync noted a link out of the bot source:\n%s", r.stdout)
	}
	sameTree(t, before, out)
}

// bots remove --apply writes bot-homes.json first, then cleans each dropped home; a home whose
// cleanup fails is reported, the other homes are still cleaned and the exit code is not zero.
// Re-running remove for a home already out of the registration (by name or by its --discover
// folder) finishes its cleanup once the cause is gone.
func TestBotsRemoveWritesTheConfigFirstAndCleansEveryHomeItCan(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, verifier, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	// A healthy home after the failing ones: writer (codex).
	writer := filepath.Join(f.Home, ".orca/bots/writer")
	f.Write(filepath.Join(writer, "bot.json"), `{"name": "writer", "agent": "codex"}`)
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !f.IsDir(filepath.Join(writer, "skills/ak-cook")) {
		t.Fatal("writer was not synced")
	}
	// Homes are cleaned in discover order: reviewer, scout, verifier, writer. scout and verifier
	// each have a file in acp's folder that acp did not make.
	smine, vmine := filepath.Join(scout, "skills/ak-cook/mine.md"), filepath.Join(verifier, "skills/ak-cook/mine.md")
	f.Write(smine, "mine")
	f.Write(vmine, "mine")

	code, data := acpJSON(t, f, "bots", "remove", "--discover", "~/.orca/bots", "--apply")
	cfg := readMap(t, filepath.Join(f.CP, "bot-homes.json"))
	if code == 0 || fmt.Sprint(cfg["discover"]) != "[]" || !strings.Contains(fmt.Sprint(data["error"]), "has mine.md, which acp did not make; left alone") ||
		fmt.Sprint(data["unlinked"]) != "["+filepath.Join(home, ".agents/skills/ak-cook")+" "+filepath.Join(writer, "skills/ak-cook")+"]" {
		t.Fatalf("remove with a failing home: %d %v\nconfig %v", code, data, cfg)
	}
	if f.Exists(filepath.Join(home, ".agents/skills/ak-cook")) || f.Exists(filepath.Join(writer, "skills/ak-cook")) || !f.Exists(smine) || !f.Exists(vmine) {
		t.Fatal("a healthy home before or after the failing ones was not cleaned, or a failing home lost the user's file")
	}

	// By name: scout is out of the registration, and remove still finishes it.
	os.Remove(smine)
	r := mustOK(t, acp(t, f, "", "bots", "remove", scout, "--apply"))
	if !strings.Contains(r.stdout, "already says so") || f.Exists(filepath.Join(scout, "skills/ak-cook")) {
		t.Fatalf("re-run by name:\n%s", r.stdout)
	}
	// By --discover folder: verifier too.
	os.Remove(vmine)
	r = mustOK(t, acp(t, f, "", "bots", "remove", "--discover", "~/.orca/bots"))
	if !strings.Contains(r.stdout, "remove acp's links (1)") || !f.IsDir(filepath.Join(verifier, "skills/ak-cook")) {
		t.Fatalf("re-run preview:\n%s", r.stdout)
	}
	mustOK(t, acp(t, f, "", "bots", "remove", "--discover", "~/.orca/bots", "--apply"))
	if f.Exists(filepath.Join(verifier, "skills/ak-cook")) {
		t.Fatal("re-run by --discover did not clean verifier")
	}
	if got := readMap(t, filepath.Join(f.CP, "bot-homes.json")); fmt.Sprint(got) != fmt.Sprint(cfg) {
		t.Fatalf("a re-run changed bot-homes.json: %v -> %v", cfg, got)
	}
}

// A home named through an alias of a registered home is still registered: remove neither cleans it
// nor counts it as dropped.
func TestBotsRemoveLeavesARegisteredHomeNamedThroughAnAliasAlone(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "homes": ["`+scout+`"]}`)
	mustOK(t, acp(t, f, "", "bots", "sync"))
	alias := filepath.Join(f.Base, "scout-alias")
	f.Symlink(scout, alias)
	before := testkit.Fingerprint(filepath.Join(scout, "skills"), filepath.Join(f.CP, "bot-homes.json"))
	code, data := acpJSON(t, f, "bots", "remove", alias, "--apply")
	if u := fmt.Sprint(data["unlinked"]); code != 0 || (u != "[]" && u != "<nil>") {
		t.Fatalf("remove through an alias: %d %v", code, data)
	}
	sameTree(t, before, filepath.Join(scout, "skills"), filepath.Join(f.CP, "bot-homes.json"))
}

// A bot whose agent changed keeps acp's skills in the skills folder of its previous runtime. acp
// only reports them (leftover in --json, an i line in the bots table and in bots sync) and never
// removes them: they do not change ok, healthy or the exit code. Orca's links, the user's folders
// and symlinks there stay too.
func TestBotsSyncReportsAcpSkillsLeftByThePreviousAgent(t *testing.T) {
	f := testkit.NewParallel(t)
	botHomes(t, f)
	home, orcaSkill := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	agents, skills := filepath.Join(home, ".agents/skills"), filepath.Join(home, "skills")
	xsrc, csrc := filepath.Join(botSource(f), ".agents/skills"), filepath.Join(botSource(f), ".claude/skills")
	botSkill(t, f, filepath.Join(agents, "ak-cook"), filepath.Join(xsrc, "ak-cook"))
	mine := filepath.Join(agents, "my-skill")
	f.Write(filepath.Join(mine, "SKILL.md"), "mine")
	link := filepath.Join(agents, "ak-link")
	f.Symlink(filepath.Join(xsrc, "ak-cook"), link)
	left := filepath.Join(agents, "ak-cook")
	before := testkit.Fingerprint(orcaSkill, mine, link, left)
	agent := func(name string) {
		f.Write(filepath.Join(home, "bot.json"), `{"name": "reviewer", "agent": "`+name+`"}`)
	}
	note := "i reviewer: .agents/skills/ has 1 acp skill(s) from the bot's previous agent (ak-cook); acp keeps them: once nothing uses them, rm -r each from " + agents

	// antigravity -> codex
	agent("codex")
	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "reviewer"); code != 0 || fmt.Sprint(h["leftover"]) != "[.agents/skills/ak-cook]" || fmt.Sprint(h["stale"]) != "[]" {
		t.Fatalf("status after the switch to codex: %v", h)
	}
	r := mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !strings.Contains(r.stdout, note) || strings.Contains(r.stdout, "- reviewer: .agents") {
		t.Fatalf("codex: want the leftover noted and nothing removed:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(skills, "ak-cook"), filepath.Join(xsrc, "ak-cook"))
	sameTree(t, before, orcaSkill, mine, link, left)
	code, data = acpJSON(t, f, "bots")
	h := botHomeJSON(t, data, "reviewer")
	if code != 0 || h["ok"] != true || data["bot_homes"].(map[string]any)["healthy"] != true || fmt.Sprint(h["leftover"]) != "[.agents/skills/ak-cook]" {
		t.Fatalf("a leftover must not make the home unhealthy: %v", h)
	}
	r = mustOK(t, acp(t, f, "", "bots"))
	if !strings.Contains(r.stdout, "i .agents/skills/ has 1 acp skill(s) from the bot's previous agent (ak-cook)") || strings.Contains(r.stdout, "fix: acp bots sync") {
		t.Fatalf("bots table with a leftover:\n%s", r.stdout)
	}

	// codex -> claude: the same folder, refreshed in place from the Claude Code copy.
	agent("claude")
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	botSkill(t, f, filepath.Join(skills, "ak-cook"), filepath.Join(csrc, "ak-cook"))

	// claude -> antigravity: .agents/skills/ak-cook is wanted again and current; skills/ak-cook is
	// now the leftover, and it stays.
	agent("antigravity")
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !strings.Contains(r.stdout, "i reviewer: skills/ has 1 acp skill(s) from the bot's previous agent (ak-cook)") || !f.IsDir(filepath.Join(skills, "ak-cook")) {
		t.Fatalf("antigravity: acp's skill in skills/ must stay and be noted:\n%s", r.stdout)
	}
	botSkill(t, f, filepath.Join(agents, "ak-cook"), filepath.Join(xsrc, "ak-cook"))
	botSkill(t, f, filepath.Join(skills, "ak-cook"), filepath.Join(csrc, "ak-cook"))
	code, data = acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "reviewer"); code != 0 || h["ok"] != true || fmt.Sprint(h["stale"]) != "[]" || fmt.Sprint(h["leftover"]) != "[skills/ak-cook]" {
		t.Fatalf("status after the switches: %v", h)
	}
}

// When the new runtime's skill is blocked (here by Orca's link to the previous runtime's copy, as
// Orca makes for a bot that was a claude bot), the previous runtime's copy is what the bot still
// reads. acp reports both and removes neither.
func TestBotsKeepThePreviousAgentsSkillWhileTheNewOneIsBlocked(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	old := filepath.Join(scout, "skills/ak-cook")
	botSkill(t, f, old, filepath.Join(botSource(f), ".claude/skills/ak-cook"))
	f.Write(filepath.Join(scout, "bot.json"), `{"name": "scout", "agent": "antigravity"}`)
	orca := filepath.Join(scout, ".agents/skills/ak-cook")
	f.Symlink(old, orca)
	before := testkit.Fingerprint(old, orca)

	r := acp(t, f, "", "bots", "sync")
	if r.code != 1 || !strings.Contains(r.stdout, orca+" is a link acp did not make (to get acp's copy: rm "+orca) {
		t.Fatalf("sync with the new runtime's skill blocked: %d\n%s", r.code, r.stdout)
	}
	sameTree(t, before, old, orca)
	if f.Read(filepath.Join(orca, "SKILL.md")) != f.Read(filepath.Join(botSource(f), ".claude/skills/ak-cook/SKILL.md")) {
		t.Fatal("the bot can no longer read ak-cook through its runtime's link")
	}
	code, data := acpJSON(t, f, "bots")
	if h := botHomeJSON(t, data, "scout"); code != 0 || fmt.Sprint(h["blocked"]) != "[ak-cook]" || fmt.Sprint(h["leftover"]) != "[skills/ak-cook]" || fmt.Sprint(h["stale"]) != "[]" {
		t.Fatalf("status: %v", h)
	}
}

// With an --offline source not at the pin, or no usable source for the new runtime, the skills the
// previous runtime left stay: acp only reports them.
func TestBotsKeepThePreviousAgentsSkillsWhileTheSourceIsUnusable(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	cook := filepath.Join(scout, "skills/ak-cook")
	f.Write(filepath.Join(scout, "bot.json"), `{"name": "scout", "agent": "antigravity"}`)
	manifest := filepath.Join(botSource(f), ".agentkit/adapters/codex/engineer/.agentkit/install-manifest.json")
	f.Write(manifest, strings.Replace(f.Read(manifest), "3.0.0-beta.36", "3.0.0-beta.35", 1))
	before := testkit.Fingerprint(cook)
	r := acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 0 || strings.Contains(r.stdout, "- scout: skills/ak-cook") {
		t.Fatalf("offline sync on a source not at the pin:\n%s", r.stdout)
	}
	sameTree(t, before, cook)
	os.RemoveAll(filepath.Join(botSource(f), ".agents/skills"))
	os.RemoveAll(filepath.Join(scout, ".agents"))
	r = acp(t, f, "", "bots", "sync", "--offline")
	if r.code != 1 || strings.Contains(r.stdout, "- scout: skills/ak-cook") {
		t.Fatalf("offline sync with no codex source:\n%s", r.stdout)
	}
	sameTree(t, before, cook)
}

// bots remove --apply takes an emptied .agents/skills out of an antigravity home and then .agents,
// each only when nothing else is in it.
func TestBotsRemoveTakesAnEmptiedAgentsFolderOutOfAnAntigravityHome(t *testing.T) {
	f := testkit.NewParallel(t)
	home, orcaSkill := antigravityHome(t, f)
	os.Remove(orcaSkill)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	if !f.IsDir(filepath.Join(home, ".agents/skills/ak-cook")) {
		t.Fatal("add --apply did not sync")
	}
	mustOK(t, acp(t, f, "", "bots", "remove", home, "--apply"))
	if f.Exists(filepath.Join(home, ".agents")) || !f.Exists(filepath.Join(home, "bot.json")) {
		t.Fatal("remove left an empty .agents (or took more than that)")
	}

	// Something else in .agents keeps it; only the emptied skills folder goes.
	mustOK(t, acp(t, f, "", "bots", "add", home, "--apply"))
	cfg := filepath.Join(home, ".agents/config.json")
	f.Write(cfg, "{}")
	mustOK(t, acp(t, f, "", "bots", "remove", home, "--apply"))
	if f.Exists(filepath.Join(home, ".agents/skills")) || f.Read(cfg) != "{}" {
		t.Fatal("remove must take out the emptied .agents/skills and keep .agents with the user's file")
	}
}

// scanFindings is `acp scan --module hooks --json`, by code, then subject.
func scanFindings(t *testing.T, f *testkit.Fixture) map[string]map[string]map[string]any {
	t.Helper()
	_, scan := acpJSON(t, f, "scan", "--module", "hooks")
	out := map[string]map[string]map[string]any{}
	for _, it := range scan["findings"].([]any) {
		fd := it.(map[string]any)
		code := fd["code"].(string)
		if out[code] == nil {
			out[code] = map[string]map[string]any{}
		}
		out[code][fmt.Sprint(fd["subject"])] = fd
	}
	return out
}

// acp doctor and acp scan read an antigravity home through the same dry sync as acp bots: the codex
// source it needs, its drift in .agents/skills, a wanted name held by a link and a symlinked
// .agents.
func TestBotsDoctorAndScanReportAnAntigravityHome(t *testing.T) {
	f := testkit.NewParallel(t)
	home, orcaSkill := antigravityHome(t, f)
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"]}`)
	folder := filepath.Join(home, ".agents/skills")

	r := acp(t, f, "", "doctor")
	if r.code != 1 || !strings.Contains(r.stdout, "reviewer  antigravity  0/0") || !strings.Contains(r.stdout, "fix: acp bots sync") {
		t.Fatalf("doctor before a sync:\n%s", r.stdout)
	}
	if fd := scanFindings(t, f)["bot_source_outdated"]["bot-skills codex"]; fd == nil || fd["fix"].(map[string]any)["command"] != "acp bots sync" {
		t.Fatalf("scan before a sync: %v", scanFindings(t, f))
	}
	if f.Exists(filepath.Join(folder, "ak-cook")) || f.Exists(botSource(f)) {
		t.Fatal("doctor or scan wrote something")
	}

	mustOK(t, acp(t, f, "", "sync", "--all"))
	if r := acp(t, f, "", "doctor"); r.code != 0 || !strings.Contains(r.stdout, "reviewer  antigravity  1/1") {
		t.Fatalf("doctor after sync --all:\n%s", r.stdout)
	}
	if fs := scanFindings(t, f); len(fs["bot_links_drift"])+len(fs["bot_source_outdated"])+len(fs["bot_link_blocked"])+len(fs["bot_home_invalid"]) > 0 {
		t.Fatalf("scan after sync --all: %v", fs)
	}

	// Missing, then held by a link.
	cook := filepath.Join(folder, "ak-cook")
	os.RemoveAll(cook)
	if r := acp(t, f, "", "doctor"); r.code != 1 || !strings.Contains(r.stdout, "+ add ak-cook") {
		t.Fatalf("doctor with a missing skill:\n%s", r.stdout)
	}
	if fd := scanFindings(t, f)["bot_links_drift"][home]; fd == nil || fd["params"].(map[string]any)["missing"] != "1" {
		t.Fatalf("scan with a missing skill: %v", scanFindings(t, f))
	}
	f.Symlink(filepath.Join(botSource(f), ".agents/skills/ak-cook"), cook)
	if r := acp(t, f, "", "doctor"); r.code != 1 || !strings.Contains(r.stdout, "! .agents/skills/ak-cook holds something acp did not make; left alone") {
		t.Fatalf("doctor with a blocked skill:\n%s", r.stdout)
	}
	if fd := scanFindings(t, f)["bot_link_blocked"][cook]; fd == nil || fd["params"].(map[string]any)["path"] != cook {
		t.Fatalf("scan with a blocked skill: %v", scanFindings(t, f))
	}

	// A symlinked .agents makes the home unusable.
	os.Remove(orcaSkill)
	os.RemoveAll(filepath.Join(home, ".agents"))
	shared := filepath.Join(f.Base, "shared-agents")
	os.MkdirAll(shared, 0o755)
	f.Symlink(shared, filepath.Join(home, ".agents"))
	if r := acp(t, f, "", "doctor"); r.code != 1 || !strings.Contains(r.stdout, "! .agents is a symlink; acp does not write through it") {
		t.Fatalf("doctor with a symlinked .agents:\n%s", r.stdout)
	}
	if fd := scanFindings(t, f)["bot_home_invalid"][home]; fd == nil || fd["params"].(map[string]any)["problem"] != ".agents is a symlink; acp does not write through it" {
		t.Fatalf("scan with a symlinked .agents: %v", scanFindings(t, f))
	}
	if entries, _ := os.ReadDir(shared); len(entries) != 0 {
		t.Fatal("doctor or scan wrote through the symlinked .agents")
	}
}

// bots sync prints one info line per kept link in its text output, without changing the exit code
// or health.
func TestBotsSyncPrintsAKeptLink(t *testing.T) {
	f := testkit.NewParallel(t)
	scout, _, _ := botHomes(t, f)
	home, _ := antigravityHome(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": ["ak-cook"]}}`)
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	scook, rcook := filepath.Join(scout, "skills/ak-cook"), filepath.Join(home, ".agents/skills/ak-cook")
	f.Symlink(filepath.Join(botSource(f), ".claude/skills/ak-cook"), scook)
	f.Symlink(filepath.Join(botSource(f), ".agents/skills/ak-cook"), rcook)

	for _, args := range [][]string{{"bots", "sync", "--offline"}, {"bots", "sync"}, {"bots", "sync", "--dry-run"}} {
		r := mustOK(t, acp(t, f, "", args...))
		for _, p := range []string{scook, rcook} {
			line := "i " + p + " is a link into the bot source that acp did not make; kept (rm it if unwanted)"
			if strings.Count(r.stdout, line) != 1 {
				t.Fatalf("%v: want one line %q:\n%s", args, line, r.stdout)
			}
		}
	}
	code, data := acpJSON(t, f, "bots", "sync", "--offline")
	if bh := data["bot_homes"].(map[string]any); code != 0 || bh["healthy"] != true ||
		!strings.Contains(fmt.Sprint(data["text"]), "i "+scook+" is a link into the bot source") {
		t.Fatalf("sync --json with kept links: %d %v", code, data)
	}
}

// selectedSkillFixture registers the scout (claude) and verifier (codex) homes, selects ak-cook and
// ak-plan, and syncs so both homes hold acp's copy of each. It returns the homes and the source.
func selectedSkillFixture(t *testing.T) (f *testkit.Fixture, scout, verifier, src string) {
	t.Helper()
	f = testkit.NewParallel(t)
	scout, verifier, _ = botHomes(t, f)
	mustOK(t, acp(t, f, "", "bots", "add", "--discover", "~/.orca/bots", "--apply"))
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": ["ak-cook", "ak-plan"]}}`)
	src = botSource(f)
	for _, dir := range []string{".claude/skills", ".agents/skills"} {
		f.Write(filepath.Join(src, dir, "ak-plan/SKILL.md"), "---\nname: ak-plan\n---\n")
	}
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	for _, home := range []string{scout, verifier} {
		if !f.IsDir(filepath.Join(home, "skills/ak-cook")) || !f.IsDir(filepath.Join(home, "skills/ak-plan")) {
			t.Fatalf("%s lacks the selected skills", home)
		}
	}
	return f, scout, verifier, src
}

// indexAtOldLocation makes the codex install's index list its files at another (old) source
// location, so acp finds no recorded file missing and a native sync does not refresh the install.
func indexAtOldLocation(f *testkit.Fixture, src string) {
	old := filepath.Join(f.Base, "old-source/.agents/skills")
	var paths []string
	for _, name := range []string{"ak-cook", "ak-plan"} {
		f.Write(filepath.Join(old, name, "SKILL.md"), "---\nname: "+name+"\n---\n")
		paths = append(paths, `"`+filepath.Join(old, name, "SKILL.md")+`"`)
	}
	f.Write(filepath.Join(src, ".agentkit/adapters/codex/engineer/.agentkit/native-skill-paths.json"), "["+strings.Join(paths, ", ")+"]\n")
}

// A selected skill the source install does not have stays byte for byte, in status, dry runs,
// --offline and native syncs: acp removes one of its skill folders only when bot-homes.json drops
// the name, never because an incomplete or stale source lacks it. The home is reported (not ok, a
// problem line with the way out, exit 1 from a sync and from doctor). Each source state and command
// starts from a fresh fixture, so one command's result cannot hide another's.
func TestBotsKeepASelectedSkillTheSourceLacks(t *testing.T) {
	const problem = "verifier: ak-cook is selected but the engineer source install for codex does not have it; kept (drop it from skills or add it to exclude to remove it)"
	states := []struct {
		name      string
		unsourced string
		setup     func(f *testkit.Fixture, src string)
	}{
		{"at the pin with an index at an old location", "[ak-cook]", func(f *testkit.Fixture, src string) {
			os.RemoveAll(filepath.Join(src, ".agents/skills/ak-cook"))
			indexAtOldLocation(f, src)
		}},
		// The codex install lists its files at an old location and has no skills left: every
		// selected skill is reported, not only the source problem.
		{"at the pin with an index at an old location and no skills left", "[ak-cook ak-plan]", func(f *testkit.Fixture, src string) {
			os.RemoveAll(filepath.Join(src, ".agents/skills"))
			indexAtOldLocation(f, src)
		}},
		{"at another version that lost the skill", "[ak-cook]", func(f *testkit.Fixture, src string) {
			os.RemoveAll(filepath.Join(src, ".agents/skills/ak-cook"))
			manifest := filepath.Join(src, ".agentkit/adapters/codex/engineer/.agentkit/install-manifest.json")
			f.Write(manifest, strings.Replace(f.Read(manifest), "3.0.0-beta.36", "3.0.0-beta.35", 1))
		}},
	}
	commands := [][]string{{"bots"}, {"doctor"}, {"bots", "sync", "--dry-run"}, {"bots", "sync", "--offline"}, {"bots", "sync"}}
	for _, state := range states {
		for _, args := range commands {
			t.Run(state.name+"/"+strings.Join(args, " "), func(t *testing.T) {
				f, _, verifier, src := selectedSkillFixture(t)
				state.setup(f, src)
				skills := filepath.Join(verifier, "skills")
				before := testkit.Fingerprint(skills)
				calls := f.Read(filepath.Join(src, ".ak-calls"))

				r := acp(t, f, "", args...)
				sameTree(t, before, skills)
				native := len(args) == 2 && args[1] == "sync"
				if native && state.name == "at another version that lost the skill" {
					// The native sync refreshes the source to the pin, which brings ak-cook back:
					// the home's copy is the same and the home is ok again (as on v0.2.0-beta.3).
					code, data := acpJSON(t, f, "bots")
					if h := botHomeJSON(t, data, "verifier"); r.code != 0 || code != 0 || h["ok"] != true {
						t.Fatalf("after the native refresh: exit %d, %v\n%s", r.code, h, r.stdout)
					}
					return
				}
				if strings.Contains(r.stdout, "- verifier: ak-") || strings.Contains(r.stdout, "remove acp's ak-") {
					t.Fatalf("%v plans to remove a selected skill:\n%s", args, r.stdout)
				}
				wantCode, wantLine := 1, problem
				switch args[0] {
				case "doctor":
					wantLine = "! ak-cook is selected but the engineer source does not have it; kept (drop it from skills or add it to exclude to remove it)"
				case "bots":
					if len(args) == 1 {
						wantCode = 0 // acp bots (status) reports and exits 0
						wantLine = "! ak-cook is selected but the engineer source does not have it; kept"
					}
				}
				for _, name := range strings.Fields(strings.Trim(state.unsourced, "[]")) {
					line := strings.Replace(wantLine, "ak-cook", name, 1)
					if r.code != wantCode || !strings.Contains(r.stdout, line) {
						t.Fatalf("%v: exit %d, want %d and %q:\n%s", args, r.code, wantCode, line, r.stdout)
					}
				}
				if args[0] == "bots" {
					code, data := acpJSON(t, f, args...)
					h := botHomeJSON(t, data, "verifier")
					if code != wantCode || fmt.Sprint(h["stale"]) != "[]" || h["ok"] != false || fmt.Sprint(h["unsourced"]) != state.unsourced ||
						data["bot_homes"].(map[string]any)["healthy"] != false {
						t.Fatalf("%v --json: exit %d, %v", args, code, h)
					}
					sameTree(t, before, skills)
				}
				if strings.HasPrefix(state.name, "at the pin") && f.Read(filepath.Join(src, ".ak-calls")) != calls {
					t.Fatal("the fixture's source was refreshed; it must look complete at the pin")
				}
			})
		}
	}
}

// When bot-homes.json drops a skill, acp removes its folder in --offline and native syncs alike,
// whatever the source has: here the claude install is at another version that lost ak-cook, and the
// codex install is at the pin with no skills at all and an index at an old location.
func TestBotsRemoveASkillWhenTheSelectionDropsItWhateverTheSource(t *testing.T) {
	for _, mode := range [][]string{{"bots", "sync", "--offline"}, {"bots", "sync"}} {
		t.Run(strings.Join(mode, " "), func(t *testing.T) {
			f, scout, verifier, src := selectedSkillFixture(t)
			os.RemoveAll(filepath.Join(src, ".claude/skills/ak-cook"))
			manifest := filepath.Join(src, ".agentkit/adapters/claude-code/engineer/.agentkit/install-manifest.json")
			f.Write(manifest, strings.Replace(f.Read(manifest), "3.0.0-beta.36", "3.0.0-beta.35", 1))
			os.RemoveAll(filepath.Join(src, ".agents/skills"))
			indexAtOldLocation(f, src)
			f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": ["ak-plan"]}}`)
			plan := testkit.Fingerprint(filepath.Join(verifier, "skills/ak-plan"))

			r := acp(t, f, "", mode...)
			for _, want := range []string{"- scout: ak-cook", "- verifier: ak-cook"} {
				if !strings.Contains(r.stdout, want) {
					t.Fatalf("%v lacks %q:\n%s", mode, want, r.stdout)
				}
			}
			if f.Exists(filepath.Join(scout, "skills/ak-cook")) || f.Exists(filepath.Join(verifier, "skills/ak-cook")) {
				t.Fatalf("%v kept a dropped skill:\n%s", mode, r.stdout)
			}
			// ak-plan is still selected: the codex source has no skills, so it stays as it was and
			// is reported, and the source line does not claim the home's skills were all kept.
			sameTree(t, plan, filepath.Join(verifier, "skills/ak-plan"))
			for _, want := range []string{
				"verifier: the engineer source install has no skills for codex; nothing linked, selected skills are kept",
				"verifier: ak-plan is selected but the engineer source install for codex does not have it; kept (drop it from skills or add it to exclude to remove it)",
			} {
				if r.code != 1 || !strings.Contains(r.stdout, want) {
					t.Fatalf("%v: exit %d, want 1 and %q:\n%s", mode, r.code, want, r.stdout)
				}
			}
			if strings.Contains(r.stdout, "the home's skills are kept") {
				t.Fatalf("%v says the home's skills are kept while it removes one:\n%s", mode, r.stdout)
			}
		})
	}
}

// acp scan reports each selected skill the source lacks, with no removal and no fix to run: the
// finding names the home, the kept skill and how to drop it, and scan still exits 0. The source
// lacks one skill, then every skill.
func TestBotsScanReportsASelectedSkillTheSourceLacks(t *testing.T) {
	for _, tc := range []struct{ name, drop, want string }{
		{"missing one skill", ".agents/skills/ak-cook", "ak-cook"},
		{"missing every skill", ".agents/skills", "ak-cook ak-plan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, verifier, src := selectedSkillFixture(t)
			os.RemoveAll(filepath.Join(src, tc.drop))
			indexAtOldLocation(f, src)
			skills := filepath.Join(verifier, "skills")
			before := testkit.Fingerprint(skills)

			fs := scanFindings(t, f)
			if fd := fs["bot_links_drift"][verifier]; fd != nil {
				t.Fatalf("scan plans a change for %s: %v", verifier, fd)
			}
			got := fs["bot_skill_unsourced"]
			if len(got) != len(strings.Fields(tc.want)) {
				t.Fatalf("bot_skill_unsourced: %v", got)
			}
			for _, name := range strings.Fields(tc.want) {
				dest := filepath.Join(skills, name)
				fd := got[dest]
				if fd == nil {
					t.Fatalf("no bot_skill_unsourced for %s: %v", dest, got)
				}
				p := fd["params"].(map[string]any)
				if fd["fix"] != nil || p["home"] != verifier || p["bot"] != "verifier" || p["skill"] != name ||
					!strings.Contains(fmt.Sprint(fd["title"]), "verifier") || !strings.Contains(fmt.Sprint(fd["title"]), name) ||
					!strings.Contains(fmt.Sprint(fd["todo"]), "drop "+name+" from agentkit.skills or add it to agentkit.exclude") {
					t.Fatalf("bot_skill_unsourced for %s: %v", name, fd)
				}
			}
			r := acp(t, f, "", "scan", "--module", "hooks")
			if r.code != 0 || !strings.Contains(r.stdout, "Bot verifier keeps skill ak-cook") ||
				!strings.Contains(r.stdout, "drop ak-cook from agentkit.skills or add it to agentkit.exclude in bot-homes.json") ||
				strings.Contains(r.stdout, "preview: acp bots sync") {
				t.Fatalf("scan text: exit %d\n%s", r.code, r.stdout)
			}
			sameTree(t, before, skills)
		})
	}
}
