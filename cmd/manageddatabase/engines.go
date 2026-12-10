package manageddatabase

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// --- engines ---

func enginesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "engines",
		Short: "List the database engines with their versions, node counts and what each supports",
		Long: `List the engines you can pass to --engine in 'managed-database plans' and
'managed-database create', with the versions, the number of nodes each one
runs on, the port it listens on and the objects you manage on it (databases,
users, topics, access rules).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching engines...")
			s.Start()
			resp, err := client.Get("/managed-databases/engines")
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var engines []struct {
				Engine      string   `json:"engine"`
				Label       string   `json:"label"`
				Versions    []string `json:"versions"`
				Topology    string   `json:"topology"`
				NodeCounts  []int    `json:"node_counts"`
				DefaultPort int      `json:"default_port"`
				ObjectTypes []string `json:"object_types"`
				Features    struct {
					PointInTime  bool `json:"point_in_time"`
					AllowedCIDRs bool `json:"allowed_cidrs"`
				} `json:"features"`
			}
			if err := json.Unmarshal(resp, &engines); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("Managed Database Engines", []string{"Engine", "Name", "Versions", "Nodes", "Port", "Objects", "Point in time"})
			for _, e := range engines {
				nodes := make([]string, len(e.NodeCounts))
				for i, n := range e.NodeCounts {
					nodes[i] = strconv.Itoa(n)
				}
				t.AddRow(
					e.Engine,
					e.Label,
					strings.Join(e.Versions, ", "),
					strings.Join(nodes, ", "),
					strconv.Itoa(e.DefaultPort),
					strings.Join(e.ObjectTypes, ", "),
					cmdutil.YesNo(e.Features.PointInTime),
				)
			}
			t.Render()
			return nil
		},
	}
}

// --- backup ---

func backupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "backup <md_uuid>",
		Short: "Start a backup now, besides the daily one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Starting backup...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/backups", args[0]), nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Backup started")
			return nil
		},
	}
}

// --- restore ---

func restoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore <md_uuid>",
		Short: "Create a new managed database from the backups of an existing one",
		Long: `Create a new managed database from the backups of an existing one (or of one
you deleted recently). The original is never touched and the new one is billed
like any other database.

Without --to-time the most recent data is restored. PostgreSQL and MySQL restore
to the exact second, Valkey to the last backup at or before the moment and
Apache Kafka to the copy cycle closest to it (about 5 minutes). ClickHouse does
not restore to a moment: it always restores the latest backup. --to-time is an
ISO 8601 date and time in UTC, like 2026-12-09T14:30:00.

--topics (Apache Kafka only) lists the topics to bring; without it every topic
comes. The plan, if you pass --plan, has to be of the same engine and location
and have at least the disk of the original. The project defaults to the
original's.`,
		Example: `  cubecli mdb restore <md_uuid> --name app-db-restored
  cubecli mdb restore <md_uuid> --name app-db-restored --to-time 2026-12-09T14:30:00
  cubecli mdb restore <md_uuid> --name events-copy --topics orders,payments --project 12`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			name, _ := cmd.Flags().GetString("name")
			body := map[string]interface{}{"name": name}
			if v, _ := cmd.Flags().GetString("to-time"); v != "" {
				body["restore_to_time"] = v
			}
			if v, _ := cmd.Flags().GetStringSlice("topics"); len(v) > 0 {
				body["restore_topics"] = v
			}
			if v, _ := cmd.Flags().GetString("plan"); v != "" {
				body["plan_uuid"] = v
			}
			if cmd.Flags().Changed("project") {
				v, _ := cmd.Flags().GetInt("project")
				body["project_id"] = v
			}

			s := output.NewSpinner("Restoring managed database...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/restore", args[0]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result struct {
				UUID   string `json:"uuid"`
				Status string `json:"status"`
			}
			if err := json.Unmarshal(resp, &result); err == nil && result.UUID != "" {
				output.PrintSuccess(fmt.Sprintf("Managed database %s is being created from the backups (%s)", result.UUID, result.Status))
			} else {
				output.PrintSuccess("Restore initiated")
			}
			return nil
		},
	}
	cmd.Flags().StringP("name", "n", "", "Name of the new database (lowercase letters, digits and hyphens)")
	cmd.Flags().String("to-time", "", "Moment to restore to, ISO 8601 in UTC (default: the most recent data)")
	cmd.Flags().StringSlice("topics", nil, "Apache Kafka only: topics to restore, separated by commas (default: all)")
	cmd.Flags().String("plan", "", "Plan UUID of the new database (default: the original's)")
	cmd.Flags().IntP("project", "p", 0, "Project ID of the new database (default: the original's)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

// restoreReport is what a restored Apache Kafka database says about what it got.
type restoreReport struct {
	Summary  string   `json:"summary"`
	Warnings []string `json:"warnings"`
	Topics   []struct {
		Name              string `json:"name"`
		Records           *int64 `json:"records"`
		RetentionExtended bool   `json:"retention_extended"`
		RetentionMsFinal  *int64 `json:"retention_ms_final"`
		Gaps              []struct {
			Partition  int   `json:"partition"`
			FromOffset int64 `json:"from_offset"`
			ToOffset   int64 `json:"to_offset"`
		} `json:"gaps"`
	} `json:"topics"`
}

func (r restoreReport) render() {
	if r.Summary != "" {
		output.PrintInfo(r.Summary)
	}
	if len(r.Topics) > 0 {
		t := output.NewTable("Restored topics", []string{"Topic", "Records", "Gaps", "Retention"})
		for _, tp := range r.Topics {
			records := "-"
			if tp.Records != nil {
				records = strconv.FormatInt(*tp.Records, 10)
			}
			retention := "-"
			if tp.RetentionMsFinal != nil {
				retention = formatDuration(*tp.RetentionMsFinal)
				if tp.RetentionExtended {
					retention += " (extended)"
				}
			}
			t.AddRow(tp.Name, records, strconv.Itoa(len(tp.Gaps)), retention)
		}
		t.Render()
	}
	for _, w := range r.Warnings {
		output.PrintWarning(w)
	}
}

// formatDuration writes a retention in milliseconds as days, hours or minutes.
func formatDuration(ms int64) string {
	const hour = int64(3600000)
	switch {
	case ms >= 24*hour && ms%(24*hour) == 0:
		return fmt.Sprintf("%d d", ms/(24*hour))
	case ms >= hour && ms%hour == 0:
		return fmt.Sprintf("%d h", ms/hour)
	}
	return fmt.Sprintf("%d ms", ms)
}
