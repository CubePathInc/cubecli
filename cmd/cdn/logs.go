package cdn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// The log explorer: GraphQL cdnLogs and cdnLogsExport of the public endpoint (plan cdn-logs, 2.2).
// This file has the command and the query; logs_render.go prints, logs_follow.go is --follow
// and logs_export.go is `cdn logs export`.

const (
	logsMaxPageRows  = 200  // CdnLogsInput.limit is 1 to 200
	logsMaxLimit     = 5000 // rows one command asks for, in pages of 200
	logsMaxWindow    = 30 * 24 * time.Hour
	logsMaxExportWin = 7 * 24 * time.Hour
)

const logsPageQuery = `query CubecliCdnLogs($input: CdnLogsInput!) {
  cdnLogs(input: $input) {
    rows { requestId timestampMs values truncatedFields untrustedFields }
    next { timestampMs requestId }
    canonical
    plan { class estimatedRows branches retentionDays dataUntilMs effectiveFromMs approximate }
    retentionDays
    visitorDataVisible
    tailToken
  }
}`

// visitorLogFields are the catalog fields that are personal data of the visitor. Asking for one
// writes an audit row on the server.
var visitorLogFields = map[string]bool{
	"clientIp": true, "userAgent": true, "ja4": true, "ja4s": true, "referer": true,
	"queryKeys": true, "acceptLanguage": true, "hasQuery": true, "refererHost": true, "serverHost": true,
}

type logCursor struct {
	TimestampMs int64  `json:"timestampMs"`
	RequestID   string `json:"requestId"`
}

func (c logCursor) String() string { return strconv.FormatInt(c.TimestampMs, 10) + ":" + c.RequestID }

// parseLogCursor reads --cursor. origin_requests has no request id, so its cursor is "<ms>:".
func parseLogCursor(s, dataset string) (*logCursor, error) {
	ts, id, ok := strings.Cut(s, ":")
	n, err := strconv.ParseInt(ts, 10, 64)
	if !ok || err != nil || n <= 0 || (id == "" && dataset != "ORIGIN_REQUESTS") {
		return nil, fmt.Errorf("invalid --cursor %q: use the value printed as next cursor (<timestampMs>:<requestId>)", s)
	}
	return &logCursor{TimestampMs: n, RequestID: id}, nil
}

type logRow struct {
	RequestID       string          `json:"requestId"`
	TimestampMs     int64           `json:"timestampMs"`
	Values          json.RawMessage `json:"values"`
	TruncatedFields []string        `json:"truncatedFields"`
	UntrustedFields []string        `json:"untrustedFields"`
}

type logPlan struct {
	Class           string `json:"class"`
	EstimatedRows   *int64 `json:"estimatedRows"`
	Branches        int    `json:"branches"`
	RetentionDays   int    `json:"retentionDays"`
	DataUntilMs     int64  `json:"dataUntilMs"`
	EffectiveFromMs int64  `json:"effectiveFromMs"`
	Approximate     bool   `json:"approximate"`
}

type logPage struct {
	Rows               []logRow   `json:"rows"`
	Next               *logCursor `json:"next"`
	Canonical          string     `json:"canonical"`
	Plan               logPlan    `json:"plan"`
	RetentionDays      int        `json:"retentionDays"`
	VisitorDataVisible bool       `json:"visitorDataVisible"`
	TailToken          string     `json:"tailToken,omitempty"`
}

// pageFunc reads one page of cdnLogs for an input object.
type pageFunc func(ctx context.Context, input map[string]any) (*logPage, error)

// logsTransport is what the command needs from the API client: the GraphQL operation.
type logsTransport interface {
	Query(ctx context.Context, query string, variables map[string]any) (json.RawMessage, error)
}

// rateLimitRetries and rateLimitMaxWait bound how long a read waits for RATE_LIMITED by itself;
// a longer wait is the caller's decision, and the error says how long.
const (
	rateLimitRetries = 3
	rateLimitMaxWait = 10 * time.Second
)

