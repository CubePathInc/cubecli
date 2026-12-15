package gqlread

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"

	"github.com/CubePathInc/cubecli/internal/api"
)

// Security events, the ranking of the security log and the managed WAF of `cubecli cdn events`, `cdn security-top`
// and `cdn metrics waf|waf-events`.

// EventsRetentionDays is how long the security log is kept; the REST routes returned it as retention_days.
const EventsRetentionDays = 30

const (
	queryEvents = `query CdnSecurityEvents($zoneUuid: ID!, $minutes: Int!, $limit: Int!, $after: CdnEventCursorInput, $filter: CdnSecurityEventsFilter) {
  cdnSecurityEvents(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit, after: $after, filter: $filter) {
    events {
      timestampMs clientIp country asn asnOrg host method path status userAgent blockReason rule
      requestId pop ja4 wouldRule wouldReason botScore resolvedRule { kind uuid name type }
    }
    nextCursor { timestampMs requestId }
    visitorDataVisible
  }
}`
	querySecurityTop = `query CdnSecurityAnalytics($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int!) {
  cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit) {
    key label displayLabel events blocked challenged monitored rateLimited
  }
}`
	queryWaf = `query CdnMetricsWaf($zoneUuid: ID!, $minutes: Int!) {
  summary: cdnWafSummary(zoneUuid: $zoneUuid, minutes: $minutes) {
    evaluated flagged wouldBlock blocked skipped ruleset notes
  }
  rules: cdnWafRules(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { ruleId category description hits }
  paths: cdnWafPaths(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { path hits }
  countries: cdnWafCountries(zoneUuid: $zoneUuid, minutes: $minutes, limit: 20) { country hits }
}`
	queryWafEvents = `query CdnMetricsWafEvents($zoneUuid: ID!, $minutes: Int!, $limit: Int!, $minScore: Int!, $ruleId: String) {
  cdnWafEvents(zoneUuid: $zoneUuid, minutes: $minutes, limit: $limit, minScore: $minScore, ruleId: $ruleId) {
    timestampMs host method path status country asn clientIp score wouldBlock ruleIds ruleset requestId pop
  }
}`
)

// --- the rule of an event ---

// The service names the rule of each event (resolvedRule) and gives each row of the ranking its readable label
// (displayLabel), resolved against every rule the zone has now and the protections of the platform, as the REST routes
// did. The client derives only the action and the reason, as the REST route did with action_for_reason.

var (
	rateLimitReasons = map[string]bool{"rate_limit": true, "connection_limit": true, "bandwidth_limit": true}
	requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	// idPattern is what a zone or rule uuid can be written as; anything else is no zone or rule, and must not become
	// another path.
	idPattern         = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	securityActions   = map[string]bool{"blocked": true, "challenged": true, "rate_limited": true, "monitored": true}
	securityTopByEnum = map[string]string{"reason": "REASON", "rule": "RULE", "ip": "IP", "asn": "ASN", "country": "COUNTRY",
		"path": "PATH", "user_agent": "USER_AGENT", "pop": "POP", "ja4": "JA4"}
)

// MatcherNames are the four names the edge can give a rule: the short and the long base, each with and without _blk.
// They are the ruleNames filter of `cdn events --rule`, as matcher_names of the REST route built them.
func MatcherNames(ruleUUID string) []string {
	clean := strings.ToLower(strings.ReplaceAll(ruleUUID, "-", ""))
	short, long := "r"+clean[:min(8, len(clean))], "r"+clean
	return []string{short, long, short + "_blk", long + "_blk"}
}

// noRuleUUID is a uuid no rule has (rules get random ones, never the nil uuid).
const noRuleUUID = "00000000-0000-0000-0000-000000000000"

// CheckRule fails with the 404s of the REST route when the zone has no rule with this uuid: "CDN zone not found" when
// there is no such zone, "Rule not found" (in the language of the account) when the zone has no such rule. The REST
// route looked the uuid up among all the rules of the zone before it filtered by the matcher names; GraphQL takes the
// names and looks nothing up, so the command reads that one rule with GET /cdn/zones/{zone}/rules/{uuid}. That route
// checks the zone first, as the REST route did, and answers for a rule of any type (the WAF ones too) and 404 for one
// of another zone or deleted.
func CheckRule(c *api.Client, zone, ruleUUID string) error {
	if !idPattern.MatchString(zone) {
		// No zone has such an id. The text of the REST route, which never translated it.
		return &api.APIError{StatusCode: 404, Detail: "CDN zone not found"}
	}
	asked := ruleUUID
	if !idPattern.MatchString(ruleUUID) {
		// No rule has such an id either. Asked as one no rule has, the route still answers the 404 of the zone first.
		asked = noRuleUUID
	}
	raw, err := c.Get(fmt.Sprintf("/cdn/zones/%s/rules/%s", zone, asked))
	if err != nil {
		return err
	}
	var rule struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal(raw, &rule); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	if rule.UUID != ruleUUID {
		// The REST route compared the uuid as written; another spelling the database matches is not the rule.
		return &api.APIError{StatusCode: 404, Detail: "Rule not found"}
	}
	return nil
}

