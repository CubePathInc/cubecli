package cdn

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
)

// --follow is the live tail of the explorer (plan 2.2.7): a poll every 5 seconds with `tail: true` that
// overlaps the last 30 seconds, because a row can reach the table after one with a later time (the
// timestamp is the end of the request and the ingest batches by 5 s), and removes the repeats on the
// client by request id. The server only reads up to 15 seconds ago.

const (
	followInterval = 5 * time.Second
	followOverlap  = 30 * time.Second
	followSession  = 60 * time.Minute // the lease of a tail session
	followMaxFails = 5                // consecutive failed polls before giving up
)

type followConfig struct {
	window   time.Duration // how far back a poll may reach: the first read and the floor of every poll
	first    int           // rows of the first page
	interval time.Duration
	session  time.Duration
	now      func() time.Time
}

// seenKey identifies a row to drop repeats: its request id, or, for origin_requests (no request id), the
// millisecond plus the values.
func seenKey(row logRow) string {
	if row.RequestID != "" {
		return row.RequestID
	}
	return strconv.FormatInt(row.TimestampMs, 10) + "|" + string(row.Values)
}

// followLogs runs the tail. It returns nil on Ctrl-C (ctx cancelled) and when the 60 minute session ends.
func followLogs(ctx context.Context, page pageFunc, sel *logsSelection, cfg followConfig, r *logsRenderer) error {
	start := cfg.now()
	base := sel.baseInput(cfg.window)
	delete(base, "range")
	var token string
	endedOnServer := false
	// Release the tail slot now (the organization has 2) instead of after the 30 s lease: a poll with the
	// token and without `tail` closes the session. New context, because ctx is usually cancelled here.
	defer func() {
		if token == "" || endedOnServer {
			return
		}
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		in := cloneInput(base)
		in["range"] = map[string]any{"minutes": 1}
		in["limit"] = 1
		in["tailToken"] = token
		_, _ = page(cctx, in)
	}()

	// First page: the last rows of the window, which also opens the session and gives the token.
	in := cloneInput(base)
	in["range"] = map[string]any{"minutes": int((cfg.window + time.Minute - 1) / time.Minute)}
	in["limit"] = cfg.first
	in["tail"] = true
	p, err := page(ctx, in)
	if err != nil {
		return stopOnCancel(ctx, decorateLogsError(err, sel.q))
	}
	token = p.TailToken
	seen := map[string]int64{}
	var lastSeen int64
	// A first page cut by its limit leaves older rows of the window unprinted on purpose: the overlap of the
	// next poll must not bring them back. floor is the oldest time of that page.
	var floor int64
	if p.Next != nil && len(p.Rows) > 0 {
		floor = p.Rows[len(p.Rows)-1].TimestampMs
	}
	emit := func(rows []logRow) {
		// rows come newest first; print them oldest first, as tail does
		for i := len(rows) - 1; i >= 0; i-- {
			row := rows[i]
			if row.TimestampMs < floor {
				continue
			}
			k := seenKey(row)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = row.TimestampMs
			if row.TimestampMs > lastSeen {
				lastSeen = row.TimestampMs
			}
			r.followRow(row)
		}
	}
	emit(p.Rows)
	if lastSeen == 0 {
		lastSeen = start.Add(-cfg.window).UnixMilli()
	}
	fmt.Fprintln(r.errOut, "Following; Ctrl-C to stop. New rows arrive about 15 seconds after the request.")

	fails := 0
	for {
		if err := sleepCtx(ctx, cfg.interval); err != nil {
			return nil
		}
		now := cfg.now()
		if now.Sub(start) >= cfg.session {
			fmt.Fprintln(r.errOut, "The 60 minute tail session ended. Run the command again to keep following.")
			return nil
		}
		from := lastSeen - followOverlap.Milliseconds()
		if windowStart := now.Add(-cfg.window).UnixMilli(); from < windowStart {
			from = windowStart
		}
		poll := cloneInput(base)
		poll["range"] = map[string]any{"from": from, "to": now.UnixMilli()}
		poll["limit"] = logsMaxPageRows
		poll["tail"] = true
		if token != "" {
			poll["tailToken"] = token
		}
		p, err := page(ctx, poll)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var g *api.GQLError
			if errors.As(err, &g) {
				if g.Reason == "tail_expired" {
					endedOnServer = true
					fmt.Fprintln(r.errOut, "The tail session ended on the server. Run the command again to keep following.")
					return nil
				}
				// a limit, a permission, a syntax error: not going to get better by waiting
				if g.Code != "RATE_LIMITED" && g.Code != "METRICS_UNAVAILABLE" {
					return decorateLogsError(err, sel.q)
				}
				if g.Code == "RATE_LIMITED" && g.RetryAfterMs > 0 {
					fmt.Fprintf(r.errOut, "Rate limited (%s); waiting %dms.\n", g.Reason, g.RetryAfterMs)
					if serr := sleepCtx(ctx, time.Duration(g.RetryAfterMs)*time.Millisecond); serr != nil {
						return nil
					}
				}
			}
			if fails++; fails >= followMaxFails {
				return fmt.Errorf("following stopped after %d failed polls: %w", fails, err)
			}
			fmt.Fprintf(r.errOut, "Poll failed (%v); trying again.\n", err)
			continue
		}
		fails = 0
		if p.TailToken != "" {
			token = p.TailToken
		}
		if p.Next != nil {
			fmt.Fprintf(r.errOut, "More than %d new rows since the last poll: showing the %d most recent. Narrow it with --q.\n",
				logsMaxPageRows, logsMaxPageRows)
		}
		emit(p.Rows)
		for k, ts := range seen { // rows older than the next window cannot come back
			if ts < from-followOverlap.Milliseconds() {
				delete(seen, k)
			}
		}
	}
}

func stopOnCancel(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func cloneInput(m map[string]any) map[string]any {
	c := make(map[string]any, len(m)+3)
	for k, v := range m {
		c[k] = v
	}
	return c
}
