package spot

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

const (
	rulesPath        = "/spot/event-rules"
	destinationsPath = "/object-storage/event-destinations"
)

// eventTypes maps the short names accepted by --events to the API event types.
var eventTypes = map[string]string{
	"notice":      "vps.spot.interruption_notice",
	"interrupted": "vps.spot.interrupted",
	"risk":        "vps.spot.interruption_risk",
	"cancelled":   "vps.spot.interruption_cancelled",
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type eventRule struct {
	UUID            string   `json:"uuid"`
	Name            string   `json:"name"`
	DestinationUUID string   `json:"destination_uuid"`
	DestinationName string   `json:"destination_name"`
	Events          []string `json:"events"`
	ProjectID       *int     `json:"project_id"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
}

// parseEvents turns --events notice,interrupted,risk,cancelled (or the full vps.spot.* names)
// into API types.
func parseEvents(values []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		t, ok := eventTypes[strings.TrimPrefix(v, "vps.spot.")]
		if !ok {
			// Full names are interruption_notice and so on.
			t, ok = eventTypes[strings.TrimPrefix(strings.TrimPrefix(v, "vps.spot."), "interruption_")]
		}
		if !ok {
			return nil, fmt.Errorf("unknown event %q: use notice, interrupted, risk or cancelled", v)
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--events needs at least one of notice, interrupted, risk, cancelled")
	}
	return out, nil
}

// shortEvent is the --events alias of an API event type.
func shortEvent(t string) string {
	for k, v := range eventTypes {
		if v == t {
			return k
		}
	}
	return t
}

func shortEvents(types []string) string {
	out := make([]string, 0, len(types))
	for _, t := range types {
		out = append(out, shortEvent(t))
	}
	return strings.Join(out, ",")
}

func rulesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rules",
		Aliases: []string{"rule"},
		Short:   "Send spot events to a signed webhook or a Slack/Discord channel",
		Long: `Rules subscribe an event destination to the spot events of your servers, for the
whole organization or one project:

  notice       interruption notice: the server will be deleted at action_at
  interrupted  the server was deleted by the interruption
  risk         the interruption risk of the server is elevated
  cancelled    the interruption did not go ahead

Destinations (a signed webhook URL or a Slack/Discord channel) are managed with
'cubecli s3 events destination ...'. Webhook deliveries are signed as the Object
Storage events: CubePath-Timestamp and CubePath-Signature headers, v1=<hex
HMAC-SHA256 of timestamp + "." + raw body>. Deliveries are at least once and not
ordered: use the interruption state and created_at of the payload.`,
	}
	cmd.AddCommand(ruleListCmd(), ruleCreateCmd(), ruleUpdateCmd(), ruleDeleteCmd())
	return cmd
}

func listRules(client *api.Client) ([]eventRule, json.RawMessage, error) {
	resp, err := client.Get(rulesPath)
	if err != nil {
		return nil, nil, err
	}
	var rules []eventRule
	if err := json.Unmarshal(resp, &rules); err != nil {
		return nil, nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return rules, resp, nil
}

// resolveRule returns the uuid of a rule given its uuid or its name.
func resolveRule(client *api.Client, ref string) (string, error) {
	if uuidRe.MatchString(ref) {
		return ref, nil
	}
	rules, _, err := listRules(client)
	if err != nil {
		return "", err
	}
	var matches []string
	for _, r := range rules {
		if r.Name == ref {
			matches = append(matches, r.UUID)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("spot event rule %q not found", ref)
	default:
		return "", fmt.Errorf("several spot event rules are named %q; use the uuid", ref)
	}
}

// resolveDestination returns the uuid of an event destination given its uuid or its name.
func resolveDestination(client *api.Client, ref string) (string, error) {
	if uuidRe.MatchString(ref) {
		return ref, nil
	}
	resp, err := client.Get(destinationsPath)
	if err != nil {
		return "", err
	}
	var dests []struct {
		UUID string `json:"uuid"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(resp, &dests); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}
	var matches []string
	for _, d := range dests {
		if d.Name == ref {
			matches = append(matches, d.UUID)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("event destination %q not found", ref)
	default:
		return "", fmt.Errorf("several event destinations are named %q; use the uuid", ref)
	}
}

func renderRule(r eventRule) {
	project := "all"
	if r.ProjectID != nil {
		project = strconv.Itoa(*r.ProjectID)
	}
	enabled := "yes"
	if !r.Enabled {
		enabled = "no"
	}
	t := output.NewTable("Spot Event Rule", []string{"Field", "Value"})
	t.AddRow("UUID", r.UUID)
	t.AddRow("Name", r.Name)
	t.AddRow("Destination", fmt.Sprintf("%s (%s)", r.DestinationName, r.DestinationUUID))
	t.AddRow("Events", shortEvents(r.Events))
	t.AddRow("Project", project)
	t.AddRow("Enabled", enabled)
	t.AddRow("Created", r.CreatedAt)
	t.Render()
}

func ruleListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the spot event rules",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Fetching spot event rules...")
			s.Start()
			rules, raw, err := listRules(client)
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(raw)
			}
			t := output.NewTable("Spot Event Rules", []string{"UUID", "Name", "Destination", "Events", "Project", "Enabled"})
			for _, r := range rules {
				project := "all"
				if r.ProjectID != nil {
					project = strconv.Itoa(*r.ProjectID)
				}
				enabled := "yes"
				if !r.Enabled {
					enabled = "no"
				}
				t.AddRow(r.UUID, r.Name, r.DestinationName, shortEvents(r.Events), project, enabled)
			}
			t.Render()
			return nil
		},
	}
}

func ruleCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a spot event rule",
		Long: `Create a rule that sends spot events to an event destination (uuid or name). The
destination must be active. Without --project the rule covers every project.`,
		Example: `  cubecli spot rules create --name failover --destination ops-hook --events notice,interrupted
  cubecli spot rules create --name risk-ch --destination ops --events risk --project 7 --disabled`,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, _ := cmd.Flags().GetString("name")
			destination, _ := cmd.Flags().GetString("destination")
			eventsFlag, _ := cmd.Flags().GetStringSlice("events")
			project, _ := cmd.Flags().GetInt("project")
			disabled, _ := cmd.Flags().GetBool("disabled")

			events, err := parseEvents(eventsFlag)
			if err != nil {
				return err
			}
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Creating spot event rule...")
			s.Start()
			destUUID, err := resolveDestination(client, destination)
			if err != nil {
				s.Stop()
				return err
			}
			body := map[string]interface{}{
				"name":             name,
				"destination_uuid": destUUID,
				"events":           events,
				"enabled":          !disabled,
			}
			if project > 0 {
				body["project_id"] = project
			} else {
				body["project_id"] = nil
			}
			resp, err := client.Post(rulesPath, body)
			s.Stop()
			if err != nil {
				return err
			}
			return printRule(cmd, resp, "Spot event rule created.")
		},
	}
	cmd.Flags().String("name", "", "Rule name (1 to 64 characters)")
	cmd.Flags().String("destination", "", "Event destination uuid or name")
	cmd.Flags().StringSlice("events", nil, "Events: notice, interrupted, risk, cancelled (comma separated)")
	cmd.Flags().Int("project", 0, "Only servers of this project id (default: the whole organization)")
	cmd.Flags().Bool("disabled", false, "Create the rule disabled")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("destination")
	_ = cmd.MarkFlagRequired("events")
	return cmd
}

func printRule(cmd *cobra.Command, resp json.RawMessage, msg string) error {
	if cmdutil.IsJSON(cmd) {
		return output.PrintJSON(resp)
	}
	var r eventRule
	if err := json.Unmarshal(resp, &r); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	output.PrintSuccess(msg)
	renderRule(r)
	return nil
}

func ruleUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <rule>",
		Short: "Change the name, events or state of a spot event rule (uuid or name)",
		Long: `Change a rule. The destination and the project of a rule cannot change: delete
the rule and create another. --events replaces the whole list.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				name, _ := cmd.Flags().GetString("name")
				body["name"] = name
			}
			if cmd.Flags().Changed("events") {
				eventsFlag, _ := cmd.Flags().GetStringSlice("events")
				events, err := parseEvents(eventsFlag)
				if err != nil {
					return err
				}
				body["events"] = events
			}
			enable, _ := cmd.Flags().GetBool("enable")
			disable, _ := cmd.Flags().GetBool("disable")
			if enable && disable {
				return fmt.Errorf("use either --enable or --disable")
			}
			if enable {
				body["enabled"] = true
			}
			if disable {
				body["enabled"] = false
			}
			if len(body) == 0 {
				return fmt.Errorf("nothing to change: use --name, --events, --enable or --disable")
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Updating spot event rule...")
			s.Start()
			uuid, err := resolveRule(client, args[0])
			var resp json.RawMessage
			if err == nil {
				resp, err = client.Put(rulesPath+"/"+url.PathEscape(uuid), body)
			}
			s.Stop()
			if err != nil {
				return err
			}
			return printRule(cmd, resp, "Spot event rule updated.")
		},
	}
	cmd.Flags().String("name", "", "New name")
	cmd.Flags().StringSlice("events", nil, "New events: notice, interrupted, risk, cancelled")
	cmd.Flags().Bool("enable", false, "Enable the rule")
	cmd.Flags().Bool("disable", false, "Disable the rule")
	return cmd
}

func ruleDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <rule>",
		Short: "Delete a spot event rule (uuid or name)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			uuid, err := resolveRule(client, args[0])
			if err != nil {
				return err
			}
			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Delete spot event rule %s?", args[0])) {
				output.PrintInfo("Operation cancelled")
				return nil
			}
			s := output.NewSpinner("Deleting spot event rule...")
			s.Start()
			resp, err := client.Delete(rulesPath + "/" + url.PathEscape(uuid))
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var out struct {
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(resp, &out); err != nil || out.Detail == "" {
				out.Detail = "Spot event rule deleted."
			}
			output.PrintSuccess(out.Detail)
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation")
	return cmd
}
