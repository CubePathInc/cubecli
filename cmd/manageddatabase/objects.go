package manageddatabase

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// object is a logical database or a user of an instance.
type object struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	// Users of ClickHouse: the access level and the databases reached (null: all).
	AccessLevel   string   `json:"access_level"`
	DatabaseScope []string `json:"database_scope"`
}

func (o object) scope() string {
	if o.AccessLevel == "" {
		return "-"
	}
	if o.DatabaseScope == nil {
		return "all"
	}
	return strings.Join(o.DatabaseScope, ", ")
}

// hasUserLevels says the instance's engine gives its users an access level and a database scope (ClickHouse). An
// instance that cannot be read shows no levels rather than ones that may be false.
func hasUserLevels(client *api.Client, mdUUID string) bool {
	resp, err := client.Get(fmt.Sprintf("/managed-databases/%s", mdUUID))
	if err != nil {
		return false
	}
	var md struct {
		Engine string `json:"engine"`
	}
	return json.Unmarshal(resp, &md) == nil && md.Engine == "clickhouse"
}

// --- databases ---

func databaseCmd() *cobra.Command {
	dbCmd := &cobra.Command{
		Use:     "database",
		Aliases: []string{"db"},
		Short:   "Manage the logical databases of an instance (MySQL, PostgreSQL, ClickHouse)",
	}

	listCmd := &cobra.Command{
		Use:   "list <md_uuid>",
		Short: "List logical databases",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching databases...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/databases", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var items []object
			if err := json.Unmarshal(resp, &items); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Databases", []string{"UUID", "Name", "Status", "Created"})
			for _, o := range items {
				t.AddRow(o.UUID, o.Name, output.FormatStatus(o.Status), o.CreatedAt)
			}
			t.Render()
			return nil
		},
	}

	createCmd := &cobra.Command{
		Use:   "create <md_uuid> <name>",
		Short: "Create a logical database",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Creating database...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/databases", args[0]), map[string]string{"name": args[1]})
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var o object
			if json.Unmarshal(resp, &o) == nil && o.UUID != "" {
				output.PrintSuccess(fmt.Sprintf("Database '%s' creation started (%s)", o.Name, o.UUID))
			} else {
				output.PrintSuccess("Database creation started")
			}
			return nil
		},
	}

	deleteCmd := &cobra.Command{
		Use:   "delete <md_uuid> <db_uuid>",
		Short: "Delete a logical database and its data",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this database? Its data will be destroyed.") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting database...")
			s.Start()
			resp, err := client.Delete(fmt.Sprintf("/managed-databases/%s/databases/%s", args[0], args[1]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Database deletion started")
			return nil
		},
	}
	deleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	dbCmd.AddCommand(listCmd, createCmd, deleteCmd)
	return dbCmd
}

// --- users ---

