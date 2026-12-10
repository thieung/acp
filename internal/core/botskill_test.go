package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A marker is acp's only when it names a source inside the bot source folder: a folder whose
// marker points elsewhere is someone else's, so acp neither refreshes nor removes it.
func TestBotSkillMarkerMustPointIntoTheBotSource(t *testing.T) {
	base := t.TempDir()
	anchor := filepath.Join(base, "cp/runtime/bot-skills")
	src := filepath.Join(anchor, "engineer-beta/.claude/skills/ak-plan")
	os.MkdirAll(filepath.Join(src, "references"), 0o755)
	os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: ak-plan\n---\n"), 0o644)
	dest := filepath.Join(base, "home/skills/ak-plan")

	p := planBotSkill(dest, src, anchor)
	if p.state != "create" || !p.writeMD || p.link["references"] != filepath.Join(src, "references") {
		t.Fatalf("plan for a missing skill: %+v", p)
	}
	if err := applyBotSkill(dest, src, p); err != nil {
		t.Fatal(err)
	}
	if p := planBotSkill(dest, src, anchor); p.state != "ok" {
		t.Fatalf("after apply: %+v", p)
	}
	if !isBotSkill(dest, anchor) {
		t.Fatal("acp's own folder is not recognized")
	}

	foreign := filepath.Join(base, "home/skills/ak-help")
	os.MkdirAll(foreign, 0o755)
	os.WriteFile(filepath.Join(foreign, "SKILL.md"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(foreign, BotSkillMarker), []byte(`{"source": "`+filepath.Join(base, "elsewhere")+`", "skill_md_sha256": ""}`), 0o644)
	if isBotSkill(foreign, anchor) {
		t.Fatal("a marker pointing outside the bot source made the folder acp's")
	}
	if p := planBotSkill(foreign, src, anchor); p.state != "blocked" {
		t.Fatalf("foreign folder: %+v", p)
	}
	if err := removeBotSkill(foreign, anchor, false); err == nil || !Exists(filepath.Join(foreign, "SKILL.md")) {
		t.Fatalf("removeBotSkill took a foreign folder: %v", err)
	}
	if err := removeBotSkill(dest, anchor, false); err != nil || Exists(dest) {
		t.Fatalf("removeBotSkill left acp's folder: %v", err)
	}
	if !Exists(filepath.Join(src, "SKILL.md")) || !isRealDir(filepath.Join(src, "references")) {
		t.Fatal("removing the home skill touched the source")
	}
}

// Discovery reads bot.json's agent: claude and codex homes get skills in <home>/skills (Orca links
// them on), an antigravity home gets the codex skills in its own .agents/skills, and an agent acp
// does not know is left alone with a problem.
func TestBotHomesDiscoverAntigravityAndLeaveUnknownAgentsAlone(t *testing.T) {
	bots := t.TempDir()
	for name, agent := range map[string]string{"scout": "claude", "verifier": "codex", "reviewer": "antigravity", "odd": "gemini"} {
		os.MkdirAll(filepath.Join(bots, name), 0o755)
		os.WriteFile(filepath.Join(bots, name, "bot.json"), []byte(`{"agent": "`+agent+`"}`), 0o644)
	}
	c := ParseBotConfig(Obj("discover", []any{bots}), true)
	byName := map[string]BotHome{}
	for _, h := range c.BotHomes() {
		byName[h.Name] = h
	}
	rev, odd := byName["reviewer"], byName["odd"]
	if rev.Problem != "" || rev.Runtime != "antigravity" || rev.Folder() != filepath.Join(bots, "reviewer", ".agents", "skills") {
		t.Fatalf("antigravity home: %+v folder %s", rev, rev.Folder())
	}
	if byName["scout"].Folder() != filepath.Join(bots, "scout", "skills") || byName["verifier"].Folder() != filepath.Join(bots, "verifier", "skills") {
		t.Fatal("claude and codex homes must keep <home>/skills")
	}
	if odd.Runtime != "" || odd.Problem != `bot.json agent "gemini" is not claude, codex or antigravity` {
		t.Fatalf("unknown agent: %+v", odd)
	}
	if got := BotTargets([]BotHome{rev, odd}); len(got) != 1 || got[0] != "codex" {
		t.Fatalf("an antigravity home needs the codex target, got %v", got)
	}
}

// acp writes the SKILL.md digest in lower-case hex. A marker whose digest is spelled any other way,
// upper case included, is not acp's: the folder is neither refreshed nor removed.
func TestBotSkillMarkerDigestMustBeLowerCaseHex(t *testing.T) {
	base := t.TempDir()
	anchor := filepath.Join(base, "cp/runtime/bot-skills")
	src := filepath.Join(anchor, "engineer-beta/.claude/skills/ak-plan")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: ak-plan\n---\n"), 0o644)
	dest := filepath.Join(base, "home/skills/ak-plan")
	if err := applyBotSkill(dest, src, planBotSkill(dest, src, anchor)); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dest, BotSkillMarker)
	data, _ := os.ReadFile(marker)
	sha := fileSHA(filepath.Join(src, "SKILL.md"))
	if !strings.Contains(string(data), sha) || !isBotSkill(dest, anchor) {
		t.Fatalf("acp's own marker is not lower-case hex or not recognized: %s", data)
	}
	os.WriteFile(marker, []byte(strings.Replace(string(data), sha, strings.ToUpper(sha), 1)), 0o644)
	if _, ok := readBotMarker(dest, anchor); ok || isBotSkill(dest, anchor) {
		t.Fatal("a marker with an upper-case digest made the folder acp's")
	}
	if p := planBotSkill(dest, src, anchor); p.state != "blocked" || p.why != "is a folder acp did not make" {
		t.Fatalf("plan for a folder with an upper-case digest: %+v", p)
	}
	if err := removeBotSkill(dest, anchor, false); err == nil || !Exists(filepath.Join(dest, "SKILL.md")) {
		t.Fatalf("removeBotSkill took a folder with an upper-case digest: %v", err)
	}
}

// A home held back because its source cannot be trusted, and whose source has no skills at all,
// gets one bot_source_outdated fact, not one for the hold and one for the missing skills.
func TestBotHomeHeldWithoutASourceLogsTheOutdatedSourceOnce(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "bots/scout")
	os.MkdirAll(home, 0o755)
	e := NewEngine(&Root{Dir: filepath.Join(base, "cp")})
	c := &BotConfig{Kit: "engineer", Channel: "beta", All: true}
	for _, dry := range []bool{true, false} {
		log := NewLog("scout")
		st := e.SyncBotHome(c, BotHome{Path: home, Name: "scout", Agent: "claude", Runtime: "claude"}, log, dry, false,
			"the engineer source install for claude-code is not installed (pin 1.0.0)", "hint")
		n := 0
		for _, f := range log.Facts {
			if f.Code == "bot_source_outdated" {
				n++
			}
		}
		if n != 1 || st.OK() {
			t.Fatalf("dry %v: %d bot_source_outdated facts (want 1), state %+v", dry, n, st)
		}
	}
}
