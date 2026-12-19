package manageddatabase

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/gqlread"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func NewCmd() *cobra.Command {
	mdbCmd := &cobra.Command{
		Use:     "managed-database",
		Aliases: []string{"mdb", "dbaas"},
		Short:   "Manage managed databases (MySQL, PostgreSQL, Valkey, ClickHouse, Apache Kafka)",
		Long: `Manage CubePath Managed Databases. The engines, their versions and what each
one supports are listed by 'managed-database engines'. Each node is a
dedicated server reached over TLS; plans are sized and priced per node. With 3
nodes MySQL, PostgreSQL and Valkey have high availability with automatic
failover: <id>.cubemdb.io always answers on the primary and
<id>-ro.cubemdb.io on the replicas. 'managed-database credentials' lists every
address of a database (Kafka includes its Schema Registry, with the same user
and password). Daily backups are always on: you choose their hour (UTC)
and how long they are kept, and 'managed-database restore' brings them back
into a new database.

Provisioning and every change (scale, configuration, credential rotation) run
in the background: check progress with 'managed-database show'.`,
	}

	mdbCmd.AddCommand(
		enginesCmd(),
		plansCmd(),
		listCmd(),
		showCmd(),
		createCmd(),
		updateCmd(),
		deleteCmd(),
		cmdutil.ProtectionCmd("md_uuid", "Managed database", cmdutil.StringPath("/managed-databases/%s/protection")),
		scaleCmd(),
		failoversCmd(),
		credentialsCmd(),
		rotateCredentialsCmd(),
		configCmd(),
		metricsCmd(),
		databaseCmd(),
		userCmd(),
		topicCmd(),
		aclCmd(),
		backupCmd(),
		restoreCmd(),
	)

	return mdbCmd
}

// --- plans ---

func plansCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plans",
		Short: "List managed database plans and engine versions (prices are per node per hour)",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			path := "/managed-database-plans/"
			if engine, _ := cmd.Flags().GetString("engine"); engine != "" {
				path += "?engine=" + url.QueryEscape(engine)
			}

			s := output.NewSpinner("Fetching managed database plans...")
			s.Start()
			resp, err := client.Get(path)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var locations []struct {
				LocationName string `json:"location_name"`
				Plans        []struct {
					UUID         string   `json:"uuid"`
					Name         string   `json:"name"`
					Engine       string   `json:"engine"`
					CPU          int      `json:"cpu"`
					MemoryGB     float64  `json:"memory_gb"`
					StorageGB    int      `json:"storage_gb"`
					MaxReplicas  int      `json:"max_replicas"`
					PricePerHour float64  `json:"price_per_hour"`
					Versions     []string `json:"versions"`
				} `json:"plans"`
			}
			if err := json.Unmarshal(resp, &locations); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("Managed Database Plans", []string{"Location", "Plan", "UUID", "Engine", "Versions", "vCPU", "RAM (GB)", "Storage (GB)", "Max Replicas", "Price/Node/Hour"})
			for _, loc := range locations {
				for _, p := range loc.Plans {
					t.AddRow(
						loc.LocationName,
						p.Name,
						p.UUID,
						p.Engine,
						strings.Join(p.Versions, ", "),
						strconv.Itoa(p.CPU),
						fmt.Sprintf("%g", p.MemoryGB),
						strconv.Itoa(p.StorageGB),
						strconv.Itoa(p.MaxReplicas),
						fmt.Sprintf("$%.5f", p.PricePerHour),
					)
				}
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().StringP("engine", "e", "", "Filter by engine (see 'managed-database engines')")
	return cmd
}

// summary is one entry of GET /managed-databases/.
type summary struct {
	UUID         string `json:"uuid"`
	ProjectID    int    `json:"project_id"`
	Name         string `json:"name"`
	Label        string `json:"label"`
	Engine       string `json:"engine"`
	Version      string `json:"version"`
	Status       string `json:"status"`
	EndpointHost string `json:"endpoint_host"`
	EndpointPort *int   `json:"endpoint_port"`
	Replicas     int    `json:"replicas"`
	Protected    bool   `json:"protected"`
}

