package commands

import (
	"reflect"
	"strings"
	"testing"
)

// acp describe --names-only, run through the built binary and checked against the contract catalog.
func TestDescribeNamesOnly(t *testing.T) {
	dir := t.TempDir()
	names := make([]string, len(contracts))
	for i, c := range contracts {
		names[i] = c.name
	}
	want := strings.Join(names, "\n") + "\n"

	r := runBin(t, acpBin, dir, "", "describe", "--names-only")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("describe --names-only: exit %d, stderr %q", r.code, r.stderr)
	}
	if r.stdout != want {
		t.Errorf("describe --names-only:\n got %q\nwant %q", r.stdout, want)
	}

	if r = runBin(t, acpBin, dir, "", "describe", "--names-only", "skills", "set"); r.code != 0 || r.stdout != "skills set\n" {
		t.Errorf("describe --names-only skills set: exit %d, stdout %q", r.code, r.stdout)
	}

	plainBad := runBin(t, acpBin, dir, "", "describe", "nope")
	namesBad := runBin(t, acpBin, dir, "", "describe", "--names-only", "nope")
	if plainBad.code == 0 || namesBad != plainBad {
		t.Errorf("unknown command: names-only %+v, plain %+v", namesBad, plainBad)
	}

	full := envelope(t, mustOK(t, runBin(t, acpBin, dir, "", "describe", "--json")).stdout)
	both := envelope(t, mustOK(t, runBin(t, acpBin, dir, "", "describe", "--names-only", "--json")).stdout)
	fullData, bothData := full["data"].(map[string]any), both["data"].(map[string]any)
	if bothData["text"] != want {
		t.Errorf("--names-only --json data.text = %q, want %q", bothData["text"], want)
	}
	if fullData["text"] == want {
		t.Errorf("describe --json data.text should stay the aligned table")
	}
	delete(fullData, "text")
	delete(bothData, "text")
	if !reflect.DeepEqual(fullData, bothData) || full["kind"] != both["kind"] || full["schema_version"] != both["schema_version"] {
		t.Errorf("--names-only --json changed the envelope beyond data.text")
	}

	if help := mustOK(t, runBin(t, acpBin, dir, "", "describe", "--help")).stdout; !strings.Contains(help, "--names-only") {
		t.Errorf("describe --help does not list --names-only:\n%s", help)
	}
}