// withRateLimitRetry runs fn and, when the server says RATE_LIMITED with a short retryAfterMs, waits
// and runs it again. notify, when not nil, is told about each wait.
func withRateLimitRetry(ctx context.Context, notify func(wait time.Duration, g *api.GQLError), fn func() error) error {
	for attempt := 0; ; attempt++ {
		err := fn()
		var g *api.GQLError
		if err == nil || !errors.As(err, &g) || g.Code != "RATE_LIMITED" || g.Reason == "tail_expired" ||
			attempt >= rateLimitRetries || g.RetryAfterMs <= 0 {
			return err
		}
		wait := time.Duration(g.RetryAfterMs) * time.Millisecond
		if wait > rateLimitMaxWait {
			return err
		}
		if notify != nil {
			notify(wait, g)
		}
		if serr := sleepCtx(ctx, wait); serr != nil {
			return serr
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func newPageFunc(c logsTransport, notify func(time.Duration, *api.GQLError)) pageFunc {
	return func(ctx context.Context, input map[string]any) (*logPage, error) {
		var out struct {
			CdnLogs logPage `json:"cdnLogs"`
		}
		err := withRateLimitRetry(ctx, notify, func() error {
			data, err := c.Query(ctx, logsPageQuery, map[string]any{"input": input})
			if err != nil {
				return err
			}
			out.CdnLogs = logPage{}
			return json.Unmarshal(data, &out)
		})
		if err != nil {
			return nil, err
		}
		return &out.CdnLogs, nil
	}
}

// logsFlags are the flags shared by `cdn logs` and `cdn logs export`.
type logsSelection struct {
	zone     string
	dataset  string
	q        string
	fields   []string
	since    time.Duration
	hasSince bool
	from, to time.Time
}

func addSelectionFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.String("q", "", `Query: status >= 500 AND cacheStatus = "MISS" AND path startsWith "/api/"`)
	f.String("since", "", "Window ending now, for example 15m, 1h, 24h or 7d (default 1h; at most 30d)")
	f.String("from", "", "Start of the window: RFC 3339 time or Unix milliseconds (use with --to)")
	f.String("to", "", "End of the window: RFC 3339 time or Unix milliseconds (default now)")
	f.String("dataset", "requests", "requests, origin_requests or security_events")
	f.StringSlice("fields", nil, "Columns to return, comma separated (default: the server default set)")
}

func readSelection(cmd *cobra.Command, args []string) (*logsSelection, error) {
	s := &logsSelection{}
	var err error
	s.zone, err = parseLogZone(args[0])
	if err != nil {
		return nil, err
	}
	ds, _ := cmd.Flags().GetString("dataset")
	if s.dataset, err = parseLogDataset(ds); err != nil {
		return nil, err
	}
	s.q, _ = cmd.Flags().GetString("q")
	s.fields, _ = cmd.Flags().GetStringSlice("fields")
	for _, f := range s.fields {
		if strings.TrimSpace(f) == "" {
			return nil, fmt.Errorf("--fields has an empty name")
		}
	}
	sinceStr, _ := cmd.Flags().GetString("since")
	fromStr, _ := cmd.Flags().GetString("from")
	toStr, _ := cmd.Flags().GetString("to")
	if sinceStr != "" {
		if fromStr != "" || toStr != "" {
			return nil, fmt.Errorf("use --since or --from/--to, not both")
		}
		if s.since, err = parseSince(sinceStr); err != nil {
			return nil, err
		}
		s.hasSince = true
	}
	if toStr != "" && fromStr == "" {
		return nil, fmt.Errorf("--to needs --from")
	}
	if fromStr != "" {
		if s.from, err = parseLogTime(fromStr); err != nil {
			return nil, fmt.Errorf("invalid --from: %w", err)
		}
		s.to = time.Now()
		if toStr != "" {
			if s.to, err = parseLogTime(toStr); err != nil {
				return nil, fmt.Errorf("invalid --to: %w", err)
			}
		}
		if !s.to.After(s.from) {
			return nil, fmt.Errorf("--to must be after --from")
		}
	}
	return s, nil
}

// window is the time the selection covers, for the client-side limits: 1h by default.
func (s *logsSelection) window(def time.Duration) time.Duration {
	switch {
	case s.hasSince:
		return s.since
	case !s.from.IsZero():
		return s.to.Sub(s.from)
	}
	return def
}

// rangeInput is the LogRange of the operation.
func (s *logsSelection) rangeInput(def time.Duration) map[string]any {
	if !s.from.IsZero() {
		return map[string]any{"from": s.from.UnixMilli(), "to": s.to.UnixMilli()}
	}
	d := s.window(def)
	return map[string]any{"minutes": int((d + time.Minute - 1) / time.Minute)}
}

func (s *logsSelection) scopeInput() map[string]any {
	if s.zone == "" {
		return map[string]any{}
	}
	return map[string]any{"zoneUuid": s.zone}
}

func (s *logsSelection) checkWindow(def, max time.Duration, what string) error {
	w := s.window(def)
	if w <= 0 {
		return fmt.Errorf("the window must be longer than zero")
	}
	if w > max {
		return fmt.Errorf("%s: the window is at most %s", what, shortDuration(max))
	}
	return nil
}

func shortDuration(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	return d.String()
}

// parseLogZone gives the zone uuid, or "" for all the zones of the organization (the word "all").
func parseLogZone(arg string) (string, error) {
	if strings.EqualFold(arg, "all") {
		return "", nil
	}
	if len(arg) != 36 || strings.Count(arg, "-") != 4 {
		return "", fmt.Errorf("invalid zone %q: use the zone UUID (cubecli cdn zone list) or the word all", output.SafeText(arg, false))
	}
	return arg, nil
}

func parseLogDataset(s string) (string, error) {
	switch strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "_") {
	case "requests":
		return "REQUESTS", nil
	case "origin_requests":
		return "ORIGIN_REQUESTS", nil
	case "security_events":
		return "SECURITY_EVENTS", nil
	}
	return "", fmt.Errorf("invalid --dataset %q: use requests, origin_requests or security_events", output.SafeText(s, false))
}

// parseSince reads 90s, 15m, 2h, 7d and combinations such as 1d12h.
func parseSince(s string) (time.Duration, error) {
	orig := s
	var total time.Duration
	if i := strings.IndexByte(s, 'd'); i > 0 {
		days, err := strconv.Atoi(s[:i])
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid --since %q: use for example 15m, 1h or 7d", orig)
		}
		total = time.Duration(days) * 24 * time.Hour
		s = s[i+1:]
	}
	if s != "" {
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0, fmt.Errorf("invalid --since %q: use for example 15m, 1h or 7d", orig)
		}
		total += d
	}
	if total <= 0 {
		return 0, fmt.Errorf("invalid --since %q: it must be longer than zero", orig)
	}
	if total > logsMaxWindow {
		return 0, fmt.Errorf("--since %s: the window is at most 30d", orig)
	}
	return total, nil
}