func (s summary) endpoint() string {
	if s.EndpointHost == "" || s.EndpointPort == nil {
		return "-"
	}
	return fmt.Sprintf("%s:%d", s.EndpointHost, *s.EndpointPort)
}

// health is what the engine reports about itself (null until measured).
type health struct {
	Up          bool            `json:"up"`
	Role        string          `json:"role"`
	Version     string          `json:"version"`
	Connections *int            `json:"connections"`
	MaxConns    *int            `json:"max_connections"`
	LatencyMS   int             `json:"latency_ms"`
	ErrorKind   string          `json:"error_kind"`
	NodesTotal  json.RawMessage `json:"nodes_total"`
	NodesUp     json.RawMessage `json:"nodes_up"`
}

// node is one server of the database as the detail lists it.
type node struct {
	Ordinal          int      `json:"ordinal"`
	Version          string   `json:"version"`
	Status           string   `json:"status"`
	Role             string   `json:"role"`
	Up               *bool    `json:"up"`
	ReplicationState string   `json:"replication_state"`
	LagSeconds       *float64 `json:"lag_seconds"`
}

func (n node) state() string {
	if n.Status != "active" {
		return n.Status
	}
	switch {
	case n.Up == nil:
		return "not measured"
	case !*n.Up:
		return "down"
	case n.Role == "replica" && n.ReplicationState != "":
		return n.ReplicationState
	}
	return "up"
}

func orDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

func (n node) lag() string {
	if n.Role != "replica" || n.LagSeconds == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f s", *n.LagSeconds)
}

// detail is GET /managed-databases/{uuid}.
type detail struct {
	summary
	ReadHost string `json:"read_host"`
	Nodes    []node `json:"nodes"`
	Topology string `json:"topology"`
	Plan     struct {
		Name         string  `json:"name"`
		CPU          int     `json:"cpu"`
		MemoryGB     float64 `json:"memory_gb"`
		StorageGB    int     `json:"storage_gb"`
		PricePerHour float64 `json:"price_per_hour"`
	} `json:"plan"`
	Location struct {
		LocationName string `json:"location_name"`
	} `json:"location"`
	AllowedCIDRs        []string       `json:"allowed_cidrs"`
	AllowedCIDRLists    []string       `json:"allowed_cidr_lists"`
	AllowedEffective    []string       `json:"allowed_cidrs_effective"`
	RestoreReport       *restoreReport `json:"restore_report"`
	BackupHourUTC       *int           `json:"backup_hour_utc"`
	BackupRetentionDays int            `json:"backup_retention_days"`
	BillingType         string         `json:"billing_type"`
	UpdatedAt           string         `json:"updated_at"`
	Health              *health        `json:"health"`
	MetricsAvailable    *bool          `json:"metrics_available"`
}

func (d detail) backupSummary() string {
	if d.BackupHourUTC == nil {
		return fmt.Sprintf("daily, kept %d days", d.BackupRetentionDays)
	}
	return fmt.Sprintf("daily at %02d:00 UTC, kept %d days", *d.BackupHourUTC, d.BackupRetentionDays)
}

func (d detail) healthSummary() string {
	if d.MetricsAvailable != nil && !*d.MetricsAvailable {
		return "unavailable (metrics database unreachable)"
	}
	h := d.Health
	if h == nil {
		return "not measured yet"
	}
	var parts []string
	if h.Up {
		parts = append(parts, "up")
	}
	if h.Role != "" {
		parts = append(parts, h.Role)
	}
	if h.Connections != nil {
		if h.MaxConns != nil {
			parts = append(parts, fmt.Sprintf("%d/%d connections", *h.Connections, *h.MaxConns))
		} else {
			parts = append(parts, fmt.Sprintf("%d connections", *h.Connections))
		}
	}
	if h.Up {
		parts = append(parts, fmt.Sprintf("%d ms", h.LatencyMS))
	}
	// ClickHouse and Kafka do not say which server is down: no node counts.
	if total, up := nodeCount(h.NodesTotal), nodeCount(h.NodesUp); total != "" && up != "" {
		parts = append(parts, fmt.Sprintf("%s/%s nodes up", up, total))
	}
	if !h.Up {
		reason := h.ErrorKind
		if reason == "" {
			reason = "unreachable"
		}
		return strings.Join(append([]string{fmt.Sprintf("down (%s)", reason)}, parts...), ", ")
	}
	return strings.Join(parts, ", ")
}

