package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/api"
)

func meServer(t *testing.T, status int, body string) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/me" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return api.NewClient(srv.URL, "tok")
}

func TestAccountPlanFree(t *testing.T) {
	raw, ok := accountPlan(meServer(t, 200, `{"email":"a@b.c","plan":null}`))
	if !ok || string(raw) != "null" {
		t.Fatalf("got %q %v", raw, ok)
	}
	if got := planSummary(&raw); got != "Free" {
		t.Fatalf("summary %q", got)
	}
}

func TestAccountPlanPaid(t *testing.T) {
	raw, ok := accountPlan(meServer(t, 200, `{"plan":{"code":"pro","name":"Pro","status":"active","renews_at":"2026-11-01T00:00:00","cancel_at_period_end":true}}`))
	if !ok {
		t.Fatal("not ok")
	}
	if got := planSummary(&raw); got != "Pro, ends 2026-11-01" {
		t.Fatalf("summary %q", got)
	}
}

func TestAccountPlanMissingOrError(t *testing.T) {
	if _, ok := accountPlan(meServer(t, 200, `{"email":"a@b.c"}`)); ok {
		t.Fatal("an API without the plan block is not Free")
	}
	if _, ok := accountPlan(meServer(t, 401, `{"detail":"Unauthorized"}`)); ok {
		t.Fatal("error must not be ok")
	}
	if got := planSummary(nil); got != "" {
		t.Fatalf("summary %q", got)
	}
}

// A collaborator's GET /account/me carries project_access.mode "selected": the
// login says the session is limited to their projects and level.
const collaboratorMe = `{"email":"c@example.com","organizations":[{"name":"Acme","is_active":true}],` +
	`"project_access":{"mode":"selected","projects":[{"id":7,"name":"web","role":"editor"}]}}`

func TestWhoamiCollaboratorIsLimited(t *testing.T) {
	email, org, limited := parseWhoami([]byte(collaboratorMe))
	if email != "c@example.com" || org != "Acme" || !limited {
		t.Fatalf("got %q %q %v", email, org, limited)
	}
	_, _, limited = parseWhoami([]byte(`{"email":"o@example.com","project_access":{"mode":"all","projects":[]}}`))
	if limited {
		t.Fatal("a member of the whole organization is not limited")
	}
	_, _, limited = parseWhoami([]byte(`{"email":"o@example.com"}`))
	if limited {
		t.Fatal("an API without project_access is not limited")
	}
}

func TestAccessNotice(t *testing.T) {
	if got := accessNotice("p", true, false); got != "" {
		t.Fatalf("full write access: %q", got)
	}
	if got := accessNotice("p", true, true); got != LimitedAccessText {
		t.Fatalf("limited writer: %q", got)
	}
	got := accessNotice("p", false, true)
	if !strings.HasPrefix(got, "Read-only access granted") || !strings.Contains(got, "Editor or Project lead") ||
		!strings.Contains(got, "cubecli login p") || !strings.HasSuffix(got, LimitedAccessText) {
		t.Fatalf("limited reader: %q", got)
	}
	if got := accessNotice("p", false, false); !strings.Contains(got, "cubecli login p") || strings.Contains(got, "Limited") {
		t.Fatalf("reader: %q", got)
	}
}
