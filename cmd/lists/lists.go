package lists

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func NewCmd() *cobra.Command {
	listsCmd := &cobra.Command{
		Use:     "lists",
		Aliases: []string{"list", "managed-list"},
		Short:   "Manage Managed Lists (IP lists used by CDN rules, DDoS profiles, API tokens and managed databases)",
		Long: `Managed Lists are generic lists of IPs and CIDR prefixes of your organization.
A list only holds values: it blocks or allows depending on where you use it,
a CDN firewall rule or the protection profile of a DDoS-protected address.

Customer lists hold IPs and prefixes only. Countries and ASNs are chosen
directly in the rules. The lists CubePath keeps up to date (cp-*) show up in
the listing, can be used in rules, and never show their entries.

A list that a rule or a protection profile uses cannot be deleted, and a change
to its entries is checked against each use. The older
"ddos-mitigation prefix-list" commands keep working on the same lists.`,
	}

	listsCmd.AddCommand(listCmd(), showCmd(), createCmd(), updateCmd(), deleteCmd(), itemsCmd())
	return listsCmd
}

type listOut struct {
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Kind        string  `json:"kind"`
	Origin      string  `json:"origin"`
	IsGlobal    bool    `json:"is_global"`
	Status      string  `json:"status"`
	Entries     int     `json:"entries_count"`
	UpdatedAt   string  `json:"updated_at"`
	UsedInCount *int    `json:"used_in_count"`
}

func used(n *int) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(*n)
}

func listCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your lists and the CubePath ones",
		Example: `  cubecli lists list
  cubecli lists list --kind ip --query office`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			if v, _ := cmd.Flags().GetString("kind"); v != "" {
				q.Set("kind", v)
			}
			if v, _ := cmd.Flags().GetString("query"); v != "" {
				q.Set("q", v)
			}
			path := "/lists"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			resp, err := fetch(cmd, "Fetching lists...", path)
			if err != nil || resp == nil {
				return err
			}
			var r struct {
				Lists []listOut `json:"lists"`
			}
			if err := json.Unmarshal(resp, &r); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Lists", []string{"UUID", "Name", "Kind", "Origin", "Entries", "Used in", "Updated"})
			for _, l := range r.Lists {
				name := l.Name
				if l.IsGlobal {
					name += " (CubePath)"
				}
				t.AddRow(l.UUID, name, l.Kind, l.Origin, strconv.Itoa(l.Entries), used(l.UsedInCount), l.UpdatedAt)
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().String("kind", "", "Only lists of this kind: ip, asn or country")
	cmd.Flags().StringP("query", "q", "", "Part of the name")
	return cmd
}

func showCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "show <uuid>",
		Aliases: []string{"get"},
		Short:   "Show a list and where it is used",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := fetch(cmd, "Fetching list...", "/lists/"+url.PathEscape(args[0]))
			if err != nil || resp == nil {
				return err
			}
			var l struct {
				listOut
				UsedIn []map[string]interface{} `json:"used_in"`
			}
			if err := json.Unmarshal(resp, &l); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			desc := "-"
			if l.Description != nil && *l.Description != "" {
				desc = *l.Description
			}
			t := output.NewTable("List", []string{"Field", "Value"})
			t.AddRow("UUID", l.UUID)
			t.AddRow("Name", l.Name)
			t.AddRow("Description", desc)
			t.AddRow("Kind", l.Kind)
			t.AddRow("Origin", l.Origin)
			t.AddRow("CubePath list", cmdutil.YesNo(l.IsGlobal))
			t.AddRow("Status", l.Status)
			t.AddRow("Entries", strconv.Itoa(l.Entries))
			t.AddRow("Updated", l.UpdatedAt)
			t.Render()

			u := output.NewTable("Uses", []string{"Type", "Where", "Detail"})
			for _, x := range l.UsedIn {
				switch x["type"] {
				case "cdn_rule":
					u.AddRow("CDN rule", str(x["zone_name"])+" / "+str(x["rule_name"]), "rule "+str(x["rule_uuid"])+", enabled: "+str(x["enabled"]))
				case "ddos_profile":
					u.AddRow("DDoS profile", str(x["network"]), str(x["mode"]))
				case "api_token":
					if x["token_id"] == nil {
						u.AddRow("API token", "(not visible to you)", "")
					} else {
						u.AddRow("API token", str(x["name"]), "token "+str(x["token_id"]))
					}
				case "managed_database":
					u.AddRow("Managed database", str(x["name"]), str(x["engine"])+", "+str(x["uuid"]))
				default:
					b, _ := json.Marshal(x)
					u.AddRow(str(x["type"]), string(b), "")
				}
			}
			u.Render()
			return nil
		},
	}
}

