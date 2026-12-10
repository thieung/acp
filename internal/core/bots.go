package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Bot homes are agent homes that are not git repos, such as Orca's ~/.orca/bots/<bot>/. They get
// AgentKit skills only: acp installs the kit once into a source folder under its runtime folder and
// puts the selected ak-* skills into the home's skills folder (see BotHome.Folder). Hooks, rules,
// agents and settings stay in the source folder, which no agent runs in.

// BotHomesFile registers bot homes: bot-homes.json in the control plane.
func (r *Root) BotHomesFile() string { return filepath.Join(r.Dir, "bot-homes.json") }

// BotSkills holds one AgentKit source install per kit and channel. Every skill folder acp makes in a
// bot home names its source inside it, which is how acp tells its skills from anything else.
func (r *Root) BotSkills() string { return filepath.Join(r.Dir, "runtime", "bot-skills") }

// BotSource is the folder `ak kit init` runs in for a kit and channel.
func (r *Root) BotSource(kit, channel string) string {
	return filepath.Join(r.BotSkills(), kit+"-"+channel)
}

// DefaultBotDiscover is where Orca keeps its bots.
const DefaultBotDiscover = "~/.orca/bots"

// BotConfig is bot-homes.json:
//
//	{"schemaVersion": 1,
//	 "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": []},
//	 "discover": ["~/.orca/bots"], "homes": [], "skip": []}
//
// discover lists folders whose subfolders with a bot.json are bot homes; homes lists more homes;
// skip lists homes (paths or folder names) discover must leave out. skills is "all", comma-separated
// presets such as "minimal,pr", or a list of skill names.
type BotConfig struct {
	Present  bool // the file exists
	Object   *Object
	Kit      string
	Channel  string
	All      bool
	Skills   []string
	Exclude  []string
	Discover []string
	Homes    []string
	Skip     []string
	Problems []string // invalid settings; acp leaves bot homes alone while there are any
}

// ReadBotConfig reads bot-homes.json; a missing file is an empty, not present config.
func ReadBotConfig(r *Root) (*BotConfig, error) {
	o, err := ReadObjectOr(r.BotHomesFile())
	if err != nil {
		return nil, err
	}
	return ParseBotConfig(o, Exists(r.BotHomesFile())), nil
}

// ParseBotConfig reads a bot-homes.json object.
func ParseBotConfig(o *Object, present bool) *BotConfig {
	c := &BotConfig{Present: present, Object: o, All: true}
	ak := o.Object("agentkit")
	c.Kit, c.Channel = ak.StringOr("kit", "engineer"), ak.StringOr("channel", "beta")
	if !ValidName(c.Kit) {
		c.Problems = append(c.Problems, fmt.Sprintf("agentkit.kit %q is not a valid kit name", c.Kit))
	}
	if c.Channel != "beta" && c.Channel != "stable" {
		c.Problems = append(c.Problems, fmt.Sprintf("agentkit.channel %q is not beta or stable", c.Channel))
	}
	if v, ok := ak.Get("skills"); ok {
		switch s := v.(type) {
		case string:
			all, list, err := ResolvePresets(s, c.Kit)
			if err != nil {
				c.Problems = append(c.Problems, "agentkit.skills: "+err.Error())
			}
			c.All, c.Skills = all, list
		case []any:
			c.All, c.Skills = false, StringList(s)
		default:
			c.Problems = append(c.Problems, "agentkit.skills must be \"all\", presets or a list of skill names")
		}
	}
	c.Exclude = ak.Strings("exclude")
	if o.Has("discover") {
		c.Discover = o.Strings("discover")
	}
	c.Homes, c.Skip = o.Strings("homes"), o.Strings("skip")
	return c
}

// ExpandHome turns a leading ~/ into the home folder and makes the path absolute.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(HomeDir(), strings.TrimPrefix(p, "~"))
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// TildePath writes a path inside the home folder as ~/..., the form bot-homes.json keeps.
func TildePath(p string) string {
	home := filepath.Clean(HomeDir())
	if p == home {
		return "~"
	}
	if Within(p, home) {
		return "~/" + filepath.ToSlash(strings.TrimPrefix(p, home+string(filepath.Separator)))
	}
	return p
}

