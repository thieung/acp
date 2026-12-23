package commands

import (
	"slices"
	"testing"
)

// Characterizes quoteList, the formatter behind invalid command, flag choice
// and positional choice diagnostics.
func TestQuoteListCharacterization(t *testing.T) {
	cases := []struct {
		name  string
		items []string
		want  string
	}{
		{"nil", nil, ""},
		{"empty", []string{}, ""},
		{"one", []string{"list"}, "'list'"},
		{"many keep order", []string{"set", "list", "add"}, "'set', 'list', 'add'"},
		{"one empty string", []string{""}, "''"},
		{"empty strings", []string{"", "a", ""}, "'', 'a', ''"},
		{"apostrophe not escaped", []string{"it's", "o'clock"}, "'it's', 'o'clock'"},
		{"comma kept", []string{"a, b", "c,d"}, "'a, b', 'c,d'"},
		{"unicode", []string{"tiếng Việt", "日本", "😀"}, "'tiếng Việt', '日本', '😀'"},
	}
	for _, tc := range cases {
		before := slices.Clone(tc.items)
		if got := quoteList(tc.items); got != tc.want {
			t.Errorf("%s: quoteList(%q) = %q, want %q", tc.name, tc.items, got, tc.want)
		}
		if !slices.Equal(tc.items, before) || (tc.items == nil) != (before == nil) {
			t.Errorf("%s: input changed to %q, want %q", tc.name, tc.items, before)
		}
	}
}
