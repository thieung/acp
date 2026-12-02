package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// PluginRuntimes are the runtimes a manifest's `plugins` entry may name. Plugins exist in Claude
// Code only; Codex has no plugin system.
var PluginRuntimes = []string{"claude"}

// Plugin is one entry of a manifest's `plugins` list: a Claude Code plugin named
// <plugin>@<marketplace>, the version the manifest pins (or "") and the rule files it brings.
type Plugin struct {
	Name    string
	Runtime string
	Version string
	Rules   []string
}

// Plugins lists the manifest's declared plugins in manifest order; runtime defaults to claude.
func (p *Project) Plugins() []Plugin {
	var out []Plugin
	for _, it := range p.Manifest.Array("plugins") {
		o, ok := it.(*Object)
		if !ok {
			continue
		}
		out = append(out, Plugin{Name: o.String("name"), Runtime: o.StringOr("runtime", "claude"),
			Version: o.String("version"), Rules: o.Strings("rules")})
	}
	return out
}

// Supported says whether acp can manage this plugin: a Claude Code plugin named <plugin>@<marketplace>.
func (pl Plugin) Supported() bool {
	for _, rt := range PluginRuntimes {
		if rt == pl.Runtime {
			return strings.Contains(pl.Name, "@")
		}
	}
	return false
}

// Short is the plugin name without its marketplace.
func (pl Plugin) Short() string { return strings.SplitN(pl.Name, "@", 2)[0] }

// PluginState is what Claude Code records for one declared plugin, read from
// ~/.claude/plugins/installed_plugins.json and the enabledPlugins of two settings files: the main
// checkout's .claude/settings.json (project scope) and ~/.claude/settings.json (user scope).
// It mirrors plugin_state of the Python acp.
type PluginState struct {
	Plugin
	Installed   string // version installed at project scope for the main checkout, "" when none
	Enabled     bool   // enabledPlugins[name] is true in <main>/.claude/settings.json
	UserEnabled bool   // enabledPlugins[name] is true in ~/.claude/settings.json
	UserVersion string // version installed at user scope, "" when none
}

// OK is the Python acp's ok: installed and enabled at project scope, at the pinned version if any.
func (s PluginState) OK() bool {
	return s.Installed != "" && s.Enabled && (s.Version == "" || s.Installed == s.Version)
}

// PluginRegistry is installed_plugins.json's path under the Claude Code home.
func PluginRegistry() string {
	return filepath.Join(GlobalHomes()["claude"], "plugins", "installed_plugins.json")
}

// ReadPluginState reads one plugin's state for a main checkout (already resolved). Missing or
// unreadable files count as nothing installed and nothing enabled.
func ReadPluginState(pl Plugin, main string) PluginState {
	s := PluginState{Plugin: pl}
	registry, _ := ReadObjectOr(PluginRegistry())
	for _, it := range registry.Object("plugins").Array(pl.Name) {
		install, ok := it.(*Object)
		if !ok {
			continue
		}
		switch install.String("scope") {
		case "project":
			if path := install.String("projectPath"); path != "" && resolvePath(path) == main {
				s.Installed = install.String("version")
			}
		case "user":
			if s.UserVersion == "" {
				s.UserVersion = install.String("version")
			}
		}
	}
	s.Enabled = pluginEnabled(filepath.Join(main, ".claude", "settings.json"), pl.Name)
	s.UserEnabled = pluginEnabled(filepath.Join(GlobalHomes()["claude"], "settings.json"), pl.Name)
	return s
}

// pluginEnabled is `enabledPlugins[name] is True` of one settings file.
func pluginEnabled(settings, name string) bool {
	o, err := ReadObjectOr(settings)
	if err != nil {
		return false
	}
	return o.Object("enabledPlugins").Bool(name)
}

