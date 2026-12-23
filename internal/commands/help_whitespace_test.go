package commands

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// Help for commands whose positional choices have no description must not
// end any line with blanks, and must keep the layout of described rows.
func TestHelpHasNoTrailingWhitespace(t *testing.T) {
	trailing := regexp.MustCompile(`[ \t]+$`)
	for _, name := range []string{"skills", "kit", "bots", "hooks", "setup"} {
		var out, errw bytes.Buffer
		if code := Main([]string{name, "--help"}, strings.NewReader(""), &out, &errw); code != 0 {
			t.Fatalf("%s --help: exit %d, stderr %q", name, code, errw.String())
		}
		help := out.String()
		if !strings.HasSuffix(help, "\n") || strings.HasSuffix(help, "\n\n") {
			t.Errorf("%s --help: want exactly one final newline, got %q", name, help)
		}
		for i, line := range strings.Split(strings.TrimSuffix(help, "\n"), "\n") {
			if trailing.MatchString(line) {
				t.Errorf("%s --help line %d has trailing whitespace: %q", name, i+1, line)
			}
		}
		if !strings.Contains(help, "\npositional arguments:\n  {") {
			t.Errorf("%s --help: positional choices row missing or reindented:\n%s", name, help)
		}
		want := "  " + "-h, --help" + strings.Repeat(" ", 13) + "show this help message and exit\n"
		if !strings.Contains(help, want) {
			t.Errorf("%s --help: described row lost its padding, want %q in:\n%s", name, want, help)
		}
	}
}
