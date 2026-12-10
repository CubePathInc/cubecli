package spot

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// interruptionStates are the states the API filters on. The internal "failed" state is never
// shown to customers (it counts as cancelled), so it is not accepted.
var interruptionStates = []string{"notified", "completed", "completed_by_customer", "cancelled"}

type interruption struct {
	ID         string `json:"id"`
	VPSID      int    `json:"vps_id"`
	VPSName    string `json:"vps_name"`
	PlanName   string `json:"plan_name"`
	Location   string `json:"location"`
	ProjectID  int    `json:"project_id"`
	Kubernetes *struct {
		ClusterUUID string `json:"cluster_uuid"`
		PoolUUID    string `json:"pool_uuid"`
	} `json:"kubernetes"`
	Action      string  `json:"action"`
	State       string  `json:"state"`
	NoticeAt    string  `json:"notice_at"`
	ActionAt    string  `json:"action_at"`
	HardStopAt  string  `json:"hard_stop_at"`
	CompletedAt *string `json:"completed_at"`
}

func strOr(s *string, def string) string {
	if s == nil || *s == "" {
		return def
	}
	return *s
}

func validISO(flag, v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, v); err != nil {
		if _, err2 := time.Parse("2006-01-02T15:04:05", v); err2 != nil {
			return fmt.Errorf("--%s must be an ISO 8601 time such as 2026-12-10T10:00:00Z", flag)
		}
	}
	return nil
}

func interruptionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "interruptions",
		Aliases: []string{"interruption"},
		Short:   "List the spot interruptions of the organization, newest first",
		Long: `List the spot interruptions of the organization, newest notice first, also for
servers that are already deleted.

States: notified (notice in progress), completed (deleted by CubePath),
completed_by_customer (you deleted it during the notice) and cancelled (the
interruption did not go ahead).

--since and --before take an ISO 8601 time and compare with the notice time.
With more results than --limit, the command prints the --before value of the
next page.`,
		Example: `  cubecli spot interruptions --state notified
  cubecli spot interruptions --vps 12345 --since 2026-12-01T00:00:00Z --limit 100`,
		RunE: func(cmd *cobra.Command, args []string) error {
			state, _ := cmd.Flags().GetString("state")
			project, _ := cmd.Flags().GetInt("project")
			vps, _ := cmd.Flags().GetInt("vps")
			since, _ := cmd.Flags().GetString("since")
			before, _ := cmd.Flags().GetString("before")
			limit, _ := cmd.Flags().GetInt("limit")

			if state != "" {
				ok := false
				for _, s := range interruptionStates {
					ok = ok || s == state
				}
				if !ok {
					return fmt.Errorf("--state must be one of %s", strings.Join(interruptionStates, ", "))
				}
			}
			if err := validISO("since", since); err != nil {
				return err
			}
			if err := validISO("before", before); err != nil {
				return err
			}
			if limit < 0 || limit > 200 {
				return fmt.Errorf("--limit must be between 1 and 200")
			}

			q := url.Values{}
			if state != "" {
				q.Set("state", state)
			}
			if project > 0 {
				q.Set("project_id", strconv.Itoa(project))
			}
			if vps > 0 {
				q.Set("vps_id", strconv.Itoa(vps))
			}
			if since != "" {
				q.Set("since", since)
			}
			if before != "" {
				q.Set("before", before)
			}
			if limit > 0 {
				q.Set("limit", strconv.Itoa(limit))
			}
			path := "/spot/interruptions"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Fetching spot interruptions...")
			s.Start()
			resp, err := client.Get(path)
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var page struct {
				Interruptions []interruption `json:"interruptions"`
				NextBefore    *string        `json:"next_before"`
			}
			if err := json.Unmarshal(resp, &page); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Spot Interruptions", []string{"ID", "VPS", "Name", "Plan", "Location", "State", "Notice at", "Action at", "Completed at"})
			for _, i := range page.Interruptions {
				t.AddRow(i.ID, strconv.Itoa(i.VPSID), i.VPSName, i.PlanName, i.Location, output.FormatStatus(i.State),
					i.NoticeAt, i.ActionAt, strOr(i.CompletedAt, "-"))
			}
			t.Render()
			if page.NextBefore != nil && *page.NextBefore != "" {
				output.PrintInfo("More results: repeat with --before " + *page.NextBefore)
			}
			return nil
		},
	}
	cmd.Flags().String("state", "", "Only this state: notified, completed, completed_by_customer or cancelled")
	cmd.Flags().Int("project", 0, "Only servers of this project id")
	cmd.Flags().Int("vps", 0, "Only this VPS id")
	cmd.Flags().String("since", "", "Only notices at or after this ISO 8601 time")
	cmd.Flags().String("before", "", "Only notices before this ISO 8601 time (pagination)")
	cmd.Flags().Int("limit", 0, "Results per page, 1 to 200 (default 50)")
	return cmd
}

// --- capacity ---

func capacityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "capacity",
		Short: "Show which spot plans can be ordered and how often they were interrupted",
		Long: `Show, for each spot plan and location, whether it can be ordered now and how
often its servers were interrupted over the last 30 days (a band such as <5%,
5-10% or >20% of instance-months). It is information about the platform, the same
for every organization.`,
		Example: `  cubecli spot capacity --location Miami
  cubecli spot capacity --plan gp.small.spot`,
		RunE: func(cmd *cobra.Command, args []string) error {
			location, _ := cmd.Flags().GetString("location")
			plan, _ := cmd.Flags().GetString("plan")
			q := url.Values{}
			if location != "" {
				q.Set("location", location)
			}
			if plan != "" {
				q.Set("plan_name", plan)
			}
			path := "/spot/capacity"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Fetching spot capacity...")
			s.Start()
			resp, err := client.Get(path)
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var out struct {
				WindowDays int `json:"window_days"`
				Plans      []struct {
					PlanName            string  `json:"plan_name"`
					Location            string  `json:"location"`
					Available           bool    `json:"available"`
					Interruptions30d    int     `json:"interruptions_30d"`
					InstanceMonths30d   float64 `json:"instance_months_30d"`
					InterruptionRate30d float64 `json:"interruption_rate_30d"`
					InterruptionBand    string  `json:"interruption_band"`
				} `json:"plans"`
			}
			if err := json.Unmarshal(resp, &out); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			days := out.WindowDays
			if days == 0 {
				days = 30
			}
			t := output.NewTable("Spot Capacity", []string{"Plan", "Location", "Available", fmt.Sprintf("Interruptions (%dd)", days), "Instance-months", "Rate", "Band"})
			for _, p := range out.Plans {
				avail := "no"
				if p.Available {
					avail = "yes"
				}
				t.AddRow(p.PlanName, p.Location, avail, strconv.Itoa(p.Interruptions30d),
					fmt.Sprintf("%.1f", p.InstanceMonths30d), fmt.Sprintf("%.2f%%", p.InterruptionRate30d*100), p.InterruptionBand)
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().String("location", "", "Only this location name")
	cmd.Flags().String("plan", "", "Only this spot plan name")
	return cmd
}
