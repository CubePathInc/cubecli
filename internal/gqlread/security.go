package gqlread

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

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
      requestId pop ja4 wouldRule wouldReason botScore
    }
    nextCursor { timestampMs requestId }
    visitorDataVisible
  }
}`
	querySecurityTop = `query CdnSecurityAnalytics($zoneUuid: ID!, $minutes: Int!, $by: CdnSecurityTopBy!, $limit: Int!) {
  cdnSecurityTop(zoneUuid: $zoneUuid, minutes: $minutes, by: $by, limit: $limit) {
    key label events blocked challenged monitored rateLimited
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

// --- rules of the zone: what the edge names a rule by, and what the customer calls it ---

// Rule is the part of a zone rule the events need.
type Rule struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
	Type string `json:"rule_type"`
}

// Rules resolves the `rule` of an event against the rules the zone has now. The REST route did it in the API; the
// public GraphQL returns the name the edge wrote, so the client does it, with the same rules.
type Rules struct {
	byFull  map[string]Rule
	byShort map[string][]Rule
	list    []Rule
}

// NewRules indexes the rules of a zone (GET /cdn/zones/{zone}/rules).
func NewRules(rules []Rule) *Rules {
	r := &Rules{byFull: map[string]Rule{}, byShort: map[string][]Rule{}, list: rules}
	for _, rule := range rules {
		clean := strings.ToLower(strings.ReplaceAll(rule.UUID, "-", ""))
		r.byFull[clean] = rule
		if len(clean) >= 8 {
			r.byShort[clean[:8]] = append(r.byShort[clean[:8]], rule)
		}
	}
	return r
}

// LoadRules reads the rules of a zone. It is the one REST read of these commands: the rules are configuration,
// not analytics.
func LoadRules(c *api.Client, zone string) (*Rules, error) {
	raw, err := c.Get(fmt.Sprintf("/cdn/zones/%s/rules", zone))
	if err != nil {
		return nil, err
	}
	var rules []Rule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return NewRules(rules), nil
}

// Has reports whether the zone has a rule with this uuid.
func (r *Rules) Has(uuid string) bool {
	if r == nil {
		return false
	}
	for _, rule := range r.list {
		if rule.UUID == uuid {
			return true
		}
	}
	return false
}

// MatcherNames are the four names the edge can give a rule: the short and the long base, each with and without _blk.
func MatcherNames(ruleUUID string) []string {
	clean := strings.ToLower(strings.ReplaceAll(ruleUUID, "-", ""))
	short, long := "r"+clean[:min(8, len(clean))], "r"+clean
	return []string{short, long, short + "_blk", long + "_blk"}
}

// What the edge names its own protections, with the name the customer reads.
var managedRules = map[string]string{
	"attack_live": "Under attack",
	"bf_tool":     "Bot protection: known scripting tool",
	"bf_chr":      "Bot protection: browser without client hints",
	"bf_chr_any":  "Bot protection: browser without Accept",
	"bf_nav":      "Bot protection: browser without Accept-Language",
	"bf_fake":     "Bot protection: fake search crawler",
	"ai_ua":       "AI crawlers",
	"rep_fh1":     "FireHOL level1",
	"rep_tor":     "Tor exit nodes",
	"rep_off":     "CubePath offenders",
	"rep_host":    "Hosting networks",
	"bf_js":       "Bot protection: browser signals",
	"bf_ja4":      "Bot protection: browser fingerprint mismatch",
	"bf_nojs":     "Bot protection: no browser signals",
}

var reasonLabels = map[string]string{
	"rep_firehol":      "Listed by FireHOL level1",
	"bot_js_score":     "Browser signals scored low",
	"bot_ja4_mismatch": "Browser fingerprint does not match its User-Agent",
	"bot_no_score":     "No browser signals after several pages",
}

var (
	systemRules       = map[string]bool{"bad_path": true, "allow_methods": true, "all_requests": true, "has_ua": true}
	systemReasons     = map[string]bool{"waf": true}
	emptyRuleReasons  = map[string]bool{"empty_ua": true}
	rateLimitReasons  = map[string]bool{"rate_limit": true, "connection_limit": true, "bandwidth_limit": true}
	matcherPattern    = regexp.MustCompile(`^r([0-9a-f]{8}|[0-9a-f]{32})(_blk)?$`)
	requestIDPattern  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	securityActions   = map[string]bool{"blocked": true, "challenged": true, "rate_limited": true, "monitored": true}
	securityTopByEnum = map[string]string{"reason": "REASON", "rule": "RULE", "ip": "IP", "asn": "ASN", "country": "COUNTRY",
		"path": "PATH", "user_agent": "USER_AGENT", "pop": "POP", "ja4": "JA4"}
)

// ruleInfo is {rule_kind, rule_uuid, rule_name, rule_type} of one event.
type ruleInfo struct {
	kind                string
	uuid, name, ruleTyp any
}

func (r *Rules) resolve(rule, reason string) ruleInfo {
	if r == nil {
		r = NewRules(nil)
	}
	none := ruleInfo{kind: "unknown"}
	if name, ok := managedRules[rule]; ok {
		return ruleInfo{kind: "system", name: name}
	}
	if systemReasons[reason] || systemRules[rule] || (rule == "" && emptyRuleReasons[reason]) {
		return ruleInfo{kind: "system"}
	}
	m := matcherPattern.FindStringSubmatch(rule)
	if m == nil {
		return none
	}
	var found *Rule
	if key := m[1]; len(key) == 32 {
		if rule, ok := r.byFull[key]; ok {
			found = &rule
		}
	} else if candidates := r.byShort[key]; len(candidates) == 1 {
		// Two rules that share the prefix are told apart by the long name; the short one is not a guess.
		found = &candidates[0]
	}
	if found == nil {
		return none
	}
	return ruleInfo{kind: "customer", uuid: found.UUID, name: found.Name, ruleTyp: found.Type}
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

// normalizeClientIP is the address as the log writes it (an IPv4 mapped in IPv6 is the IPv4).
func normalizeClientIP(v string) (string, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		return "", badInput("invalid client IP %q", v)
	}
	return addr.Unmap().String(), nil
}

// EventsVars builds the variables of one page of events and checks what the REST route checked.
func EventsVars(p EventsParams, rules *Rules) (map[string]any, error) {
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
		if !rules.Has(p.RuleUUID) {
			return nil, &api.APIError{StatusCode: 404, Detail: "Rule not found"}
		}
		filter["ruleNames"] = MatcherNames(p.RuleUUID)
	}
	if p.Country != "" {
		if len(p.Country) != 2 {
			return nil, badInput("country must be a two letter code")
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

// Events reads one page of GET .../security-events.
func Events(ctx context.Context, c *api.Client, p EventsParams, rules *Rules) (json.RawMessage, error) {
	vars, err := EventsVars(p, rules)
	if err != nil {
		return nil, err
	}
	data, err := c.Query(ctx, queryEvents, vars)
	if err != nil {
		return nil, err
	}
	return ShapeEvents(data, rules)
}

func ShapeEvents(data json.RawMessage, rules *Rules) (json.RawMessage, error) {
	page, err := objOf(data, "cdnSecurityEvents")
	if err != nil {
		return nil, err
	}
	events := make([]obj, 0)
	for _, e := range page.list("events") {
		reason, rule := e.str("blockReason"), e.str("rule")
		action := actionForReason(reason, e.str("wouldReason"))
		if action == "monitored" {
			// A monitored row is told by what the rule would have done, not by what happened (nothing).
			reason, rule = e.str("wouldReason"), e.str("wouldRule")
		}
		info := rules.resolve(rule, reason)
		var ja4 any
		if s, ok := e.nullable("ja4").(string); ok && s != "" {
			ja4 = s
		}
		events = append(events, obj{
			{"timestamp", tsMsZ(e.i64("timestampMs"))}, {"action", action}, {"reason", reason},
			{"rule_kind", info.kind}, {"rule_uuid", info.uuid}, {"rule_name", info.name}, {"rule_type", info.ruleTyp},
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

// SecurityTop reads GET .../security-analytics. rules is only needed for by=rule and may be nil otherwise.
func SecurityTop(ctx context.Context, c *api.Client, zone string, minutes int, by string, limit int, rules *Rules) (json.RawMessage, error) {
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
	return ShapeSecurityTop(data, zone, minutes, by, rules)
}

// ShapeSecurityTop gives the rows their readable label: the name of the rule for by=rule, the text of the
// reasons that have one. visitor_data_visible is not in the answer (the field is FORBIDDEN without the permission
// for the visitor dimensions and masks nothing for the others).
func ShapeSecurityTop(data json.RawMessage, zone string, minutes int, by string, rules *Rules) (json.RawMessage, error) {
	rows, err := rowsOf(data, "cdnSecurityTop")
	if err != nil {
		return nil, err
	}
	out := make([]obj, 0, len(rows))
	for _, r := range rows {
		label := r.str("label")
		switch by {
		case "rule":
			if rules != nil {
				if name, ok := rules.resolve(r.str("key"), "").name.(string); ok && name != "" {
					label = name
				}
			}
		case "reason":
			if l, ok := reasonLabels[r.str("key")]; ok {
				label = l
			}
		}
		out = append(out, obj{{"key", r.str("key")}, {"label", label}, {"events", r.num("events")}, {"blocked", r.num("blocked")},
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