// BotHome is one registered bot home.
type BotHome struct {
	Path     string // absolute
	Name     string // bot.json "name", else the folder name
	Agent    string // bot.json "agent"
	Runtime  string // claude, codex or antigravity; "" when the agent is not one acp links skills for
	Explicit bool   // listed in homes rather than discovered
	Problem  string // why acp leaves this home alone
}

// BotAgents are the bot.json agents acp links skills for, in the order it names them.
var BotAgents = []string{"claude", "codex", "antigravity"}

// botSourceRuntimes maps a bot runtime to the AgentKit runtime whose skills its home gets.
// AgentKit has no Antigravity target; Antigravity loads skills in the open Agent Skills layout from
// <workspace>/.agents/skills, the folder the codex target installs, so it gets the codex skills.
var botSourceRuntimes = map[string]string{"claude": "claude", "codex": "codex", "antigravity": "codex"}

// SourceRuntime is the AgentKit runtime whose source install the home's skills come from.
func (h BotHome) SourceRuntime() string { return botSourceRuntimes[h.Runtime] }

// SkillsDir is the home's skills folder relative to the home. Orca links each real folder in a
// bot's skills/ into the home's .claude/skills and .agents/skills for Claude Code and Codex bots, so
// acp writes there. Antigravity bots load .agents/skills directly, the same folder as Codex
// (SkillDirs["codex"]), so acp writes the skills there.
func (h BotHome) SkillsDir() string {
	if h.Runtime == "antigravity" {
		return SkillDirs["codex"]
	}
	return "skills"
}

