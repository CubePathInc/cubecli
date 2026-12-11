package cdn

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/gqlread"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

var securityTopBy = gqlread.SecurityTopBy()

// addSecurityTopCmd wires `cdn security-top <zone_uuid> --by ...`.
func addSecurityTopCmd(parent *cobra.Command) {
	cmd := &cobra.Command{
		Use:   "security-top <zone_uuid>",
		Short: "Rank the security events of a zone by reason, rule, IP, ASN, country, path, user agent, PoP or JA4",
		Long: `Count the blocked, challenged, monitored and rate limited requests of a zone
grouped by one dimension. Events are kept for 30 days. Grouping by ip,
user_agent or ja4 needs the permission to see visitor data.`,
		Example: `  cubecli cdn security-top <zone_uuid> --by reason --minutes 1440
  cubecli cdn security-top <zone_uuid> --by asn --limit 10 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f := cmd.Flags()
			by, _ := f.GetString("by")
			ok := false
			for _, v := range securityTopBy {
				ok = ok || v == by
			}
			if !ok {
				return fmt.Errorf("--by must be one of %s", strings.Join(securityTopBy, ", "))
			}
			minutes, _ := f.GetInt("minutes")
			limit, _ := f.GetInt("limit")
			if minutes < 1 || minutes > 43200 {
				return fmt.Errorf("--minutes must be 1 to 43200")
			}
			if limit < 1 || limit > 100 {
				return fmt.Errorf("--limit must be 1 to 100")
			}
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Fetching security analytics...")
			s.Start()
			var rules *gqlread.Rules
			var err error
			if by == "rule" {
				// The label of a rule is its name, which only the zone's rules know.
				rules, err = gqlread.LoadRules(client, args[0])
			}
			var resp json.RawMessage
			if err == nil {
				resp, err = gqlread.SecurityTop(cmd.Context(), client, args[0], minutes, by, limit, rules)
			}
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var r struct {
				Data []struct {
					Key         string `json:"key"`
					Label       string `json:"label"`
					Events      int64  `json:"events"`
					Blocked     int64  `json:"blocked"`
					Challenged  int64  `json:"challenged"`
					Monitored   int64  `json:"monitored"`
					RateLimited int64  `json:"rate_limited"`
				} `json:"data"`
			}
			if err := json.Unmarshal(resp, &r); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Security events by "+by, []string{"Key", "Events", "Blocked", "Challenged", "Monitored", "Rate limited"})
			for _, row := range r.Data {
				name := row.Key
				if row.Label != "" && row.Label != row.Key {
					name = row.Label + " (" + row.Key + ")"
				}
				t.AddRow(safe(name), strconv.FormatInt(row.Events, 10), strconv.FormatInt(row.Blocked, 10), strconv.FormatInt(row.Challenged, 10),
					strconv.FormatInt(row.Monitored, 10), strconv.FormatInt(row.RateLimited, 10))
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().String("by", "reason", "Group by: "+strings.Join(securityTopBy, ", "))
	cmd.Flags().IntP("minutes", "m", 60, "Time range in minutes (1 to 43200)")
	cmd.Flags().IntP("limit", "l", 20, "Rows to return (1 to 100)")
	parent.AddCommand(cmd)
}