// ClaudeCLI is the Claude Code CLI: ACP_CLAUDE when set, else PATH, else ~/.local/bin and
// ~/.claude/local (a local install often reached only by a shell alias). "" when not found.
func ClaudeCLI() string {
	home := HomeDir()
	p, _ := FindCLI("ACP_CLAUDE", "claude", filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"))
	return p
}

// ClaudeTimeout bounds one `claude plugin` call (ACP_CLAUDE_TIMEOUT, default 5m).
func ClaudeTimeout() time.Duration { return envDuration("ACP_CLAUDE_TIMEOUT", 5*time.Minute) }

// Marketplace is the part of the name after the @.
func (pl Plugin) Marketplace() string {
	if _, m, ok := strings.Cut(pl.Name, "@"); ok {
		return m
	}
	return ""
}

// marketplaceMissing reports whether known_marketplaces.json is readable and lacks the plugin's
// marketplace. An unreadable or absent file says nothing: claude then decides.
func marketplaceMissing(pl Plugin) bool {
	path := filepath.Join(GlobalHomes()["claude"], "plugins", "known_marketplaces.json")
	if !isFile(path) {
		return false
	}
	known, err := ReadObjectOr(path)
	if err != nil {
		return false
	}
	_, ok := known.Get(pl.Marketplace())
	return !ok
}

// PluginNotes is the drift acp reports but never repairs: a version other than the pin, and a
// copy still enabled at user scope.
func PluginNotes(s PluginState) []string {
	var notes []string
	if s.Version != "" && s.Installed != "" && s.Installed != s.Version {
		notes = append(notes, fmt.Sprintf("~ plugin %s: installed %s, manifest pins %s (`claude plugin update %s`, then move the pin)",
			s.Name, s.Installed, s.Version, s.Name))
	}
	if s.UserEnabled {
		notes = append(notes, fmt.Sprintf("~ plugin %s is also enabled at user scope: `claude plugin disable %s --scope user`",
			s.Name, s.Name))
	}
	return notes
}

// SyncPlugins installs or enables each declared Claude Code plugin at project scope in the main
// checkout: `claude plugin install <name> --scope project` when it is not installed for this
// checkout, `claude plugin enable <name> --scope project` when it is installed but disabled, and
// nothing when it is enabled. A dry run only reports. Version drift and a user-scope copy are
// reported, never repaired. Worktrees get the plugin through the mirrored .claude/settings.json.
// A missing claude or marketplace is an issue for that plugin; the rest of the sync goes on.
func (e *Engine) SyncPlugins(ctx context.Context, p *Project, main string, log *Log, dry bool) {
	main = resolvePath(main)
	for _, pl := range p.Plugins() {
		if !pl.Supported() {
			log.Issue("plugin '%s': runtime '%s' is not supported (Claude Code only, named <plugin>@<marketplace>)",
				pl.Name, pl.Runtime)
			continue
		}
		s := ReadPluginState(pl, main)
		ran := false
		switch {
		case s.Installed == "":
			log.Change("+ plugin %s --scope project", pl.Name)
			if !dry && e.claudePlugin(ctx, main, log, pl, "install") {
				ran, s = true, ReadPluginState(pl, main)
				if s.Installed == "" {
					log.Issue("plugin %s: claude finished but %s has no project install for %s",
						pl.Name, PluginRegistry(), main)
				}
			}
		case !s.Enabled:
			log.Change("+ plugin %s: enable --scope project", pl.Name)
			if !dry && e.claudePlugin(ctx, main, log, pl, "enable") {
				ran, s = true, ReadPluginState(pl, main)
			}
		default:
			log.Ok("plugin %s %s", pl.Name, s.Installed)
		}
		if ran && s.Installed != "" && !s.Enabled {
			log.Issue("plugin %s: installed but not enabled in %s", pl.Name, filepath.Join(main, ".claude", "settings.json"))
		}
		for _, note := range PluginNotes(s) {
			log.Change("%s", note)
		}
	}
}

// claudePlugin runs `claude plugin <verb> <name> --scope project --json` in the main checkout and
// reports why it could not or did not succeed.
func (e *Engine) claudePlugin(ctx context.Context, main string, log *Log, pl Plugin, verb string) bool {
	cli := ClaudeCLI()
	if cli == "" {
		log.Issue("plugin %s: the Claude Code CLI `claude` is not on PATH (or ACP_CLAUDE); run `claude plugin %s %s --scope project` in %s",
			pl.Name, verb, pl.Name, main)
		return false
	}
	if verb == "install" && marketplaceMissing(pl) {
		log.Issue("plugin %s: marketplace '%s' is not added on this machine; add it with `claude plugin marketplace add <source>`, then run acp sync again",
			pl.Name, pl.Marketplace())
		return false
	}
	args := []string{"plugin", verb, pl.Name, "--scope", "project", "--json"}
	res := Exec(ctx, ExecOpts{Dir: main, Timeout: ClaudeTimeout()}, cli, args...)
	if res.OK() {
		return true
	}
	var detail []string
	for _, line := range strings.Split(res.Stderr+res.Stdout, "\n") {
		if strings.TrimSpace(line) != "" {
			detail = append(detail, line)
		}
	}
	switch {
	case res.TimedOut:
		log.Issue("`claude plugin %s %s` timed out after %s (ACP_CLAUDE_TIMEOUT)", verb, pl.Name, ClaudeTimeout())
	case res.Err != nil:
		log.Issue("`claude plugin %s %s` failed: %v", verb, pl.Name, res.Err)
	default:
		last := "no output"
		if len(detail) > 0 {
			last = strings.TrimSpace(detail[len(detail)-1])
		}
		log.Issue("`claude plugin %s %s` failed (exit %d): %s", verb, pl.Name, res.Code, Redact(last))
	}
	if len(detail) > 40 {
		detail = detail[len(detail)-40:]
	}
	log.Details = append(log.Details, "$ claude "+strings.Join(args, " "))
	for _, line := range detail {
		log.Details = append(log.Details, Redact(line))
	}
	return false
}

// pluginRules maps each rule the supported plugins bring to the plugin that declares it.
func (p *Project) pluginRules() map[string]string {
	out := map[string]string{}
	for _, pl := range p.Plugins() {
		if !pl.Supported() {
			continue
		}
		for _, r := range pl.Rules {
			if _, ok := out[r]; !ok {
				out[r] = pl.Name
			}
		}
	}
	return out
}

// planRules links the rule files the manifest's plugins bring into the main checkout's
// .claude/rules/<rule>.md -> <control plane>/rules/<rule>.md, and drops links into rules/ the
// manifest no longer declares. Real files and links acp did not make are left alone.
func (s *session) planRules(p *Project) []op {
	const rel = ".claude/rules"
	rulesDir := s.e.Root.Rules()
	wanted := p.pluginRules()
	names := make([]string, 0, len(wanted))
	for n := range wanted {
		names = append(names, n)
	}
	sort.Strings(names)
	if parent := s.linkedParent(rel + "/x"); parent != "" {
		// acp never writes through a linked folder, but a rule missing behind it must still
		// keep the project out of the green: check each one read-only through the link.
		for _, name := range names {
			source := filepath.Join(rulesDir, name+".md")
			if !isFile(source) {
				s.log.Issue("rule '%s' of plugin %s is missing from %s", name, wanted[name], rulesDir)
				continue
			}
			key := rel + "/" + name + ".md"
			if exists(s.abs(key)) && realPath(s.abs(key)) == realPath(source) {
				continue
			}
			s.log.Issue("parent %s is a symlink acp does not manage; cannot link rule %s (%s -> %s)",
				parent, name, key, source)
			s.log.Fact("foreign_link", parent)
		}
		return nil
	}
	tracked := s.e.Tracked(s.dir)
	var ops []op
	for _, name := range names {
		key := rel + "/" + name + ".md"
		source := filepath.Join(rulesDir, name+".md")
		dest := s.abs(key)
		if !ValidName(name) {
			s.log.Issue("rule name %q of plugin %s is not valid", name, wanted[name])
			continue
		}
		if !isFile(source) {
			s.log.Issue("rule '%s' of plugin %s is missing from %s", name, wanted[name], rulesDir)
			continue
		}
		if tracked[key] {
			s.log.Issue("%s is tracked by git; left alone", key)
			continue
		}
		switch {
		case lstatIsLink(dest):
			if realPath(dest) == realPath(source) {
				s.record(key)
				continue
			}
			if !IsManaged(dest, []string{s.e.Root.Dir, s.main}, s.dir) {
				s.log.Issue("%s is a link acp did not make; left alone", key)
				s.log.Fact("foreign_link", key)
				continue
			}
			ops = append(ops, op{kind: opLink, rel: key, target: source, replace: true, line: "+ " + key})
		case Exists(dest):
			s.log.Issue("%s is a real file; left alone", key)
			s.log.Fact("real_dir_blocks_link", key)
		default:
			ops = append(ops, op{kind: opLink, rel: key, target: source, line: "+ " + key})
		}
	}
	folder := s.abs(rel)
	if fi, err := os.Lstat(folder); err != nil || !fi.IsDir() {
		return ops
	}
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		key := rel + "/" + entry.Name()
		path := filepath.Join(folder, entry.Name())
		if tracked[key] || !IsManaged(path, []string{rulesDir}, s.dir) {
			continue
		}
		if stem, ok := strings.CutSuffix(entry.Name(), ".md"); ok && wanted[stem] != "" && exists(path) {
			continue
		}
		ops = append(ops, op{kind: opUnlink, rel: key, line: "- " + key})
	}
	return ops
}
