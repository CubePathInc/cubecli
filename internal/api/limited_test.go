package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientSeesTheLimitedHeaderOnAnyAnswer(t *testing.T) {
	for _, status := range []int{200, 403, 404, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(LimitedHeader, "projects")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"x"}`))
		}))
		ResetLimitedSeen()
		c := NewClient(srv.URL, "tok")
		if c.Limited() {
			t.Fatal("limited before any call")
		}
		_, _ = c.Get("/account/me")
		srv.Close()
		if !c.Limited() || !LimitedSeen() {
			t.Fatalf("status %d: header not noticed", status)
		}
	}
}

func TestClientWithoutTheHeaderIsNotLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	ResetLimitedSeen()
	c := NewClient(srv.URL, "tok")
	_, _ = c.Get("/account/me")
	if c.Limited() || LimitedSeen() {
		t.Fatal("no header, not limited")
	}
}

func TestLimitedMessage(t *testing.T) {
	cases := []struct {
		name   string
		err    APIError
		want   []string
		unlike []string
	}{
		{"404", APIError{StatusCode: 404, Detail: "VPS not found"}, []string{"VPS not found", "does not exist or is outside this token's projects"}, nil},
		{"403", APIError{StatusCode: 403, Detail: "Forbidden"}, []string{"Forbidden", "outside this token's projects"}, nil},
		{"id required", APIError{StatusCode: 400, Detail: "Project ID is required"}, []string{"pass --project with one of the token's projects"}, nil},
		{"id required es", APIError{StatusCode: 400, Detail: "Se requiere el ID del proyecto"}, []string{"pass --project"}, nil},
		{"other 400", APIError{StatusCode: 400, Detail: "bad name"}, []string{"bad name"}, []string{"--project", "outside"}},
		{"client outdated", APIError{StatusCode: 403, Detail: "This API token is limited to projects: update terraform-provider-cubepath to 0.25.0 or later."},
			[]string{"update terraform-provider-cubepath"}, []string{"outside"}},
		{"paused", APIError{StatusCode: 403, Detail: "Collaborator tokens are paused: an organization administrator has to allow them."},
			[]string{"paused", "owner or administrator allows"}, []string{"outside"}},
		{"off", APIError{StatusCode: 403, Detail: "Creating tokens is allowed by an organization administrator."},
			[]string{"ask an organization owner"}, []string{"outside"}},
		{"gateway", APIError{StatusCode: 403, Detail: "This token is not valid for this service."},
			[]string{"AI Gateway does not accept"}, []string{"outside"}},
		{"scope not allowed", APIError{StatusCode: 403, Detail: "One of the permissions is not available to you in this token."},
			[]string{"One of the permissions"}, []string{"outside"}},
		{"narrow only", APIError{StatusCode: 403, Detail: "The projects of a collaborator's token can be reduced here, not widened: the collaborator widens them."},
			[]string{"reduced here"}, []string{"outside"}},
		{"conflict", APIError{StatusCode: 409, Detail: "busy"}, []string{"busy"}, []string{"outside", "--project"}},
	}
	for _, c := range cases {
		got := LimitedMessage(&c.err)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
		for _, u := range c.unlike {
			if strings.Contains(got, u) {
				t.Errorf("%s: %q has %q", c.name, got, u)
			}
		}
	}
}
