package tui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The console does everything the web page does: whoever adds a server call to
// the page adds it to the console too, in api/routes.go and in a view.
func TestParityWithTheWebPage(t *testing.T) {
	web, console := webCalls(t), consoleCalls(t)
	if len(web) < 80 || len(console) < 80 {
		t.Fatalf("read only %d calls of the page and %d of the console: they are written another way now", len(web), len(console))
	}
	used := map[string]bool{}
	for _, file := range sources(t, ".", ".go") {
		for _, m := range regexp.MustCompile(`\bAPI\.(\w+)`).FindAllStringSubmatch(read(t, file), -1) {
			used[m[1]] = true
		}
	}
	for call, line := range web {
		if fn := console[call]; fn == "" {
			t.Errorf("only the web page calls %s: %s", call, line)
		} else if !used[fn] {
			t.Errorf("no view of the console uses Client.%s (%s)", fn, call)
		}
	}
}

// webCalls are the calls in the page's lib/*.ts, one a line, as "METHOD /path" with * for a parameter.
func webCalls(t *testing.T) map[string]string {
	path := regexp.MustCompile("['`](/api/[^'`]*)['`]")
	method := regexp.MustCompile(`'(GET|PUT|DELETE)'|\b(post)\b`)
	param := regexp.MustCompile(`\$\{[^}]*\}`)
	calls := map[string]string{}
	for _, file := range sources(t, "../../web/src", ".ts") {
		for line := range strings.Lines(read(t, file)) {
			p := path.FindStringSubmatch(line)
			if p == nil || strings.Contains(line, "!== '/api/") { // a comparison, not a call
				continue
			}
			verb := "GET"
			if m := method.FindStringSubmatch(line); m != nil {
				verb = strings.ToUpper(m[1] + m[2])
			}
			calls[verb+" "+param.ReplaceAllString(p[1], "*")] = strings.TrimSpace(line)
		}
	}
	return calls
}

// consoleCalls are the calls of api.Client's methods, with the method that makes each.
func consoleCalls(t *testing.T) map[string]string {
	calls := map[string]string{}
	for _, file := range sources(t, "api", ".go") {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			name := fn.Name.Name
			if name == "follow" { // Follow's
				name = "Follow"
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				verb := map[string]string{"get": "GET", "Download": "GET", "post": "POST", "run": "POST"}[callee(call)]
				for _, arg := range call.Args {
					if s, ok := arg.(*ast.SelectorExpr); ok && strings.HasPrefix(s.Sel.Name, "Method") {
						verb = strings.ToUpper(strings.TrimPrefix(s.Sel.Name, "Method"))
					} else if p := route(arg); verb != "" && strings.HasPrefix(p, "/api/") {
						calls[verb+" "+p] = name
					}
				}
				return true
			})
		}
	}
	return calls
}

func callee(c *ast.CallExpr) string {
	fun := c.Fun
	if x, ok := fun.(*ast.IndexExpr); ok { // get[T]
		fun = x.X
	}
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// route is the path an expression makes, with * for what is not constant.
func route(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, _ := strconv.Unquote(e.Value)
		return s
	case *ast.BinaryExpr:
		return route(e.X) + route(e.Y)
	case *ast.CallExpr:
		if callee(e) == "host" {
			return "/api/hosts/*" + route(e.Args[1])
		}
		if callee(e) == "query" {
			return route(e.Args[0])
		}
	}
	return "*"
}

// sources are the files under dir with this ending, without the tests.
func sources(t *testing.T, dir, ext string) (files []string) {
	err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if strings.HasSuffix(p, ext) && !strings.HasSuffix(p, "_test.go") && !strings.HasSuffix(p, ".test.ts") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func read(t *testing.T, file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
