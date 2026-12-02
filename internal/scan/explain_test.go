package scan

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/thieung/acp/internal/core"
)

func TestEveryCodeHasAnExplanation(t *testing.T) {
	for lang, catalog := range catalogs {
		for _, code := range Codes {
			e, ok := catalog.Codes[code]
			if !ok {
				t.Errorf("%s %s: no catalog entry", lang, code)
				continue
			}
			for name, text := range map[string]string{"title": e.Title, "what": e.What, "why": e.Why, "ignore": e.Ignore, "todo": e.Todo} {
				if strings.TrimSpace(text) == "" {
					t.Errorf("%s %s: empty %s", lang, code, name)
				}
			}
			for _, term := range e.Glossary {
				if catalog.Glossary[term] == "" {
					t.Errorf("%s %s: glossary term %q is not defined", lang, code, term)
				}
			}
		}
		if len(catalog.Codes) != len(Codes) {
			t.Errorf("%s catalog has %d codes, scan emits %d", lang, len(catalog.Codes), len(Codes))
		}
	}
	vi, en := catalogs[core.LangVI], catalogs[core.LangEN]
	for _, term := range []string{"AgentKit", "skill", "worktree", "kênh Beta", "kênh Stable", "Claude Code", "Codex",
		"Git", "commit", "hook", "MCP", "bản sao lưu"} {
		if vi.Glossary[term] == "" {
			t.Errorf("vi glossary lacks %q", term)
		}
	}
	// The dashboard asks for these terms by name.
	for _, term := range []string{"AgentKit", "skill", "worktree", "Beta channel", "Stable channel", "hook", "MCP", "link"} {
		if en.Glossary[term] == "" {
			t.Errorf("en glossary lacks %q", term)
		}
	}
	if beta := vi.Glossary["kênh Beta"]; beta != "Bản chưa phát hành chính thức. Các tính năng mới nhất luôn có ở đây trước, nhưng có thể gặp một số lỗi khi sử dụng." {
		t.Errorf("Beta wording changed: %q", beta)
	}
}

// TestCatalogsMatch keeps the English and Vietnamese catalogs in step: the same codes, the same
// {params} in each part and as many glossary terms, so a finding reads the same in either language.
func TestCatalogsMatch(t *testing.T) {
	en, vi := catalogs[core.LangEN], catalogs[core.LangVI]
	for code := range vi.Codes {
		if _, ok := en.Codes[code]; !ok {
			t.Errorf("%s is in catalog_vi.json but not in catalog_en.json", code)
		}
	}
	for code := range en.Codes {
		if _, ok := vi.Codes[code]; !ok {
			t.Errorf("%s is in catalog_en.json but not in catalog_vi.json", code)
		}
	}
	params := func(text string) string {
		found := placeholder.FindAllString(text, -1)
		sort.Strings(found)
		return strings.Join(slices.Compact(found), " ")
	}
	for code, e := range en.Codes {
		v, ok := vi.Codes[code]
		if !ok {
			continue
		}
		for _, part := range [][3]string{{"title", e.Title, v.Title}, {"what", e.What, v.What}, {"why", e.Why, v.Why},
			{"ignore", e.Ignore, v.Ignore}, {"todo", e.Todo, v.Todo}} {
			if params(part[1]) != params(part[2]) {
				t.Errorf("%s %s: en uses {%s}, vi uses {%s}", code, part[0], params(part[1]), params(part[2]))
			}
		}
		if len(e.Glossary) != len(v.Glossary) {
			t.Errorf("%s: en has %d glossary terms, vi %d", code, len(e.Glossary), len(v.Glossary))
		}
	}
	if len(en.Glossary) != len(vi.Glossary) {
		t.Errorf("en glossary has %d terms, vi %d", len(en.Glossary), len(vi.Glossary))
	}
}