// actionForReason is `challenged`, `rate_limited`, `blocked` or `monitored` from the block reason of the log.
func actionForReason(reason, wouldReason string) string {
	switch {
	case reason == "" && wouldReason != "":
		return "monitored"
	case reason == "js_challenge":
		return "challenged"
	case rateLimitReasons[reason]:
		return "rate_limited"
	}
	return "blocked"
}

// --- events ---

// EventsParams are the flags of `cdn events` for one page.
type EventsParams struct {
	Zone       string
	Minutes    int
	Limit      int
	Cursor     string // the next_cursor of a previous page
	Action     string
	Reason     string
	RuleUUID   string
	Country    string
	ASN        int
	ClientIP   string
	PathPrefix string
	Status     int
	RequestID  string
}

func badInput(format string, args ...any) error {
	return &api.APIError{StatusCode: 400, Detail: fmt.Sprintf(format, args...)}
}

// EncodeCursor and DecodeCursor are the opaque cursor of the REST route: base64url of {"t": ms, "i": request id}.
func EncodeCursor(timestampMs int64, requestID string) string {
	raw, _ := json.Marshal(struct {
		T int64  `json:"t"`
		I string `json:"i"`
	}{timestampMs, requestID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func DecodeCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(cursor, "="))
	if err != nil {
		return 0, "", badInput("invalid cursor")
	}
	var c struct {
		T *int64  `json:"t"`
		I *string `json:"i"`
	}
	if json.Unmarshal(raw, &c) != nil || c.T == nil || c.I == nil || *c.T < 0 || !requestIDPattern.MatchString(*c.I) {
		return 0, "", badInput("invalid cursor")
	}
	return *c.T, *c.I, nil
}

// twoLetters is the country check of the REST route: len(country) == 2 and country.isalpha() (two characters, letters).
func twoLetters(v string) bool {
	n := 0
	for _, r := range v {
		if !unicode.IsLetter(r) {
			return false
		}
		n++
	}
	return n == 2
}

// normalizeClientIP is the address as the log writes it (an IPv4 mapped in IPv6 is the IPv4).
func normalizeClientIP(v string) (string, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		return "", badInput("invalid client IP %q", v)
	}
	return addr.Unmap().String(), nil
}

// EventsVars builds the variables of one page of events and checks what the REST route checked. The order is the
// route's for what is checked here (action, client IP, rule, country, cursor); the zone and the visitor permission,
// which the route checked first, are checked by the server after all of these (docs/graphql-reads.md). ruleExists
// checks that the rule of --rule is a rule of the zone (CheckRule); nil leaves that check out (the pages after the
// first one).
func EventsVars(p EventsParams, ruleExists func(ruleUUID string) error) (map[string]any, error) {
	if !securityActions[p.Action] && p.Action != "" {
		return nil, badInput("action must be blocked, rate_limited, challenged or monitored")
	}
	filter := map[string]any{}
	if p.ClientIP != "" {
		ip, err := normalizeClientIP(p.ClientIP)
		if err != nil {
			return nil, err
		}
		filter["clientIp"] = ip
	}
	switch {
	case p.Action != "":
		filter["actions"] = []string{p.Action}
	case p.Reason == "js_challenge":
		// Challenges are listed only when asked for, but this reason is theirs.
		filter["actions"] = []string{"blocked", "rate_limited", "challenged"}
	}
	if p.Reason != "" {
		filter["reason"] = p.Reason
	}
	if p.RuleUUID != "" {
		if ruleExists != nil {
			if err := ruleExists(p.RuleUUID); err != nil {
				return nil, err
			}
		}
		filter["ruleNames"] = MatcherNames(p.RuleUUID)
	}
	if p.Country != "" {
		if !twoLetters(p.Country) {
			return nil, badInput("country must be a two-letter country code")
		}
		filter["country"] = strings.ToUpper(p.Country)
	}
	if p.ASN != 0 {
		filter["asn"] = p.ASN
	}
	if p.PathPrefix != "" {
		filter["pathPrefix"] = p.PathPrefix
	}
	if p.Status != 0 {
		filter["status"] = p.Status
	}
	if p.RequestID != "" {
		filter["requestId"] = p.RequestID
	}
	vars := map[string]any{"zoneUuid": p.Zone, "minutes": p.Minutes, "limit": p.Limit}
	if len(filter) > 0 {
		vars["filter"] = filter
	}
	if p.Cursor != "" {
		ts, id, err := DecodeCursor(p.Cursor)
		if err != nil {
			return nil, err
		}
		vars["after"] = map[string]any{"timestampMs": ts, "requestId": id}
	}
	return vars, nil
}

