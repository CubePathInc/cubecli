package vps

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// SpotNoticeExitCode is the exit status of "vps spot" while an interruption notice is open.
const SpotNoticeExitCode = 3

// now is the clock of the countdown, replaced in tests.
var now = time.Now

type spotBlock struct {
	Interruption *struct {
		ID         string `json:"id"`
		Action     string `json:"action"`
		NoticeAt   string `json:"notice_at"`
		ActionAt   string `json:"action_at"`
		HardStopAt string `json:"hard_stop_at"`
	} `json:"interruption"`
	InterruptionRisk string `json:"interruption_risk"`
}

// risk is the interruption risk, normal when the API sent none.
func (b *spotBlock) risk() string {
	if b == nil || b.InterruptionRisk == "" {
		return "normal"
	}
	return b.InterruptionRisk
}

// summary is the Spot column of "vps list": "-" for a regular server.
func (b *spotBlock) summary() string {
	switch {
	case b == nil:
		return "-"
	case b.Interruption != nil:
		return "spot, interruption at " + b.Interruption.ActionAt
	case b.risk() == "elevated":
		return "spot, risk elevated"
	}
	return "spot"
}

// countdown is the time left until the ISO 8601 time at, as "1m 23s" ("now" once it passed).
func countdown(at string, ref time.Time) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "-"
	}
	d := t.Sub(ref).Round(time.Second)
	if d <= 0 {
		return "now"
	}
	if d >= time.Minute {
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

func addSpotCmd(parent *cobra.Command) {
	spotCmd := &cobra.Command{
		Use:   "spot <vps_id>",
		Short: "Show the spot block of a VPS: interruption notice and risk",
		Long: `Show the spot block of a spot VPS: the interruption notice in progress, if any,
and the interruption risk (normal or elevated).

When a notice is open the server is deleted at "Action at" (a graceful ACPI
shutdown is sent then) and at the latest at "Hard stop at". In that case the
command exits with status 3, so a script can tell it apart from "no notice" (0)
and from errors (1):

  cubecli vps spot 12345 --json > /dev/null; [ $? -eq 3 ] && ./fail-over.sh

Fails if the server is not a spot instance. See the full history with
"cubecli spot interruptions --vps <id>".`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching spot status...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/vps/%d/spot", vpsID))
			s.Stop()
			if err != nil {
				return err
			}

			var block spotBlock
			if err := json.Unmarshal(resp, &block); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			noticed := block.Interruption != nil

			if cmdutil.IsJSON(cmd) {
				if err := output.PrintJSON(json.RawMessage(resp)); err != nil {
					return err
				}
			} else {
				t := output.NewTable("Spot", []string{"Field", "Value"})
				t.AddRow("VPS", strconv.Itoa(vpsID))
				t.AddRow("Interruption risk", block.InterruptionRisk)
				if noticed {
					i := block.Interruption
					t.AddRow("Interruption", i.ID)
					t.AddRow("Action", i.Action)
					t.AddRow("Notice at", i.NoticeAt)
					t.AddRow("Action at", fmt.Sprintf("%s (in %s)", i.ActionAt, countdown(i.ActionAt, now())))
					t.AddRow("Hard stop at", i.HardStopAt)
				} else {
					t.AddRow("Interruption", "none")
				}
				t.Render()
				if noticed {
					output.PrintWarning("This server will be deleted at " + block.Interruption.ActionAt + " (UTC). Save your work now.")
				}
			}
			if noticed {
				return &cmdutil.ExitError{Code: SpotNoticeExitCode}
			}
			return nil
		},
	}
	parent.AddCommand(spotCmd)
}
