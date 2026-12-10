package core

import (
	"os"
	"path/filepath"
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
	if !isBotSkill(dest, anchor, func(string) bool { return true }) {
		t.Fatal("acp's own folder is not recognized")
	}

	foreign := filepath.Join(base, "home/skills/ak-help")
	os.MkdirAll(foreign, 0o755)
	os.WriteFile(filepath.Join(foreign, "SKILL.md"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(foreign, BotSkillMarker), []byte(`{"source": "`+filepath.Join(base, "elsewhere")+`", "skill_md_sha256": ""}`), 0o644)
	if isBotSkill(foreign, anchor, func(string) bool { return true }) {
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

// A link is acp's only when, after following every link, it is the skill folder of its own name in
// a bot source install and that name is configured. Where its target path points is not enough.
func TestOldBotLinkMustResolveToTheSameNamedSkillInTheBotSource(t *testing.T) {
	base := t.TempDir()
	anchor := filepath.Join(base, "cp/runtime/bot-skills")
	skills := filepath.Join(anchor, "engineer-beta/.agents/skills")
	for _, n := range []string{"ak-cook", "ak-code-review"} {
		os.MkdirAll(filepath.Join(skills, n), 0o755)
		os.WriteFile(filepath.Join(skills, n, "SKILL.md"), []byte("---\nname: "+n+"\n---\n"), 0o644)
	}
	outside := filepath.Join(base, "outside")
	os.MkdirAll(filepath.Join(outside, "ak-cook"), 0o755)
	os.WriteFile(filepath.Join(outside, "ak-cook/SKILL.md"), []byte("mine"), 0o644)
	os.Symlink(outside, filepath.Join(skills, "vendor"))
	home := filepath.Join(base, "home/.agents/skills")
	os.MkdirAll(home, 0o755)
	link := func(name, target string) string {
		p := filepath.Join(home, name)
		os.Remove(p)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	all := func(n string) bool { return n == "ak-cook" || n == "ak-code-review" }
	none := func(string) bool { return false }

	if p := link("ak-cook", filepath.Join(skills, "ak-cook")); !isOldBotLink(p, anchor) || !isBotSkill(p, anchor, all) {
		t.Fatal("a link to the same-named skill in the bot source is acp's")
	}
	if p := link("ak-cook", filepath.Join(skills, "ak-cook")); isBotSkill(p, anchor, none) {
		t.Fatal("a link whose name is not configured is not acp's")
	}
	if p := link("my-review-shortcut", filepath.Join(skills, "ak-code-review")); isOldBotLink(p, anchor) || isBotSkill(p, anchor, all) {
		t.Fatal("an alias to a skill in the bot source is the user's")
	}
	if p := link("ak-cook", filepath.Join(skills, "ak-code-review")); isOldBotLink(p, anchor) {
		t.Fatal("a link to another skill is not acp's")
	}
	if p := link("ak-cook", filepath.Join(skills, "vendor/ak-cook")); isOldBotLink(p, anchor) || isBotSkill(p, anchor, all) {
		t.Fatal("a link that leaves the bot source through a linked folder is not acp's")
	}
	if p := link("ak-cook", filepath.Join(skills, "vendor/ak-cook")); planBotSkill(p, filepath.Join(skills, "ak-cook"), anchor).state != "blocked" {
		t.Fatal("a wanted name held by a link that leaves the bot source must be blocked")
	}
	// The manual workaround, a link to another runtime's copy in the bot source, is still adopted.
	claude := filepath.Join(anchor, "engineer-beta/.claude/skills/ak-cook")
	os.MkdirAll(claude, 0o755)
	os.WriteFile(filepath.Join(claude, "SKILL.md"), []byte("x"), 0o644)
	if p := link("ak-cook", claude); !isOldBotLink(p, anchor) {
		t.Fatal("a link to the Claude Code copy of the same skill is acp's to replace")
	}
}
