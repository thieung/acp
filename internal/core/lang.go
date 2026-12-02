package core

import (
	"os"
	"strings"
)

// Languages acp writes its plain-language text in. English is the default.
const (
	LangEN = "en"
	LangVI = "vi"
)

// Lang is the language for acp's plain-language text: scan and explain, the dashboard and its
// errors. ACP_LANG wins when set; otherwise the first set of LC_ALL, LC_MESSAGES and LANG decides,
// as the C library picks the message locale. Vietnamese when that value starts with "vi"
// (vi, vi_VN.UTF-8), English for anything else or nothing. JSON keys and finding codes never change
// with it.
func Lang() string {
	for _, k := range []string{"ACP_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return ParseLang(v)
		}
	}
	return LangEN
}

// ParseLang maps a locale or language name to LangVI or LangEN.
func ParseLang(v string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "vi") {
		return LangVI
	}
	return LangEN
}

// T picks the English or the Vietnamese text for Lang().
func T(en, vi string) string {
	if Lang() == LangVI {
		return vi
	}
	return en
}
