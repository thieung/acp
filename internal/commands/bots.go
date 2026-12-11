package commands

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/thieung/acp/internal/core"
)

// cmdBots shows, syncs or changes the bot homes bot-homes.json registers.
func cmdBots(e *Env, a *Args) (int, error) {
	root, err := e.Root()
	if err != nil {
		return 0, err
	}
	action := a.Str("action")
	if (action == "status" || action == "sync") && (len(a.List("paths")) > 0 || len(a.List("discover")) > 0) {
		return 0, usageErr("bots %s takes no folders; use bots add or bots remove", action)
	}
	switch action {
	case "sync":
		return botsSync(e, a, root)
	case "add", "remove":
		return botsEdit(e, a, root)
	}
	return botsStatus(e, a, root)
}

// botReport reads the bot homes without changing anything.
func botReport(root *core.Root) (*core.BotReport, error) {
	c, err := core.ReadBotConfig(root)
	if err != nil {
		return nil, err
	}
	return core.NewEngine(root).SyncBots(context.Background(), c, core.BotSyncOpts{Dry: true}), nil
}

func botsStatus(e *Env, a *Args, root *core.Root) (int, error) {
	r, err := botReport(root)
	if err != nil {
		return 0, err
	}
	e.Set("bot_homes", r.Object(root))
	if !r.Config.Present {
		e.Printf("no bot homes: %s does not exist\n", root.BotHomesFile())
		e.Printf("%s\n", e.Paint("2", "register Orca's bots: acp bots add --discover "+core.DefaultBotDiscover+" --apply"))
		return 0, nil
	}
	notes := printBotTable(e, root, r)
	printBotNotes(e, notes, a.Bool("verbose"))
	return 0, nil
}

// printBotTable prints the source pin and one row per home; it returns the notes per home label.
func printBotTable(e *Env, root *core.Root, r *core.BotReport) [][2]string {
	c := r.Config
	var notes [][2]string
	for _, p := range c.Problems {
		notes = append(notes, [2]string{"bot-homes.json", "! " + p})
	}
	var src []string
	for _, s := range r.Sources {
		installed := s.Installed
		if installed == "" {
			installed = "none"
		}
		color := "33"
		if s.OK {
			color = "32"
		}
		name := s.Target
		if name == "claude-code" {
			name = "cc"
		}
		src = append(src, e.Paint(color, name+" "+installed))
		if !s.OK {
			notes = append(notes, [2]string{"bot skills source", fmt.Sprintf("~ AgentKit %s %s: %s -> %s", c.Kit, s.Target, installed, s.Pin)})
		}
	}
	if len(src) == 0 {
		src = []string{"-"}
	}
	e.Printf("%s\n", e.Paint("1", fmt.Sprintf("BOT HOMES  %s/%s  source %s", c.Channel, c.Kit, strings.Join(src, " "))))
	rows := [][]string{{"BOT", "AGENT", "AK SKILLS", "HOME"}}
	for _, s := range r.States {
		agent := s.Home.Agent
		if agent == "" {
			agent = "-"
		}
		linked := fmt.Sprintf("%d/%d", s.Linked, s.Wanted)
		if s.Home.Problem != "" {
			linked = "-"
		}
		rows = append(rows, []string{s.Home.Name, agent, linked, core.TildePath(s.Home.Path)})
		label := s.Home.Name
		if s.Home.Problem != "" {
			notes = append(notes, [2]string{label, "! " + s.Home.Problem})
		}
		for _, n := range s.Missing {
			notes = append(notes, [2]string{label, "+ add " + n})
		}
		for _, n := range s.Outdated {
			notes = append(notes, [2]string{label, "~ refresh " + n})
		}
		for _, n := range s.Stale {
			notes = append(notes, [2]string{label, "- remove acp's " + n})
		}
		for _, n := range s.Blocked {
			notes = append(notes, [2]string{label, "! " + filepath.ToSlash(filepath.Join(s.Home.SkillsDir(), n)) + " holds something acp did not make; left alone"})
		}
		for _, n := range s.Unsourced {
			notes = append(notes, [2]string{label, "! " + n + " is selected but the " + c.Kit + " source does not have it; kept (drop it from skills or add it to exclude to remove it)"})
		}
		for _, n := range s.Kept {
			notes = append(notes, [2]string{label, "i " + filepath.ToSlash(filepath.Join(s.Home.SkillsDir(), n)) + " is a link into the bot source that acp did not make; kept (rm it if unwanted)"})
		}
		for _, l := range leftoverNotes(s) {
			notes = append(notes, [2]string{label, "i " + l})
		}
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			if l := visibleLen(c); l > widths[i] {
				widths[i] = l
			}
		}
	}
	for i, row := range rows {
		var cells []string
		for j, c := range row {
			cell := c + strings.Repeat(" ", widths[j]-visibleLen(c))
			if i == 0 {
				cell = e.Paint("1", cell)
			}
			cells = append(cells, cell)
		}
		line := strings.Join(cells, "  ")
		if i > 0 {
			mark := e.Paint("32", "✓")
			if !r.States[i-1].OK() {
				mark = e.Paint("31", "!")
			}
			line += "  " + mark
		}
		e.Printf("%s\n", line)
	}
	if len(r.States) == 0 {
		e.Printf("%s\n", e.Paint("2", "no bot home found (discover: "+strings.Join(c.Discover, ", ")+")"))
	}
	return notes
}

