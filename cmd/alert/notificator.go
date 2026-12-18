package alert

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

type notificatorOut struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Config  map[string]string `json:"config"`
	Enabled bool              `json:"enabled"`
}

// destination is the masked place the channel notifies, whatever its type.
func (n notificatorOut) destination() string {
	for _, key := range []string{"webhook_url", "routing_key", "bot_token", "email"} {
		if v := n.Config[key]; v != "" {
			return v
		}
	}
	return ""
}

// secretFields are the settings the API keeps encrypted. They never travel as a
// command line argument, where the shell history and the process list would show
// them: they come from a file (--secret-file) or, for webhook_url, from the
// older --webhook-url flag.
var secretFields = map[string]bool{
	"webhook_url":    true,
	"routing_key":    true,
	"bot_token":      true,
	"signing_secret": true,
	"auth_token":     true,
}

// parseConfig reads repeated --config key=value pairs. A secret field is refused
// here: it has to come from --secret-file.
func parseConfig(pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --config %q: use key=value", pair)
		}
		if secretFields[key] {
			return nil, fmt.Errorf("%s is a secret: pass it with --secret-file %s=<path> (use - to read it from standard input), not as an argument", key, key)
		}
		out[key] = value
	}
	return out, nil
}

// readSecrets reads repeated --secret-file field=path pairs. A path of - reads
// standard input. The value is the file content without its trailing line break.
func readSecrets(cmd *cobra.Command, pairs []string) (map[string]string, error) {
	out := map[string]string{}
	stdinUsed := false
	for _, pair := range pairs {
		field, path, ok := strings.Cut(pair, "=")
		field = strings.TrimSpace(field)
		if !ok || field == "" || path == "" {
			return nil, fmt.Errorf("invalid --secret-file %q: use field=path", pair)
		}
		var raw []byte
		var err error
		if path == "-" {
			if stdinUsed {
				return nil, fmt.Errorf("only one --secret-file can read standard input")
			}
			stdinUsed = true
			raw, err = io.ReadAll(cmd.InOrStdin())
		} else {
			raw, err = os.ReadFile(path)
		}
		if err != nil {
			return nil, fmt.Errorf("reading the secret for %s: %w", field, err)
		}
		value := strings.TrimRight(string(raw), "\r\n")
		if value == "" {
			return nil, fmt.Errorf("the secret file for %s is empty", field)
		}
		out[field] = value
	}
	return out, nil
}

// channelConfig merges --webhook-url, --config and --secret-file into one config.
// It is empty when none of them was given.
func channelConfig(cmd *cobra.Command) (map[string]string, error) {
	pairs, _ := cmd.Flags().GetStringArray("config")
	files, _ := cmd.Flags().GetStringArray("secret-file")
	cfg, err := parseConfig(pairs)
	if err != nil {
		return nil, err
	}
	secrets, err := readSecrets(cmd, files)
	if err != nil {
		return nil, err
	}
	for k, v := range secrets {
		cfg[k] = v
	}
	if webhook, _ := cmd.Flags().GetString("webhook-url"); webhook != "" {
		if _, dup := cfg["webhook_url"]; dup {
			return nil, fmt.Errorf("webhook_url was given twice: use --webhook-url or --secret-file webhook_url=<path>, not both")
		}
		cfg["webhook_url"] = webhook
	}
	return cfg, nil
}

func addConfigFlags(c *cobra.Command) {
	c.Flags().StringArray("config", nil, "Public setting as key=value (repeatable), for example region=eu or severity=critical")
	c.Flags().StringArray("secret-file", nil, "Secret setting as field=path (repeatable); the file holds only the secret, - reads standard input")
}

