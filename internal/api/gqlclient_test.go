package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/version"
)

func TestQuerySendsIdentityAndReturnsData(t *testing.T) {
	var hdr http.Header
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		_, _ = w.Write([]byte(`{"data":{"x":{"n":5}}}`))
	}))
	defer srv.Close()

	var out struct{ X struct{ N int } }
	err := NewClient(srv.URL, "tok").QueryInto(context.Background(), "query($a: Int) { x(a: $a) { n } }", map[string]any{"a": 1}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.X.N != 5 {
		t.Fatalf("got %+v", out)
	}
	if hdr.Get("Authorization") != "Bearer tok" || hdr.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", hdr)
	}
	if hdr.Get(ClientHeader) != "cubecli/"+version.Release() || hdr.Get(ClientHeader) == "" {
		t.Fatalf("%s: %q", ClientHeader, hdr.Get(ClientHeader))
	}
	if !strings.HasPrefix(hdr.Get("User-Agent"), "CubeCLI/") {
		t.Fatalf("User-Agent %q", hdr.Get("User-Agent"))
	}
	if vars, _ := body["variables"].(map[string]any); vars["a"] != 1.0 {
		t.Fatalf("body %v", body)
	}
}

func gqlErrServer(t *testing.T, status int, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "t")
}

func TestQueryErrorsComeFromExtensions(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		check func(t *testing.T, g *GQLError)
	}{
		{"syntax", `{"data":null,"errors":[{"message":"unexpected token","extensions":{"code":"BAD_USER_INPUT","reason":"syntax","position":7,"line":1,"column":8}}]}`,
			func(t *testing.T, g *GQLError) {
				if g.Code != "BAD_USER_INPUT" || g.Reason != "syntax" || g.Position == nil || *g.Position != 7 || g.Line != 1 || g.Column != 8 {
					t.Fatalf("%+v", g)
				}
				if !strings.Contains(g.Error(), "position 7") {
					t.Fatal(g.Error())
				}
			}},
		{"range", `{"errors":[{"message":"too big","extensions":{"code":"BAD_USER_INPUT","reason":"range","maxMinutes":390,"suggestedFilters":["status","host"]}}]}`,
			func(t *testing.T, g *GQLError) {
				if g.Reason != "range" || g.MaxMinutes == nil || *g.MaxMinutes != 390 || len(g.SuggestedFilters) != 2 {
					t.Fatalf("%+v", g)
				}
				if e := g.Error(); !strings.Contains(e, "390 minutes") || !strings.Contains(e, "status, host") {
					t.Fatal(e)
				}
			}},
		{"rate limited", `{"errors":[{"message":"slow down","extensions":{"code":"RATE_LIMITED","reason":"org_busy","retryAfterMs":1500}}]}`,
			func(t *testing.T, g *GQLError) {
				if g.Code != "RATE_LIMITED" || g.Reason != "org_busy" || g.RetryAfterMs != 1500 {
					t.Fatalf("%+v", g)
				}
				var a *APIError
				if !errors.As(g, &a) || a.StatusCode != http.StatusTooManyRequests {
					t.Fatalf("api error %v", a)
				}
			}},
		{"visitor permission", `{"errors":[{"message":"no","extensions":{"code":"FORBIDDEN","reason":"visitor_permission","field":"clientIp"}}]}`,
			func(t *testing.T, g *GQLError) {
				if g.Field != "clientIp" || !strings.Contains(g.Error(), "cdn_visitors:view") {
					t.Fatalf("%+v %s", g, g.Error())
				}
			}},
		{"filter with suggestions", `{"errors":[{"message":"unknown field","extensions":{"code":"BAD_USER_INPUT","reason":"filter","field":"statuss","suggestions":["status"]}}]}`,
			func(t *testing.T, g *GQLError) {
				if !strings.Contains(g.Error(), "did you mean status") {
					t.Fatal(g.Error())
				}
			}},
		{"more errors", `{"errors":[{"message":"a","extensions":{"code":"NOT_FOUND","reason":"zone_not_found"}},{"message":"b"}]}`,
			func(t *testing.T, g *GQLError) {
				if g.More != 1 || g.Reason != "zone_not_found" || !strings.Contains(g.Error(), "+1 more") {
					t.Fatalf("%+v", g)
				}
			}},
		{"control characters in the message", "{\"errors\":[{\"message\":\"bad \\u001b[31mfield\\nx\",\"extensions\":{\"code\":\"BAD_USER_INPUT\"}}]}",
			func(t *testing.T, g *GQLError) {
				if strings.ContainsAny(g.Error(), "\x1b\n") {
					t.Fatalf("%q", g.Error())
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := gqlErrServer(t, 200, c.body).Query(context.Background(), "{ x }", nil)
			var g *GQLError
			if !errors.As(err, &g) {
				t.Fatalf("got %T %v", err, err)
			}
			c.check(t, g)
		})
	}
}

func TestQueryHTTPFailureWithoutGraphQLBody(t *testing.T) {
	_, err := gqlErrServer(t, 502, `<html>bad gateway</html>`).Query(context.Background(), "{ x }", nil)
	var a *APIError
	var g *GQLError
	if !errors.As(err, &a) || a.StatusCode != 502 || errors.As(err, &g) {
		t.Fatalf("got %T %v", err, err)
	}
}

func TestQueryHTTPErrorWithGraphQLBodyIsGQLError(t *testing.T) {
	_, err := gqlErrServer(t, 429, `{"errors":[{"message":"x","extensions":{"code":"RATE_LIMITED","reason":"budget","retryAfterMs":900}}]}`).Query(context.Background(), "{ x }", nil)
	if !IsGQLError(err, "RATE_LIMITED", "budget") || IsGQLError(err, "RATE_LIMITED", "org_busy") {
		t.Fatalf("got %v", err)
	}
}

type refreshing struct{ tokens []string }

func (r *refreshing) Token() (string, error)         { return "old", nil }
func (r *refreshing) Refresh(string) (string, error) { return "new", nil }

func TestQueryRefreshesTheTokenOnce(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer new" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer srv.Close()
	c := NewClientWithAuth(srv.URL, &refreshing{})
	data, err := c.Query(context.Background(), "{ ok }", nil)
	if err != nil || string(data) != `{"ok":true}` || calls.Load() != 2 {
		t.Fatalf("%s %v calls=%d", data, err, calls.Load())
	}
}

func TestQueryStopsWhenTheContextEnds(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := NewClient(srv.URL, "t").Query(ctx, "{ x }", nil)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("got %v after %s", err, time.Since(start))
	}
}

func TestQueryNotFoundIs404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"baremetal":null},"errors":[{"message":"Resource not found.","extensions":{"code":"NOT_FOUND"}}]}`))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "t").Query(context.Background(), "{ x }", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || apiErr.Detail != "Resource not found." {
		t.Fatalf("got %v", err)
	}
}

func TestRESTRequestsNameTheClient(t *testing.T) {
	var ua, client string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, client = r.Header.Get("User-Agent"), r.Header.Get(ClientHeader)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	if _, err := NewClient(srv.URL, "t").Get("/x"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ua, "CubeCLI/") || client != ClientID() || !strings.HasPrefix(client, "cubecli/") {
		t.Fatalf("User-Agent %q, %s %q", ua, ClientHeader, client)
	}
}