func userCmd() *cobra.Command {
	userCmd := &cobra.Command{
		Use:   "user",
		Short: "Manage the database users of an instance",
	}

	listCmd := &cobra.Command{
		Use:   "list <md_uuid>",
		Short: "List database users",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching users...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/users", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var items []object
			if err := json.Unmarshal(resp, &items); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			// Only ClickHouse users have an access level and a scope. The API answers `write` and every database for
			// the users of the other engines, which would be false: a Kafka user reaches what its ACL rules give it.
			if !hasUserLevels(client, args[0]) {
				t := output.NewTable("Database Users", []string{"UUID", "Username", "Status", "Created"})
				for _, o := range items {
					t.AddRow(o.UUID, o.Username, output.FormatStatus(o.Status), o.CreatedAt)
				}
				t.Render()
				return nil
			}
			t := output.NewTable("Database Users", []string{"UUID", "Username", "Access", "Databases", "Status", "Created"})
			for _, o := range items {
				t.AddRow(o.UUID, o.Username, orDash(o.AccessLevel), o.scope(), output.FormatStatus(o.Status), o.CreatedAt)
			}
			t.Render()
			return nil
		},
	}

	createCmd := &cobra.Command{
		Use:   "create <md_uuid> <username>",
		Short: "Create a database user",
		Long: `Create a database user. Without --password a random one is generated.
The password is shown only once: store it now.

In ClickHouse --access-level (read, write or admin; write by default) says what
the user can do and --database-scope the databases it reaches (every database
by default). In Apache Kafka a new user has access to nothing until it gets
rules: see 'managed-database acl create'.`,
		Example: `  cubecli mdb user create <md_uuid> reporting --access-level read --database-scope sales,logs`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			body := map[string]interface{}{"username": args[1]}
			if pw, _ := cmd.Flags().GetString("password"); pw != "" {
				body["password"] = pw
			}
			if v, _ := cmd.Flags().GetString("access-level"); v != "" {
				body["access_level"] = v
			}
			if v, _ := cmd.Flags().GetStringSlice("database-scope"); len(v) > 0 {
				body["database_scope"] = v
			}

			s := output.NewSpinner("Creating user...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/users", args[0]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var u struct {
				object
				Password string  `json:"password"`
				Notice   *string `json:"notice"`
			}
			if err := json.Unmarshal(resp, &u); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Database User Created", []string{"Field", "Value"})
			t.AddRow("UUID", u.UUID)
			t.AddRow("Username", u.Username)
			t.AddRow("Password", u.Password)
			t.AddRow("Status", output.FormatStatus(u.Status))
			t.Render()
			output.PrintWarning("The password is shown only once. Store it now.")
			if u.Notice != nil && *u.Notice != "" {
				output.PrintInfo(*u.Notice)
			}
			return nil
		},
	}
	createCmd.Flags().String("password", "", "Password (12-64 characters); generated when omitted")
	createCmd.Flags().String("access-level", "", "ClickHouse: read, write or admin (default write)")
	createCmd.Flags().StringSlice("database-scope", nil, "ClickHouse: databases the user reaches, separated by commas (default: all)")

	updateCmd := &cobra.Command{
		Use:   "update <md_uuid> <user_uuid>",
		Short: "Change the access level or the databases of a user (ClickHouse)",
		Long: `Change what a user can do and reach. --database-scope replaces the databases
the user reaches; --all-databases gives it every database again.`,
		Example: `  cubecli mdb user update <md_uuid> <user_uuid> --access-level admin
  cubecli mdb user update <md_uuid> <user_uuid> --database-scope sales
  cubecli mdb user update <md_uuid> <user_uuid> --all-databases`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if v, _ := cmd.Flags().GetString("access-level"); v != "" {
				body["access_level"] = v
			}
			scope, _ := cmd.Flags().GetStringSlice("database-scope")
			all, _ := cmd.Flags().GetBool("all-databases")
			switch {
			case len(scope) > 0 && all:
				return fmt.Errorf("--database-scope and --all-databases cannot go together")
			case len(scope) > 0:
				body["database_scope"] = scope
			case all:
				body["database_scope"] = nil
			case cmd.Flags().Changed("database-scope"):
				return fmt.Errorf("--database-scope needs at least one database; use --all-databases for every database")
			}
			if len(body) == 0 {
				return fmt.Errorf("at least one of --access-level, --database-scope or --all-databases must be specified")
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Updating user...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/managed-databases/%s/users/%s", args[0], args[1]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("User update started")
			return nil
		},
	}
	updateCmd.Flags().String("access-level", "", "read, write or admin")
	updateCmd.Flags().StringSlice("database-scope", nil, "Databases the user reaches, separated by commas (replaces the current ones)")
	updateCmd.Flags().Bool("all-databases", false, "Give the user every database")

	deleteCmd := &cobra.Command{
		Use:   "delete <md_uuid> <user_uuid>",
		Short: "Delete a database user",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this database user?") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting user...")
			s.Start()
			resp, err := client.Delete(fmt.Sprintf("/managed-databases/%s/users/%s", args[0], args[1]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("User deletion started")
			return nil
		},
	}
	deleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	userCmd.AddCommand(listCmd, createCmd, updateCmd, deleteCmd)
	return userCmd
}
