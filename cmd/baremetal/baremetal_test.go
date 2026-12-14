package baremetal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdtest"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/spf13/cobra"
)

type recorded struct {
	Method string
	Path   string
	Body   map[string]interface{}
}

// run executes `baremetal <args>` against a fake API and returns the requests it sent.
func run(t *testing.T, graphql string, args ...string) ([]recorded, error) {
	t.Helper()
	var mu sync.Mutex
	var reqs []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		mu.Lock()
		reqs = append(reqs, recorded{r.Method, r.URL.Path, body})
		mu.Unlock()
		switch {
		case r.URL.Path == "/graphql":
			_, _ = w.Write([]byte(graphql))
		case r.URL.Path == "/projects/":
			_, _ = w.Write([]byte(`[{"project":{"id":1,"name":"p"},"baremetals":[{"id":"` + deployingUUID + `","uuid":"` + deployingUUID + `","status":"deploying"},{"id":"` + testUUID + `","uuid":"` + testUUID + `","status":"active"}]}]`))
		default:
			_, _ = w.Write([]byte(`{"detail":"ok"}`))
		}
	}))
	defer srv.Close()

	root := &cobra.Command{Use: "cubecli", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.AddCommand(NewCmd())
	root.SetArgs(append([]string{"baremetal"}, args...))
	ctx := context.WithValue(context.Background(), cmdutil.ClientKey, api.NewClient(srv.URL, "tok"))

	oldStdout, oldStderr := os.Stdout, os.Stderr
	devnull, _ := os.Open(os.DevNull)
	os.Stdout, os.Stderr = devnull, devnull
	err := root.ExecuteContext(ctx)
	os.Stdout, os.Stderr = oldStdout, oldStderr
	_ = devnull.Close()
	return reqs, err
}

func TestSensorsReadsGraphQL(t *testing.T) {
	reqs, err := run(t, `{"data":{"baremetal":{"sensors":{"ipmiAvailable":true,"powerOn":true,"lastSeen":100,"temperatures":[{"name":"CPU","value":41,"unit":"CELSIUS"}],"fans":[]}}}}`, "sensors", testUUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Method != http.MethodPost || reqs[0].Path != "/graphql" {
		t.Fatalf("got %+v", reqs)
	}
	if vars, _ := reqs[0].Body["variables"].(map[string]interface{}); vars["id"] != testUUID {
		t.Fatalf("body %v", reqs[0].Body)
	}
}

func TestSensorsUnknownServer(t *testing.T) {
	_, err := run(t, `{"data":{"baremetal":null},"errors":[{"message":"Resource not found.","extensions":{"code":"NOT_FOUND"}}]}`, "sensors", testUUID)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}

func TestSensorsOAuthLoginHint(t *testing.T) {
	_, err := run(t, `{"data":{"baremetal":null},"errors":[{"message":"Authentication required: send the session cookie or an API token.","extensions":{"code":"UNAUTHENTICATED"}}]}`, "sensors", testUUID)
	if err == nil || !strings.Contains(err.Error(), "CUBE_API_TOKEN") {
		t.Fatalf("got %v", err)
	}
}

func TestReinstallStatusFromServerStatus(t *testing.T) {
	reqs, err := run(t, "", "reinstall", "status", deployingUUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Path != "/projects/" {
		t.Fatalf("got %+v", reqs)
	}
	if _, err := run(t, "", "reinstall", "status", "aaaaaaaa-0000-4000-8000-000000000000"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestReinstallCancel(t *testing.T) {
	reqs, err := run(t, "", "reinstall", "cancel", testUUID, "--force")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].Method != http.MethodDelete || reqs[0].Path != "/baremetal/"+testUUID+"/reinstall" {
		t.Fatalf("got %+v", reqs)
	}
}

func TestDeployBillingPeriodAndCard(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), nil, "deploy", "-p", "3", "-l", "BCN", "-m", "m1",
		"--hostname", "h", "--password", "pw", "--billing-period", "yearly")
	if err != nil {
		t.Fatal(err)
	}
	_ = out
	r := cmdtest.Last(reqs)
	if r.Path != "/baremetal/deploy/3" {
		t.Fatalf("path %s", r.Path)
	}
	b := r.Obj()
	if b["billing_period"] != "yearly" || b["payment_method"] != "card" {
		t.Fatalf("body %v", b)
	}
	if r.Header.Get("Idempotency-Key") != "" {
		t.Fatal("card order must not send Idempotency-Key")
	}
}

const bankAnswer = `{"detail":"ok","status":"awaiting_payment","payment_method":"bank_transfer","hostname":"h","model":"m1","location":"BCN","billing_period":"quarterly","total":300.5,"currency":"USD","invoice_number":"INV-77","due_date":"2026-12-17","bank_info":{"beneficiary":"CubePath Inc.","accounts":[{"currency":"USD","fields":[{"label":"IBAN","value":"ES00 1234"},{"label":"Swift/BIC","value":"SWFT"}]}],"reference":"INV-77"}}`

func TestDeployBankTransferGivenKey(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, bankAnswer },
		"deploy", "-p", "3", "-l", "BCN", "-m", "m1", "--hostname", "h", "--password", "pw",
		"--billing-period", "quarterly", "--payment-method", "bank-transfer", "--idempotency-key", "k-1")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Obj()["payment_method"] != "bank_transfer" || r.Obj()["billing_period"] != "quarterly" {
		t.Fatalf("body %v", r.Obj())
	}
	if r.Header.Get("Idempotency-Key") != "k-1" {
		t.Fatalf("key %q", r.Header.Get("Idempotency-Key"))
	}
	for _, want := range []string{"awaiting payment", "INV-77", "300.50 USD", "2026-12-17", "CubePath Inc.", "ES00 1234", "SWFT", "Reference:", "payment is received"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestDeployBankTransferGeneratedKey(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, bankAnswer },
		"deploy", "-p", "3", "-l", "BCN", "-m", "m1", "--hostname", "h", "--password", "pw", "--payment-method", "bank_transfer")
	if err != nil {
		t.Fatal(err)
	}
	k := cmdtest.Last(reqs).Header.Get("Idempotency-Key")
	if len(k) != 36 || k[14] != '4' {
		t.Fatalf("generated key %q", k)
	}
}

func TestDeployBankTransferJSON(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, bankAnswer },
		"--json", "deploy", "-p", "3", "-l", "BCN", "-m", "m1", "--hostname", "h", "--password", "pw", "--payment-method", "bank_transfer")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"invoice_number"`) || !strings.Contains(out, `"bank_info"`) {
		t.Fatalf("json output %s", out)
	}
}

func TestModelListShowsPeriodPrices(t *testing.T) {
	models := `{"locations":[{"location_name":"BCN","models":[{"model_name":"m1","cpu":"x","ram_size":64,"ram_type":"DDR5","disk_size":"1TB","disk_type":"NVMe","port":1,"price":100,"setup":0,"stock_available":2,"discount_value":0,"discount_type":"fixed","prices":[{"period":"monthly","months":1,"price":100,"setup_fee":0,"monthly_equivalent":100,"discount_percent":0},{"period":"quarterly","months":3,"price":270,"setup_fee":0,"monthly_equivalent":90,"discount_percent":10}]}]}]}`
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, models }, "model", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "3m $90.00/mo (-10%)") || strings.Contains(out, "6m") {
		t.Fatalf("output:\n%s", out)
	}
}
