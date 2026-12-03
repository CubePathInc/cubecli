package cdn

import (
	"encoding/json"
	"fmt"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

type zoneProtection struct {
	BotProtection *struct {
		Mode       string `json:"mode"`
		AICrawlers string `json:"ai_crawlers"`
	} `json:"bot_protection"`
	Security *struct {
		Level          string `json:"level"`
		LevelEffective string `json:"level_effective"`
	} `json:"security"`
}

func printBotProtection(resp json.RawMessage) error {
	var z zoneProtection
	if err := json.Unmarshal(resp, &z); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	if z.BotProtection == nil {
		output.PrintSuccess("Zone updated")
		return nil
	}
	fmt.Printf("Bot protection: %s\n  AI crawlers: %s\n", z.BotProtection.Mode, z.BotProtection.AICrawlers)
	return nil
}

func printSecurityLevel(resp json.RawMessage) error {
	var z zoneProtection
	if err := json.Unmarshal(resp, &z); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	if z.Security == nil {
		output.PrintSuccess("Zone updated")
		return nil
	}
	fmt.Printf("Security level: %s\n", z.Security.Level)
	if z.Security.LevelEffective != "" && z.Security.LevelEffective != z.Security.Level {
		fmt.Printf("  Effective:    %s\n", z.Security.LevelEffective)
	}
	return nil
}

// addBotProtectionCmd wires `cdn bot-protection <zone> --mode ... [--ai-crawlers ...]`.
func addBotProtectionCmd(parent *cobra.Command) {
	cmd := &cobra.Command{
		Use:   "bot-protection <zone_uuid>",
		Short: "Set the bot protection mode and the AI crawler policy of a zone",
		Long: `Bot protection spots automated clients by their request fingerprint (tool user
agents, headless browsers, missing browser headers). Verified search engine
and monitoring crawlers are never touched.

Modes:
  off        nothing is done (default)
  log        requests that would be acted on are only recorded (see "cdn events --action monitored")
  challenge  suspicious requests get the JavaScript challenge
  block      suspicious requests are refused

The challenge answers HTTP 503 to clients that cannot run JavaScript (APIs,
mobile apps, webhooks). Try "log" first and except those requests with a WAF
rule of type bypass and {"skip": ["bot_protection"]}.

--ai-crawlers block refuses the known AI training and scraping crawlers.`,
		Example: `  cubecli cdn bot-protection <zone_uuid> --mode log
  cubecli cdn bot-protection <zone_uuid> --mode challenge --ai-crawlers block
  cubecli cdn bot-protection <zone_uuid> --mode off`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f := cmd.Flags()
			bp := map[string]interface{}{}
			if f.Changed("mode") {
				v, _ := f.GetString("mode")
				switch v {
				case "off", "log", "challenge", "block":
				default:
					return fmt.Errorf("--mode must be off, log, challenge or block")
				}
				bp["mode"] = v
			}
			if f.Changed("ai-crawlers") {
				v, _ := f.GetString("ai-crawlers")
				if v != "allow" && v != "block" {
					return fmt.Errorf("--ai-crawlers must be allow or block")
				}
				bp["ai_crawlers"] = v
			}
			if len(bp) == 0 {
				return fmt.Errorf("give --mode or --ai-crawlers")
			}
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Updating bot protection...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/cdn/zones/%s", args[0]), map[string]interface{}{"bot_protection": bp})
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			return printBotProtection(resp)
		},
	}
	cmd.Flags().String("mode", "", "off, log, challenge or block")
	cmd.Flags().String("ai-crawlers", "", "allow or block the known AI crawlers")
	parent.AddCommand(cmd)
}

// addSecurityLevelCmd wires `cdn security-level <zone> --level ...`.
func addSecurityLevelCmd(parent *cobra.Command) {
	cmd := &cobra.Command{
		Use:   "security-level <zone_uuid>",
		Short: "Set the security level (IP reputation) of a zone",
		Long: `The security level applies shared reputation lists to the zone:
  off     nothing (default)
  low     refuse IPs on the FireHOL level 1 list
  medium  low, plus a challenge for Tor exit nodes and repeat offenders
  high    medium, plus a challenge for hosting networks (verified crawlers excepted)

A challenge answers HTTP 503 to clients that cannot run JavaScript (APIs, apps,
webhooks). Except them with a WAF rule of type bypass and {"skip": ["reputation"]}.
The under attack mode is not a level: use "cdn under-attack".`,
		Example: `  cubecli cdn security-level <zone_uuid> --level low
  cubecli cdn security-level <zone_uuid> --level off`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			level, _ := cmd.Flags().GetString("level")
			switch level {
			case "off", "low", "medium", "high":
			default:
				return fmt.Errorf("--level must be off, low, medium or high")
			}
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Updating security level...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/cdn/zones/%s", args[0]), map[string]interface{}{"security": map[string]interface{}{"level": level}})
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			return printSecurityLevel(resp)
		},
	}
	cmd.Flags().String("level", "", "off, low, medium or high")
	cmd.MarkFlagRequired("level")
	parent.AddCommand(cmd)
}