// Events reads one page of GET .../security-events. ruleExists is the one of EventsVars.
func Events(ctx context.Context, c *api.Client, p EventsParams, ruleExists func(ruleUUID string) error) (json.RawMessage, error) {
	vars, err := EventsVars(p, ruleExists)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryEvents, vars)
	if err != nil {
		return nil, err
	}
	return ShapeEvents(data)
}

// ShapeEvents is the REST page. rule_kind, rule_uuid, rule_name and rule_type are resolvedRule of the event, which the
// service resolves as the REST route did (the would rule of a monitored event); action and reason are derived here.
func ShapeEvents(data json.RawMessage) (json.RawMessage, error) {
	page, err := objOf(data, "cdnSecurityEvents")
	if err != nil {
		return nil, err
	}
	events := make([]obj, 0)
	for _, e := range page.list("events") {
		reason := e.str("blockReason")
		action := actionForReason(reason, e.str("wouldReason"))
		if action == "monitored" {
			// A monitored row is told by what the rule would have done, not by what happened (nothing).
			reason = e.str("wouldReason")
		}
		rule := e.obj("resolvedRule")
		var ja4 any
		if s, ok := e.nullable("ja4").(string); ok && s != "" {
			ja4 = s
		}
		events = append(events, obj{
			{"timestamp", tsMsZ(e.i64("timestampMs"))}, {"action", action}, {"reason", reason},
			{"rule_kind", rule.str("kind")}, {"rule_uuid", rule.nullable("uuid")}, {"rule_name", rule.nullable("name")}, {"rule_type", rule.nullable("type")},
			{"status", e.num("status")}, {"client_ip", e.nullable("clientIp")}, {"user_agent", e.nullable("userAgent")}, {"ja4", ja4},
			{"bot_score", e.nullable("botScore")}, {"country", e.str("country")}, {"asn", e.num("asn")}, {"asn_org", e.str("asnOrg")}, {"host", e.str("host")},
			{"method", e.str("method")}, {"path", e.str("path")}, {"request_id", e.str("requestId")}, {"pop", e.str("pop")},
		})
	}
	var next any
	if n := page.obj("nextCursor"); n != nil {
		next = EncodeCursor(n.i64("timestampMs"), n.str("requestId"))
	}
	visible, _ := page["visitorDataVisible"].(bool)
	return marshal(obj{{"events", events}, {"next_cursor", next}, {"retention_days", EventsRetentionDays}, {"visitor_data_visible", visible}})
}

// --- ranking ---

// SecurityTopBy lists the dimensions `cdn security-top --by` accepts.
func SecurityTopBy() []string {
	return []string{"reason", "rule", "ip", "asn", "country", "path", "user_agent", "pop", "ja4"}
}

// SecurityTop reads GET .../security-analytics.
func SecurityTop(ctx context.Context, c *api.Client, zone string, minutes int, by string, limit int) (json.RawMessage, error) {
	enum, ok := securityTopByEnum[by]
	if !ok {
		return nil, badInput("invalid by %q", by)
	}
	vars := zoneVars(zone, minutes)
	vars["by"], vars["limit"] = enum, limit
	data, err := c.Query(ctx, querySecurityTop, vars)
	if err != nil {
		return nil, err
	}
	return ShapeSecurityTop(data, zone, minutes, by)
}

