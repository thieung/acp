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