func notificatorCmd() *cobra.Command {
	nCmd := &cobra.Command{
		Use:     "notificator",
		Aliases: []string{"channel"},
		Short:   "Manage alert notification channels (email, Slack, Discord, PagerDuty, Squadcast, Better Stack, signed webhook, Teams, Telegram)",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List notification channels",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching notificators...")
			s.Start()
			resp, err := client.Get("/triggers/notificators/")
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var items []notificatorOut
			if err := json.Unmarshal(resp, &items); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Notificators", []string{"ID", "Name", "Type", "Destination", "Enabled"})
			for _, n := range items {
				t.AddRow(n.ID, n.Name, n.Type, n.destination(), cmdutil.YesNo(n.Enabled))
			}
			t.Render()
			return nil
		},
	}

	showCmd := &cobra.Command{
		Use:   "show <notificator_id>",
		Short: "Show a notification channel",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching notificator...")
			s.Start()
			resp, err := client.Get("/triggers/notificators/" + args[0])
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			return renderNotificator("Notificator", resp)
		},
	}

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a notification channel",
		Long: `Create a notification channel. Email channels always notify the address of the
account that creates them. The other types take public settings with --config
key=value and secrets (a webhook URL, a routing key, a bot token) from a file
with --secret-file field=path, so that a secret never shows in the shell history
or in the process list. A path of - reads it from standard input. Run
'cubecli alert channel types' to see the types and the settings each one takes.
Slack and Discord also accept --webhook-url.`,
		Example: `  cubecli alert notificator create --name me --type email
  cubecli alert notificator create --name ops --type slack --webhook-url https://hooks.slack.com/services/...
  cubecli alert notificator create --name oncall --type pagerduty --config region=eu --config severity=critical --secret-file routing_key=./routing-key.txt
  cubecli alert notificator create --name hook --type signed_webhook --secret-file webhook_url=./url.txt`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			name, _ := cmd.Flags().GetString("name")
			typ, _ := cmd.Flags().GetString("type")
			disabled, _ := cmd.Flags().GetBool("disabled")
			cfg, err := channelConfig(cmd)
			if err != nil {
				return err
			}

			body := map[string]interface{}{
				"name":    name,
				"type":    typ,
				"enabled": !disabled,
			}
			if len(cfg) > 0 {
				body["config"] = cfg
			}

			s := output.NewSpinner("Creating notificator...")
			s.Start()
			resp, err := client.Post("/triggers/notificators/", body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			if err := renderNotificator("Notificator Created", resp); err != nil {
				return err
			}
			printSigningSecret(resp)
			output.PrintSuccess("Notificator created successfully")
			return nil
		},
	}
	createCmd.Flags().StringP("name", "n", "", "Name")
	createCmd.Flags().String("type", "", "Type: email, slack, discord, pagerduty, squadcast, betterstack, signed_webhook, teams or telegram")
	createCmd.Flags().String("webhook-url", "", "Webhook URL (slack and discord); it shows in the shell history, prefer --secret-file webhook_url=<path>")
	addConfigFlags(createCmd)
	createCmd.Flags().Bool("disabled", false, "Create it disabled")
	_ = createCmd.MarkFlagRequired("name")
	_ = createCmd.MarkFlagRequired("type")

	updateCmd := &cobra.Command{
		Use:   "update <notificator_id>",
		Short: "Update a notification channel",
		Long: `Update a notification channel. Only what you pass changes: a secret you leave out
keeps its current value. See 'cubecli alert notificator create --help' for
--config and --secret-file.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				v, _ := cmd.Flags().GetString("name")
				body["name"] = v
			}
			cfg, err := channelConfig(cmd)
			if err != nil {
				return err
			}
			if len(cfg) > 0 {
				body["config"] = cfg
			}
			if cmd.Flags().Changed("enabled") {
				v, _ := cmd.Flags().GetBool("enabled")
				body["enabled"] = v
			}
			if len(body) == 0 {
				return fmt.Errorf("at least one of --name, --config, --secret-file, --webhook-url or --enabled must be specified")
			}

			s := output.NewSpinner("Updating notificator...")
			s.Start()
			resp, err := client.Put("/triggers/notificators/"+args[0], body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Notificator updated successfully")
			return nil
		},
	}
	updateCmd.Flags().StringP("name", "n", "", "New name")
	updateCmd.Flags().String("webhook-url", "", "New webhook URL (slack and discord); it shows in the shell history, prefer --secret-file webhook_url=<path>")
	addConfigFlags(updateCmd)
	updateCmd.Flags().Bool("enabled", true, "Enable or disable (--enabled=false)")

	deleteCmd := &cobra.Command{
		Use:   "delete <notificator_id>",
		Short: "Delete a notification channel (it must not be used by any alert)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this notificator?") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting notificator...")
			s.Start()
			resp, err := client.Delete("/triggers/notificators/" + args[0])
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Notificator deleted successfully")
			return nil
		},
	}
	deleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	rotateCmd := &cobra.Command{
		Use:   "rotate-secret <notificator_id>",
		Short: "Rotate the signing secret of a signed webhook channel",
		Long: `Create a new signing secret for a signed_webhook channel. The new secret is shown
once; the previous one keeps signing for 24 hours so that the receiver can switch
without losing deliveries. Only signed_webhook channels have a signing secret.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Rotate the signing secret of this channel?") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Rotating the signing secret...")
			s.Start()
			resp, err := client.Post("/triggers/notificators/"+args[0]+"/rotate-secret", nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			printSigningSecret(resp)
			output.PrintSuccess("Signing secret rotated; the previous one stays valid for 24 hours")
			return nil
		},
	}
	rotateCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	nCmd.AddCommand(listCmd, showCmd, createCmd, updateCmd, deleteCmd, rotateCmd, typesCmd())
	return nCmd
}

