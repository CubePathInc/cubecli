package cdn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
)

type followFake struct {
	mu     sync.Mutex
	inputs []map[string]any
	answer func(n int, in map[string]any) string
}

func (f *followFake) client(t *testing.T) *api.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Variables struct{ Input map[string]any }
		}
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		n := len(f.inputs)
		f.inputs = append(f.inputs, body.Variables.Input)
		f.mu.Unlock()
		_, _ = w.Write([]byte(f.answer(n, body.Variables.Input)))
	}))
	t.Cleanup(srv.Close)
	return api.NewClient(srv.URL, "tok")
}

func (f *followFake) got() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.inputs...)
}

func newFollowSel(t *testing.T) *logsSelection {
	sel := &logsSelection{zone: testZone, dataset: "REQUESTS", q: "status = 200"}
	return sel
}

func runFollow(t *testing.T, f *followFake, cfg followConfig, ctx context.Context) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	r := &logsRenderer{out: &out, errOut: &errOut}
	err := followLogs(ctx, newPageFunc(f.client(t), nil), newFollowSel(t), cfg, r)
	return out.String(), errOut.String(), err
}

func fastCfg(window time.Duration, session time.Duration) followConfig {
	return followConfig{window: window, first: 3, interval: 5 * time.Millisecond, session: session, now: time.Now}
}

func tsAgo(d time.Duration) int64 { return time.Now().Add(-d).UnixMilli() }

