// Package spot holds the organization-wide commands of the spot instances: interruptions,
// capacity and the webhook event rules. The spot block of one server is "cubecli vps spot".
package spot

import (
	"github.com/spf13/cobra"
)

func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "spot",
		Short: "Spot instances: interruptions, capacity and event rules",
		Long: `Spot instances run on spare capacity at a lower price (plans ending in .spot) and can
be interrupted: the server gets a notice, then is deleted. This group lists those
interruptions, shows which spot plans can be ordered and how often they were
interrupted, and manages the rules that send the spot events to a signed webhook
or a Slack/Discord channel.

The spot block of one server is "cubecli vps spot <id>".`,
	}
	cmd.AddCommand(interruptionsCmd(), capacityCmd(), rulesCmd())
	return cmd
}