// parseLogTime reads an RFC 3339 time or Unix milliseconds.
func parseLogTime(s string) (time.Time, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 1e11 {
			return time.Time{}, fmt.Errorf("%q: Unix milliseconds expected (13 digits); for a date use RFC 3339", s)
		}
		return time.UnixMilli(n), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not RFC 3339 (2026-12-10T12:00:00Z) nor Unix milliseconds", s)
	}
	return t, nil
}

func (s *logsSelection) warnVisitor(w io.Writer) {
	for _, f := range s.fields {
		if visitorLogFields[f] {
			fmt.Fprintln(w, "Note: visitor fields (client IP, User-Agent, JA4, referer...) need the cdn_visitors:view permission and every read of them is audited.")
			return
		}
	}
}

func newLogsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs <zone_uuid|all>",
		Short: "Search the request logs of a CDN zone",
		Long: `Search the request logs of a CDN zone (or of all the zones of the organization with the word "all"),
newest first, with the query language of the dashboard Log Explorer.

Query language (--q). Fields are camelCase names of the log catalog (status, cacheStatus, host, method, path,
country, outcome, requestId, totalTimeMs...). Operators: = != > >= < <= and ":" (contains), in (...), NOT in (...),
startsWith(field, "x"), endsWith(field, "x"), contains(field, "x"), exists(field). Combine with AND, OR, NOT and
parentheses (at most 10 conditions, depth 4). A 32 character hex value alone is a requestId. Examples:

  status >= 500 AND cacheStatus = "MISS" AND host = "static.example.com"
  outcome = "mitigated" AND NOT country in ("ES", "FR")
  path startsWith "/api/" AND method in ("POST", "PUT")

Window: --since 15m|1h|24h|7d (default 1h, at most 30 days) or --from/--to (RFC 3339 or Unix milliseconds).
A window that is too large for the query is refused with the longest window that would be admitted and the
fields whose condition would make it cheaper.

Rows: --limit is the number of rows in total (default 100, at most 5000, read in pages of 200). When there are
more, the cursor to continue is printed (--cursor). --fields chooses the columns.

--follow polls every 5 seconds for new rows (like tail -f) until Ctrl-C or until the 60 minute session of the
server ends. Rows reach the table about 15 seconds after the request, so the newest rows are always a bit behind.

Output: a table, or JSON with --output json (or the global --json). Text from third parties (paths, headers,
user agents) is printed with control characters escaped (\n, \xNN), never raw.

Fields of the visitor (clientIp, userAgent, ja4, referer, queryKeys...) need the cdn_visitors:view permission;
every read of them is audited. Reading never changes anything.`,
		Example: `  cubecli cdn logs 0b9e5a2c-1111-2222-3333-444455556666 --q 'status >= 500' --since 1h
  cubecli cdn logs <zone_uuid> --q 'cacheStatus = "MISS"' --fields host,path,status,totalTimeMs --limit 50
  cubecli cdn logs <zone_uuid> --follow --q 'outcome = "mitigated"'
  cubecli cdn logs all --dataset security_events --since 24h --output json
  cubecli cdn logs export <zone_uuid> --format csv --since 24h --out logs.csv`,
		Args: cobra.ExactArgs(1),
		RunE: runLogs,
	}
	addSelectionFlags(cmd)
	f := cmd.Flags()
	f.Int("limit", 100, "Rows to return in total (1 to 5000; with --follow, the rows of the first page, at most 200)")
	f.String("cursor", "", "Continue after this cursor (<timestampMs>:<requestId>, printed as next cursor)")
	f.Bool("follow", false, "Keep polling for new rows until Ctrl-C (like tail -f)")
	f.String("output", "table", "table or json")
	cmd.AddCommand(newLogsExportCmd())
	return cmd
}

