package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/config"
	"github.com/spf13/cobra"
)

// runToken executes `cubecli auth token <args...>` and returns stdout.
func runToken(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "cubecli", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().Bool("json", false, "")
	root.PersistentFlags().String("profile", "", "")
	root.AddCommand(NewCmd())
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"auth", "token"}, args...))
	err := root.Execute()
	return out.String(), err
}

// isolate gives each test its own empty config and no env credentials.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("CUBE_API_TOKEN", "")
	t.Setenv("CUBE_PROFILE", "")
	t.Setenv("CUBE_API_URL", "")
}

func saveConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

// tokenServer is an API host that is also its own OAuth token endpoint.
type tokenServer struct {
	srv       *httptest.Server
	refreshes int32
}

func newTokenServer(t *testing.T) *tokenServer {
	t.Helper()
	ts := &tokenServer{}
	ts.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rt-1" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		atomic.AddInt32(&ts.refreshes, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"at-new","token_type":"Bearer","expires_in":3600,"refresh_token":"rt-2"}`))
	}))
	t.Cleanup(ts.srv.Close)
	return ts
}

func (ts *tokenServer) oauthProfile(accessToken string, expiresIn time.Duration) *config.Profile {
	return &config.Profile{
		APIURL: ts.srv.URL,
		OAuth: &config.OAuthCredentials{
			Issuer:          ts.srv.URL,
			TokenEndpoint:   ts.srv.URL + "/oauth/token",
			ClientID:        "client-1",
			Resource:        ts.srv.URL,
			AccessToken:     accessToken,
			RefreshToken:    "rt-1",
			AccessExpiresAt: time.Now().Add(expiresIn),
		},
	}
}

func TestTokenPrintsAPITokenOfActiveProfile(t *testing.T) {
	isolate(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "work",
		Profiles: map[string]*config.Profile{
			"work":     {APIToken: "work-token"},
			"personal": {APIToken: "personal-token"},
		},
	})

	out, err := runToken(t)
	if err != nil {
		t.Fatal(err)
	}
	if out != "work-token\n" {
		t.Fatalf("got %q", out)
	}
}

func TestTokenSelectsProfileByArgumentOrFlag(t *testing.T) {
	isolate(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "work",
		Profiles: map[string]*config.Profile{
			"work":     {APIToken: "work-token"},
			"personal": {APIToken: "personal-token"},
		},
	})

	for _, args := range [][]string{{"personal"}, {"--profile", "personal"}} {
		out, err := runToken(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if out != "personal-token\n" {
			t.Fatalf("%v: got %q", args, out)
		}
	}
}

func TestTokenFreshOAuthIsNotRefreshed(t *testing.T) {
	isolate(t)
	ts := newTokenServer(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "personal",
		Profiles:       map[string]*config.Profile{"personal": ts.oauthProfile("at-fresh", time.Hour)},
	})

	out, err := runToken(t)
	if err != nil {
		t.Fatal(err)
	}
	if out != "at-fresh\n" {
		t.Fatalf("got %q", out)
	}
	if n := atomic.LoadInt32(&ts.refreshes); n != 0 {
		t.Fatalf("expected no refresh, got %d", n)
	}
}

func TestTokenExpiredOAuthIsRefreshedAndPersisted(t *testing.T) {
	isolate(t)
	ts := newTokenServer(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "personal",
		Profiles:       map[string]*config.Profile{"personal": ts.oauthProfile("at-old", -time.Minute)},
	})

	out, err := runToken(t)
	if err != nil {
		t.Fatal(err)
	}
	if out != "at-new\n" {
		t.Fatalf("got %q", out)
	}
	saved := config.LoadOrEmpty().Profiles["personal"].OAuth
	if saved.AccessToken != "at-new" || saved.RefreshToken != "rt-2" {
		t.Fatalf("refreshed tokens not persisted: %+v", saved)
	}
}

func TestTokenMinValidityForcesRefresh(t *testing.T) {
	isolate(t)
	ts := newTokenServer(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "personal",
		Profiles:       map[string]*config.Profile{"personal": ts.oauthProfile("at-short", 5*time.Minute)},
	})

	out, err := runToken(t, "--min-validity", "15m")
	if err != nil {
		t.Fatal(err)
	}
	if out != "at-new\n" {
		t.Fatalf("got %q", out)
	}
	if n := atomic.LoadInt32(&ts.refreshes); n != 1 {
		t.Fatalf("expected 1 refresh, got %d", n)
	}
}

func TestTokenMinValidityKeepsTokenThatLastsLongEnough(t *testing.T) {
	isolate(t)
	ts := newTokenServer(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "personal",
		Profiles:       map[string]*config.Profile{"personal": ts.oauthProfile("at-long", time.Hour)},
	})

	out, err := runToken(t, "--min-validity", "15m")
	if err != nil {
		t.Fatal(err)
	}
	if out != "at-long\n" {
		t.Fatalf("got %q", out)
	}
}

func TestTokenEnvTokenWinsUnlessProfileIsNamed(t *testing.T) {
	isolate(t)
	t.Setenv("CUBE_API_TOKEN", "env-token")
	saveConfig(t, &config.Config{
		CurrentProfile: "work",
		Profiles:       map[string]*config.Profile{"work": {APIToken: "work-token"}},
	})

	out, err := runToken(t)
	if err != nil {
		t.Fatal(err)
	}
	if out != "env-token\n" {
		t.Fatalf("without a profile name: got %q", out)
	}

	out, err = runToken(t, "work")
	if err != nil {
		t.Fatal(err)
	}
	if out != "work-token\n" {
		t.Fatalf("with a profile name: got %q", out)
	}
}

func TestTokenJSON(t *testing.T) {
	isolate(t)
	ts := newTokenServer(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "personal",
		Profiles:       map[string]*config.Profile{"personal": ts.oauthProfile("at-fresh", time.Hour)},
	})

	out, err := runToken(t, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Profile   string     `json:"profile"`
		Auth      string     `json:"auth"`
		Token     string     `json:"token"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if got.Profile != "personal" || got.Auth != "oauth" || got.Token != "at-fresh" || got.ExpiresAt == nil {
		t.Fatalf("got %+v", got)
	}
}

func TestTokenErrors(t *testing.T) {
	isolate(t)
	saveConfig(t, &config.Config{
		CurrentProfile: "work",
		Profiles: map[string]*config.Profile{
			"work":   {APIToken: "work-token"},
			"logout": {},
			"oldweb": {OAuth: &config.OAuthCredentials{Resource: "https://my.cubepath.com", AccessToken: "x", AccessExpiresAt: time.Now().Add(time.Hour)}},
		},
	})

	cases := map[string][]string{
		"not found":       {"missing"},
		"no credentials":  {"logout"},
		"unusable oauth":  {"oldweb"},
		"bad duration":    {"--min-validity", "soon"},
		"negative window": {"--min-validity", "-1m"},
	}
	for name, args := range cases {
		out, err := runToken(t, args...)
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%s: printed %q to stdout", name, out)
		}
	}
}
