// Package gqlschema is the public GraphQL schema this client is written against, and the checks of the client's
// documents against it: offline against the copy in schema.graphql (README.md says which commit of cubepath-graphql it
// is), and before a release against the API that serves /graphql. Only the tests use it; no command imports it.
package gqlschema

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2"
	gqlast "github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	gqlparse "github.com/vektah/gqlparser/v2/parser"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/version"
)

//go:embed schema.graphql
var sdl string

var load = sync.OnceValues(func() (*gqlast.Schema, error) {
	return gqlparser.LoadSchema(&gqlast.Source{Name: "schema.graphql", Input: sdl})
})

// Schema is the pinned public schema.
func Schema() (*gqlast.Schema, error) { return load() }

// Validate checks one document against the pinned schema, as the server validates it before running anything.
func Validate(doc string) error {
	schema, err := Schema()
	if err != nil {
		return err
	}
	if _, errs := gqlparser.LoadQueryWithRules(schema, doc, nil); len(errs) > 0 {
		return joinErrors(errs)
	}
	return nil
}

func joinErrors(errs gqlerror.List) error {
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Error())
	}
	return errors.New(strings.Join(msgs, "; "))
}

// Document is a GraphQL document written as a Go string literal.
type Document struct {
	File string // relative to the root given to Documents, with /
	Line int
	Text string
}

func (d Document) String() string { return fmt.Sprintf("%s:%d", d.File, d.Line) }

// Complete says whether the literal is a whole document (it parses), not the start of one a function builds.
func (d Document) Complete() bool {
	_, err := gqlparse.ParseQuery(&gqlast.Source{Input: d.Text})
	return err == nil
}

var operationStart = regexp.MustCompile(`^(query|mutation|subscription)[\s({]`)

// Documents finds the GraphQL documents of the Go code under root: every string literal of a .go file that starts with
// query, mutation or subscription. Test files and testdata are left out.
func Documents(root string) ([]Document, error) {
	var docs []Document
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil || !operationStart.MatchString(strings.TrimSpace(text)) {
				return true
			}
			docs = append(docs, Document{File: filepath.ToSlash(rel), Line: fset.Position(lit.Pos()).Line, Text: text})
			return true
		})
		return nil
	})
	return docs, err
}

// Variables are values for the variables the document requires, of the right type and otherwise meaningless (a nil
// uuid, 1, the first value of an enum): enough for the server to validate the document and start running it.
func Variables(doc string) (map[string]any, error) {
	schema, err := Schema()
	if err != nil {
		return nil, err
	}
	q, errs := gqlparser.LoadQueryWithRules(schema, doc, nil)
	if len(errs) > 0 {
		return nil, joinErrors(errs)
	}
	if len(q.Operations) != 1 {
		return nil, fmt.Errorf("%d operations: the check sends documents with one", len(q.Operations))
	}
	vars := map[string]any{}
	for _, v := range q.Operations[0].VariableDefinitions {
		if v.Type.NonNull && v.DefaultValue == nil {
			vars[v.Variable] = placeholder(schema, v.Type, 0)
		}
	}
	return vars, nil
}

func placeholder(schema *gqlast.Schema, t *gqlast.Type, depth int) any {
	if t.Elem != nil {
		return []any{placeholder(schema, t.Elem, depth)}
	}
	def := schema.Types[t.NamedType]
	switch {
	case def == nil:
		return nil
	case def.Kind == gqlast.Enum && len(def.EnumValues) > 0:
		return def.EnumValues[0].Name
	case def.Kind == gqlast.InputObject:
		obj := map[string]any{}
		for _, f := range def.Fields {
			if f.Type.NonNull && f.DefaultValue == nil && depth < 8 {
				obj[f.Name] = placeholder(schema, f.Type, depth+1)
			}
		}
		return obj
	}
	switch t.NamedType {
	case "ID":
		return "00000000-0000-0000-0000-000000000000"
	case "String":
		return "x"
	case "Boolean":
		return false
	case "JSONObject":
		return map[string]any{}
	}
	return 1 // Int, Float, Count, Timestamp
}

// CheckServed sends the document to the GraphQL endpoint at url without a credential and fails when the server refuses
// it before running it. The server never answers 401: an anonymous caller is validated like any other, and its fields
// then fail one by one (UNAUTHENTICATED), so nothing is read. Every error the server gives about the document itself
// (parse, validation, variables, limits) comes without a path; an error with a path comes from running a field, which
// the server does only for a document it accepted.
func CheckServed(ctx context.Context, client *http.Client, url, doc string) error {
	vars, err := Variables(doc)
	if err != nil {
		return fmt.Errorf("the pinned schema refuses it: %w", err)
	}
	body, err := json.Marshal(map[string]any{"query": doc, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// The CSRF rule of the API: a POST without a Bearer token must carry X-Requested-With.
	req.Header.Set("X-Requested-With", "cubecli")
	req.Header.Set("User-Agent", version.UserAgent())
	req.Header.Set(api.ClientHeader, api.ClientID())
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var answer struct {
		Errors []struct {
			Message    string         `json:"message"`
			Path       []any          `json:"path"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return fmt.Errorf("not a GraphQL answer: %w", err)
	}
	var refused []string
	for _, e := range answer.Errors {
		if len(e.Path) == 0 {
			refused = append(refused, fmt.Sprintf("%v: %s", e.Extensions["code"], e.Message))
		}
	}
	if len(refused) > 0 {
		return errors.New(strings.Join(refused, "; "))
	}
	return nil
}