// channelTypesOut is the shape of GET /triggers/notificators/types.
type channelTypesOut struct {
	Version int `json:"version"`
	Types   []struct {
		ID              string `json:"id"`
		Group           string `json:"group"`
		SupportsResolve bool   `json:"supports_resolve"`
		Test            struct {
			Steps           int  `json:"steps"`
			MayNotifyOncall bool `json:"may_notify_oncall"`
		} `json:"test"`
		Fields []struct {
			Name      string   `json:"name"`
			Secret    bool     `json:"secret"`
			Required  bool     `json:"required"`
			Enum      []string `json:"enum"`
			Generated bool     `json:"generated"`
		} `json:"fields"`
	} `json:"types"`
}

func typesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "types",
		Short: "List the channel types and the settings each one takes",
		Long: `List the types of notification channel, whether they close the incident when the
alert recovers, how a test behaves and the settings of each type. A setting marked
with * is required and one marked (secret) goes in a file with --secret-file.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching channel types...")
			s.Start()
			resp, err := client.Get("/triggers/notificators/types")
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var out channelTypesOut
			if err := json.Unmarshal(resp, &out); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Channel Types", []string{"Type", "Group", "Resolves", "Test", "Settings"})
			for _, ty := range out.Types {
				var fields []string
				for _, f := range ty.Fields {
					if f.Generated {
						continue
					}
					label := f.Name
					if f.Required {
						label += "*"
					}
					if f.Secret {
						label += " (secret)"
					}
					if len(f.Enum) > 0 {
						label += " [" + strings.Join(f.Enum, "|") + "]"
					}
					fields = append(fields, label)
				}
				test := "1 step"
				if ty.Test.Steps > 1 {
					test = fmt.Sprintf("%d steps", ty.Test.Steps)
				}
				if ty.Test.MayNotifyOncall {
					test += ", may page on-call"
				}
				t.AddRow(ty.ID, ty.Group, cmdutil.YesNo(ty.SupportsResolve), test, strings.Join(fields, ", "))
			}
			t.Render()
			return nil
		},
	}
}

// printSigningSecret shows the signing secret of a signed webhook once, when the
// response carries one.
func printSigningSecret(resp json.RawMessage) {
	var r struct {
		SigningSecret string `json:"signing_secret"`
	}
	if err := json.Unmarshal(resp, &r); err != nil || r.SigningSecret == "" {
		return
	}
	output.PrintWarning("Signing secret (shown only now, store it): " + r.SigningSecret)
}

func renderNotificator(title string, resp json.RawMessage) error {
	var n notificatorOut
	if err := json.Unmarshal(resp, &n); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	t := output.NewTable(title, []string{"Field", "Value"})
	t.AddRow("ID", n.ID)
	t.AddRow("Name", n.Name)
	t.AddRow("Type", n.Type)
	t.AddRow("Destination", n.destination())
	t.AddRow("Enabled", cmdutil.YesNo(n.Enabled))
	t.Render()
	return nil
}
