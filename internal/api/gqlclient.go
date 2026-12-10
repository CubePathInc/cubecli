package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/CubePathInc/cubecli/internal/version"
)

// This file is the GraphQL transport of the CLI for the public endpoint
// (POST <base>/graphql). It is general on purpose: the log explorer uses it first and
// the commands that move from REST to GraphQL use it next.
//
//	data, err := client.Query(ctx, `query($z: ID!) { ... }`, map[string]any{"z": uuid})
//	var out struct{ ... }
//	err := client.QueryInto(ctx, query, vars, &out)
//
// What it does for every operation:
//   - same base URL, bearer token (and OAuth refresh on 401) and profile as the REST calls;
//   - User-Agent CubeCLI/<version> and X-CubePath-Client: cubecli/<version>;
//   - the context cancels the request (Ctrl-C, deadlines);
//   - errors come back as *GQLError, read from errors[].extensions (code, reason and the
//     parameters of the reason), never from the message text. An HTTP failure with no
//     GraphQL body comes back as *APIError, as with REST.

// ClientHeader is the header that tells the API which client sent the operation.
const ClientHeader = "X-CubePath-Client"

// ClientID is the value of ClientHeader for this build: cubecli/<version>.
func ClientID() string { return "cubecli/" + version.Release() }

// GQLError is the first error of a GraphQL answer, with the extensions the server
// documents (docs/port/PUBLIC-EDGE.md of cubepath-graphql). Branch on Code and Reason.
type GQLError struct {
	Code    string // BAD_USER_INPUT, FORBIDDEN, NOT_FOUND, RATE_LIMITED, METRICS_UNAVAILABLE, QUERY_TOO_COMPLEX...
	Reason  string // range, window, syntax, filter, visitor_permission, budget, org_busy, tail_expired...
	Message string // English, for people; do not parse it

	// Parameters of the reason. Pointers and nil slices mean "not sent".
	Position         *int     // syntax and filter: character offset in q, from 0
	Line, Column     int      // syntax and filter: from 1, 0 when not sent
	Field            string   // filter and visitor_permission: the field
	Suggestions      []string // filter: field names close to an unknown one
	MaxMinutes       *int     // range: the longest window that would be admitted
	SuggestedFilters []string // range: fields whose condition would make the read cheaper
	MaxRows          *int     // limit
	RetryAfterMs     int64    // RATE_LIMITED: wait this long before the same request

	// More is how many further errors the answer had.
	More int
	// HTTPStatus is the status of the HTTP answer (200 for most GraphQL errors).
	HTTPStatus int
	// Extensions are all the extensions as sent.
	Extensions map[string]json.RawMessage
}

// Error is the message of the server plus the parameters of the reason, with control
// characters escaped: the message may echo what the caller sent.
func (e *GQLError) Error() string {
	return output.SafeText(e.text(), false)
}

func (e *GQLError) text() string {
	var b strings.Builder
	b.WriteString(e.Message)
	if b.Len() == 0 {
		b.WriteString(e.Code)
	}
	switch {
	case e.Reason == "range" && e.MaxMinutes != nil:
		fmt.Fprintf(&b, " (the window must be at most %d minutes", *e.MaxMinutes)
		if len(e.SuggestedFilters) > 0 {
			fmt.Fprintf(&b, "; or filter by %s", strings.Join(e.SuggestedFilters, ", "))
		}
		b.WriteString(")")
	case e.Reason == "syntax" && e.Position != nil:
		fmt.Fprintf(&b, " (at position %d)", *e.Position)
	case e.Reason == "filter" && e.Field != "":
		fmt.Fprintf(&b, " (field %s", e.Field)
		if len(e.Suggestions) > 0 {
			fmt.Fprintf(&b, "; did you mean %s?", strings.Join(e.Suggestions, ", "))
		}
		b.WriteString(")")
	case e.Reason == "visitor_permission":
		b.WriteString(" (needs the cdn_visitors:view permission")
		if e.Field != "" {
			fmt.Fprintf(&b, "; field %s", e.Field)
		}
		b.WriteString(")")
	case e.Code == "RATE_LIMITED" && e.RetryAfterMs > 0:
		fmt.Fprintf(&b, " (retry in %d ms)", e.RetryAfterMs)
	}
	if e.More > 0 {
		fmt.Fprintf(&b, " (+%d more errors)", e.More)
	}
	return b.String()
}

