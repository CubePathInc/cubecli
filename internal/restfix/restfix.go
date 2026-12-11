// Package restfix reads the recorded REST/GraphQL fixtures of internal/testdata/restshape for the tests of the
// commands: a command that moved from REST to GraphQL is run against the recorded GraphQL answer and its --json
// output is compared with the recorded REST body.
package restfix

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata", "restshape")
}

// Fixture is one route directory.
type Fixture struct {
	ID string
	// Rest is the REST body, decoded.
	Rest any
	// GraphQL is the whole recorded GraphQL answer ({"data": ...}) as text, ready to be a server answer.
	GraphQL string
	// Variables of the recorded query.
	Variables map[string]any
	// Request is rest.request.json.
	Request map[string]any
}

// Load reads a route.
func Load(t *testing.T, id string) Fixture {
	t.Helper()
	read := func(name string) []byte {
		raw, err := os.ReadFile(filepath.Join(dir(), id, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	f := Fixture{ID: id, GraphQL: string(read("graphql.response.json"))}
	for name, into := range map[string]any{"rest.response.json": &f.Rest, "graphql.variables.json": &f.Variables, "rest.request.json": &f.Request} {
		if err := json.Unmarshal(read(name), into); err != nil {
			t.Fatalf("%s/%s: %v", id, name, err)
		}
	}
	return f
}

// RestObject is the REST body as an object, a copy the test may edit.
func (f Fixture) RestObject(t *testing.T) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(f.Rest)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s: the REST body is not an object", f.ID)
	}
	return m
}

// Equal fails the test when the output of a command is not the wanted JSON.
func Equal(t *testing.T, id, output string, want any) {
	t.Helper()
	var got any
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("%s: the output is not JSON: %v\n%s", id, err, output)
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", " ")
		w, _ := json.MarshalIndent(want, "", " ")
		t.Errorf("%s: output differs from the REST body\n got:\n%s\n want:\n%s", id, g, w)
	}
}

// EqualValues reports whether two decoded JSON values are the same.
func EqualValues(a, b any) bool { return reflect.DeepEqual(norm(a), norm(b)) }

func norm(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}
