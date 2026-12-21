package commands

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// argsRead is one literal Args lookup in the source, such as a.Bool("dry-run").
type argsRead struct {
	accessor, name, pos string
}

// argsCallGraph reads the package's source. For each top-level function it lists the literal
// Args lookups it makes and the other top-level functions it calls that take *Args.
func argsCallGraph(t *testing.T) (reads map[string][]argsRead, calls map[string][]string) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var decls []*ast.FuncDecl
	takesArgs := map[string]bool{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv != nil {
				continue
			}
			decls = append(decls, fn)
			if len(argsParams(fn.Type)) > 0 {
				takesArgs[fn.Name.Name] = true
			}
		}
	}
	reads, calls = map[string][]argsRead{}, map[string][]string{}
	accessors := map[string]bool{"Bool": true, "Str": true, "List": true, "Given": true, "Int": true}
	for _, fn := range decls {
		params := argsParams(fn.Type)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok {
				for name := range argsParams(lit.Type) {
					params[name] = true
				}
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.Ident:
				if takesArgs[fun.Name] {
					calls[fn.Name.Name] = append(calls[fn.Name.Name], fun.Name)
				}
			case *ast.SelectorExpr:
				recv, ok := fun.X.(*ast.Ident)
				if !ok || !params[recv.Name] || !accessors[fun.Sel.Name] {
					return true
				}
				where := fset.Position(call.Pos()).String()
				if len(call.Args) != 1 {
					t.Errorf("%s: %s.%s takes one name", where, recv.Name, fun.Sel.Name)
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Errorf("%s: %s.%s needs a literal name, so this test can check it", where, recv.Name, fun.Sel.Name)
					return true
				}
				name, _ := strconv.Unquote(lit.Value)
				reads[fn.Name.Name] = append(reads[fn.Name.Name], argsRead{fun.Sel.Name, name, where})
			}
			return true
		})
	}
	return reads, calls
}

// argsParams names the parameters of type *Args.
func argsParams(ft *ast.FuncType) map[string]bool {
	out := map[string]bool{}
	for _, field := range ft.Params.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if id, ok := star.X.(*ast.Ident); ok && id.Name == "Args" {
			for _, n := range field.Names {
				out[n.Name] = true
			}
		}
	}
	return out
}

// TestEveryArgsLookupIsDeclared checks, without running anything, that every name a handler (or a
// helper it passes Args to) reads is a flag or positional its command declares, of a kind the
// accessor can read. The accessors panic on such a name at run time; this finds the ones on paths
// the integration tests do not reach.
func TestEveryArgsLookupIsDeclared(t *testing.T) {
	reads, calls := argsCallGraph(t)
	handlers := map[string][]*command{}
	for _, c := range commandTable {
		full := runtime.FuncForPC(reflect.ValueOf(c.run).Pointer()).Name()
		name := full[strings.LastIndex(full, ".")+1:]
		handlers[name] = append(handlers[name], c)
	}
	checked := 0
	reached := map[string]bool{}
	for handler, cmds := range handlers {
		if _, ok := reads[handler]; !ok && len(calls[handler]) == 0 {
			continue
		}
		seen := map[string]bool{}
		todo := []string{handler}
		for len(todo) > 0 {
			fn := todo[0]
			todo = todo[1:]
			if seen[fn] {
				continue
			}
			seen[fn] = true
			reached[fn] = true
			todo = append(todo, calls[fn]...)
			for _, r := range reads[fn] {
				for _, c := range cmds {
					checked++
					a := &Args{cmd: c}
					if msg := panicOf(func() { a.declared(r.name, r.accessor) }); msg != "" {
						t.Errorf("%s (via %s): %s", r.pos, handler, msg)
					}
				}
			}
		}
	}
	for fn, rs := range reads {
		if !reached[fn] {
			t.Errorf("%s: %s reads Args but no command's handler reaches it, so nothing checks %q", rs[0].pos, fn, rs[0].name)
		}
	}
	if checked < 50 {
		t.Fatalf("checked only %d lookups; did the handlers stop taking a *Args parameter?", checked)
	}
}

func panicOf(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

func TestArgsRejectUndeclaredNames(t *testing.T) {
	a, err := parse([]string{"sync", "demo", "--dry-run"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Bool("dry-run") || len(a.List("ids")) != 1 || a.List("ids")[0] != "demo" {
		t.Fatalf("declared names: dry-run=%v ids=%q", a.Bool("dry-run"), a.List("ids"))
	}
	for _, c := range []struct {
		read func()
		want string
	}{
		{func() { a.Bool("dry_run") }, `acp sync declares no flag or positional "dry_run"`},
		{func() { a.Str("dry-run") }, `--dry-run of acp sync is not that kind of flag`},
		{func() { a.Str("ids") }, `positional ids of acp sync cannot be read that way`},
	} {
		if got := panicOf(c.read); !strings.Contains(got, c.want) {
			t.Errorf("panic %q, want it to contain %q", got, c.want)
		}
	}
}
