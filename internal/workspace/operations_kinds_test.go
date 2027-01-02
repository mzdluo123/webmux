package workspace

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The web app validates the operation list against a closed set of kinds: one
// kind it does not know hides every entry of the repository. The ledger also
// refuses to load a kind validOpKind leaves out.
func TestOperationKindsAreKnownToLedgerAndWeb(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.ValueSpec)
			if !ok || len(spec.Values) != 1 || !strings.HasPrefix(spec.Names[0].Name, "GitOp") {
				return true
			}
			literal, ok := spec.Values[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			switch {
			case err != nil || validOpStatus(value):
			case !validOpKind(value):
				t.Errorf("the ledger refuses %s (%q)", spec.Names[0].Name, value)
			default:
				kinds = append(kinds, value)
			}
			return true
		})
	}
	schema, err := os.ReadFile("../../web/src/contracts/git-operation-schemas.ts")
	if err != nil {
		t.Fatal(err)
	}
	enum := regexp.MustCompile(`(?s)GitOperationKindSchema = z\.enum\(\[(.*?)\]\)`).FindSubmatch(schema)
	if enum == nil {
		t.Fatal("GitOperationKindSchema not found")
	}
	var web []string
	for _, match := range regexp.MustCompile(`"(\w+)"`).FindAllSubmatch(enum[1], -1) {
		web = append(web, string(match[1]))
	}
	slices.Sort(kinds)
	slices.Sort(web)
	if !slices.Equal(kinds, web) {
		t.Fatalf("server kinds %v\nweb kinds    %v", kinds, web)
	}
}