// otherSkillsDirs are the skills folders acp writes for the other runtimes, relative to the home.
// acp keeps no record of a home's previous runtime, so these are where a bot whose agent changed
// may still have acp's skills.
func (h BotHome) otherSkillsDirs() []string {
	seen := map[string]bool{h.SkillsDir(): true}
	var out []string
	for _, rt := range BotAgents {
		if d := (BotHome{Runtime: rt}).SkillsDir(); !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// Folder is where acp puts the home's skills.
func (h BotHome) Folder() string { return filepath.Join(h.Path, h.SkillsDir()) }

// folderProblem says why acp must not write the home's skills folder: a symlink or a file on the
// way from the home to it.
func (h BotHome) folderProblem() string { return h.pathProblem(h.SkillsDir()) }

// pathProblem says why acp must not write dir (relative to the home): a symlink or a file on the
// way from the home to it.
func (h BotHome) pathProblem(dir string) string {
	p := h.Path
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		p = filepath.Join(p, part)
		rel := filepath.ToSlash(strings.TrimPrefix(p, h.Path+string(filepath.Separator)))
		switch {
		case lstatIsLink(p):
			return rel + " is a symlink; acp does not write through it"
		case Exists(p) && !isRealDir(p):
			return rel + " is not a folder"
		}
	}
	return ""
}

// IsBotHome reports whether a folder has a bot.json (Orca writes one in every bot home).
func IsBotHome(dir string) bool { return isFile(filepath.Join(dir, "bot.json")) }

// readBotHome fills a home's name, agent and runtime from its bot.json.
func readBotHome(path string, explicit bool) BotHome {
	h := BotHome{Path: path, Name: filepath.Base(path), Explicit: explicit}
	switch {
	case !isDir(path):
		h.Problem = "the folder does not exist"
		return h
	case !IsBotHome(path):
		h.Problem = "no bot.json; not a bot home"
		return h
	}
	o, err := ReadObject(filepath.Join(path, "bot.json"))
	if err != nil {
		h.Problem = fmt.Sprintf("bot.json is unreadable: %v", err)
		return h
	}
	if n := o.String("name"); n != "" {
		h.Name = n
	}
	h.Agent = o.String("agent")
	if _, ok := botSourceRuntimes[h.Agent]; ok {
		h.Runtime = h.Agent
	} else {
		n := len(BotAgents) - 1
		h.Problem = fmt.Sprintf("bot.json agent %q is not %s or %s", h.Agent, strings.Join(BotAgents[:n], ", "), BotAgents[n])
	}
	return h
}

// BotHomes lists the homes the config registers: each discovered home, then each listed one, once
// per real folder, minus the skipped ones.
func (c *BotConfig) BotHomes() []BotHome {
	skip := map[string]bool{}
	for _, s := range c.Skip {
		if strings.ContainsRune(s, '/') || strings.HasPrefix(s, "~") {
			skip[resolvePath(ExpandHome(s))] = true
		} else {
			skip[s] = true
		}
	}
	seen := map[string]bool{}
	var out []BotHome
	add := func(path string, explicit bool) {
		key := resolvePath(path)
		if seen[key] || (!explicit && (skip[key] || skip[filepath.Base(path)])) {
			return
		}
		seen[key] = true
		out = append(out, readBotHome(path, explicit))
	}
	for _, d := range c.Discover {
		dir := ExpandHome(d)
		for _, name := range sortedNames(dir) {
			p := filepath.Join(dir, name)
			if strings.HasPrefix(name, ".") || !isRealDir(p) || !IsBotHome(p) {
				continue
			}
			add(p, false)
		}
	}
	for _, p := range c.Homes {
		add(ExpandHome(p), true)
	}
	return out
}

// BotTargets are the AgentKit targets the homes need, in TargetNames order.
func BotTargets(homes []BotHome) []string {
	need := map[string]bool{}
	for _, h := range homes {
		if h.Problem == "" {
			need[h.SourceRuntime()] = true
		}
	}
	var out []string
	for _, t := range TargetNames {
		if need[Targets[t]] {
			out = append(out, t)
		}
	}
	return out
}

// SyncBotSource installs or refreshes the configured kit in the bot source folder, for each target
// at the channel's pin. The whole kit is installed; the selection applies to the links. It returns
// the targets whose install or refresh failed (every target when there is no pin to install, as
// with a missing pin or an unreadable lock): their source may be missing, old or half written, so
// the homes that get skills from it are left as they are.
func (e *Engine) SyncBotSource(ctx context.Context, c *BotConfig, targets []string, log *Log, dry bool) map[string]bool {
	failed := map[string]bool{}
	pin := e.Root.PinnedVersion(c.Channel, c.Kit)
	if pin == "" {
		log.Issue("no %s/%s pin in agentkit-releases.lock.json; run `acp upgrade`", c.Channel, c.Kit)
		log.Fact("pin_missing", c.Channel+"/"+c.Kit)
		for _, t := range targets {
			failed[t] = true
		}
		return failed
	}
	src := e.Root.BotSource(c.Kit, c.Channel)
	if !dry {
		if err := os.MkdirAll(src, 0o755); err != nil {
			log.Issue("cannot create %s: %v", src, err)
			for _, t := range targets {
				failed[t] = true
			}
			return failed
		}
	}
	ak := &akBin{}
	k := KitSpec{Name: c.Kit, All: true, Primary: true}
	for _, target := range targets {
		if _, ok := e.syncKit(ctx, k, c.Channel, pin, src, target, ak, log, dry); !ok {
			failed[target] = true
		}
	}
	return failed
}

// BotSourceState is one target of the source install.
type BotSourceState struct {
	Target, Installed, Pin string
	// Index says AgentKit's ownership index (native-skill-paths.json) of the install is readable.
	// Without it acp cannot tell whether files of the pin are missing, so the source is not OK.
	Index bool
	OK    bool
}

// BotSourceStatus reads the source install for each target without changing anything.
func (e *Engine) BotSourceStatus(c *BotConfig, targets []string) []BotSourceState {
	pin := e.Root.PinnedVersion(c.Channel, c.Kit)
	src := e.Root.BotSource(c.Kit, c.Channel)
	var out []BotSourceState
	for _, t := range targets {
		have := InstalledVersion(InstallManifest(src, t, c.Kit))
		missing, index := KitFilesMissing(src, t, c.Kit)
		ok := pin != "" && have == pin && index && len(missing) == 0
		out = append(out, BotSourceState{Target: t, Installed: have, Pin: pin, Index: index, OK: ok})
	}
	return out
}

// BotHomeState is what one link pass found in a home.
type BotHomeState struct {
	Home     BotHome
	Wanted   int      // ak-* skills the selection gives this home
	Linked   int      // of those, in place and current before the pass
	Missing  []string // wanted and absent
	Outdated []string // acp's skill folders the source changed since
	Stale    []string // acp's skill folders the selection no longer wants
	Blocked  []string // wanted names held by something acp did not make
	Kept     []string // unwanted ak-* links into the bot source: not acp's, kept, only noted
	Leftover []string // acp's skill folders in another runtime's skills folder (<folder>/<name>): only noted
}

// OK reports a home with nothing to change and nothing in the way. Kept links and leftover skills
// are only noted and do not count.
func (s *BotHomeState) OK() bool {
	return s.Home.Problem == "" && len(s.Missing)+len(s.Outdated)+len(s.Stale)+len(s.Blocked) == 0
}

// Object is the state as JSON.
func (s *BotHomeState) Object() *Object {
	var problem any
	if s.Home.Problem != "" {
		problem = s.Home.Problem
	}
	var folder any
	if s.Home.Runtime != "" {
		folder = s.Home.Folder()
	}
	return Obj("path", s.Home.Path, "name", s.Home.Name, "agent", s.Home.Agent, "runtime", s.Home.Runtime,
		"skills_folder", folder, "explicit", s.Home.Explicit, "wanted", s.Wanted, "linked", s.Linked, "missing", nonNil(s.Missing),
		"outdated", nonNil(s.Outdated), "stale", nonNil(s.Stale), "blocked", nonNil(s.Blocked), "kept", nonNil(s.Kept), "leftover", nonNil(s.Leftover), "problem", problem, "ok", s.OK())
}

// botSkillNames lists the ak-* skills of the source install for a runtime.
func (e *Engine) botSkillNames(c *BotConfig, runtime string) []string {
	dir := filepath.Join(e.Root.BotSource(c.Kit, c.Channel), SkillDirs[runtime])
	var out []string
	for _, name := range sortedNames(dir) {
		if strings.HasPrefix(name, "ak-") && isRealDir(filepath.Join(dir, name)) && isFile(filepath.Join(dir, name, "SKILL.md")) {
			out = append(out, name)
		}
	}
	return out
}

// inAnyBotSource reports whether a skill is in the source install for any runtime.
func (e *Engine) inAnyBotSource(c *BotConfig, name string) bool {
	for _, rt := range Runtimes {
		if isFile(filepath.Join(e.Root.BotSource(c.Kit, c.Channel), SkillDirs[rt], name, "SKILL.md")) {
			return true
		}
	}
	return false
}

// SyncBotHome puts the selected skills of the source install into one home's skills folder (see
// botskill.go for the shape), refreshes the ones the source changed and removes the ones the
// selection dropped. It never touches anything but acp's skill folders (isBotSkill): a link is never
// acp's, wherever it points, and a wanted name held by one is reported. With dry it only reports.
// When this run's refresh of the home's source failed (srcFailed) it touches nothing and the home
// has a problem; when the source has no skills for the home's runtime it removes nothing: the home
// keeps the skills it has until a usable source exists. hold, when set, says why the source cannot
// be trusted to list every skill (an --offline run on a source not at the pin, or a source whose
// ownership index is gone): the pass adds and refreshes skills but removes none, and the home has
// hold as its problem; holdHint says what clears it.
func (e *Engine) SyncBotHome(c *BotConfig, h BotHome, log *Log, dry, srcFailed bool, hold, holdHint string) *BotHomeState {
	st := &BotHomeState{Home: h}
	label := h.Name
	if h.Problem != "" {
		log.Issue("%s (%s): %s; left alone", label, h.Path, h.Problem)
		log.Fact("bot_home_invalid", h.Path)
		return st
	}
	if srcFailed {
		target, _ := TargetOf(h.SourceRuntime())
		st.Home.Problem = fmt.Sprintf("the %s source install for %s did not refresh", c.Kit, target)
		log.Fact("bot_source_outdated", target)
		log.Issue("%s: %s; the home's skills are left as they are", label, st.Home.Problem)
		return st
	}
	folder := h.Folder()
	if p := h.folderProblem(); p != "" {
		st.Home.Problem = p
		log.Issue("%s: %s/%s; left alone", label, h.Path, p)
		log.Fact("bot_home_invalid", h.Path)
		return st
	}
	if hold != "" {
		target, _ := TargetOf(h.SourceRuntime())
		st.Home.Problem = hold
		log.Fact("bot_source_outdated", target)
		log.Issue("%s: %s; %s", label, hold, holdHint)
	}
	anchor := e.Root.BotSkills()
	available := e.botSkillNames(c, h.SourceRuntime())
	srcDir := filepath.Join(e.Root.BotSource(c.Kit, c.Channel), SkillDirs[h.SourceRuntime()])
	wanted := map[string]bool{}
	if len(available) > 0 {
		have := setOf(available)
		if c.All {
			skip := setOf(c.Exclude)
			for _, n := range available {
				if !skip[n] {
					wanted[n] = true
				}
			}
		} else {
			skip := setOf(c.Exclude)
			for _, n := range c.Skills {
				switch {
				case skip[n]:
				case have[n]:
					wanted[n] = true
				case e.inAnyBotSource(c, n):
					// A skill the kit ships for another runtime only, such as ak-team on Claude Code.
					log.Ok("%s: %s is not in the %s kit for %s; skipped", label, n, c.Kit, h.Runtime)
				default:
					log.Issue("%s: %s is not in the %s kit", label, n, c.Kit)
				}
			}
		}
	} else {
		target, _ := TargetOf(h.SourceRuntime())
		if hold == "" {
			// A hold already logged it.
			log.Fact("bot_source_outdated", target)
		}
		if dry {
			log.Change("~ %s: link the %s skills once the source install for %s exists", label, c.Kit, target)
		} else {
			log.Issue("%s: the %s source install has no skills for %s; nothing linked, the home's skills are kept", label, c.Kit, target)
		}
	}
	st.Wanted = len(wanted)
	madeFolder := false
	for _, name := range sortedKeys(wanted) {
		source, dest := filepath.Join(srcDir, name), filepath.Join(folder, name)
		plan := planBotSkill(dest, source, anchor)
		switch plan.state {
		case "ok":
			st.Linked++
			log.Ok("%s: %s", label, name)
			continue
		case "blocked":
			st.Blocked = append(st.Blocked, name)
			log.Issue("%s %s; left alone", dest, plan.why)
			log.Fact("bot_link_blocked", dest)
			continue
		case "create":
			st.Missing = append(st.Missing, name)
			log.Change("+ %s: %s", label, name)
		default:
			st.Outdated = append(st.Outdated, name)
			log.Change("~ %s: %s", label, name)
		}
		log.Fact("bot_links_drift", h.Path)
		if dry {
			continue
		}
		if !madeFolder {
			if err := os.MkdirAll(folder, 0o755); err != nil {
				log.Issue("cannot create %s: %v", folder, err)
				return st
			}
			madeFolder = true
		}
		if err := applyBotSkill(dest, source, plan); err != nil {
			log.Issue("cannot write %s: %v", dest, err)
		}
	}
	for _, name := range sortedNames(folder) {
		p := filepath.Join(folder, name)
		if wanted[name] {
			continue
		}
		if !isBotSkill(p, anchor) {
			if t, ok := rawLinkTarget(p); ok && strings.HasPrefix(name, "ak-") && Within(resolveAll(t), resolveAll(anchor)) {
				st.Kept = append(st.Kept, name)
				log.Ok("%s is a link into the bot source that acp did not make; kept (rm it if unwanted)", p)
			}
			continue
		}
		if len(available) == 0 {
			// No usable source: what the home has is all it gets, so nothing is stale.
			continue
		}
		if hold != "" {
			// The source may have lost this skill part way through a refresh: keep it.
			log.Ok("%s: %s is not in the source; kept while the source is not at the pin", label, name)
			continue
		}
		st.Stale = append(st.Stale, name)
		log.Change("- %s: %s", label, name)
		log.Fact("bot_links_drift", h.Path)
		if err := removeBotSkill(p, anchor, dry); err != nil {
			log.Issue("cannot remove %s: %v", p, err)
		}
	}
	e.notePreviousRuntimeSkills(st, log)
	return st
}

// notePreviousRuntimeSkills lists, under Leftover as <folder>/<name> relative to the home, acp's
// skill folders (isBotSkill: real folders with acp's marker) in the skills folders of the other
// runtimes, where a bot whose agent changed (codex to antigravity, or claude to antigravity and
// back) still has them. It only reports: the running agent, or Orca's links, may still read them,
// and acp cannot tell whether the new runtime's copy works yet, so they stay until removed by hand.
func (e *Engine) notePreviousRuntimeSkills(st *BotHomeState, log *Log) {
	h, anchor := st.Home, e.Root.BotSkills()
	for _, rel := range h.otherSkillsDirs() {
		dir := filepath.Join(h.Path, rel)
		if h.pathProblem(rel) != "" || !isRealDir(dir) {
			continue
		}
		for _, name := range sortedNames(dir) {
			if !isBotSkill(filepath.Join(dir, name), anchor) {
				continue
			}
			entry := filepath.ToSlash(filepath.Join(rel, name))
			st.Leftover = append(st.Leftover, entry)
			log.Ok("%s: %s is acp's skill from the bot's previous agent; kept (remove it by hand once nothing uses it)", h.Name, entry)
		}
	}
}

// rawLinkTarget is a symlink's target as os.Readlink gives it, put after the link's folder when it
// is relative, and not cleaned: "a/link/../b" must go through link before "..", as the system does.
func rawLinkTarget(link string) (string, bool) {
	dest, err := os.Readlink(link)
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Dir(link) + string(filepath.Separator) + dest
	}
	return dest, true
}