// nodeCount reads a node count that is a number, a text or null ("" for null).
func nodeCount(raw json.RawMessage) string {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if text == "null" {
		return ""
	}
	return text
}

// --- list ---

func listCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List managed databases",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			projectID, _ := cmd.Flags().GetInt("project")

			s := output.NewSpinner("Fetching managed databases...")
			s.Start()
			resp, err := client.Get("/managed-databases/")
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var mdbs []summary
			if err := json.Unmarshal(resp, &mdbs); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("Managed Databases", []string{"UUID", "Name", "Engine", "Status", "Replicas", "Endpoint", "Project", "Protected"})
			for _, m := range mdbs {
				if projectID > 0 && m.ProjectID != projectID {
					continue
				}
				t.AddRow(
					m.UUID,
					m.Name,
					m.Engine+" "+m.Version,
					output.FormatStatus(m.Status),
					strconv.Itoa(m.Replicas),
					m.endpoint(),
					strconv.Itoa(m.ProjectID),
					cmdutil.YesNo(m.Protected),
				)
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().IntP("project", "p", 0, "Filter by project ID")
	return cmd
}

// --- show ---

func showCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <md_uuid>",
		Short: "Show managed database details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching managed database...")
			s.Start()
			resp, err := client.Get("/managed-databases/" + args[0])
			var stateErr error
			if err == nil {
				// engine_version, health, metrics_available and nodes come from the metrics store: GraphQL. When that
				// read fails the REST detail keeps the four blocks it still carries and stderr says so: a GraphQL
				// outage, a 429 or a scope the token lacks must not hide the inventory.
				var state json.RawMessage
				if state, stateErr = gqlread.ManagedDatabaseState(cmd.Context(), client, args[0]); stateErr == nil {
					resp, err = gqlread.MergeDetail(resp, state)
				} else if ctx := cmd.Context(); ctx != nil && ctx.Err() != nil {
					err = stateErr
				}
			}
			s.Stop()
			if err != nil {
				return err
			}
			if stateErr != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "Warning: health and nodes not read from the GraphQL API (%v); showing those of the REST detail\n", stateErr)
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var md detail
			if err := json.Unmarshal(resp, &md); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			info := output.NewTable("Managed Database Info", []string{"Field", "Value"})
			info.AddRow("UUID", md.UUID)
			info.AddRow("Name", md.Name)
			if md.Label != "" {
				info.AddRow("Label", md.Label)
			}
			info.AddRow("Engine", md.Engine+" "+md.Version)
			info.AddRow("Topology", md.Topology)
			info.AddRow("Status", output.FormatStatus(md.Status))
			info.AddRow("Replicas", strconv.Itoa(md.Replicas))
			info.AddRow("Plan", fmt.Sprintf("%s (%d vCPU, %g GB RAM, %d GB storage per node)", md.Plan.Name, md.Plan.CPU, md.Plan.MemoryGB, md.Plan.StorageGB))
			info.AddRow("Price/Hour", fmt.Sprintf("$%.5f per node, $%.5f total", md.Plan.PricePerHour, md.Plan.PricePerHour*float64(md.Replicas)))
			info.AddRow("Location", md.Location.LocationName)
			info.AddRow("Endpoint", md.endpoint())
			if md.Replicas >= 3 && md.ReadHost != "" && md.EndpointPort != nil {
				info.AddRow("Read endpoint", fmt.Sprintf("%s:%d", md.ReadHost, *md.EndpointPort))
			}
			info.AddRow("Project", strconv.Itoa(md.ProjectID))
			info.AddRow("Billing", md.BillingType)
			info.AddRow("Backups", md.backupSummary())
			info.AddRow("Protected", cmdutil.YesNo(md.Protected))
			info.AddRow("Updated", md.UpdatedAt)
			info.AddRow("Health", md.healthSummary())
			if md.AllowedEffective == nil && md.AllowedCIDRs == nil && len(md.AllowedCIDRLists) == 0 {
				info.AddRow("Allowed networks", "any address")
			} else {
				typed := "none"
				if len(md.AllowedCIDRs) > 0 {
					typed = strings.Join(md.AllowedCIDRs, ", ")
				}
				info.AddRow("Allowed networks", typed)
				if len(md.AllowedCIDRLists) > 0 {
					info.AddRow("Allowed lists", strings.Join(md.AllowedCIDRLists, ", "))
				}
				if md.AllowedEffective != nil {
					info.AddRow("Allowed (effective)", strings.Join(md.AllowedEffective, ", "))
				}
			}
			info.Render()

			if len(md.Nodes) > 1 {
				nodes := output.NewTable("Nodes", []string{"Node", "Role", "Version", "State", "Lag"})
				for _, n := range md.Nodes {
					nodes.AddRow(fmt.Sprintf("n%d", n.Ordinal), orDash(n.Role), orDash(n.Version), n.state(), n.lag())
				}
				nodes.Render()
			}
			if md.RestoreReport != nil {
				md.RestoreReport.render()
			}
			return nil
		},
	}
}