func str(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

func createCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a list of IPs or prefixes",
		Long: `Create a list. The name has lowercase letters, digits and underscore (1 to 50
characters) and is unique in your organization. The first entries can be given
as arguments after the name, with --file (one per line, "-" for stdin) or both.`,
		Example: `  cubecli lists create office --description "Office IPs"
  cubecli lists create scanners 203.0.113.7 198.51.100.0/24
  cubecli lists create blocked --file ips.txt`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectItems(cmd, args[1:])
			if err != nil {
				return err
			}
			body := map[string]interface{}{"name": args[0], "kind": "ip", "items": items}
			if cmd.Flags().Changed("description") {
				d, _ := cmd.Flags().GetString("description")
				body["description"] = d
			}
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Creating list...")
			s.Start()
			resp, err := client.Post("/lists", body)
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var r struct {
				Detail string `json:"detail"`
				UUID   string `json:"uuid"`
			}
			_ = json.Unmarshal(resp, &r)
			if r.Detail == "" {
				r.Detail = "List created"
			}
			output.PrintSuccess(r.Detail)
			if r.UUID != "" {
				output.PrintInfo("UUID: " + r.UUID)
			}
			return nil
		},
	}
	cmd.Flags().StringP("description", "d", "", "Description")
	addItemFlags(cmd)
	return cmd
}

func updateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <uuid>",
		Short: "Rename a list or change its description",
		Long: `Rename a list or change its description. Where the list is used keeps working
under the new name. An empty --description clears it.`,
		Example: `  cubecli lists update <uuid> --name office_vpn
  cubecli lists update <uuid> --description ""`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				v, _ := cmd.Flags().GetString("name")
				body["name"] = v
			}
			if cmd.Flags().Changed("description") {
				v, _ := cmd.Flags().GetString("description")
				if v == "" {
					body["description"] = nil
				} else {
					body["description"] = v
				}
			}
			if len(body) == 0 {
				return fmt.Errorf("nothing to update: pass --name and/or --description")
			}
			client := cmdutil.GetClient(cmd)
			return cmdutil.RunDetail(cmd, "Updating list...", "List updated", func() (json.RawMessage, error) {
				return client.Patch("/lists/"+url.PathEscape(args[0]), body)
			})
		},
	}
	cmd.Flags().String("name", "", "New name")
	cmd.Flags().StringP("description", "d", "", "New description (empty clears it)")
	return cmd
}

func deleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "delete <uuid>",
		Aliases: []string{"rm"},
		Short:   "Delete a list and its entries",
		Long: `Delete a list and its entries. A list that a CDN rule or a protection profile
uses cannot be deleted: the error says where it is used.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this list and all its entries?") {
				output.PrintWarning("Aborted")
				return nil
			}
			client := cmdutil.GetClient(cmd)
			return cmdutil.RunDetail(cmd, "Deleting list...", "List deleted", func() (json.RawMessage, error) {
				return client.Delete("/lists/" + url.PathEscape(args[0]))
			})
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

func fetch(cmd *cobra.Command, spin, path string) (json.RawMessage, error) {
	client := cmdutil.GetClient(cmd)
	s := output.NewSpinner(spin)
	s.Start()
	resp, err := client.Get(path)
	s.Stop()
	if err != nil {
		return nil, err
	}
	if cmdutil.IsJSON(cmd) {
		return nil, output.PrintJSON(json.RawMessage(resp))
	}
	return resp, nil
}