// ShapeSecurityTop is the REST body. Its label is displayLabel, the readable label the service gives a row as the REST
// route did: for by=rule the name of the rule (the key when it has none), for by=reason the text of the reasons that
// have one, label for the rest. visitor_data_visible is not in the answer (the field is FORBIDDEN without the permission
// for the visitor dimensions and masks nothing for the others).
func ShapeSecurityTop(data json.RawMessage, zone string, minutes int, by string) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnSecurityTop")
	if err != nil {
		return nil, err
	}
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		out = append(out, obj{{"key", r.str("key")}, {"label", r.str("displayLabel")}, {"events", r.num("events")}, {"blocked", r.num("blocked")},
			{"challenged", r.num("challenged")}, {"monitored", r.num("monitored")}, {"rate_limited", r.num("rateLimited")}})
	}
	return marshal(obj{{"zone_uuid", zone}, {"period_minutes", minutes}, {"by", by}, {"retention_days", EventsRetentionDays}, {"data", out}})
}

// --- managed WAF ---

// Waf reads GET .../metrics/waf (one document with the four fields).
func Waf(ctx context.Context, c *api.Client, zone string, minutes int) (json.RawMessage, error) {
	data, err := c.Query(ctx, queryWaf, zoneVars(zone, minutes))
	if err != nil {
		return nil, err
	}
	return ShapeWaf(data, minutes)
}

func ShapeWaf(data json.RawMessage, minutes int) (json.RawMessage, error) {
	var top map[string]any
	if err := decode(data, &top); err != nil {
		return nil, err
	}
	t := row(top)
	s := t.obj("summary")
	rules := make([]obj, 0)
	for _, r := range t.list("rules") {
		rules = append(rules, obj{{"rule_id", r.str("ruleId")}, {"category", r.nullable("category")}, {"description", r.nullable("description")}, {"hits", r.num("hits")}})
	}
	paths := make([]obj, 0)
	for _, r := range t.list("paths") {
		paths = append(paths, obj{{"path", r.str("path")}, {"hits", r.num("hits")}})
	}
	countries := make([]obj, 0)
	for _, r := range t.list("countries") {
		countries = append(countries, obj{{"country", r.str("country")}, {"hits", r.num("hits")}})
	}
	notes, _ := s["notes"].([]any)
	if notes == nil {
		notes = []any{}
	}
	return marshal(obj{{"ruleset", nilIfEmpty(s.str("ruleset"))}, {"period_minutes", minutes}, {"evaluated", s.num("evaluated")},
		{"flagged", s.num("flagged")}, {"would_block", s.num("wouldBlock")}, {"blocked", s.num("blocked")}, {"skipped", s.num("skipped")},
		{"top_rules", rules}, {"top_paths", paths}, {"top_countries", countries}, {"notes", notes}})
}

// WafEvents reads GET .../metrics/waf/events.
func WafEvents(ctx context.Context, c *api.Client, zone string, minutes, limit, minScore int, ruleID string) (json.RawMessage, error) {
	vars := WafEventsVars(zone, minutes, limit, minScore, ruleID)
	data, err := c.Query(ctx, queryWafEvents, vars)
	if err != nil {
		return nil, err
	}
	return ShapeWafEvents(data)
}

// WafEventsVars are the variables of the WAF events read (minScore 0 is no filter, as in REST).
func WafEventsVars(zone string, minutes, limit, minScore int, ruleID string) map[string]any {
	vars := zoneLimitVars(zone, minutes, limit)
	vars["minScore"] = minScore
	if ruleID != "" {
		vars["ruleId"] = ruleID
	}
	return vars
}

// ShapeWafEvents is the REST body. visitor_data_visible is not in it: without cdn_visitors:view clientIp is null.
func ShapeWafEvents(data json.RawMessage) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnWafEvents")
	if err != nil {
		return nil, err
	}
	events := make([]obj, 0, len(rows))
	for _, e := range rows {
		ids, _ := e["ruleIds"].([]any)
		if ids == nil {
			ids = []any{}
		}
		events = append(events, obj{{"timestamp", tsMsZ(e.i64("timestampMs"))}, {"score", e.num("score")}, {"would_block", e["wouldBlock"]},
			{"rule_ids", ids}, {"ruleset", e.str("ruleset")}, {"host", e.str("host")}, {"method", e.str("method")}, {"path", e.str("path")},
			{"status", e.num("status")}, {"country", e.str("country")}, {"asn", e.num("asn")}, {"client_ip", e.nullable("clientIp")},
			{"request_id", e.str("requestId")}, {"pop", e.str("pop")}})
	}
	return marshal(obj{{"events", events}})
}