// --- create ---

func createCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a managed database",
		Long: `Create a managed database. The plan decides the location and the size of
each node; see 'managed-database plans'. Provisioning takes several minutes.

--engine is one of the engines listed by 'managed-database engines'.
--version is one of the versions of the plan's engine, listed by
'managed-database plans' (the newest first); the version never changes after
creation. --replicas 3 creates a high
availability database (3 nodes in different hypervisors, automatic failover,
a read endpoint); each node is billed at the price of the plan, and the plan
must allow it (see Max Replicas in 'managed-database plans'). --allowed-cidrs
limits the networks that can connect (up to 256, public addresses only);
--allowed-lists adds your Managed Lists of IPs (list UUIDs, up to 10) to that
limit: the allowed networks are the union of both, up to 256 in total, and
editing a list updates the database. Without either the database accepts
connections from any address. Backups are always on: pick the hour
(UTC, 0-23) of the daily backup with --backup-hour (an hour is chosen for you
if omitted) and how many days they are kept with --backup-retention (1-30, 1-25 in ClickHouse and Apache Kafka).`,
		Example: `  cubecli mdb create --name app-db --engine mysql --version 9.7 --plan <plan_uuid> --project 12
  cubecli mdb create --name app-db --engine mysql --version 8.4 --plan <plan_uuid> --project 12 --backup-hour 3 --backup-retention 14
  cubecli mdb create --name app-db --engine mysql --version 9.7 --plan <plan_uuid> --project 12 --replicas 3
  cubecli mdb create --name app-pg --engine postgresql --version 18 --plan <plan_uuid> --project 12
  cubecli mdb create --name app-cache --engine valkey --version 8.1 --plan <plan_uuid> --project 12
  cubecli mdb create --name app-db --engine mysql --version 9.7 --plan <plan_uuid> --project 12 --allowed-cidrs 203.0.113.0/24,198.51.100.7/32
  cubecli mdb create --name app-db --engine mysql --version 9.7 --plan <plan_uuid> --project 12 --allowed-lists <list_uuid>`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			name, _ := cmd.Flags().GetString("name")
			engine, _ := cmd.Flags().GetString("engine")
			version, _ := cmd.Flags().GetString("version")
			plan, _ := cmd.Flags().GetString("plan")
			projectID, _ := cmd.Flags().GetInt("project")

			body := map[string]interface{}{
				"project_id": projectID,
				"name":       name,
				"engine":     engine,
				"version":    version,
				"plan_uuid":  plan,
			}
			if cmd.Flags().Changed("replicas") {
				replicas, _ := cmd.Flags().GetInt("replicas")
				body["replicas"] = replicas
			}
			if topology, _ := cmd.Flags().GetString("topology"); topology != "" {
				body["topology"] = topology
			}
			if backup := backupBody(cmd); len(backup) > 0 {
				body["backup"] = backup
			}
			if cidrs, _ := cmd.Flags().GetStringSlice("allowed-cidrs"); len(cidrs) > 0 {
				body["allowed_cidrs"] = cidrs
			}
			if lists, _ := cmd.Flags().GetStringSlice("allowed-lists"); len(lists) > 0 {
				body["allowed_cidr_lists"] = lists
			}

			s := output.NewSpinner("Creating managed database...")
			s.Start()
			resp, err := client.Post("/managed-databases/", body)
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
				output.PrintSuccess(fmt.Sprintf("Managed database %s created (%s)", result.UUID, result.Status))
			} else {
				output.PrintSuccess("Managed database creation initiated")
			}
			return nil
		},
	}
	cmd.Flags().StringP("name", "n", "", "Name (lowercase letters, digits and hyphens)")
	cmd.Flags().StringP("engine", "e", "", "Engine (see 'managed-database engines')")
	cmd.Flags().String("version", "", "Engine version, one of the plan's versions (see 'managed-database plans')")
	cmd.Flags().String("plan", "", "Plan UUID (see 'managed-database plans')")
	cmd.Flags().IntP("project", "p", 0, "Project ID")
	cmd.Flags().Int("replicas", 1, "Number of nodes: 1, or 3 for high availability with automatic failover")
	cmd.Flags().String("topology", "", "Topology (defaults per engine)")
	cmd.Flags().StringSlice("allowed-cidrs", nil, "Networks allowed to connect, separated by commas (default: any address)")
	cmd.Flags().StringSlice("allowed-lists", nil, "UUIDs of Managed Lists of IPs whose entries are allowed to connect, separated by commas")
	addBackupFlags(cmd, "Hour (UTC, 0-23) of the daily backup (default: chosen for you)", "Days the backups are kept (1-30, 1-25 in ClickHouse and Apache Kafka, default 7)")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("engine")
	_ = cmd.MarkFlagRequired("version")
	_ = cmd.MarkFlagRequired("plan")
	_ = cmd.MarkFlagRequired("project")
	return cmd
}

