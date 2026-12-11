package cdn

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/output"
)

// preferredColumns is the order of the default columns of the explorer; other fields follow in name order.
var preferredColumns = []string{
	"host", "method", "path", "status", "country", "cacheStatus", "totalTimeMs", "outcome",
}

const maxCellRunes = 100

type logsRenderer struct {
	out, errOut io.Writer
	json        bool
	fields      []string // the order the user asked for; empty means the default order
}

// decodeValues decodes the JSON object of a row keeping numbers exact.
func decodeValues(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

// columnsFor chooses and orders the columns of the rows: the user's --fields in their order, or the
// preferred ones first and the rest by name. "timestamp" is the TIME column, so it is never repeated.
func (r *logsRenderer) columnsFor(rows []logRow) []string {
	present := map[string]bool{}
	for _, row := range rows {
		for k := range decodeValues(row.Values) {
			present[k] = true
		}
	}
	delete(present, "timestamp")
	var cols []string
	if len(r.fields) > 0 {
		for _, f := range r.fields {
			if f != "timestamp" && !contains(cols, f) {
				cols = append(cols, f)
			}
		}
		return cols
	}
	for _, f := range preferredColumns {
		if present[f] {
			cols = append(cols, f)
			delete(present, f)
		}
	}
	rest := make([]string, 0, len(present))
	for k := range present {
		rest = append(rest, k)
	}
	sort.Strings(rest)
	return append(cols, rest...)
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func formatLogTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// cellText prints a value of a row as text. Third-party text is escaped: a value of a field the row lists as
// untrusted also has its backslashes doubled, so that what is printed is unambiguous.
func cellText(v any, untrusted bool) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		return output.SafeText(x, untrusted)
	case json.Number:
		return x.String()
	case bool:
		return fmt.Sprint(x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = cellText(e, untrusted)
		}
		return strings.Join(parts, ",")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "?"
	}
	return output.SafeText(string(b), untrusted)
}

func truncateCell(s string) string {
	r := []rune(s)
	if len(r) <= maxCellRunes {
		return s
	}
	return string(r[:maxCellRunes-1]) + "…"
}

type jsonLogsOut struct {
	Rows               []logRow   `json:"rows"`
	Next               *logCursor `json:"next"`
	Canonical          string     `json:"canonical"`
	Plan               logPlan    `json:"plan"`
	RetentionDays      int        `json:"retentionDays"`
	VisitorDataVisible bool       `json:"visitorDataVisible"`
}

// renderPage prints the rows of a command that is not --follow.
func (r *logsRenderer) renderPage(rows []logRow, last *logPage, limit int) error {
	if last == nil {
		last = &logPage{}
	}
	if r.json {
		if rows == nil {
			rows = []logRow{}
		}
		// A cursor is only worth printing when the caller stopped before the end.
		return output.PrintJSONSafe(jsonLogsOut{rows, last.Next, last.Canonical, last.Plan, last.RetentionDays, last.VisitorDataVisible})
	}
	cols := r.columnsFor(rows)
	headers := append([]string{"TIME"}, cols...)
	t := output.NewTable("log entries", headers)
	for _, row := range rows {
		vals := decodeValues(row.Values)
		cells := []string{formatLogTime(row.TimestampMs)}
		for _, c := range cols {
			cells = append(cells, truncateCell(cellText(vals[c], contains(row.UntrustedFields, c))))
		}
		t.AddRow(cells...)
	}
	t.Render()
	if len(rows) > 0 {
		fmt.Fprintf(r.errOut, "%d rows", len(rows))
		if last.Plan.DataUntilMs > 0 {
			fmt.Fprintf(r.errOut, ", data until %s", formatLogTime(last.Plan.DataUntilMs))
		}
		if last.RetentionDays > 0 {
			fmt.Fprintf(r.errOut, ", retention %d days", last.RetentionDays)
		}
		fmt.Fprintln(r.errOut)
	}
	if last.Plan.Approximate {
		fmt.Fprintln(r.errOut, "Note: the answer is approximate.")
	}
	if !last.VisitorDataVisible && fieldsAskVisitor(r.fields) {
		fmt.Fprintln(r.errOut, "Note: visitor fields are not shown: your credential does not have the cdn_visitors:view permission.")
	}
	if last.Next != nil {
		fmt.Fprintf(r.errOut, "More rows: --cursor %s\n", output.SafeText(last.Next.String(), false))
	}
	return nil
}

func fieldsAskVisitor(fields []string) bool {
	for _, f := range fields {
		if visitorLogFields[f] {
			return true
		}
	}
	return false
}

// followRow prints one row of --follow: a table does not stream, so it is one line, or one JSON object with --output json.
func (r *logsRenderer) followRow(row logRow) {
	if r.json {
		b, _ := json.Marshal(row)
		fmt.Fprintln(r.out, string(output.SafeJSON(b)))
		return
	}
	vals := decodeValues(row.Values)
	cols := r.columnsFor([]logRow{row})
	var b strings.Builder
	b.WriteString(formatLogTime(row.TimestampMs))
	for _, c := range cols {
		v, ok := vals[c]
		if !ok {
			continue
		}
		b.WriteString("  " + c + "=" + truncateCell(cellText(v, contains(row.UntrustedFields, c))))
	}
	fmt.Fprintln(r.out, b.String())
}