// printBotNotes prints the notes grouped by label, five per label unless verbose.
func printBotNotes(e *Env, notes [][2]string, verbose bool) {
	if len(notes) == 0 {
		return
	}
	var order []string
	byLabel := map[string][]string{}
	for _, n := range notes {
		if _, ok := byLabel[n[0]]; !ok {
			order = append(order, n[0])
		}
		byLabel[n[0]] = append(byLabel[n[0]], n[1])
	}
	e.Printf("\n")
	fix := false
	for _, label := range order {
		e.Printf("%s\n", e.Paint("1", label))
		list := byLabel[label]
		shown := list
		if !verbose && len(list) > 5 {
			shown = list[:5]
		}
		for _, note := range shown {
			sign, text := note[:1], note[2:]
			color := "33"
			switch sign {
			case "!":
				color = "31"
			case "i":
				color = "2"
			}
			e.Printf("  %s %s\n", e.Paint(color, sign), text)
		}
		if len(list) > 5 && !verbose {
			e.Printf("  %s\n", e.Paint("2", fmt.Sprintf("... %d more (-v)", len(list)-5)))
		}
		for _, note := range list {
			fix = fix || note[:1] != "i" // a kept link is only noted; sync does not change it
		}
	}
	if fix {
		e.Printf("%s\n", e.Paint("2", "\nfix: acp bots sync"))
	}
}

// leftoverNotes says, one line per folder, which of acp's skills a home's previous agent left in
// another runtime's skills folder and how to remove them by hand: acp only reports them.
func leftoverNotes(s *core.BotHomeState) []string {
	var dirs []string
	byDir := map[string][]string{}
	for _, l := range s.Leftover {
		dir, name := path.Split(l)
		if _, ok := byDir[dir]; !ok {
			dirs = append(dirs, dir)
		}
		byDir[dir] = append(byDir[dir], name)
	}
	var out []string
	for _, dir := range dirs {
		names := byDir[dir]
		out = append(out, fmt.Sprintf("%s has %d acp skill(s) from the bot's previous agent (%s); acp keeps them: "+
			"once nothing uses them, rm -r each from %s", dir, len(names), strings.Join(names, ", "), filepath.Join(s.Home.Path, dir)))
	}
	return out
}

// runBotSync syncs the bot homes under the root lock and prints the logs; it reports whether
// anything failed. A missing bot-homes.json is nothing to do.
func runBotSync(e *Env, root *core.Root, o core.BotSyncOpts, quietWhenAbsent bool) (bool, error) {
	c, err := core.ReadBotConfig(root)
	if err != nil {
		return true, err
	}
	if !c.Present {
		if !quietWhenAbsent {
			e.Printf("no bot homes: %s does not exist\n", root.BotHomesFile())
		}
		return false, nil
	}
	if !o.Dry {
		lock, err := lockRoot(e, root)
		if err != nil {
			return true, err
		}
		defer lock.Release()
	}
	r := core.NewEngine(root).SyncBots(context.Background(), c, o)
	logs := append([]*core.Log{r.Source}, r.Logs...)
	printLogs(e, logs)
	// Kept links and leftover skills are only noted: they do not change the exit code or health.
	for _, s := range r.States {
		for _, n := range s.Kept {
			e.Printf("  %s %s is a link into the bot source that acp did not make; kept (rm it if unwanted)\n",
				e.Paint("2", "i"), filepath.Join(s.Home.Folder(), n))
		}
		for _, l := range leftoverNotes(s) {
			e.Printf("  %s %s: %s\n", e.Paint("2", "i"), s.Home.Name, l)
		}
	}
	e.Set("bot_homes", r.Object(root))
	return hasIssues(logs), nil
}

