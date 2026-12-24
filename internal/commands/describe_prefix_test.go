package commands

import (
	"reflect"
	"strings"
	"testing"
)

// acp describe --prefix, run through the built binary and checked against the contract catalog.
func TestDescribePrefix(t *testing.T) {
	dir := t.TempDir()
	names := func(prefix string) []string {
		var out []string
		for _, c := range contracts {
			if strings.HasPrefix(c.name, prefix) {
				out = append(out, c.name)
			}
		}
		return out
	}
	lines := func(list []string) string {
		if len(list) == 0 {
			return ""
		}
		return strings.Join(list, "\n") + "\n"
	}

	// AC1: start of the full name, case-sensitive, catalog order, spaces kept.
	skills := names("skills")
	if !reflect.DeepEqual(skills, []string{"skills list", "skills set"}) {
		t.Fatalf("catalog changed: skills commands are %q", skills)
	}
	r := runBin(t, acpBin, dir, "", "describe", "--prefix", "skills", "--names-only")
	if r.code != 0 || r.stderr != "" || r.stdout != "skills list\nskills set\n" {
		t.Errorf("--prefix skills --names-only: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	bots := names("bots ")
	if len(bots) == 0 || names("bots")[0] != "bots" {
		t.Fatalf("catalog changed: bots commands are %q", names("bots"))
	}
	r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "bots ", "--names-only"))
	if r.stdout != lines(bots) || strings.Contains(r.stdout, "\nbots\n") || strings.HasPrefix(r.stdout, "bots\n") {
		t.Errorf("--prefix 'bots ' --names-only: stdout %q, want %q", r.stdout, lines(bots))
	}
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "Skills", "--names-only")); r.stdout != "" {
		t.Errorf("--prefix is case-sensitive, got %q", r.stdout)
	}

	// AC2: table, --names-only and --json agree; unmatched prefix is empty and successful;
	// an empty prefix matches all.
	table := mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "setup"))
	full := envelope(t, mustOK(t, runBin(t, acpBin, dir, "", "describe", "--json")).stdout)
	filtered := envelope(t, mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "setup", "--json")).stdout)
	fullData, data := full["data"].(map[string]any), filtered["data"].(map[string]any)
	if data["text"] != table.stdout {
		t.Errorf("--prefix --json data.text = %q, want the table %q", data["text"], table.stdout)
	}
	var tableNames []string
	for _, line := range strings.Split(strings.TrimSuffix(table.stdout, "\n"), "\n") {
		tableNames = append(tableNames, strings.TrimSpace(line[:17]))
	}
	if !reflect.DeepEqual(tableNames, names("setup")) {
		t.Errorf("table rows %q, want %q", tableNames, names("setup"))
	}
	var jsonNames []string
	byName := map[string]any{}
	for _, c := range fullData["commands"].([]any) {
		cmd := c.(map[string]any)
		byName[cmd["name"].(string)] = cmd
	}
	for _, c := range data["commands"].([]any) {
		cmd := c.(map[string]any)
		name := cmd["name"].(string)
		jsonNames = append(jsonNames, name)
		if !reflect.DeepEqual(cmd, byName[name]) {
			t.Errorf("--prefix changed the command object of %q: %v", name, cmd)
		}
	}
	if !reflect.DeepEqual(jsonNames, names("setup")) {
		t.Errorf("--json commands %q, want %q", jsonNames, names("setup"))
	}
	for _, k := range []string{"schema", "envelope"} {
		if !reflect.DeepEqual(data[k], fullData[k]) {
			t.Errorf("--prefix changed data.%s", k)
		}
	}
	if filtered["kind"] != full["kind"] || filtered["schema_version"] != full["schema_version"] {
		t.Errorf("--prefix changed the envelope")
	}
	none := mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "zzz-no-such", "--json"))
	noneEnv := envelope(t, none.stdout)["data"].(map[string]any)
	if cmds, ok := noneEnv["commands"].([]any); !ok || len(cmds) != 0 || noneEnv["text"] != "" {
		t.Errorf("unmatched --prefix --json: commands %v, text %q", noneEnv["commands"], noneEnv["text"])
	}
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "zzz-no-such")); r.stdout != "" || r.stderr != "" {
		t.Errorf("unmatched --prefix: stdout %q, stderr %q", r.stdout, r.stderr)
	}
	all := mustOK(t, runBin(t, acpBin, dir, "", "describe", "--names-only")).stdout
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "", "--names-only")); r.stdout != all {
		t.Errorf("empty --prefix: %q, want every name %q", r.stdout, all)
	}

	// AC3: without --prefix nothing changes; an exact command is filtered by the prefix; an
	// unknown exact command keeps its error.
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "skills", "set", "--names-only")); r.stdout != "skills set\n" {
		t.Errorf("exact lookup without --prefix: %q", r.stdout)
	}
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "skills", "skills", "set", "--names-only")); r.stdout != "skills set\n" {
		t.Errorf("exact match kept by its prefix: %q", r.stdout)
	}
	if r = mustOK(t, runBin(t, acpBin, dir, "", "describe", "--prefix", "setup", "skills", "set", "--names-only")); r.stdout != "" {
		t.Errorf("exact match dropped by another prefix: %q", r.stdout)
	}
	plainBad := runBin(t, acpBin, dir, "", "describe", "nope")
	prefixBad := runBin(t, acpBin, dir, "", "describe", "--prefix", "nope", "nope")
	if plainBad.code == 0 || prefixBad != plainBad {
		t.Errorf("unknown command: with prefix %+v, plain %+v", prefixBad, plainBad)
	}

	// AC4: describe --help documents the option.
	if help := mustOK(t, runBin(t, acpBin, dir, "", "describe", "--help")).stdout; !strings.Contains(help, "--prefix") {
		t.Errorf("describe --help does not list --prefix:\n%s", help)
	}
}