func outputMode(cmd *cobra.Command) (string, error) {
	if cmdutil.IsJSON(cmd) {
		return "json", nil
	}
	o, _ := cmd.Flags().GetString("output")
	switch strings.ToLower(o) {
	case "", "table":
		return "table", nil
	case "json":
		return "json", nil
	}
	return "", fmt.Errorf("invalid --output %q: use table or json", o)
}

func runLogs(cmd *cobra.Command, args []string) error {
	sel, err := readSelection(cmd, args)
	if err != nil {
		return err
	}
	mode, err := outputMode(cmd)
	if err != nil {
		return err
	}
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 1 || limit > logsMaxLimit {
		return fmt.Errorf("--limit must be between 1 and %d", logsMaxLimit)
	}
	follow, _ := cmd.Flags().GetBool("follow")
	cursorStr, _ := cmd.Flags().GetString("cursor")
	var after *logCursor
	if cursorStr != "" {
		if follow {
			return fmt.Errorf("--cursor and --follow do not go together")
		}
		if after, err = parseLogCursor(cursorStr, sel.dataset); err != nil {
			return err
		}
	}
	if err := sel.checkWindow(time.Hour, logsMaxWindow, "--since"); err != nil {
		return err
	}
	sel.warnVisitor(cmd.ErrOrStderr())

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()
	errOut := cmd.ErrOrStderr()
	notify := func(w time.Duration, g *api.GQLError) {
		fmt.Fprintf(errOut, "Rate limited (%s); waiting %s...\n", g.Reason, w.Round(100*time.Millisecond))
	}
	page := newPageFunc(cmdutil.GetClient(cmd), notify)
	r := &logsRenderer{out: cmd.OutOrStdout(), errOut: errOut, json: mode == "json", fields: sel.fields}

	if follow {
		def := 15 * time.Minute
		return followLogs(ctx, page, sel, followConfig{
			window: sel.window(def), first: minInt(limit, logsMaxPageRows), interval: followInterval,
			session: followSession, now: time.Now,
		}, r)
	}

	rows, last, err := collectPages(ctx, page, sel, limit, after)
	if err != nil {
		return decorateLogsError(err, sel.q)
	}
	return r.renderPage(rows, last, limit)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// baseInput is the CdnLogsInput of the selection, without limit, cursor or tail.
func (s *logsSelection) baseInput(def time.Duration) map[string]any {
	in := map[string]any{
		"dataset": s.dataset,
		"scope":   s.scopeInput(),
		"range":   s.rangeInput(def),
	}
	if s.q != "" {
		in["q"] = s.q
	}
	if len(s.fields) > 0 {
		in["fields"] = s.fields
	}
	return in
}

// collectPages reads pages by cursor until `limit` rows or the end. It returns the rows and the last page
// (for next, plan and canonical).
func collectPages(ctx context.Context, page pageFunc, sel *logsSelection, limit int, after *logCursor) ([]logRow, *logPage, error) {
	var rows []logRow
	var last *logPage
	for len(rows) < limit {
		in := sel.baseInput(time.Hour)
		in["limit"] = minInt(limit-len(rows), logsMaxPageRows)
		if after != nil {
			in["after"] = after
		}
		p, err := page(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		last = p
		rows = append(rows, p.Rows...)
		if p.Next == nil || len(p.Rows) == 0 {
			break
		}
		after = p.Next
	}
	if last != nil {
		last.Rows = nil
	}
	return rows, last, nil
}

// logsError is an error of a read with the query and the position marked, for people.
type logsError struct {
	gql    *api.GQLError
	detail string
}

func (e *logsError) Error() string { return e.detail }

// Unwrap returns the APIError first, so that main.go prints the detail, and then the GQLError for errors.As.
func (e *logsError) Unwrap() []error {
	return []error{&api.APIError{StatusCode: statusOf(e.gql), Detail: e.detail}, e.gql}
}

func statusOf(g *api.GQLError) int {
	var a *api.APIError
	if errors.As(g, &a) {
		return a.StatusCode
	}
	return 400
}

// decorateLogsError points at the position of a syntax or filter error inside q and explains the rest.
func decorateLogsError(err error, q string) error {
	var g *api.GQLError
	if !errors.As(err, &g) {
		return err
	}
	var b strings.Builder
	b.WriteString(g.Error())
	if (g.Reason == "syntax" || g.Reason == "filter") && g.Position != nil && q != "" {
		runes := []rune(q)
		pos := *g.Position
		if pos >= 0 && pos <= len(runes) {
			// one line, escaped; the caret goes under the position counted on the escaped text
			prefix := output.SafeText(string(runes[:pos]), false)
			b.WriteString("\n  " + output.SafeText(q, false) + "\n  " + strings.Repeat(" ", len([]rune(prefix))) + "^")
		}
	}
	switch {
	case g.Reason == "range":
		b.WriteString("\nTry a shorter --since/--from window or add conditions on the suggested fields.")
	case g.Code == "RATE_LIMITED" && g.RetryAfterMs > 0:
		b.WriteString("\nWait and run it again.")
	}
	return &logsError{gql: g, detail: b.String()}
}
