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

func limitedServer(t *testing.T, header bool, meStatus int, meBody string) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if header {
			w.Header().Set(api.LimitedHeader, "projects")
		}
		if r.URL.Path == "/account/me" {
			w.WriteHeader(meStatus)
			_, _ = w.Write([]byte(meBody))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return api.NewClient(srv.URL, "tok")
}

const limitedMe = `{"plan":null,"project_access":{"mode":"selected","token_limited":true,` +
	`"projects":[{"id":1,"name":"a","role":null},{"id":2,"name":"b","role":null},{"id":3,"name":"c","role":null}]}}`

func TestProbeAccessLimitedCountsProjects(t *testing.T) {
	c := limitedServer(t, true, 200, limitedMe)
	if _, err := c.Get("/sshkey/user/sshkeys"); err != nil {
		t.Fatal(err)
	}
	if got := probeAccess(c).Text(); got != "limited to 3 projects" {
		t.Fatalf("got %q", got)
	}
	one := limitedServer(t, true, 200, `{"project_access":{"mode":"selected","token_limited":true,"projects":[{"id":1,"name":"a"}]}}`)
	_, _ = one.Get("/sshkey/user/sshkeys")
	if got := probeAccess(one).Text(); got != "limited to 1 project" {
		t.Fatalf("got %q", got)
	}
}

// Without account:read the /account/me call is a 403 that still carries the header.
func TestProbeAccessWithoutAccountRead(t *testing.T) {
	c := limitedServer(t, true, 403, `{"detail":"Forbidden"}`)
	_, _ = c.Get("/sshkey/user/sshkeys")
	if got := probeAccess(c).Text(); got != "limited to some projects" {
		t.Fatalf("got %q", got)
	}
}

func TestProbeAccessUnlimitedAsksNothing(t *testing.T) {
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/account/me" {
			asked = true
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c := api.NewClient(srv.URL, "tok")
	_, _ = c.Get("/sshkey/user/sshkeys")
	if got := probeAccess(c); got.Limited || got.Text() != "" || asked {
		t.Fatalf("unlimited token: %+v asked=%v", got, asked)
	}
}

func TestAccountMeReportsLimitAndPlan(t *testing.T) {
	plan, ok, access := accountMe(limitedServer(t, true, 200, limitedMe))
	if !ok || string(plan) != "null" || access.Text() != "limited to 3 projects" {
		t.Fatalf("got %q %v %q", plan, ok, access.Text())
	}
	_, _, access = accountMe(limitedServer(t, false, 200, `{"plan":null,"project_access":{"mode":"all","projects":[]}}`))
	if access.Limited || access.Text() != "" {
		t.Fatalf("unlimited: %+v", access)
	}
}