// resolveAll resolves every link on the way to p, so two spellings of one place (/tmp and
// /private/tmp, or a linked ACP_ROOT) compare equal. p is not cleaned first: a ".." after a link
// goes up from where the link points, as the system resolves it. For a path that does not exist,
// such as the target of a dangling link, it resolves the longest leading part that exists and
// joins the rest as written.
func resolveAll(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	sep := string(filepath.Separator)
	parts := strings.Split(p, sep)
	for i := len(parts) - 1; i > 0; i-- {
		head := strings.Join(parts[:i], sep)
		if head == "" {
			head = sep
		}
		if real, err := filepath.EvalSymlinks(head); err == nil {
			return filepath.Join(append([]string{real}, parts[i:]...)...)
		}
	}
	return filepath.Clean(p)
}

// UnlinkBotHome removes every skill folder acp made in a home's skills folder (see isBotSkill) and
// the folder itself when that leaves it empty. It returns the removed names; a skill that holds
// something acp did not make stays and is an error, and the other skills are still removed.
func UnlinkBotHome(root *Root, h BotHome, dry bool) ([]string, error) {
	folder := h.Folder()
	if h.folderProblem() != "" || !isRealDir(folder) {
		return nil, nil
	}
	var removed []string
	var errs []error
	for _, name := range sortedNames(folder) {
		p := filepath.Join(folder, name)
		if !isBotSkill(p, root.BotSkills()) {
			continue
		}
		if err := removeBotSkill(p, root.BotSkills(), dry); err != nil {
			errs = append(errs, err)
			continue
		}
		removed = append(removed, name)
	}
	if len(errs) > 0 {
		return removed, errors.Join(errs...)
	}
	if !dry && len(removed) > 0 {
		// The skills folder, then the folders on the way to it (.agents for .agents/skills), each
		// only when empty and never through a symlink: anything else inside stays, and so does
		// the folder.
		for rel := h.SkillsDir(); rel != "." && rel != string(filepath.Separator); rel = filepath.Dir(rel) {
			p := filepath.Join(h.Path, rel)
			if lstatIsLink(p) || !isRealDir(p) || os.Remove(p) != nil {
				break
			}
		}
	}
	return removed, nil
}

