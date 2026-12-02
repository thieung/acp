package scan

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"

	"github.com/thieung/acp/internal/core"
)

var (
	//go:embed catalog_en.json
	catalogENJSON []byte
	//go:embed catalog_vi.json
	catalogVIJSON []byte
)

type entry struct {
	Title    string   `json:"title"`
	What     string   `json:"what"`
	Why      string   `json:"why"`
	Ignore   string   `json:"ignore"`
	Todo     string   `json:"todo"`
	Glossary []string `json:"glossary"`
}

type catalogFile struct {
	Codes    map[string]entry  `json:"codes"`
	Glossary map[string]string `json:"glossary"`
}

func parseCatalog(name string, data []byte) catalogFile {
	var c catalogFile
	if err := json.Unmarshal(data, &c); err != nil {
		panic("scan: " + name + ": " + err.Error())
	}
	return c
}

// catalogs holds the explanations per language; core.Lang picks one, English by default.
var catalogs = map[string]catalogFile{
	core.LangEN: parseCatalog("catalog_en.json", catalogENJSON),
	core.LangVI: parseCatalog("catalog_vi.json", catalogVIJSON),
}

func catalogFor(lang string) catalogFile {
	if c, ok := catalogs[lang]; ok {
		return c
	}
	return catalogs[core.LangEN]
}

// Explanation is one finding code in plain language: what happened, why it matters, what happens if
// it is ignored and what to do, plus the terms it uses.
type Explanation struct {
	Code, Title, What, Why, Ignore, Todo string
	Glossary                             []Term
}

type Term struct{ Term, Meaning string }

// Object is the explanation as `acp explain --json` data.
func (e Explanation) Object() *core.Object {
	terms := []any{}
	for _, t := range e.Glossary {
		terms = append(terms, core.Obj("term", t.Term, "meaning", t.Meaning))
	}
	return core.Obj("code", e.Code, "title", e.Title, "what", e.What, "why", e.Why, "ignore", e.Ignore,
		"todo", e.Todo, "glossary", terms)
}

var placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)

// fill replaces {param} with its value, or with <param> when the value is unknown.
func fill(text string, params map[string]string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		key := m[1 : len(m)-1]
		if v, ok := params[key]; ok && v != "" {
			return v
		}
		return "<" + key + ">"
	})
}

// Explain renders a code's explanation in core.Lang() with a finding's params (nil for the generic
// text).
func Explain(code string, params map[string]string) (Explanation, bool) {
	return ExplainIn(core.Lang(), code, params)
}

// ExplainIn is Explain in the given language (core.LangEN or core.LangVI).
func ExplainIn(lang, code string, params map[string]string) (Explanation, bool) {
	catalog := catalogFor(lang)
	e, ok := catalog.Codes[code]
	if !ok {
		return Explanation{}, false
	}
	out := Explanation{Code: code, Title: fill(e.Title, params), What: fill(e.What, params), Why: fill(e.Why, params),
		Ignore: fill(e.Ignore, params), Todo: fill(e.Todo, params)}
	for _, t := range e.Glossary {
		out.Glossary = append(out.Glossary, Term{t, catalog.Glossary[t]})
	}
	return out, true
}

// Glossary is every term with its meaning in core.Lang(), sorted.
func Glossary() []Term {
	catalog := catalogFor(core.Lang())
	out := make([]Term, 0, len(catalog.Glossary))
	for t, m := range catalog.Glossary {
		out = append(out, Term{t, m})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Term < out[j].Term })
	return out
}
