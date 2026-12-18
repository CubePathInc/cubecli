package lists

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func TestListQuery(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"lists":[{"uuid":"u1","name":"office","kind":"ip","origin":"manual","is_global":false,"entries_count":2,"used_in_count":1},{"uuid":"u2","name":"cp-hosting","kind":"asn","origin":"feed","is_global":true,"entries_count":900}],"total":2}`
	}, "list", "--kind", "ip", "-q", "off")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/lists?kind=ip&q=off" {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(out, "office") || !strings.Contains(out, "cp-hosting (CubePath)") {
		t.Fatalf("out %s", out)
	}
}

func TestShowPrintsUses(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"uuid":"u1","name":"office","kind":"ip","origin":"manual","entries_count":2,"used_in":[{"type":"cdn_rule","rule_uuid":"r1","rule_name":"block","enabled":true,"zone_name":"example.com"},{"type":"ddos_profile","network":"1.2.3.4","mode":"blacklist"},{"type":"api_token","token_id":"7","name":"ci"},{"type":"api_token","token_id":null,"name":null},{"type":"managed_database","uuid":"md1","name":"app-db","engine":"mysql"}]}`
	}, "show", "u1")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"example.com / block", "1.2.3.4", "blacklist", "ci", "token 7", "not visible", "app-db", "mysql, md1"} {
		if !strings.Contains(out, w) {
			t.Fatalf("missing %q in %s", w, out)
		}
	}
}

func TestShowJSONIsRaw(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `{"uuid":"u1","used_in":[]}` }, "show", "u1", "--json")
	if err != nil || !strings.Contains(out, `"uuid": "u1"`) {
		t.Fatalf("%v %s", err, out)
	}
}

func TestCreateWithItems(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "ips.txt")
	if err := os.WriteFile(f, []byte("# scanners\n198.51.100.0/24 # lab\n\n203.0.113.7\n2001:db8::/48\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 201, `{"detail":"List created","uuid":"new-uuid","name":"scanners","kind":"ip"}`
	}, "create", "scanners", "203.0.113.7", "-d", "bad ones", "--file", f)
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/lists" {
		t.Fatalf("got %+v", r)
	}
	b := r.Obj()
	items, _ := b["items"].([]interface{})
	if b["name"] != "scanners" || b["kind"] != "ip" || b["description"] != "bad ones" || len(items) != 3 {
		t.Fatalf("body %v", b)
	}
	second, _ := items[1].(map[string]interface{})
	if second["value"] != "198.51.100.0/24" || second["comment"] != "lab" {
		t.Fatalf("items %v", items)
	}
	if !strings.Contains(out, "UUID: new-uuid") {
		t.Fatalf("out %s", out)
	}
}

func TestUpdateNeedsAFlagAndClearsDescription(t *testing.T) {
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "u1"); err == nil || len(reqs) != 0 {
		t.Fatalf("got %v %v", err, reqs)
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "update", "u1", "--name", "new_name", "--description", "")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	b := r.Obj()
	if r.Method != http.MethodPatch || r.Path != "/lists/u1" || b["name"] != "new_name" {
		t.Fatalf("got %+v", r)
	}
	if v, ok := b["description"]; !ok || v != nil {
		t.Fatalf("description must be null, got %v", b)
	}
}

func TestDelete(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "delete", "u1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/lists/u1" {
		t.Fatalf("got %+v", r)
	}
}

func TestDeleteInUseShowsTheError(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 409, `{"detail":"The list is in use: CDN rule x","code":"list_in_use","used_in":[]}`
	}, "delete", "u1", "-f")
	if err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("got %v", err)
	}
}

func TestDeleteAbortsWithoutConfirmation(t *testing.T) {
	// stdin is not a terminal and empty in tests: the answer is "no".
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "delete", "u1")
	if err != nil || len(reqs) != 0 {
		t.Fatalf("got %v %v", err, reqs)
	}
}

func TestItemsAdd(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "items", "add", "u1", "1.2.3.4", "1.2.3.4", "10.0.0.0/8", "--comment", "lab")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	items, _ := r.Obj()["items"].([]interface{})
	if r.Method != http.MethodPost || r.Path != "/lists/u1/items" || len(items) != 2 {
		t.Fatalf("got %+v", r)
	}
	if first, _ := items[0].(map[string]interface{}); first["comment"] != "lab" {
		t.Fatalf("items %v", items)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "items", "add", "u1"); err == nil || len(reqs) != 0 {
		t.Fatalf("empty add must fail: %v %v", err, reqs)
	}
}

func TestItemsRemoveSendsValuesInTheBody(t *testing.T) {
	f := filepath.Join(t.TempDir(), "gone.txt")
	if err := os.WriteFile(f, []byte("10.0.0.0/8\n192.0.2.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "items", "remove", "u1", "1.2.3.4", "-f", f)
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	values, _ := r.Obj()["values"].([]interface{})
	if r.Method != http.MethodDelete || r.Path != "/lists/u1/items" || len(values) != 3 || values[0] != "1.2.3.4" || values[2] != "192.0.2.1" {
		t.Fatalf("got %+v", r)
	}
}

func TestItemsReplace(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "items", "replace", "u1", "1.2.3.4", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodPut || r.Path != "/lists/u1/items" {
		t.Fatalf("got %+v", r)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "items", "replace", "u1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	items, ok := cmdtest.Last(reqs).Obj()["items"].([]interface{})
	if !ok || len(items) != 0 {
		t.Fatalf("emptying must send an empty array, got %v", cmdtest.Last(reqs).Obj())
	}
	if _, reqs, _ := cmdtest.Run(t, NewCmd(), nil, "items", "replace", "u1", "1.2.3.4"); len(reqs) != 0 {
		t.Fatalf("no confirmation must not send: %v", reqs)
	}
}

func TestItemsList(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"items":[{"value":"1.2.3.4/32","comment":"lab"}],"total":5,"limit":1,"offset":0}`
	}, "items", "list", "u1", "--limit", "1", "-q", "1.")
	if err != nil {
		t.Fatal(err)
	}
	if p := cmdtest.Last(reqs).Path; p != "/lists/u1/items?limit=1&offset=0&q=1." {
		t.Fatalf("got %s", p)
	}
	if !strings.Contains(out, "1.2.3.4/32") || !strings.Contains(out, "of 5") {
		t.Fatalf("out %s", out)
	}
}

func TestParseLinesAndLimit(t *testing.T) {
	items, err := parseLines(strings.NewReader("  1.1.1.1  \n#x\n\n2.2.2.2#c\n"))
	if err != nil || len(items) != 2 || items[1].Value != "2.2.2.2" || items[1].Comment != "c" {
		t.Fatalf("got %v %v", items, err)
	}
}
