package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/thieung/acp/internal/core"
	"github.com/thieung/acp/internal/testkit"
)

// acpBin is the acp binary the server runs for status and fix previews, as it does in production.
var acpBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "acp-mcp-bin")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	acpBin = filepath.Join(dir, "acp")
	if out, err := exec.Command("go", "build", "-o", acpBin, "github.com/thieung/acp/cmd/acp").CombinedOutput(); err != nil {
		fmt.Printf("build acp: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func connect(t *testing.T, f *testkit.Fixture) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := New(&core.Root{Dir: f.CP}, "test", core.SelfRunner(acpBin, f.Base))
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}

func TestToolsAreTheFourReadOnlyOnes(t *testing.T) {
	cs := connect(t, testkit.New(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "acp_explain,acp_fix_preview,acp_scan,acp_status" {
		t.Fatalf("tools %v", names)
	}
}

func TestExplain(t *testing.T) {
	cs := connect(t, testkit.New(t))
	if text, isErr := call(t, cs, "acp_explain", map[string]any{"code": "nope"}); !isErr || !strings.Contains(text, "unknown finding code") {
		t.Fatalf("unknown code: %v %s", isErr, text)
	}
	text, isErr := call(t, cs, "acp_explain", map[string]any{"code": "worktree_unlinked"})
	var card map[string]any
	if isErr || json.Unmarshal([]byte(text), &card) != nil || card["title"] == "" || card["todo"] == "" {
		t.Fatalf("explain: %v %s", isErr, text)
	}
}

func TestFixPreviewChangesNothing(t *testing.T) {
	f := testkit.New(t)
	cs := connect(t, f)
	before := testkit.Fingerprint(f.Base)

	text, isErr := call(t, cs, "acp_scan", map[string]any{"module": "projects"})
	var report struct {
		Findings []struct{ ID, Code string } `json:"findings"`
	}
	if isErr || json.Unmarshal([]byte(text), &report) != nil {
		t.Fatalf("scan: %v %s", isErr, text)
	}
	id := ""
	for _, fd := range report.Findings {
		if fd.Code == "worktree_unlinked" {
			id = fd.ID
		}
	}
	if id == "" {
		t.Fatalf("no worktree_unlinked in %s", text)
	}
	text, isErr = call(t, cs, "acp_fix_preview", map[string]any{"finding_id": id})
	var prev map[string]any
	if isErr || json.Unmarshal([]byte(text), &prev) != nil {
		t.Fatalf("preview: %v %s", isErr, text)
	}
	if prev["command"] != "acp link "+f.WT || !strings.Contains(fmt.Sprint(prev["preview"]), ".claude/skills/herdr") {
		t.Fatalf("preview %s", text)
	}
	if _, isErr := call(t, cs, "acp_fix_preview", map[string]any{"finding_id": "nope-00000000"}); !isErr {
		t.Fatal("unknown finding id is not a tool error")
	}
	if text, isErr := call(t, cs, "acp_status", nil); isErr || !strings.Contains(text, "projects") {
		t.Fatalf("status: %v %s", isErr, text)
	}

	after := testkit.Fingerprint(f.Base)
	for p, v := range before {
		if after[p] != v {
			t.Errorf("changed: %s", p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("created: %s", p)
		}
	}
}

func TestScanOutputHasNoSecrets(t *testing.T) {
	f := testkit.New(t)
	f.Write(filepath.Join(f.Home, ".claude.json"), `{"mcpServers": {
  "gone": {"type": "stdio", "command": "/opt/missing/server", "args": ["--key", "secret-x"], "env": {"GITHUB_TOKEN": "ghp_x"}},
  "remote": {"type": "http", "url": "https://mcp.example.com", "headers": {"Authorization": "Bearer secret-x"}}}}`)
	cs := connect(t, f)
	text, isErr := call(t, cs, "acp_scan", nil)
	if isErr || !json.Valid([]byte(text)) || !strings.Contains(text, "mcp_command_missing") {
		t.Fatalf("scan: %v %s", isErr, text)
	}
	for _, secret := range []string{"secret-x", "ghp_x", "mcp.example.com"} {
		if strings.Contains(text, secret) {
			t.Fatalf("scan output contains %q", secret)
		}
	}
	if _, isErr := call(t, cs, "acp_scan", map[string]any{"module": "nope"}); !isErr {
		t.Fatal("unknown module is not a tool error")
	}
}

func TestScanAndExplainCoverDeclaredPlugins(t *testing.T) {
	f := testkit.New(t)
	f.Manifest("demo", `{"id": "demo", "plugins": [{"name": "pstack@cursor-plugins", "runtime": "claude", "version": "1.2.0"}]}`)
	cs := connect(t, f)
	text, isErr := call(t, cs, "acp_scan", map[string]any{"module": "projects"})
	var report struct {
		Findings []struct {
			Code   string
			Fix    any
			Todo   string
			Params map[string]string
		} `json:"findings"`
	}
	if isErr || json.Unmarshal([]byte(text), &report) != nil {
		t.Fatalf("scan: %v %s", isErr, text)
	}
	found := false
	for _, fd := range report.Findings {
		if fd.Code != "plugin_not_installed" {
			continue
		}
		found = true
		if fd.Fix != nil || !strings.Contains(fd.Todo, "claude plugin install pstack@cursor-plugins --scope project") {
			t.Errorf("finding %+v", fd)
		}
	}
	if !found {
		t.Fatalf("no plugin_not_installed in %s", text)
	}
	text, isErr = call(t, cs, "acp_explain", map[string]any{"code": "plugin_version_drift"})
	var ex struct{ Todo, Title string }
	if isErr || json.Unmarshal([]byte(text), &ex) != nil || !strings.Contains(ex.Todo, "<command>") ||
		!strings.Contains(ex.Title, "<plugin>") {
		t.Fatalf("explain: %v %s", isErr, text)
	}
	if calls := f.Read(filepath.Join(f.Home, ".fake-claude-calls")); calls != "" {
		t.Fatalf("scan ran claude: %s", calls)
	}
}

// acp_scan reports a selected skill the bot source lacks like acp scan does: the home, the kept
// skill and how to drop it, with no fix to run and no removal planned.
func TestScanReportsABotSkillTheSourceLacks(t *testing.T) {
	f := testkit.New(t)
	home := filepath.Join(f.Home, ".orca/bots/verifier")
	f.Write(filepath.Join(home, "bot.json"), `{"name": "verifier", "agent": "codex"}`)
	f.Write(filepath.Join(home, "AGENTS.md"), "# bot\n")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(acpBin, args...)
		cmd.Dir = f.Base
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("acp %v: %v\n%s", args, err, out)
		}
	}
	run("bots", "add", "--discover", "~/.orca/bots", "--apply")
	f.Write(filepath.Join(f.CP, "bot-homes.json"), `{"schemaVersion": 1, "discover": ["~/.orca/bots"],
  "agentkit": {"kit": "engineer", "channel": "beta", "skills": ["ak-cook", "ak-plan"]}}`)
	src := filepath.Join(f.CP, "runtime/bot-skills/engineer-beta")
	f.Write(filepath.Join(src, ".agents/skills/ak-plan/SKILL.md"), "---\nname: ak-plan\n---\n")
	run("bots", "sync", "--offline")
	cook := filepath.Join(home, "skills/ak-cook")
	if !f.IsDir(cook) {
		t.Fatalf("%s was not made", cook)
	}
	// The codex install at the pin lost ak-cook; its index lists files at an old location, so the
	// source itself looks complete.
	os.RemoveAll(filepath.Join(src, ".agents/skills/ak-cook"))
	old := filepath.Join(f.Base, "old-source/.agents/skills/ak-cook/SKILL.md")
	f.Write(old, "---\nname: ak-cook\n---\n")
	f.Write(filepath.Join(src, ".agentkit/adapters/codex/engineer/.agentkit/native-skill-paths.json"), `["`+old+`"]`+"\n")
	before := testkit.Fingerprint(home)

	text, isErr := call(t, connect(t, f), "acp_scan", map[string]any{"module": "hooks"})
	var report struct {
		Findings []struct {
			Code, Subject, Title, Todo string
			Fix                        any
			Params                     map[string]string
		} `json:"findings"`
	}
	if isErr || json.Unmarshal([]byte(text), &report) != nil {
		t.Fatalf("scan: %v %s", isErr, text)
	}
	found := 0
	for _, fd := range report.Findings {
		switch {
		case fd.Code == "bot_links_drift" || fd.Code == "bot_source_outdated":
			t.Errorf("unexpected %s: %+v", fd.Code, fd)
		case fd.Code == "bot_skill_unsourced":
			found++
			if fd.Subject != cook || fd.Fix != nil || fd.Params["home"] != home || fd.Params["skill"] != "ak-cook" ||
				!strings.Contains(fd.Title, "verifier") || !strings.Contains(fd.Title, "ak-cook") ||
				!strings.Contains(fd.Todo, "drop ak-cook from agentkit.skills or add it to agentkit.exclude in bot-homes.json") {
				t.Errorf("finding %+v", fd)
			}
		}
	}
	if found != 1 {
		t.Fatalf("want one bot_skill_unsourced in %s", text)
	}
	after := testkit.Fingerprint(home)
	for p, v := range before {
		if after[p] != v {
			t.Errorf("changed: %s", p)
		}
	}
}
