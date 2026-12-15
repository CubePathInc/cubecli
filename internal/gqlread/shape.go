// Package gqlread reads, over the public GraphQL endpoint, what the commands used to read from the REST
// analytics routes, and gives it back in the JSON shape of the REST answer. The commands keep their flags,
// their tables and their `--json` output; only where the numbers come from changed.
//
// Every route is two functions: one sends the query (Fetch*) and one turns the GraphQL data into the REST
// body (Shape*). The second is pure, so the contract tests run it on the recorded answers of
// internal/testdata/restshape and compare the result with the recorded REST body.
//
// What a REST body carried that GraphQL has no field for is left out, not invented: the `domain` of the zone, the
// `from` and `to` of a window the server snapped (only cdnSummary returns them), `visitor_data_visible` of the
// lists that mask visitor fields with null, and the totals a field does not return. Each case is listed in
// docs/graphql-reads.md and in the `restOnly` table of the contract tests.
package gqlread

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// kv is one key of an object whose keys keep the order the REST body had.
type kv struct {
	k string
	v any
}

// obj is a JSON object with ordered keys.
type obj []kv

func (o obj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		b.Write(k)
		b.WriteByte(':')
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func marshal(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to build output: %w", err)
	}
	return raw, nil
}

// decode reads GraphQL data keeping numbers as written (a bandwidth in bytes must not turn into 3.84e10).
func decode(data json.RawMessage, out any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("failed to parse GraphQL data: %w", err)
	}
	return nil
}

// row is one decoded object of a list.
type row map[string]any

// num returns the number under k as json.Number (0 when absent or null).
func (r row) num(k string) json.Number {
	if n, ok := r[k].(json.Number); ok {
		return n
	}
	return json.Number("0")
}

func (r row) str(k string) string {
	s, _ := r[k].(string)
	return s
}

func (r row) i64(k string) int64 {
	n := r.num(k)
	if v, err := n.Int64(); err == nil {
		return v
	}
	f, _ := n.Float64()
	return int64(f)
}

func (r row) f64(k string) float64 {
	f, _ := r.num(k).Float64()
	return f
}

// nullable returns the value under k, or nil when absent or null.
func (r row) nullable(k string) any { return r[k] }

func (r row) list(k string) []row {
	raw, _ := r[k].([]any)
	out := make([]row, 0, len(raw))
	for _, e := range raw {
		if m, ok := e.(map[string]any); ok {
			out = append(out, row(m))
		}
	}
	return out
}

func (r row) obj(k string) row {
	m, _ := r[k].(map[string]any)
	return row(m)
}

// rowsOf decodes the list under field.
func rowsOf(data json.RawMessage, field string) ([]row, error) {
	var top map[string]any
	if err := decode(data, &top); err != nil {
		return nil, err
	}
	return row(top).list(field), nil
}

func objOf(data json.RawMessage, field string) (row, error) {
	var top map[string]any
	if err := decode(data, &top); err != nil {
		return nil, err
	}
	m, ok := top[field].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("the answer has no %s", field)
	}
	return row(m), nil
}

// Time formats of the REST routes.

// tsSpace is "2026-12-01 09:20:00" (the timestamp of a metrics bucket).
func tsSpace(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02 15:04:05") }

// tsZ is "2026-12-01T09:29:30Z".
func tsZ(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02T15:04:05Z") }

// tsMsZ is "2026-12-01T09:41:12.345Z" (iso_ms of the security events).
func tsMsZ(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z") }

// tsMsNaive is "2026-12-01T09:41:12.345" (the deliveries).
func tsMsNaive(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000") }

// tsNaive is "2026-11-01T00:00:00" (since and until of the usage).
func tsNaive(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02T15:04:05") }

// isoPy is Python's datetime.isoformat() of a UTC time: microseconds only when not zero, "+00:00" offset.
func isoPy(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// round2 is Python's round(x, 2), what the REST routes did: the exact value of x rounded to 2 decimals, an exact
// tie to the even digit (3.125 is 3.12). math.Round(x*100)/100 is not that: it sends a tie away from zero, and x*100
// is rounded once more (0.015*100 is 1.5 though the float 0.015 is under it, so it gave 0.02 where REST gave 0.01).
// FormatFloat rounds the exact decimal value of x half to even, and ParseFloat takes the nearest float, as Python.
func round2(x float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 2, 64), 64)
	return r
}

// nilIfEmpty is the null REST gave where GraphQL has "".
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