// --- update ---

func updateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <md_uuid>",
		Short: "Update a managed database's name, label, allowed networks or backup hour and retention",
		Long: `Update a managed database. --allowed-cidrs replaces the networks allowed to
connect (up to 256, public addresses only); --any-address removes the limit so
every address can connect again, which also detaches the lists. --allowed-lists
replaces the Managed Lists (list UUIDs, up to 10) whose entries are allowed to
connect, on top of --allowed-cidrs; --allowed-lists "" detaches the lists and
keeps the networks. A list in use cannot be emptied or deleted.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				v, _ := cmd.Flags().GetString("name")
				body["name"] = v
			}
			if cmd.Flags().Changed("label") {
				v, _ := cmd.Flags().GetString("label")
				body["label"] = v
			}
			if backup := backupBody(cmd); len(backup) > 0 {
				body["backup"] = backup
			}
			cidrs, _ := cmd.Flags().GetStringSlice("allowed-cidrs")
			anyAddress, _ := cmd.Flags().GetBool("any-address")
			lists, _ := cmd.Flags().GetStringSlice("allowed-lists")
			listsChanged := cmd.Flags().Changed("allowed-lists")
			switch {
			case (len(cidrs) > 0 || len(lists) > 0) && anyAddress:
				return fmt.Errorf("--allowed-cidrs and --allowed-lists cannot go together with --any-address")
			case len(cidrs) > 0:
				body["allowed_cidrs"] = cidrs
			case anyAddress:
				body["allowed_cidrs"] = nil
				body["allowed_cidr_lists"] = nil
			case cmd.Flags().Changed("allowed-cidrs"):
				if len(lists) == 0 {
					return fmt.Errorf("--allowed-cidrs needs at least one network; use --any-address to allow every address")
				}
				// Empty typed networks next to lists: drop the typed part, keep the lists.
				body["allowed_cidrs"] = nil
			}
			if !anyAddress {
				switch {
				case len(lists) > 0:
					body["allowed_cidr_lists"] = lists
				case listsChanged:
					body["allowed_cidr_lists"] = nil
				}
			}
			if len(body) == 0 {
				return fmt.Errorf("at least one of --name, --label, --allowed-cidrs, --allowed-lists, --any-address, --backup-hour or --backup-retention must be specified")
			}

			s := output.NewSpinner("Updating managed database...")
			s.Start()
			resp, err := client.Patch("/managed-databases/"+args[0], body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Managed database updated successfully")
			return nil
		},
	}
	cmd.Flags().StringP("name", "n", "", "New name")
	cmd.Flags().String("label", "", "New label")
	cmd.Flags().StringSlice("allowed-cidrs", nil, "Networks allowed to connect, separated by commas (replaces the current ones)")
	cmd.Flags().StringSlice("allowed-lists", nil, "UUIDs of Managed Lists of IPs allowed to connect, separated by commas (replaces the current ones; \"\" detaches them)")
	cmd.Flags().Bool("any-address", false, "Allow connections from any address again")
	addBackupFlags(cmd, "New hour (UTC, 0-23) of the daily backup", "New number of days the backups are kept (1-30, 1-25 in ClickHouse and Apache Kafka)")
	return cmd
}

func addBackupFlags(cmd *cobra.Command, hourUsage, retentionUsage string) {
	cmd.Flags().Int("backup-hour", 0, hourUsage)
	cmd.Flags().Int("backup-retention", 0, retentionUsage)
}

// backupBody builds the "backup" object from the flags that were set. Backups
// are always on, so there is no way to disable them.
func backupBody(cmd *cobra.Command) map[string]interface{} {
	backup := map[string]interface{}{}
	if cmd.Flags().Changed("backup-hour") {
		v, _ := cmd.Flags().GetInt("backup-hour")
		backup["hour_utc"] = v
	}
	if cmd.Flags().Changed("backup-retention") {
		v, _ := cmd.Flags().GetInt("backup-retention")
		backup["retention_days"] = v
	}
	return backup
}

// --- delete ---

func deleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <md_uuid>",
		Short: "Delete a managed database and all its data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Delete managed database %s? All its data will be lost.", args[0])) {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting managed database...")
			s.Start()
			resp, err := client.Delete("/managed-databases/" + args[0])
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Managed database deletion initiated")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- scale ---

func scaleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scale <md_uuid>",
		Short: "Change the number of nodes (1 or 3) or move to another plan",
		Long: `Go from 1 node to 3 (high availability: two nodes are added and seeded from
the primary while the database stays available) or from 3 to 1, or move to
another plan of the same engine and location (rolling with 3 nodes, a short
outage with 1). Each node is billed at the price of the plan.

