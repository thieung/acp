package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A bot skill is a real folder in the home's skills folder (BotHome.Folder: <home>/skills, or
// <home>/.agents/skills for antigravity), not a link: Orca links only real folders of a bot's skills
// into the agents' skill folders, and Codex skips a skill whose SKILL.md is a symlink.
// So acp copies SKILL.md, links every other entry of the skill (scripts/, references/, ...) into
// the source install, and leaves a marker naming the source and the SKILL.md it wrote. A folder
// without that marker is never acp's.

// BotSkillMarker marks a skill folder acp made in a bot home.
const BotSkillMarker = ".acp-bot-skill.json"

func fileSHA(p string) string {
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type botMarker struct{ Source, SHA string }

// readBotMarker reads the marker of a skill folder acp made, if it points inside anchor.
func readBotMarker(dir, anchor string) (botMarker, bool) {
	if !isFile(filepath.Join(dir, BotSkillMarker)) || lstatIsLink(filepath.Join(dir, BotSkillMarker)) {
		return botMarker{}, false
	}
	o, err := ReadObject(filepath.Join(dir, BotSkillMarker))
	if err != nil {
		return botMarker{}, false
	}
	m := botMarker{Source: o.String("source"), SHA: o.String("skill_md_sha256")}
	if m.Source == "" || !filepath.IsAbs(m.Source) || !Within(filepath.Clean(m.Source), anchor) {
		return botMarker{}, false
	}
	return m, true
}

// isBotSkill reports whether a home skill entry is acp's: a folder with acp's marker, or a link an
// older acp made (see isOldBotLink) whose name is in the configured skill set.
func isBotSkill(p, anchor string, configured func(string) bool) bool {
	if lstatIsLink(p) {
		return configured(filepath.Base(p)) && isOldBotLink(p, anchor)
	}
	_, ok := readBotMarker(p, anchor)
	return ok && isRealDir(p)
}

// isOldBotLink reports whether a link in a home's skills folder is one an older acp made (or the
// hand-made workaround acp adopts): after following every link it is the skill folder of the same
// name in a bot source install, <anchor>/<kit>-<channel>/<runtime skills folder>/<name>. Where the
// target path points is not enough: an alias (my-shortcut -> .../ak-code-review) or a link that
// leaves the bot source through a linked folder inside it is someone else's, and acp keeps it.
func isOldBotLink(p, anchor string) bool {
	if !lstatIsLink(p) {
		return false
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil || !isRealDir(real) || !isFile(filepath.Join(real, "SKILL.md")) {
		return false
	}
	base, err := filepath.EvalSymlinks(anchor)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, real)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 || parts[0] == ".." || parts[len(parts)-1] != filepath.Base(p) {
		return false
	}
	for _, rt := range Runtimes {
		if strings.Join(parts[1:len(parts)-1], "/") == SkillDirs[rt] {
			return true
		}
	}
	return false
}

// botSkillPlan is what one skill folder needs.
type botSkillPlan struct {
	state   string            // ok, create, refresh or blocked
	why     string            // blocked: what is in the way
	link    map[string]string // entry -> target to (re)link
	unlink  []string          // acp's links to remove
	writeMD bool
	relink  bool // dest is a link acp made; it becomes a folder
}

func (p *botSkillPlan) block(format string, a ...any) botSkillPlan {
	return botSkillPlan{state: "blocked", why: fmt.Sprintf(format, a...)}
}

// planBotSkill compares one home skill folder with its source skill.
func planBotSkill(dest, source, anchor string) botSkillPlan {
	p := botSkillPlan{state: "ok", link: map[string]string{}}
	srcEntries := []string{}
	for _, n := range sortedNames(source) {
		if n != "SKILL.md" && n != BotSkillMarker {
			srcEntries = append(srcEntries, n)
		}
	}
	full := func(state string) botSkillPlan {
		p.state, p.writeMD = state, true
		for _, n := range srcEntries {
			p.link[n] = filepath.Join(source, n)
		}
		return p
	}
	fi, err := os.Lstat(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return full("create")
	case err != nil:
		return p.block("%v", err)
	case fi.Mode()&os.ModeSymlink != 0:
		// dest's name is one the home wants, so it is in the configured set.
		if isOldBotLink(dest, anchor) {
			p.relink = true
			return full("refresh")
		}
		return p.block("is a link acp did not make")
	case !fi.IsDir():
		return p.block("is a file")
	}
	m, ok := readBotMarker(dest, anchor)
	if !ok {
		return p.block("is a folder acp did not make")
	}
	md := filepath.Join(dest, "SKILL.md")
	if Exists(md) && (lstatIsLink(md) || fileSHA(md) != m.SHA) {
		return p.block("has a SKILL.md changed by hand")
	}
	if !Exists(md) || m.Source != source || fileSHA(filepath.Join(source, "SKILL.md")) != m.SHA {
		p.writeMD = true
	}
	want := setOf(srcEntries)
	for _, n := range srcEntries {
		d, target := filepath.Join(dest, n), filepath.Join(source, n)
		switch {
		case !Exists(d):
			p.link[n] = target
		case lstatIsLink(d) && linkPointsTo(d, target):
		case lstatIsLink(d) && IsManaged(d, []string{anchor}, ""):
			p.link[n] = target
		default:
			return p.block("has %s, which acp did not make", n)
		}
	}
	for _, n := range sortedNames(dest) {
		if want[n] || n == "SKILL.md" || n == BotSkillMarker {
			continue
		}
		d := filepath.Join(dest, n)
		if lstatIsLink(d) && IsManaged(d, []string{anchor}, "") {
			p.unlink = append(p.unlink, n)
			continue
		}
		return p.block("has %s, which acp did not make", n)
	}
	if p.writeMD || len(p.link)+len(p.unlink) > 0 {
		p.state = "refresh"
	}
	return p
}

// applyBotSkill makes dest match the plan.
func applyBotSkill(dest, source string, p botSkillPlan) error {
	if p.relink {
		if err := os.Remove(dest); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, n := range p.unlink {
		if err := os.Remove(filepath.Join(dest, n)); err != nil {
			return err
		}
	}
	for _, n := range sortedMapKeys(p.link) {
		d := filepath.Join(dest, n)
		if lstatIsLink(d) {
			if err := os.Remove(d); err != nil {
				return err
			}
		}
		if err := os.Symlink(p.link[n], d); err != nil {
			return err
		}
	}
	if !p.writeMD {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(source, "SKILL.md"))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	// The marker goes first: a crash between the two leaves a SKILL.md the marker does not match,
	// which the next run reports instead of overwriting.
	marker := Obj("schemaVersion", 1, "source", source, "skill_md_sha256", hex.EncodeToString(sum[:]),
		"note", "made by acp bots sync; acp replaces or removes this skill folder")
	if err := WriteJSON(filepath.Join(dest, BotSkillMarker), marker, 0o644); err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(dest, "SKILL.md"), data, 0o644)
}

// removeBotSkill removes a skill acp made: its links into anchor, the SKILL.md it wrote, the marker
// and the folder. Anything else inside stays, and so does the folder then; it returns why.
func removeBotSkill(dest, anchor string, dry bool) error {
	if lstatIsLink(dest) {
		if dry {
			return nil
		}
		return os.Remove(dest)
	}
	m, ok := readBotMarker(dest, anchor)
	if !ok {
		return fmt.Errorf("%s is not acp's", dest)
	}
	var remove []string
	for _, n := range sortedNames(dest) {
		d := filepath.Join(dest, n)
		switch {
		case n == BotSkillMarker:
		case n == "SKILL.md" && !lstatIsLink(d) && fileSHA(d) == m.SHA:
		case lstatIsLink(d) && IsManaged(d, []string{anchor}, ""):
		default:
			return fmt.Errorf("%s has %s, which acp did not make; left alone", dest, n)
		}
		remove = append(remove, d)
	}
	if dry {
		return nil
	}
	for _, d := range remove {
		if d == filepath.Join(dest, BotSkillMarker) {
			continue
		}
		if err := os.Remove(d); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(dest, BotSkillMarker)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Remove(dest)
}