// BotSyncOpts control one bot-home sync.
type BotSyncOpts struct {
	Dry     bool
	Native  bool // install or refresh the source (false: links only)
	Offline bool // --offline: the source is used as it is, so one not at the pin removes nothing
}

// BotReport is one bot-home pass: the source install, then each home.
type BotReport struct {
	Config  *BotConfig
	Source  *Log
	Logs    []*Log
	States  []*BotHomeState
	Sources []BotSourceState
	Targets []string
}

// Healthy reports nothing to change and no problem.
func (r *BotReport) Healthy() bool {
	if len(r.Config.Problems) > 0 || len(r.Source.Issues)+len(r.Source.Changes) > 0 {
		return false
	}
	for _, s := range r.Sources {
		if !s.OK {
			return false
		}
	}
	for _, s := range r.States {
		if !s.OK() {
			return false
		}
	}
	return true
}

// Object is the report as JSON.
func (r *BotReport) Object(root *Root) *Object {
	homes := []any{}
	for _, s := range r.States {
		homes = append(homes, s.Object())
	}
	sources := []any{}
	for _, s := range r.Sources {
		sources = append(sources, Obj("target", s.Target, "installed", s.Installed, "pin", s.Pin, "ok", s.OK))
	}
	c := r.Config
	return Obj("config", root.BotHomesFile(), "present", c.Present, "kit", c.Kit, "channel", c.Channel,
		"pin", root.PinnedVersion(c.Channel, c.Kit), "source", root.BotSource(c.Kit, c.Channel),
		"targets", AnyList(nonNil(r.Targets)), "source_targets", sources, "homes", homes,
		"problems", AnyList(nonNil(c.Problems)), "healthy", r.Healthy())
}