In Apache Kafka, going down in nodes leaves every topic with a single copy of
its data: the API asks you to confirm it with --confirm-data-redundancy-loss.`,
		Args: cobra.ExactArgs(1),
		Example: `  cubecli mdb scale <md_uuid> --replicas 3
  cubecli mdb scale <md_uuid> --replicas 1
  cubecli mdb scale <md_uuid> --plan <plan_uuid>`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			body := map[string]interface{}{}
			if cmd.Flags().Changed("replicas") {
				v, _ := cmd.Flags().GetInt("replicas")
				body["replicas"] = v
			}
			if plan, _ := cmd.Flags().GetString("plan"); plan != "" {
				body["plan_uuid"] = plan
			}
			if len(body) != 1 {
				return fmt.Errorf("exactly one of --replicas or --plan is required")
			}
			if confirm, _ := cmd.Flags().GetBool("confirm-data-redundancy-loss"); confirm {
				body["confirm_data_redundancy_loss"] = true
			}

			s := output.NewSpinner("Scaling managed database...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/scale", args[0]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Managed database scaling initiated")
			return nil
		},
	}
	cmd.Flags().Int("replicas", 0, "New number of nodes: 1 or 3")
	cmd.Flags().String("plan", "", "UUID of the new plan (same engine and location)")
	cmd.Flags().Bool("confirm-data-redundancy-loss", false, "Confirm that going down in nodes leaves the topics with a single copy (Apache Kafka)")
	return cmd
}

// --- credentials ---

func credentialsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "credentials <md_uuid>",
		Short: "Show the admin connection credentials",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching credentials...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/credentials", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var c struct {
				Host      string `json:"host"`
				ReadHost  string `json:"read_host"`
				Port      int    `json:"port"`
				Username  string `json:"username"`
				Password  string `json:"password"`
				URI       string `json:"uri"`
				Endpoints []struct {
					Name     string `json:"name"`
					Role     string `json:"role"`
					Protocol string `json:"protocol"`
					Host     string `json:"host"`
					Port     int    `json:"port"`
					TLS      bool   `json:"tls"`
				} `json:"endpoints"`
				ConnectionOptions map[string]string `json:"connection_options"`
			}
			if err := json.Unmarshal(resp, &c); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("Connection Credentials", []string{"Field", "Value"})
			t.AddRow("Host", c.Host)
			if c.ReadHost != "" {
				t.AddRow("Read host", c.ReadHost)
			}
			t.AddRow("Port", strconv.Itoa(c.Port))
			t.AddRow("Username", c.Username)
			t.AddRow("Password", c.Password)
			t.AddRow("URI", c.URI)
			for _, ep := range c.Endpoints {
				if ep.Role == "schema_registry" {
					t.AddRow("Schema Registry", fmt.Sprintf("https://%s:%d", ep.Host, ep.Port))
					break
				}
			}
			t.Render()

			if len(c.Endpoints) > 0 {
				e := output.NewTable("Endpoints", []string{"Name", "Role", "Protocol", "Host", "Port", "TLS"})
				for _, ep := range c.Endpoints {
					e.AddRow(ep.Name, ep.Role, ep.Protocol, ep.Host, strconv.Itoa(ep.Port), cmdutil.YesNo(ep.TLS))
				}
				e.Render()
			}
			if len(c.ConnectionOptions) > 0 {
				keys := make([]string, 0, len(c.ConnectionOptions))
				for k := range c.ConnectionOptions {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				o := output.NewTable("Connection Options", []string{"Option", "Value"})
				for _, k := range keys {
					o.AddRow(k, c.ConnectionOptions[k])
				}
				o.Render()
			}
			if strings.HasPrefix(c.URI, "mysql://") {
				output.PrintInfo(fmt.Sprintf("TLS is required: mysql -h %s -P %d -u %s -p --ssl-mode=VERIFY_IDENTITY", c.Host, c.Port, c.Username))
			} else {
				output.PrintInfo("TLS is required to connect to this endpoint")
			}
			return nil
		},
	}
}

// --- failovers ---

func failoversCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "failovers <md_uuid>",
		Short: "Show the changes of primary of a 3-node database (MySQL, PostgreSQL, Valkey)",
		Long: `Show when a node became the primary (primary_elected) or stopped being it
