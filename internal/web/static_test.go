package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/thieung/acp/internal/scan"
)

func TestScriptsUseNoHTMLSinks(t *testing.T) {
	b, err := fs.ReadFile(staticFS, "static/app.js")
	if err != nil || len(b) == 0 {
		t.Fatal("static/app.js is missing")
	}
	sink := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(|new Function|setTimeout\(\s*["']`)
	if m := sink.Find(b); m != nil {
		t.Fatalf("app.js uses %s; render with DOM APIs and textContent", m)
	}
	html, _ := fs.ReadFile(staticFS, "static/index.html")
	if regexp.MustCompile(`<script>|<style>|\son[a-z]+=|style="`).Match(html) {
		t.Fatal("index.html has inline script, style or event handlers, which the CSP blocks")
	}
}

// TestDashboardKindsExist keeps app.js in step with the server: every kind the page runs is in
// kinds, each preview/apply pair is the preview the server checks the apply against, and the FIX
// map covers exactly the fix kinds a scan emits. A mismatch otherwise shows only when someone
// clicks the button (400 unknown kind) or opens a fix the page cannot run.
func TestDashboardKindsExist(t *testing.T) {
	b, err := fs.ReadFile(staticFS, "static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	pairs := regexp.MustCompile(`preview: '([^']+)', apply: '([^']+)'`).FindAllStringSubmatch(js, -1)
	runs := regexp.MustCompile(`runOp\('([^']+)'`).FindAllStringSubmatch(js, -1)
	if len(pairs) < 10 || len(runs) == 0 {
		t.Fatalf("found %d preview/apply pairs and %d runOp calls in app.js; did its syntax change?", len(pairs), len(runs))
	}
	for _, m := range runs {
		if _, ok := kinds[m[1]]; !ok {
			t.Errorf("app.js runs kind %q, which kinds.go does not define", m[1])
		}
	}
	for _, m := range pairs {
		preview, apply := m[1], m[2]
		p, ok := kinds[preview]
		switch {
		case !ok:
			t.Errorf("app.js previews with kind %q, which kinds.go does not define", preview)
		case p.mutation:
			t.Errorf("app.js previews with kind %q, which kinds.go marks as a mutation", preview)
		}
		a, ok := kinds[apply]
		switch {
		case !ok:
			t.Errorf("app.js applies kind %q, which kinds.go does not define", apply)
		case a.preview != preview:
			t.Errorf("app.js pairs %q with preview %q, but kinds.go checks it against %q", apply, preview, a.preview)
		}
	}

	block := regexp.MustCompile(`(?s)const FIX = \{\n(.*?)\n  \};`).FindStringSubmatch(js)
	if block == nil {
		t.Fatal("app.js has no `const FIX = {...};` block; update this test if it moved")
	}
	fix := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^    '?([a-z][a-z.-]*)'?: \(`).FindAllStringSubmatch(block[1], -1) {
		fix[m[1]] = true
	}
	for k := range scan.FixKinds {
		if !fix[k] {
			t.Errorf("scan emits fix kind %q, but app.js FIX has no entry for it", k)
		}
	}
	for k := range fix {
		if _, ok := scan.FixKinds[k]; !ok {
			t.Errorf("app.js FIX has %q, which scan.FixKinds does not list", k)
		}
	}
}

func TestEveryFontHasItsLicense(t *testing.T) {
	fonts, _ := fs.Glob(staticFS, "static/fonts/*.woff")
	if len(fonts) == 0 {
		t.Fatal("no fonts embedded")
	}
	for _, f := range fonts {
		family := strings.SplitN(strings.TrimPrefix(f, "static/fonts/"), ".", 2)[0]
		if _, err := fs.Stat(staticFS, "static/fonts/"+family+".OFL.txt"); err != nil {
			t.Errorf("%s has no %s.OFL.txt next to it", f, family)
		}
	}
}