func TestFollowPrintsOldestFirstDedupesAndKeepsTheToken(t *testing.T) {
	t1, t2, t3, t4 := tsAgo(40*time.Second), tsAgo(30*time.Second), tsAgo(20*time.Second), tsAgo(10*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followFake{}
	f.answer = func(n int, in map[string]any) string {
		switch n {
		case 0: // first page: newest first, with the token
			return pageJSON(strings.Join([]string{rowJSON(t3, "r3", `{"status":200}`), rowJSON(t2, "r2", `{"status":200}`), rowJSON(t1, "r1", `{"status":200}`)}, ","), "", `,"tailToken":"T1"`)
		case 1: // the overlap brings r3 again, plus a new r4 and a late row r2b older than r3
			return pageJSON(strings.Join([]string{rowJSON(t4, "r4", `{"status":200}`), rowJSON(t3, "r3", `{"status":200}`), rowJSON(t2+5, "r2b", `{"status":200}`)}, ","), "", `,"tailToken":"T2"`)
		}
		cancel()
		return pageJSON("", "", `,"tailToken":"T3"`)
	}
	out, errOut, err := runFollow(t, f, fastCfg(15*time.Minute, time.Hour), ctx)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(out, "\n"); lines != 5 {
		t.Fatalf("%d lines:\n%s", lines, out)
	}
	// first page oldest first
	if !(strings.Index(out, formatLogTime(t1)) < strings.Index(out, formatLogTime(t2)) && strings.Index(out, formatLogTime(t2)) < strings.Index(out, formatLogTime(t3))) {
		t.Fatalf("order:\n%s", out)
	}
	if strings.Count(out, formatLogTime(t3)) != 1 {
		t.Fatalf("r3 repeated:\n%s", out)
	}
	if !strings.Contains(out, formatLogTime(t2+5)) || !strings.Contains(out, formatLogTime(t4)) {
		t.Fatalf("late or new row lost:\n%s", out)
	}
	if !strings.Contains(errOut, "Ctrl-C") {
		t.Fatalf("stderr %q", errOut)
	}
	in := f.got()
	if len(in) < 3 {
		t.Fatalf("%d polls", len(in))
	}
	// first read: tail on, no token, minutes window, the first page size
	if in[0]["tail"] != true || in[0]["tailToken"] != nil || in[0]["limit"] != 3.0 || in[0]["range"].(map[string]any)["minutes"] != 15.0 {
		t.Fatalf("first %v", in[0])
	}
	// polls: tail on, the token of the answer before, 200 rows, a from..to range that overlaps 30 s
	if in[1]["tail"] != true || in[1]["tailToken"] != "T1" || in[2]["tailToken"] != "T2" || in[1]["limit"] != 200.0 || in[1]["q"] != "status = 200" {
		t.Fatalf("poll %v / %v", in[1], in[2])
	}
	rng := in[1]["range"].(map[string]any)
	from, to := int64(rng["from"].(float64)), int64(rng["to"].(float64))
	if want := t3 - 30000; from != want || to <= from || in[1]["after"] != nil {
		t.Fatalf("range from=%d want %d to=%d", from, want, to)
	}
}

func TestFollowDoesNotReplayTheRowsTheFirstPageLeftOut(t *testing.T) {
	old1, old2, new1 := tsAgo(120*time.Second), tsAgo(110*time.Second), tsAgo(60*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followFake{}
	f.answer = func(n int, in map[string]any) string {
		if n == 0 { // cut by the limit: has `next`; only the newest row was printed
			return pageJSON(rowJSON(new1, "n1", `{"status":200}`), `{"timestampMs":1,"requestId":"x"}`, `,"tailToken":"T"`)
		}
		cancel() // the poll reaches back 30 s and finds the older rows the first page did not print
		return pageJSON(strings.Join([]string{rowJSON(new1, "n1", `{}`), rowJSON(old2, "o2", `{}`), rowJSON(old1, "o1", `{}`)}, ","), "", "")
	}
	out, _, err := runFollow(t, f, fastCfg(15*time.Minute, time.Hour), ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "\n") != 1 || strings.Contains(out, formatLogTime(old1)) {
		t.Fatalf("replayed old rows:\n%s", out)
	}
}

func TestFollowEndsWithTheSession(t *testing.T) {
	f := &followFake{answer: func(n int, in map[string]any) string { return pageJSON("", "", `,"tailToken":"T"`) }}
	start := time.Now()
	now := func() time.Time { return start.Add(time.Duration(len(f.got())) * 30 * time.Minute) }
	cfg := fastCfg(time.Minute, time.Hour)
	cfg.now = now
	out, errOut, err := runFollow(t, f, cfg, context.Background())
	if err != nil || out != "" || !strings.Contains(errOut, "60 minute") {
		t.Fatalf("err=%v out=%q stderr=%q", err, out, errOut)
	}
	// the first read and one poll at 30 min; the next check is at 60 min; then the close of the session
	if got := f.got(); len(got) != 3 || got[2]["tailToken"] != "T" || got[2]["tail"] != nil {
		t.Fatalf("%d requests: %v", len(got), got)
	}
}

func TestFollowStopsWhenTheServerEndsTheSession(t *testing.T) {
	f := &followFake{}
	f.answer = func(n int, in map[string]any) string {
		if n == 0 {
			return pageJSON("", "", `,"tailToken":"T"`)
		}
		return gqlError("RATE_LIMITED", "tail_expired", `,"retryAfterMs":0`)
	}
	_, errOut, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), context.Background())
	if err != nil || !strings.Contains(errOut, "ended on the server") {
		t.Fatalf("err=%v stderr=%q", err, errOut)
	}
}

func TestFollowFailsAtOnceOnAnUnrecoverableError(t *testing.T) {
	f := &followFake{answer: func(n int, in map[string]any) string {
		return gqlError("RATE_LIMITED", "tail_org", `,"retryAfterMs":60000`)
	}}
	// the session limit of the organization at the first read is an error, not a wait
	_, _, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), context.Background())
	if !api.IsGQLError(err, "RATE_LIMITED", "tail_org") {
		t.Fatalf("got %v", err)
	}
	f2 := &followFake{answer: func(n int, in map[string]any) string {
		if n == 0 {
			return pageJSON("", "", "")
		}
		return gqlError("FORBIDDEN", "visitor_permission", `,"field":"clientIp"`)
	}}
	_, _, err = runFollow(t, f2, fastCfg(time.Minute, time.Hour), context.Background())
	if !api.IsGQLError(err, "FORBIDDEN", "visitor_permission") || len(f2.got()) != 2 {
		t.Fatalf("got %v after %d requests", err, len(f2.got()))
	}
}