(primary_lost), newest first. A failover is a primary_lost followed by a
primary_elected on another node. Empty for a database with one node.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			rng, _ := cmd.Flags().GetString("range")

			s := output.NewSpinner("Fetching failovers...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/failovers?time_range=%s", args[0], url.QueryEscape(rng)))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result struct {
				TimeRange string `json:"time_range"`
				Failovers []struct {
					At          string `json:"at"`
					Event       string `json:"event"`
					NodeOrdinal int    `json:"node_ordinal"`
				} `json:"failovers"`
			}
			if err := json.Unmarshal(resp, &result); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			if len(result.Failovers) == 0 {
				output.PrintInfo(fmt.Sprintf("No change of primary in the last %s", result.TimeRange))
				return nil
			}
			t := output.NewTable("Failovers (last "+result.TimeRange+")", []string{"When (UTC)", "Event", "Node"})
			for _, f := range result.Failovers {
				t.AddRow(f.At, f.Event, fmt.Sprintf("n%d", f.NodeOrdinal))
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().String("range", "24h", "Period: 24h, 7d, 30d or 90d")
	return cmd
}

func rotateCredentialsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rotate-credentials <md_uuid>",
		Short: "Rotate the admin password",
		Long: `Rotate the admin password. Applications using the old password stop working
once the rotation completes; read the new one with 'managed-database credentials'.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Rotate the admin password? Applications using it must be updated.") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Rotating credentials...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/credentials/rotate", args[0]), nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Credentials rotation initiated")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- config ---

func configCmd() *cobra.Command {
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Show or change engine configuration parameters",
	}

	showCmd := &cobra.Command{
		Use:   "show <md_uuid>",
		Short: "List the tunable parameters with their bounds",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching configuration...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/config", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var cfg struct {
				Engine string `json:"engine"`
				Params map[string]struct {
					Type            string        `json:"type"`
					Value           interface{}   `json:"value"`
					RequiresRestart bool          `json:"requires_restart"`
					Min             interface{}   `json:"min"`
					Max             interface{}   `json:"max"`
					Enum            []interface{} `json:"enum"`
					Description     string        `json:"description"`
				} `json:"params"`
				Note string `json:"note"`
			}
			if err := json.Unmarshal(resp, &cfg); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			names := make([]string, 0, len(cfg.Params))
			for n := range cfg.Params {
				names = append(names, n)
			}
			sort.Strings(names)

			t := output.NewTable(fmt.Sprintf("Configuration (%s)", cfg.Engine), []string{"Parameter", "Type", "Value", "Allowed", "Restart", "Description"})
			for _, n := range names {
				p := cfg.Params[n]
				allowed := ""
				switch {
				case len(p.Enum) > 0:
					vals := make([]string, len(p.Enum))
					for i, v := range p.Enum {
						vals[i] = output.FormatValue(v)
					}
					allowed = strings.Join(vals, ", ")
				case p.Min != nil || p.Max != nil:
					allowed = fmt.Sprintf("%v - %v", valueOrDash(p.Min), valueOrDash(p.Max))
				}
				t.AddRow(n, p.Type, output.FormatValue(p.Value), allowed, cmdutil.YesNo(p.RequiresRestart), p.Description)
			}
			t.Render()
			if cfg.Note != "" {
				output.PrintInfo(cfg.Note)
			}
			return nil
		},
	}

	setCmd := &cobra.Command{
		Use:   "set <md_uuid> <name=value>...",
		Short: "Change one or more parameters",
		Long: `Change one or more configuration parameters. Numbers are sent as numbers and
