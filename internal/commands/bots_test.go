package commands

import (
	"os"
	"path/filepath"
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
	f := testkit.New(t)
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
	f := testkit.New(t)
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

	// A link an older acp made into the bot source becomes a folder; a skill the kit dropped goes.
	os.RemoveAll(filepath.Join(home, "ak-cook"))
	old := filepath.Join(f.CP, "runtime/bot-skills/engineer-stable/.claude/skills/ak-cook")
	f.Write(filepath.Join(old, "SKILL.md"), "old")
	f.Symlink(old, filepath.Join(home, "ak-cook"))
	mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	botSkill(t, f, filepath.Join(home, "ak-cook"), filepath.Join(src, "ak-cook"))
	os.RemoveAll(filepath.Join(src, "ak-plan"))
	r = mustOK(t, acp(t, f, "", "bots", "sync", "--offline"))
	if !strings.Contains(r.stdout, "- scout: ak-plan") || f.Exists(filepath.Join(home, "ak-plan")) {
		t.Fatalf("the dropped skill is still there:\n%s", r.stdout)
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
	f := testkit.New(t)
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
	f := testkit.New(t)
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
	f := testkit.New(t)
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
	f := testkit.New(t)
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