func botsSync(e *Env, a *Args, root *core.Root) (int, error) {
	o := core.BotSyncOpts{Dry: a.Bool("dry-run"), Native: !a.Bool("offline")}
	failed, err := runBotSync(e, root, o, false)
	if err != nil {
		return 0, err
	}
	if o.Dry {
		e.Printf("%s\n", e.Paint("2", "dry run: nothing was written"))
	}
	if failed {
		return 1, nil
	}
	return 0, nil
}

// botsEdit adds or removes homes or discover folders in bot-homes.json: a preview until --apply,
// which writes the file and syncs (add) or removes acp's links from homes no longer registered
// (remove).
func botsEdit(e *Env, a *Args, root *core.Root) (int, error) {
	add := a.Str("action") == "add"
	paths, discover := a.List("paths"), a.List("discover")
	if len(paths)+len(discover) == 0 {
		return 0, usageErr("name a bot home folder or --discover DIR")
	}
	if a.Given("preset") && !add {
		return 0, usageErr("--preset goes with bots add")
	}
	if a.Bool("apply") && a.Bool("dry-run") {
		// --dry-run belongs to bots sync; here it would be ignored and --apply would write.
		return 0, usageErr("bots %s: --apply and --dry-run contradict each other; leave out --apply to preview", a.Str("action"))
	}
	if !a.Bool("apply") {
		// A preview reads the file without the lock; --apply re-reads it under the lock.
		return botsEditRun(e, a, root, add, paths, discover)
	}
	lock, err := lockRoot(e, root)
	if err != nil {
		return 0, err
	}
	code, err := botsEditRun(e, a, root, add, paths, discover)
	lock.Release()
	if err != nil || code != 0 || !add {
		return code, err
	}
	failed, err := runBotSync(e, root, core.BotSyncOpts{Native: true}, false)
	if err != nil {
		return 0, err
	}
	if failed {
		return 1, nil
	}
	return 0, nil
}