func TestExplainFollowsTheLanguage(t *testing.T) {
	for _, tc := range []struct{ acpLang, lang, want string }{
		{"", "", "has no skills linked"},
		{"", "en_US.UTF-8", "has no skills linked"},
		{"", "vi_VN.UTF-8", "chưa được gắn skill"},
		{"vi", "en_US.UTF-8", "chưa được gắn skill"},
		{"en", "vi_VN.UTF-8", "has no skills linked"},
	} {
		t.Setenv("ACP_LANG", tc.acpLang)
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", tc.lang)
		e, ok := Explain("worktree_unlinked", nil)
		if !ok || !strings.Contains(e.Title, tc.want) {
			t.Errorf("ACP_LANG=%q LANG=%q: title %q, want %q", tc.acpLang, tc.lang, e.Title, tc.want)
		}
		f := newFinding("worktree_unlinked", Warn, "projects", "/w", map[string]string{"worktree": "/w"}, "", nil)
		o := f.Object()
		if code, _ := o.Get("code"); code != "worktree_unlinked" {
			t.Errorf("code changed with the language: %v", code)
		}
		if title, _ := o.Get("title"); !strings.Contains(title.(string), tc.want) {
			t.Errorf("finding title %q, want %q", title, tc.want)
		}
	}
}

func TestExplainFillsParams(t *testing.T) {
	params := map[string]string{"worktree": "/w/feature", "count": "3"}
	e, ok := ExplainIn(core.LangVI, "worktree_unlinked", params)
	if !ok || !strings.Contains(e.Title, "/w/feature") || !strings.Contains(e.What, "3 liên kết") {
		t.Fatalf("%+v", e)
	}
	e, ok = ExplainIn(core.LangEN, "worktree_unlinked", params)
	if !ok || !strings.Contains(e.Title, "/w/feature") || !strings.Contains(e.What, "3 links") {
		t.Fatalf("%+v", e)
	}
	generic, _ := Explain("worktree_unlinked", nil)
	if !strings.Contains(generic.Title, "<worktree>") {
		t.Fatalf("generic title %q", generic.Title)
	}
	if _, ok := Explain("nope", nil); ok {
		t.Fatal("unknown code explained")
	}
}

func TestFindingsAreRedacted(t *testing.T) {
	f := newFinding("hook_duplicate", Info, "hooks", "x token=abc123",
		map[string]string{"command": "curl -H 'Authorization: Bearer sk-abcdefghijklmnopqrstu' x"},
		"api_key=zzz", nil)
	out, _ := core.MarshalJSON(f.Object())
	for _, secret := range []string{"abc123", "sk-abcdefghijklmnopqrstu", "zzz"} {
		if strings.Contains(string(out), secret) {
			t.Fatalf("%q leaked:\n%s", secret, out)
		}
	}
}

func TestPluginExplanationsCarryTheClaudeCommand(t *testing.T) {
	params := map[string]string{"project": "ejar", "plugin": "pstack@cursor-plugins", "checkout": "/w/ejar",
		"command": "claude plugin install pstack@cursor-plugins --scope project", "pin_text": " bản 0.15.36"}
	e, ok := ExplainIn(core.LangVI, "plugin_not_installed", params)
	if !ok || !strings.Contains(e.Todo, params["command"]) || !strings.Contains(e.What, "bản 0.15.36") ||
		!strings.Contains(e.Title, "pstack@cursor-plugins") {
		t.Fatalf("%+v", e)
	}
	for _, code := range []string{"plugin_not_enabled", "plugin_version_drift", "plugin_user_scope_enabled"} {
		if e, _ := Explain(code, nil); !strings.Contains(e.Todo, "<command>") {
			t.Errorf("%s todo lacks the command: %q", code, e.Todo)
		}
	}
	if e, _ := Explain("plugin_runtime_unsupported", nil); !strings.Contains(e.Todo, "runtime") {
		t.Errorf("unsupported todo %q", e.Todo)
	}
}
