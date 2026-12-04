package cdn

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func addWAFCmd(parent *cobra.Command) {
	wafCmd := &cobra.Command{
		Use:   "waf",
		Short: "Manage CDN WAF rules",
	}

	wafListCmd := &cobra.Command{
		Use:   "list <zone_uuid>",
		Short: "List WAF rules for a zone",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			zoneUUID := args[0]

			s := output.NewSpinner("Fetching WAF rules...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/cdn/zones/%s/waf-rules", zoneUUID))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var rules []struct {
				UUID     string `json:"uuid"`
				Name     string `json:"name"`
				Type     string `json:"rule_type"`
				Priority int    `json:"priority"`
				Enabled  bool   `json:"enabled"`
			}
			if err := json.Unmarshal(resp, &rules); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("WAF Rules", []string{"UUID", "Name", "Type", "Priority", "Enabled"})
			for _, r := range rules {
				t.AddRow(
					r.UUID,
					r.Name,
					r.Type,
					strconv.Itoa(r.Priority),
					strconv.FormatBool(r.Enabled),
				)
			}
			t.Render()
			return nil
		},
	}

	wafShowCmd := &cobra.Command{
		Use:   "show <zone_uuid> <rule_uuid>",
		Short: "Show WAF rule details",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			zoneUUID := args[0]
			ruleUUID := args[1]

			s := output.NewSpinner("Fetching WAF rule details...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var rule struct {
				UUID            string                 `json:"uuid"`
				Name            string                 `json:"name"`
				Type            string                 `json:"rule_type"`
				Priority        int                    `json:"priority"`
				Enabled         bool                   `json:"enabled"`
				ActionConfig    map[string]interface{} `json:"action_config"`
				MatchConditions map[string]interface{} `json:"match_conditions"`
			}
			if err := json.Unmarshal(resp, &rule); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("WAF Rule Details", []string{"Field", "Value"})
			t.AddRow("UUID", rule.UUID)
			t.AddRow("Name", rule.Name)
			t.AddRow("Type", rule.Type)
			t.AddRow("Priority", strconv.Itoa(rule.Priority))
			t.AddRow("Enabled", strconv.FormatBool(rule.Enabled))

			if rule.ActionConfig != nil {
				actionJSON, _ := json.MarshalIndent(rule.ActionConfig, "", "  ")
				t.AddRow("Action Config", string(actionJSON))
			}
			if rule.MatchConditions != nil {
				matchJSON, _ := json.MarshalIndent(rule.MatchConditions, "", "  ")
				t.AddRow("Match Conditions", string(matchJSON))
			}
			t.Render()
			return nil
		},
	}

	wafCreateCmd := &cobra.Command{
		Use:   "create <zone_uuid>",
		Short: "Create a new WAF rule",
		Long: `Create a WAF rule. Types: firewall_ip, firewall_country, firewall_asn, firewall_ua,
rate_limit, js_challenge, limit_download_speed, limit_connections,
limit_bandwidth and bypass.

Firewall rules take an action in --action: "block" (default), "challenge" (the
JavaScript challenge) or "allow" (let the match through; not for firewall_ua):
  --action '{"block_ips": ["198.51.100.0/24"], "action": "challenge"}'
A challenge answers HTTP 503 to clients that cannot run JavaScript (APIs, apps,
webhooks): except them with a bypass rule.

In a firewall_ip or firewall_country rule, allow_ips and allow_countries mean only
these: when the list is not empty, a client that is not on it gets a 403, and
block_ips and block_countries win over the allow lists. In allow_countries, XX is a
client of no known country (blocked unless XX is listed). An IPv6 client is not on a
list of IPv4 addresses.

Match conditions (--match) narrow any rule. They include path_pattern, ip_range,
and ja4, a list of up to 100 JA4 TLS fingerprints (lowercase). One fingerprint is
shared by every client built on the same TLS library, often millions of browsers:
use it to target a tool, never alone to block "a user":
  --match '{"ja4": ["t13d1516h2_8daaf6152771_02713d6af862"]}'

rate_limit takes requests, period (1, 10, 60, 300, 600 or 3600 s), by (ip,
ip_path, net, asn, country, ja4, header, cookie or query; header, cookie and query
also need by_name), count_status (only count these status codes, for example
[401, 403]), action (block or challenge) and mitigation_timeout (0, or 60 to
86400 s of block after the limit is hit; 0 with challenge):
  --action '{"requests": 20, "period": 60, "by": "ja4", "count_status": [401, 403], "action": "block", "mitigation_timeout": 600}'

js_challenge also takes optional difficulty (12 to 22) and ttl (300 to 86400 s).

A bypass rule lets the requests it matches skip protections. Its action lists
what to skip, any of under_attack, managed_waf, rate_limit, bot_protection and
reputation:
  --action '{"skip": ["under_attack"]}'
It needs --match with conditions that narrow the traffic: not empty, not only a
host and not the path /*. A zone holds up to 20 enabled bypass rules. Firewall
rules (IP, country, ASN, user agent) still apply to bypassed requests.`,
		Example: `  cubecli cdn waf create <zone_uuid> --name eu-only --type firewall_country --action '{"allow_countries":["ES","FR","XX"]}'
  cubecli cdn waf create <zone_uuid> --name "API under attack" --type bypass \
    --action '{"skip": ["under_attack"]}' --match '{"path_pattern": "/api/*"}'
  cubecli cdn waf create <zone_uuid> --name "Webhooks" --type bypass \
    --action '{"skip": ["bot_protection", "reputation"]}' --match '{"path_pattern": "/hooks/*"}'
  cubecli cdn waf create <zone_uuid> --name "Office" --type bypass \
    --action '{"skip": ["under_attack", "managed_waf", "rate_limit", "bot_protection", "reputation"]}' --match '{"ip_range": ["203.0.113.0/24"]}'
  cubecli cdn waf create <zone_uuid> --name "Challenge a network" --type firewall_asn \
    --action '{"block_asns": [64500], "action": "challenge"}'
  cubecli cdn waf create <zone_uuid> --name "Login limit" --type rate_limit \
    --action '{"requests": 10, "period": 60, "by": "ip", "count_status": [401], "action": "challenge"}' --match '{"path_pattern": "/login"}'`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			zoneUUID := args[0]

			name, _ := cmd.Flags().GetString("name")
			ruleType, _ := cmd.Flags().GetString("type")
			priority, _ := cmd.Flags().GetInt("priority")
			actionStr, _ := cmd.Flags().GetString("action")
			matchStr, _ := cmd.Flags().GetString("match")
			disabled, _ := cmd.Flags().GetBool("disabled")

			var actionConfig map[string]interface{}
			if err := json.Unmarshal([]byte(actionStr), &actionConfig); err != nil {
				return fmt.Errorf("invalid JSON for --action: %w", err)
			}

			body := map[string]interface{}{
				"name":          name,
				"rule_type":     ruleType,
				"priority":      priority,
				"action_config": actionConfig,
				"enabled":       !disabled,
			}

			if matchStr != "" {
				var matchConditions map[string]interface{}
				if err := json.Unmarshal([]byte(matchStr), &matchConditions); err != nil {
					return fmt.Errorf("invalid JSON for --match: %w", err)
				}
				body["match_conditions"] = matchConditions
			}

			s := output.NewSpinner("Creating WAF rule...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/cdn/zones/%s/waf-rules", zoneUUID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var rule struct {
				UUID string `json:"uuid"`
				Name string `json:"name"`
				Type string `json:"rule_type"`
			}
			if err := json.Unmarshal(resp, &rule); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("WAF Rule Created", []string{"Field", "Value"})
			t.AddRow("UUID", rule.UUID)
			t.AddRow("Name", rule.Name)
			t.AddRow("Type", rule.Type)
			t.Render()

			output.PrintSuccess("WAF rule created successfully")
			return nil
		},
	}

	wafUpdateCmd := &cobra.Command{
		Use:   "update <zone_uuid> <rule_uuid>",
		Short: "Update a WAF rule",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			zoneUUID := args[0]
			ruleUUID := args[1]

			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				name, _ := cmd.Flags().GetString("name")
				body["name"] = name
			}
			if cmd.Flags().Changed("priority") {
				priority, _ := cmd.Flags().GetInt("priority")
				body["priority"] = priority
			}
			if cmd.Flags().Changed("action") {
				actionStr, _ := cmd.Flags().GetString("action")
				var actionConfig map[string]interface{}
				if err := json.Unmarshal([]byte(actionStr), &actionConfig); err != nil {
					return fmt.Errorf("invalid JSON for --action: %w", err)
				}
				body["action_config"] = actionConfig
			}
			if cmd.Flags().Changed("match") {
				matchStr, _ := cmd.Flags().GetString("match")
				var matchConditions map[string]interface{}
				if err := json.Unmarshal([]byte(matchStr), &matchConditions); err != nil {
					return fmt.Errorf("invalid JSON for --match: %w", err)
				}
				body["match_conditions"] = matchConditions
			}

			if len(body) == 0 {
				return fmt.Errorf("at least one flag must be specified")
			}

			s := output.NewSpinner("Updating WAF rule...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			output.PrintSuccess("WAF rule updated successfully")
			return nil
		},
	}

	wafDeleteCmd := &cobra.Command{
		Use:   "delete <zone_uuid> <rule_uuid>",
		Short: "Delete a WAF rule",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			zoneUUID := args[0]
			ruleUUID := args[1]

			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Are you sure you want to delete WAF rule %s?", ruleUUID)) {
				output.PrintWarning("Aborted")
				return nil
			}

			s := output.NewSpinner("Deleting WAF rule...")
			s.Start()
			resp, err := client.Delete(fmt.Sprintf("/cdn/zones/%s/waf-rules/%s", zoneUUID, ruleUUID))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			output.PrintSuccess("WAF rule deleted successfully")
			return nil
		},
	}

	// WAF create flags
	wafCreateCmd.Flags().StringP("name", "n", "", "Name of the WAF rule")
	wafCreateCmd.Flags().StringP("type", "t", "", "WAF rule type (firewall_ip, firewall_country, firewall_asn, firewall_ua, rate_limit, js_challenge, limit_download_speed, limit_connections, limit_bandwidth, bypass)")
	wafCreateCmd.Flags().IntP("priority", "p", 100, "Rule priority")
	wafCreateCmd.Flags().StringP("action", "a", "", "Action configuration (JSON string); allow_ips and allow_countries mean only these")
	wafCreateCmd.Flags().StringP("match", "m", "", "Match conditions (JSON string)")
	wafCreateCmd.Flags().Bool("disabled", false, "Create rule in disabled state")
	wafCreateCmd.MarkFlagRequired("name")
	wafCreateCmd.MarkFlagRequired("type")
	wafCreateCmd.MarkFlagRequired("action")

	// WAF update flags
	wafUpdateCmd.Flags().StringP("name", "n", "", "New name for the WAF rule")
	wafUpdateCmd.Flags().IntP("priority", "p", 0, "New priority")
	wafUpdateCmd.Flags().StringP("action", "a", "", "New action configuration (JSON string)")
	wafUpdateCmd.Flags().StringP("match", "m", "", "New match conditions (JSON string)")

	// WAF delete flags
	wafDeleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	wafCmd.AddCommand(wafListCmd, wafShowCmd, wafCreateCmd, wafUpdateCmd, wafDeleteCmd)
	parent.AddCommand(wafCmd)
}