true/false as booleans; anything else is sent as text. Parameters marked
'Restart' in 'config show' trigger a brief rolling restart.`,
		Example: `  cubecli mdb config set <md_uuid> max_connections=500 slow_query_log=ON`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			params, err := parseParams(args[1:])
			if err != nil {
				return err
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Updating configuration...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/managed-databases/%s/config", args[0]), map[string]interface{}{"params": params})
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var r struct {
				Detail string `json:"detail"`
			}
			if json.Unmarshal(resp, &r) == nil && r.Detail != "" {
				output.PrintSuccess(r.Detail)
			} else {
				output.PrintSuccess("Configuration update initiated")
			}
			return nil
		},
	}

	configCmd.AddCommand(showCmd, setCmd)
	return configCmd
}

func valueOrDash(v interface{}) string {
	if v == nil {
		return "-"
	}
	return output.FormatValue(v)
}

// parseParams turns name=value pairs into typed JSON values.
func parseParams(pairs []string) (map[string]interface{}, error) {
	params := map[string]interface{}{}
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, fmt.Errorf("invalid parameter %q: expected name=value", pair)
		}
		switch {
		case value == "true" || value == "false":
			params[name] = value == "true"
		default:
			if i, err := strconv.ParseInt(value, 10, 64); err == nil {
				params[name] = i
			} else if f, err := strconv.ParseFloat(value, 64); err == nil {
				params[name] = f
			} else {
				params[name] = value
			}
		}
	}
	return params, nil
}

// --- metrics ---

func metricsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metrics <md_uuid>",
		Short: "Show time-series metrics (availability, connections, queries, cpu, memory, network, disk)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			timeRange, _ := cmd.Flags().GetString("range")
			names, _ := cmd.Flags().GetStringSlice("metric")

			s := output.NewSpinner("Fetching metrics...")
			s.Start()
			resp, err := gqlread.ManagedDatabaseMetrics(cmd.Context(), client, args[0], timeRange, names)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			return output.RenderSeries("Managed Database Metrics", resp)
		},
	}
	cmd.Flags().String("range", "1h", "Time range: 1h, 3h, 6h, 12h, 24h, 3d, 7d, 30d")
	cmd.Flags().StringSlice("metric", nil, "Metrics to fetch (up, latency_ms, connections, queries, buffer_pool_hit_ratio, cpu, memory, disk_read, network_receive...); default all")
	return cmd
}
