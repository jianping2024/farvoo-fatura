package bootstrap

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var errorCodeRe = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// serverErrorCodes reads every error code the Agent can send from the Go source.
func serverErrorCodes(t *testing.T) map[string]string {
	t.Helper()
	// Function → index of its code argument.
	codeArg := map[string]int{"coded": 0, "codedField": 0, "failedAs": 0, "writeErr": 2, "writeTerminalCoded": 2}
	codes := map[string]string{}
	fset := token.NewFileSet()
	add := func(e ast.Expr) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		if s, err := strconv.Unquote(lit.Value); err == nil && errorCodeRe.MatchString(s) {
			codes[s] = fset.Position(lit.Pos()).String()
		}
	}
	for _, dir := range []string{"../api", "../service", "../refusal", "../worker", "../domain"} {
		pkgs, err := parser.ParseDir(fset, dir, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for name, pkg := range pkgs {
			if strings.HasSuffix(name, "_test") {
				continue
			}
			for file, f := range pkg.Files {
				if strings.HasSuffix(file, "_test.go") {
					continue
				}
				ast.Inspect(f, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.ValueSpec:
						for i, id := range n.Names {
							isCode := name == "refusal" || strings.HasPrefix(id.Name, "ErrCode") || strings.HasPrefix(id.Name, "BarcodeReason")
							if isCode && i < len(n.Values) {
								add(n.Values[i])
							}
						}
					case *ast.CallExpr:
						if id, ok := n.Fun.(*ast.Ident); ok {
							if i, ok := codeArg[id.Name]; ok && i < len(n.Args) {
								add(n.Args[i])
							}
						}
					case *ast.KeyValueExpr:
						if id, ok := n.Key.(*ast.Ident); ok && id.Name == "code" {
							add(n.Value)
						}
						if lit, ok := n.Key.(*ast.BasicLit); ok && lit.Value == `"error"` {
							add(n.Value)
						}
					case *ast.FuncDecl:
						if n.Name.Name == "writeCoded" || n.Name.Name == "failCode" {
							ast.Inspect(n.Body, func(m ast.Node) bool {
								switch m := m.(type) {
								case *ast.CaseClause:
									for _, e := range m.List {
										add(e)
									}
								case *ast.ReturnStmt:
									for _, e := range m.Results {
										add(e)
									}
								}
								return true
							})
						}
					}
					return true
				})
			}
		}
	}
	if len(codes) < 120 {
		t.Fatalf("found only %d error codes; the scan is broken", len(codes))
	}
	return codes
}

func errorTextKeys(t *testing.T) map[string]string {
	t.Helper()
	js := string(fiscalUIToastJS)
	_, block, ok := strings.Cut(js, "var SAME_TEXT = {")
	if !ok {
		t.Fatal("toast.js must keep SAME_TEXT, the only list of codes sharing one text")
	}
	block, _, _ = strings.Cut(block, "\n  };")
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    (\w+): '(\w+)',?$`).FindAllStringSubmatch(block, -1) {
		out[m[1]] = m[2]
	}
	return out
}

// A code without a text would reach the cashier as "error code xyz".
func TestEveryServerErrorCodeHasText(t *testing.T) {
	codes, same := serverErrorCodes(t), errorTextKeys(t)
	for _, loc := range []string{"zh", "en", "pt"} {
		b := i18nBundle(t, loc)
		var missing []string
		for code, at := range codes {
			key := code
			if to, ok := same[code]; ok {
				key = to
				if b["errors."+code] != "" {
					t.Errorf("%s: %s shares the text of %s and must not have its own", loc, code, to)
				}
			}
			if b["errors."+key] == "" {
				missing = append(missing, code+" ("+at+")")
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s: %d codes without a text:\n%s", loc, len(missing), strings.Join(missing, "\n"))
		}
		for from, to := range same {
			if b["errors."+to] == "" {
				t.Errorf("%s: SAME_TEXT %s points to missing errors.%s", loc, from, to)
			}
		}
	}
}

// One meaning, one wording: the dictionary never repeats an error text under a second key.
func TestErrorTextHasOneSource(t *testing.T) {
	for _, loc := range []string{"zh", "en", "pt"} {
		seen := map[string]string{}
		b := i18nBundle(t, loc)
		for k, v := range b {
			if strings.HasPrefix(k, "errors.") {
				if other, dup := seen[v]; dup {
					t.Errorf("%s: %s and %s say the same", loc, k, other)
				}
				seen[v] = k
			}
		}
		for k, v := range b {
			if other, dup := seen[v]; dup && k != other {
				t.Errorf("%s: %s repeats %s", loc, k, other)
			}
		}
	}
}

// Texts that name neither the problem nor the next step are banned.
func TestErrorTextsAreNotVague(t *testing.T) {
	zh := i18nBundle(t, "zh")
	for _, k := range []string{"errors.validation_failed", "errors.not_found", "errors.forbidden", "errors.sync_failed"} {
		if zh[k] != "" {
			t.Errorf("%s is too vague; use a code that names the reason", k)
		}
	}
	for k, v := range zh {
		if strings.HasPrefix(k, "errors.") && len([]rune(v)) < 8 {
			t.Errorf("%s: %q does not say what to do", k, v)
		}
	}
}

// formatError is the only place that turns a code into words.
func TestErrorTextIsPickedOnlyByFormatError(t *testing.T) {
	for _, bad := range []string{"ErrMsg(", "cloudSyncFailText", "message: FiscalAdminI18n", "'validation_failed'"} {
		if strings.Contains(adminHTML, bad) {
			t.Errorf("admin page picks error text on its own: %s", bad)
		}
	}
	if m := regexp.MustCompile(`(?:code|error) === '\w+'\s*\?\s*FiscalAdminI18n`).FindString(adminHTML); m != "" {
		t.Errorf("admin page maps a code to a text: %s", m)
	}
	// The server's English message goes to the console and into {msg}, nowhere else.
	if n := strings.Count(string(fiscalUIToastJS), "err.message"); n != 2 {
		t.Errorf("toast.js reads err.message %d times, want 2", n)
	}
	for loc, want := range map[string]int{"zh": 2, "en": 2, "pt": 2} {
		n := 0
		for k, v := range i18nBundle(t, loc) {
			if strings.HasPrefix(k, "errors.") && strings.Contains(v, "{msg}") {
				if !strings.HasPrefix(k, "errors.at_") {
					t.Errorf("%s: %s shows the server message; only tax authority reasons may", loc, k)
				}
				n++
			}
		}
		if n != want {
			t.Errorf("%s: %d texts quote {msg}, want %d", loc, n, want)
		}
	}
}
