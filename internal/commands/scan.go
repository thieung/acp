package commands

import (
	"context"
	"fmt"

	"github.com/thieung/acp/internal/core"
	"github.com/thieung/acp/internal/scan"
)

// The text output's labels per language (core.Lang); --json carries codes, never these.
var severityLabels = map[string]map[string]string{
	core.LangEN: {scan.Error: "error", scan.Warn: "fix", scan.Decide: "your call", scan.Info: "note"},
	core.LangVI: {scan.Error: "lỗi", scan.Warn: "cần sửa", scan.Decide: "bạn quyết định", scan.Info: "để ý"},
}

var severityColor = map[string]string{scan.Error: "31", scan.Warn: "33", scan.Decide: "35", scan.Info: "2"}

var moduleLabels = map[string]map[string]string{
	core.LangEN: {"projects": "Projects & Skills", "agentkit": "AgentKit & Runtime", "hooks": "Hooks, MCP & Settings"},
	core.LangVI: {"projects": "Dự án & Skill", "agentkit": "AgentKit & Runtime", "hooks": "Hook, MCP & Cài đặt"},
}

// explainParts are the headings of `acp explain`, in the catalog's order: what, why, ignore, todo.
var explainParts = map[string][4]string{
	core.LangEN: {"What happened", "Why it matters", "If you ignore it", "What to do"},
	core.LangVI: {"Chuyện gì", "Vì sao quan trọng", "Nếu bỏ qua", "Nên làm gì"},
}

func cmdScan(e *Env, a *Args) (int, error) {
	root, err := e.Root()
	if err != nil {
		return 0, err
	}
	r := scan.Run(context.Background(), root, scan.Options{Module: a.Str("module")})
	lang := core.Lang()
	report := r.Object()
	for _, k := range report.Keys() {
		v, _ := report.Get(k)
		e.Set(k, v)
	}
	for _, m := range scan.Modules {
		s, ok := r.Summary[m]
		if !ok {
			continue
		}
		state := e.Paint("32", core.T("ok", "ổn"))
		if s["total"] > 0 {
			state = e.Paint("33", fmt.Sprintf(core.T("%d found", "%d mục"), s["total"]))
		}
		e.Printf("%s  %s\n", e.Paint("1", moduleLabels[lang][m]), state)
		for _, f := range r.Findings {
			if f.Module != m {
				continue
			}
			ex, _ := scan.ExplainIn(lang, f.Code, f.Params)
			e.Printf("  %s %s  %s\n", e.Paint(severityColor[f.Severity], "["+severityLabels[lang][f.Severity]+"]"), ex.Title,
				e.Paint("2", f.Code))
			e.Printf("    %s\n", ex.Todo)
			if f.Fix != nil {
				e.Printf("    %s %s\n", e.Paint("2", core.T("preview:", "xem trước:")), f.Fix.Preview())
			}
		}
	}
	if len(r.Findings) == 0 {
		e.Printf("%s\n", e.Paint("32", core.T("Nothing to fix.", "Không có gì cần sửa.")))
	} else {
		e.Printf("%s\n", e.Paint("2", core.T("details of one finding: acp explain <code>", "chi tiết một mục: acp explain <code>")))
	}
	return 0, nil
}

func cmdExplain(e *Env, a *Args) (int, error) {
	code := a.Str("code")
	lang := core.Lang()
	ex, ok := scan.ExplainIn(lang, code, nil)
	if !ok {
		return 0, fail("unknown finding code %q; `acp scan` shows the codes it found", code)
	}
	o := ex.Object()
	for _, k := range o.Keys() {
		v, _ := o.Get(k)
		e.Set(k, v)
	}
	e.Printf("%s\n\n", e.Paint("1", ex.Title))
	heads := explainParts[lang]
	for i, text := range []string{ex.What, ex.Why, ex.Ignore, ex.Todo} {
		e.Printf("%s\n  %s\n", e.Paint("1", heads[i]), text)
	}
	if len(ex.Glossary) > 0 {
		e.Printf("\n%s\n", e.Paint("1", core.T("Terms", "Thuật ngữ")))
		for _, t := range ex.Glossary {
			e.Printf("  %s: %s\n", t.Term, t.Meaning)
		}
	}
	return 0, nil
}