// Unwrap lets errors.As find an *APIError, so the commands that print an APIError (main.go)
// keep working and Detail carries the readable text.
func (e *GQLError) Unwrap() error {
	return &APIError{StatusCode: e.statusCode(), Detail: e.Error()}
}

func (e *GQLError) statusCode() int {
	switch e.Code {
	case "NOT_FOUND":
		return http.StatusNotFound
	case "FORBIDDEN":
		return http.StatusForbidden
	case "UNAUTHENTICATED":
		return http.StatusUnauthorized
	case "RATE_LIMITED":
		return http.StatusTooManyRequests
	case "METRICS_UNAVAILABLE":
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

// IsGQLError reports whether err is a GraphQL error with this code and, when reason is not empty, this reason.
func IsGQLError(err error, code, reason string) bool {
	var g *GQLError
	if !errors.As(err, &g) {
		return false
	}
	return g.Code == code && (reason == "" || g.Reason == reason)
}

type gqlEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message    string                     `json:"message"`
		Extensions map[string]json.RawMessage `json:"extensions"`
	} `json:"errors"`
}

// Query runs one GraphQL operation and returns its "data" object. A GraphQL error is a *GQLError.
func (c *Client) Query(ctx context.Context, query string, variables map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}
	token, err := c.Auth.Token()
	if err != nil {
		return nil, err
	}
	resp, err := c.sendGraphQL(ctx, body, token)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if fresh, rerr := c.Auth.Refresh(token); rerr == nil {
			resp.Body.Close()
			if resp, err = c.sendGraphQL(ctx, body, fresh); err != nil {
				return nil, err
			}
		} else if !errors.Is(rerr, errNotRefreshable) {
			resp.Body.Close()
			return nil, rerr
		}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var env gqlEnvelope
	parsed := json.Unmarshal(raw, &env) == nil && (len(env.Errors) > 0 || env.Data != nil)
	if parsed && len(env.Errors) > 0 {
		return nil, newGQLError(env, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		return nil, parseErrorResponse(resp)
	}
	if !parsed {
		return nil, fmt.Errorf("failed to parse GraphQL response")
	}
	return env.Data, nil
}

// QueryInto is Query and then json.Unmarshal of the data into out.
func (c *Client) QueryInto(ctx context.Context, query string, variables map[string]any, out any) error {
	data, err := c.Query(ctx, query, variables)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("failed to parse GraphQL data: %w", err)
	}
	return nil
}

func (c *Client) sendGraphQL(ctx context.Context, body []byte, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", version.UserAgent())
	req.Header.Set(ClientHeader, ClientID())
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("connection error: %w", err)
	}
	return resp, nil
}

func newGQLError(env gqlEnvelope, status int) *GQLError {
	first := env.Errors[0]
	g := &GQLError{Message: first.Message, More: len(env.Errors) - 1, HTTPStatus: status, Extensions: first.Extensions}
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(first.Extensions[k], &s)
		return s
	}
	num := func(k string) *int {
		raw, ok := first.Extensions[k]
		if !ok {
			return nil
		}
		var f float64
		if json.Unmarshal(raw, &f) != nil {
			return nil
		}
		n := int(f)
		return &n
	}
	list := func(k string) []string {
		var l []string
		_ = json.Unmarshal(first.Extensions[k], &l)
		return l
	}
	g.Code, g.Reason, g.Field = str("code"), str("reason"), str("field")
	g.Position = num("position")
	if n := num("line"); n != nil {
		g.Line = *n
	}
	if n := num("column"); n != nil {
		g.Column = *n
	}
	g.MaxMinutes, g.MaxRows = num("maxMinutes"), num("maxRows")
	g.Suggestions, g.SuggestedFilters = list("suggestions"), list("suggestedFilters")
	if raw, ok := first.Extensions["retryAfterMs"]; ok {
		var f float64
		if json.Unmarshal(raw, &f) == nil {
			g.RetryAfterMs = int64(f)
		}
	}
	return g
}
