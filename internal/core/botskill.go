package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A bot skill is a real folder in the home's skills folder (BotHome.Folder: <home>/skills, or
// <home>/.agents/skills for antigravity), not a link: Orca links only real folders of a bot's skills
// into the agents' skill folders, and Codex skips a skill whose SKILL.md is a symlink.
// So acp copies SKILL.md, links every other entry of the skill (scripts/, references/, ...) into
// the source install, and leaves a marker naming the source and the SKILL.md it wrote. That marker
// is the whole ledger: acp owns a real folder with a valid marker, its SKILL.md while the hash
// matches, and its links whose target is exactly <marker source>/<entry name>. A folder without the
// marker, and a link in the skills folder, are never acp's, wherever they point.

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
	if !isSHA256Hex(m.SHA) {
		return botMarker{}, false
	}
	if m.Source == "" || !filepath.IsAbs(m.Source) || !Within(filepath.Clean(m.Source), anchor) {
		return botMarker{}, false
	}
	return m, true
}

// isSHA256Hex reports whether s is a SHA-256 as acp writes it: 64 lower-case hex digits. Any other
// spelling, upper case included, never matches the hash acp computes, so it is not acp's marker.
func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// isBotSkill reports whether a home skill entry is acp's: a real folder with acp's marker. A link
// is never acp's, wherever it points.
func isBotSkill(p, anchor string) bool {
	if lstatIsLink(p) || !isRealDir(p) {
		return false
	}
	_, ok := readBotMarker(p, anchor)
	return ok
}

// isBotEntryLink reports whether an entry of a skill folder acp made from source is a link acp
// made: its raw target is exactly <source>/<entry name>, the string acp writes. Any other link,
// even one that leads to the same place, is someone else's. A dangling acp link still counts.
func isBotEntryLink(d, source string) bool {
	t, err := os.Readlink(d)
	return err == nil && t == filepath.Join(source, filepath.Base(d))
}

// isBotSkillMD reports whether md is the SKILL.md acp wrote: a regular file whose hash is sha.
func isBotSkillMD(md, sha string) bool {
	if fi, err := os.Lstat(md); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(md)
	sum := sha256.Sum256(data)
	return err == nil && hex.EncodeToString(sum[:]) == sha
}

// botSkillPlan is what one skill folder needs.
type botSkillPlan struct {
	state   string            // ok, create, refresh or blocked
	why     string            // blocked: what is in the way
	link    map[string]string // entry -> target to (re)link
	unlink  []string          // acp's links to remove
	writeMD bool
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
		return p.block("is a link acp did not make (to get acp's copy: rm %s, then acp bots sync)", dest)
	case !fi.IsDir():
		return p.block("is a file")
	}
	m, ok := readBotMarker(dest, anchor)
	if !ok {
		return p.block("is a folder acp did not make")
	}
	md := filepath.Join(dest, "SKILL.md")
	if Exists(md) && !isBotSkillMD(md, m.SHA) {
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
		case isBotEntryLink(d, source):
		case isBotEntryLink(d, m.Source):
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
		if isBotEntryLink(d, m.Source) {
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

// removeBotSkill removes a skill folder acp made: its links into the marker's source, the SKILL.md
// it wrote, the marker and the folder. Anything else inside stays, and so does the folder then; it
// returns why.
func removeBotSkill(dest, anchor string, dry bool) error {
	m, ok := readBotMarker(dest, anchor)
	if !ok {
		return fmt.Errorf("%s is not acp's", dest)
	}
	var remove []string
	for _, n := range sortedNames(dest) {
		d := filepath.Join(dest, n)
		switch {
		case n == BotSkillMarker:
		case n == "SKILL.md" && isBotSkillMD(d, m.SHA):
		case n != "SKILL.md" && isBotEntryLink(d, m.Source):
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