func botsEditRun(e *Env, a *Args, root *core.Root, add bool, paths, discover []string) (int, error) {
	before, err := core.ReadBotConfig(root)
	if err != nil {
		return 0, err
	}
	o := before.Object
	if !before.Present {
		if !add {
			return 0, fail("%s does not exist; nothing to remove", root.BotHomesFile())
		}
		o = core.Obj("schemaVersion", 1, "agentkit", core.Obj("kit", "engineer", "channel", "beta", "skills", "all"),
			"discover", []any{}, "homes", []any{}, "skip", []any{})
	} else {
		o = core.Clone(o).(*core.Object)
	}
	homes, disc, skip := o.Strings("homes"), o.Strings("discover"), o.Strings("skip")
	var changes []string
	has := func(list []string, p string) int {
		for i, it := range list {
			if core.ExpandHome(it) == core.ExpandHome(p) || it == p {
				return i
			}
		}
		return -1
	}
	for _, d := range discover {
		full := core.ExpandHome(d)
		short := core.TildePath(full)
		if add {
			if fi, err := os.Stat(full); err != nil || !fi.IsDir() {
				return 0, fail("%s is not a folder", full)
			}
			if has(disc, short) < 0 {
				disc = append(disc, short)
				changes = append(changes, "+ discover "+short)
			}
		} else if i := has(disc, short); i >= 0 {
			disc = append(disc[:i], disc[i+1:]...)
			changes = append(changes, "- discover "+short)
		}
	}
	discovered := map[string]bool{}
	for _, h := range core.ParseBotConfig(core.Obj("discover", core.AnyList(disc)), true).BotHomes() {
		discovered[h.Path] = true
	}
	for _, p := range paths {
		full := core.ExpandHome(p)
		short := core.TildePath(full)
		if add {
			if !core.IsBotHome(full) {
				return 0, fail("%s has no bot.json; not a bot home", full)
			}
			if i := has(skip, short); i >= 0 {
				skip = append(skip[:i], skip[i+1:]...)
				changes = append(changes, "- skip "+short)
			}
			if !discovered[full] && has(homes, short) < 0 {
				homes = append(homes, short)
				changes = append(changes, "+ home "+short)
			}
			continue
		}
		if i := has(homes, short); i >= 0 {
			homes = append(homes[:i], homes[i+1:]...)
			changes = append(changes, "- home "+short)
		}
		if discovered[full] && has(skip, short) < 0 {
			skip = append(skip, short)
			changes = append(changes, "+ skip "+short+" (discovered)")
		}
	}
	ak := o.Object("agentkit")
	if ak == nil {
		ak = core.NewObject()
		o.Set("agentkit", ak)
	}
	if add && a.Given("preset") {
		preset := a.Str("preset")
		if _, _, err := core.ResolvePresets(preset, ak.StringOr("kit", "engineer")); err != nil {
			return 0, usageErr("--preset: %v", err)
		}
		if old, _ := ak.Get("skills"); fmt.Sprint(old) != preset {
			ak.Set("skills", preset)
			changes = append(changes, fmt.Sprintf("~ agentkit.skills %v -> %s", old, preset))
		}
	}
	o.Set("discover", core.AnyList(disc))
	o.Set("homes", core.AnyList(homes))
	o.Set("skip", core.AnyList(skip))
	after := core.ParseBotConfig(o, true)
	if len(after.Problems) > 0 {
		return 0, fail("bot-homes.json would be invalid: %s", strings.Join(after.Problems, "; "))
	}
	// Homes that leave the registration lose acp's skills. bots remove also cleans a home it names,
	// or finds under a --discover folder it names, that is already out of the registration: that is
	// how a remove whose cleanup failed for a home is finished once the cause is fixed.
	// Homes compare by their resolved path, so a home named through an alias of a registered one
	// stays registered and is not cleaned.
	stay := map[string]bool{}
	for _, h := range after.BotHomes() {
		stay[resolve(h.Path)] = true
	}
	var dropped []core.BotHome
	seen := map[string]bool{}
	drop := func(h core.BotHome) {
		if key := resolve(h.Path); !stay[key] && !seen[key] {
			seen[key] = true
			dropped = append(dropped, h)
		}
	}
	if before.Present {
		for _, h := range before.BotHomes() {
			drop(h)
		}
	}
	if !add {
		named := core.ParseBotConfig(core.Obj("discover", core.AnyList(discover), "homes", core.AnyList(paths)), true)
		for _, h := range named.BotHomes() {
			if h.Problem == "" {
				drop(h)
			}
		}
	}
	apply := a.Bool("apply")
	e.Set("changes", core.AnyList(nonNilStrings(changes)))
	e.Set("config", o)
	e.Set("applied", false)
	if len(changes) == 0 {
		e.Printf("bot-homes.json already says so; nothing to change\n")
		if len(dropped) == 0 {
			return 0, nil
		}
	} else {
		e.Printf("%s\n", e.Paint("1", root.BotHomesFile()))
		for _, c := range changes {
			e.Printf("  %s %s\n", e.Paint("33", c[:1]), c[2:])
		}
		for _, h := range after.BotHomes() {
			e.Printf("  %s %s %s\n", e.Paint("2", "home"), core.TildePath(h.Path), e.Paint("2", h.Agent))
		}
	}
	if apply && len(changes) > 0 {
		// The file goes first (WriteJSON writes a temp file and renames it): a home whose cleanup
		// then fails is out of the registration all the same, and bots remove <home> --apply
		// finishes it.
		if err := core.WriteJSON(root.BotHomesFile(), o, 0o644); err != nil {
			return 0, err
		}
		e.Printf("wrote %s\n", root.BotHomesFile())
	}
	unlinked := []any{}
	var failed []string
	for _, h := range dropped {
		names, err := core.UnlinkBotHome(root, h, !apply)
		for _, n := range names {
			unlinked = append(unlinked, filepath.Join(h.Folder(), n))
		}
		if len(names) > 0 {
			e.Printf("  %s %s: remove acp's links (%d)\n", e.Paint("33", "-"), core.TildePath(h.Path), len(names))
		}
		if err != nil {
			e.Printf("  %s %s: %v\n", e.Paint("31", "!"), core.TildePath(h.Path), err)
			failed = append(failed, err.Error())
		}
	}
	e.Set("unlinked", unlinked)
	e.Set("applied", apply && (len(changes) > 0 || len(unlinked) > 0))
	if !apply && (len(changes) > 0 || len(unlinked) > 0) {
		e.Printf("%s\n", e.Paint("2", "preview: nothing was written; add --apply"))
	}
	if len(failed) > 0 {
		return 0, fail("%s", strings.Join(failed, "\nacp: "))
	}
	return 0, nil
}
