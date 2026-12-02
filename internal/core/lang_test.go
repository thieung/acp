package core

import "testing"

func TestLangPicksEnglishUnlessAskedForVietnamese(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		acpLang, lcAll, lcMsg, lang string
		want                        string
	}{
		{"nothing set", "", "", "", "", LangEN},
		{"English locale", "", "", "", "en_US.UTF-8", LangEN},
		{"C locale", "", "", "", "C.UTF-8", LangEN},
		{"Vietnamese LANG", "", "", "", "vi_VN.UTF-8", LangVI},
		{"Vietnamese LC_ALL", "", "vi_VN.UTF-8", "", "en_US.UTF-8", LangVI},
		{"LC_ALL wins over LANG", "", "en_US.UTF-8", "", "vi_VN.UTF-8", LangEN},
		{"LC_MESSAGES wins over LANG", "", "", "vi_VN", "en_US.UTF-8", LangVI},
		{"ACP_LANG=vi wins", "vi", "en_US.UTF-8", "", "en_US.UTF-8", LangVI},
		{"ACP_LANG=en wins", "en", "vi_VN.UTF-8", "", "vi_VN.UTF-8", LangEN},
		{"ACP_LANG is case-blind", "VI", "", "", "", LangVI},
		{"unknown ACP_LANG is English", "fr", "", "", "vi_VN.UTF-8", LangEN},
		{"blank ACP_LANG is unset", "  ", "", "", "vi", LangVI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ACP_LANG", tc.acpLang)
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LC_MESSAGES", tc.lcMsg)
			t.Setenv("LANG", tc.lang)
			if got := Lang(); got != tc.want {
				t.Fatalf("Lang() = %q, want %q", got, tc.want)
			}
			wantText := map[string]string{LangEN: "hello", LangVI: "xin chào"}[tc.want]
			if got := T("hello", "xin chào"); got != wantText {
				t.Fatalf("T() = %q, want %q", got, wantText)
			}
		})
	}
}