func TestFollowSurvivesAShortRateLimitAndGivesUpAfterManyFailures(t *testing.T) {
	f := &followFake{}
	f.answer = func(n int, in map[string]any) string {
		switch {
		case n == 0:
			return pageJSON("", "", `,"tailToken":"T"`)
		case n == 1:
			return gqlError("METRICS_UNAVAILABLE", "unavailable", "")
		}
		return pageJSON(rowJSON(tsAgo(20*time.Second), "r", `{"status":200}`), "", "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	out, errOut, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), ctx)
	if err != nil || strings.Count(out, "\n") != 1 || !strings.Contains(errOut, "trying again") {
		t.Fatalf("err=%v out=%q stderr=%q", err, out, errOut)
	}

	g := &followFake{answer: func(n int, in map[string]any) string {
		if n == 0 {
			return pageJSON("", "", "")
		}
		return gqlError("METRICS_UNAVAILABLE", "unavailable", "")
	}}
	_, _, err = runFollow(t, g, fastCfg(time.Minute, time.Hour), context.Background())
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("after %d failed polls", followMaxFails)) {
		t.Fatalf("got %v", err)
	}
}

func TestFollowKeepsRowsWithoutRequestIDApart(t *testing.T) {
	// origin_requests has no request id: the key is the millisecond and the values
	a, b := tsAgo(20*time.Second), tsAgo(20*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followFake{}
	f.answer = func(n int, in map[string]any) string {
		if n == 0 {
			return pageJSON(strings.Join([]string{rowJSON(a, "", `{"status":200}`), rowJSON(b, "", `{"status":502}`)}, ","), "", "")
		}
		cancel()
		return pageJSON(strings.Join([]string{rowJSON(a, "", `{"status":200}`), rowJSON(b, "", `{"status":502}`)}, ","), "", "")
	}
	out, _, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), ctx)
	if err != nil || strings.Count(out, "\n") != 2 {
		t.Fatalf("err=%v out:\n%s", err, out)
	}
}

func TestFollowJSONIsOneObjectPerLine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followFake{answer: func(n int, in map[string]any) string {
		if n > 0 {
			cancel()
		}
		return pageJSON(rowJSON(tsAgo(20*time.Second), "r1", `{"status":200}`), "", "")
	}}
	var out, errOut bytes.Buffer
	r := &logsRenderer{out: &out, errOut: &errOut, json: true}
	if err := followLogs(ctx, newPageFunc(f.client(t), nil), newFollowSel(t), fastCfg(time.Minute, time.Hour), r); err != nil {
		t.Fatal(err)
	}
	var row logRow
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &row); err != nil || row.RequestID != "r1" {
		t.Fatalf("%v\n%s", err, out.String())
	}
}

func TestFollowClosesTheTailSessionOnExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &followFake{answer: func(n int, in map[string]any) string {
		if n == 1 {
			cancel()
		}
		return pageJSON(rowJSON(tsAgo(20*time.Second), "r1", `{"status":200}`), "", `,"tailToken":"tok1"`)
	}}
	if _, _, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), ctx); err != nil {
		t.Fatal(err)
	}
	in := f.got()
	last := in[len(in)-1]
	if last["tailToken"] != "tok1" || last["tail"] != nil || len(in) < 3 {
		t.Fatalf("last request %v of %d", last, len(in))
	}
}

func TestFollowDoesNotCloseAnExpiredSession(t *testing.T) {
	f := &followFake{answer: func(n int, in map[string]any) string {
		if n == 0 {
			return pageJSON("", "", `,"tailToken":"tok1"`)
		}
		return gqlError("RATE_LIMITED", "tail_expired", `,"retryAfterMs":0`)
	}}
	if _, _, err := runFollow(t, f, fastCfg(time.Minute, time.Hour), context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.got()); n != 2 {
		t.Fatalf("%d requests", n)
	}
}