// sourceHold says why a run does not trust the source install for one target to list every skill.
func sourceHold(c *BotConfig, s BotSourceState) string {
	head := fmt.Sprintf("the %s source install for %s", c.Kit, s.Target)
	switch {
	case s.Pin == "":
		return fmt.Sprintf("%s cannot be checked: no %s/%s pin", head, c.Channel, c.Kit)
	case s.Installed == "":
		return fmt.Sprintf("%s is not installed (pin %s)", head, s.Pin)
	case s.Installed != s.Pin:
		return fmt.Sprintf("%s is at %s, not the pin %s", head, s.Installed, s.Pin)
	case !s.Index:
		return fmt.Sprintf("%s has no readable native-skill-paths.json, so acp cannot confirm the files of the pin %s", head, s.Pin)
	}
	return fmt.Sprintf("%s is missing files of the pin %s", head, s.Pin)
}

// SyncBots brings the source install and every registered home in line with bot-homes.json. With
// o.Dry it changes nothing, which is also how status and scan read the state.
func (e *Engine) SyncBots(ctx context.Context, c *BotConfig, o BotSyncOpts) *BotReport {
	r := &BotReport{Config: c, Source: NewLog("bot skills source  " + e.Root.BotSource(c.Kit, c.Channel))}
	for _, p := range c.Problems {
		r.Source.Issue("bot-homes.json: %s", p)
	}
	if len(c.Problems) > 0 {
		return r
	}
	homes := c.BotHomes()
	r.Targets = BotTargets(homes)
	failed := map[string]bool{}
	if o.Native {
		failed = e.SyncBotSource(ctx, c, r.Targets, r.Source, o.Dry)
	}
	r.Sources = e.BotSourceStatus(c, r.Targets)
	if !o.Native {
		for _, s := range r.Sources {
			if !s.OK {
				installed := s.Installed
				if installed == "" {
					installed = "not installed"
				}
				r.Source.Fact("bot_source_outdated", s.Target)
				r.Source.Ok("AgentKit %s %s: %s, pin %s (acp bots sync installs it)", c.Kit, s.Target, installed, s.Pin)
			}
		}
	}
	if o.Dry && o.Native {
		// A dry run left the source as it was; links are planned against what is there now.
		r.Sources = e.BotSourceStatus(c, r.Targets)
	}
	// A skill goes from a home only when its source is confirmed complete at the pin: at the pin,
	// with a readable ownership index and none of its files missing. An --offline run cannot tell a
	// skill the pin dropped from one a refresh that failed part way did not write yet. A native run
	// does not refresh a source at the pin whose index is gone, so it cannot confirm it either; a
	// source that a native run reinstalls or refreshes is judged after it (a dry run predicts it).
	hold := map[string]string{}
	hint := "acp adds and refreshes skills but removes none until the source install is complete at the pin"
	if o.Offline && !o.Native {
		hint = "--offline adds and refreshes skills but removes none until acp bots sync refreshes the source"
	}
	for _, s := range r.Sources {
		switch {
		case s.OK || failed[s.Target]:
		case o.Offline && !o.Native, o.Native && (!o.Dry || (s.Pin != "" && s.Installed == s.Pin && !s.Index)):
			hold[s.Target] = sourceHold(c, s)
		}
	}
	for _, h := range homes {
		log := NewLog("  bot " + h.Name + "  " + h.Path)
		target, _ := TargetOf(h.SourceRuntime())
		r.States = append(r.States, e.SyncBotHome(c, h, log, o.Dry, failed[target], hold[target], hint))
		r.Logs = append(r.Logs, log)
	}
	return r
}
