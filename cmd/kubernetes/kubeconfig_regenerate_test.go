package kubernetes

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func fastPoll(t *testing.T) {
	t.Helper()
	oi, ot := regeneratePollInterval, regenerateTimeout
	regeneratePollInterval, regenerateTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { regeneratePollInterval, regenerateTimeout = oi, ot })
}

func withStdin(t *testing.T, input string) {
	t.Helper()
	r, w, _ := os.Pipe()
	_, _ = w.WriteString(input)
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old })
}

const kubeYAML = "apiVersion: v1\nkind: Config\n"

// regenServer answers the cluster, regenerate and kubeconfig routes. The
// cluster reads return the credential states in order, the last one repeating.
func regenServer(states []string) cmdtestResponder {
	var n int32
	return func(m, p string) (int, string) {
		switch {
		case m == "POST" && p == "/kubernetes/c1/kubeconfig/regenerate":
			return 202, `{"detail":"Kubeconfig regeneration started","mode":"regenerate","base_generation":1}`
		case p == "/kubernetes/c1/kubeconfig":
			return 200, kubeYAML
		case p == "/kubernetes/c1":
			i := int(atomic.AddInt32(&n, 1)) - 1
			if i >= len(states) {
				i = len(states) - 1
			}
			return 200, `{"name":"prod","credential":` + states[i] + `}`
		}
		return 404, `{"detail":"nope"}`
	}
}

type cmdtestResponder = cmdtest.Responder

const (
	credBefore = `{"generation":1,"regenerating":false}`
	credBusy   = `{"generation":1,"regenerating":true}`
	credDone   = `{"generation":2,"regenerating":false,"expires_at":"2027-01-01T00:00:00Z"}`
)

func TestRegenerateYesWritesFile0600(t *testing.T) {
	fastPoll(t)
	path := filepath.Join(t.TempDir(), "kc.yaml")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	out, reqs, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore, credBusy, credDone}),
		"kubeconfig", "regenerate", "c1", "--yes", "-o", path)
	if err != nil {
		t.Fatal(err)
	}
	// Progress and result lines go to stderr; stdout stays empty when the file is written.
	if out != "" {
		t.Fatalf("stdout %q", out)
	}
	got, _ := os.ReadFile(path)
	if string(got) != kubeYAML {
		t.Fatalf("file %q", got)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if r := cmdtest.Last(reqs); r.Path != "/kubernetes/c1/kubeconfig" {
		t.Fatalf("last %s", r.Path)
	}
}

func TestRegenerateStdoutWithoutOutput(t *testing.T) {
	fastPoll(t)
	out, _, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore, credDone}), "kubeconfig", "regenerate", "c1", "-y")
	// stdout carries only the kubeconfig, so `> file` gives a valid file.
	if err != nil || out != kubeYAML {
		t.Fatalf("err %v out %q", err, out)
	}
}

func TestRegenerateConfirmByName(t *testing.T) {
	fastPoll(t)
	withStdin(t, "wrong\n")
	_, reqs, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore}), "kubeconfig", "regenerate", "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reqs {
		if r.Method == "POST" {
			t.Fatal("POST sent without confirmation")
		}
	}

	withStdin(t, "prod\n")
	_, reqs, err = cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore, credDone}), "kubeconfig", "regenerate", "c1")
	if err != nil {
		t.Fatal(err)
	}
	posted := false
	for _, r := range reqs {
		posted = posted || r.Method == "POST"
	}
	if !posted {
		t.Fatal("POST not sent after confirmation")
	}
}

func TestRegenerateRateLimited(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		if m == "POST" {
			return http.StatusTooManyRequests, `{"detail":"Cooldown active"}`
		}
		return 200, `{"name":"prod"}`
	}, "kubeconfig", "regenerate", "c1", "--yes")
	if err == nil || !strings.Contains(err.Error(), "Cooldown active") {
		t.Fatalf("err %v", err)
	}
}

func TestRegenerateFailed(t *testing.T) {
	fastPoll(t)
	_, _, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore, credBusy, credBefore}), "kubeconfig", "regenerate", "c1", "--yes")
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("err %v", err)
	}
}

func TestRegenerateTimeout(t *testing.T) {
	fastPoll(t)
	_, _, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBusy}), "kubeconfig", "regenerate", "c1", "--yes")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err %v", err)
	}
}

// The parent command takes a positional uuid and now has a subcommand: the
// plain form must keep working.
func TestKubeconfigPlainStillWorks(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore}), "kubeconfig", "c1")
	if err != nil || !strings.Contains(out, "kind: Config") {
		t.Fatalf("err %v out %s", err, out)
	}
	if r := cmdtest.Last(reqs); r.Method != "GET" || r.Path != "/kubernetes/c1/kubeconfig" {
		t.Fatalf("got %+v", r)
	}
	path := filepath.Join(t.TempDir(), "kc.yaml")
	if _, _, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore}), "kubeconfig", "c1", "-o", path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != kubeYAML {
		t.Fatalf("file %q", got)
	}
	// flags before the uuid too
	if _, _, err := cmdtest.Run(t, NewCmd(), regenServer([]string{credBefore}), "kubeconfig", "-o", path, "c1"); err != nil {
		t.Fatal(err)
	}
}

func TestRegenerateErrorRetryAfter(t *testing.T) {
	err := regenerateError(&api.APIError{StatusCode: 429, Detail: "Cooldown active", RetryAfter: "570"})
	if err == nil || !strings.Contains(err.Error(), "Cooldown active (try again in 9m30s)") {
		t.Fatalf("err %v", err)
	}
	other := &api.APIError{StatusCode: 409, Detail: "busy"}
	if regenerateError(other) != error(other) {
		t.Fatal("non-429 must pass through")
	}
}
