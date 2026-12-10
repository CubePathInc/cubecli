package auth

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	internalConfig "github.com/CubePathInc/cubecli/internal/config"
	"github.com/CubePathInc/cubecli/internal/oauth"
	"github.com/spf13/cobra"
)

func newTokenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "token [profile]",
		Short: "Print the API access token of a profile",
		Long: `Print the API access token of a profile, so other tools (Terraform, OpenTofu,
scripts, SDKs) can authenticate as that profile without reading the config file.

For an API token profile it prints the stored token. For a browser login it
prints a valid access token, refreshing the session first when it has expired
or is about to. Use --min-validity to make sure the token lasts long enough for
a long-running job: a token that expires sooner is refreshed.

Without a profile name, CUBE_API_TOKEN is printed when it is set (as it
overrides every profile); otherwise the active profile is used.

The token is a secret: avoid printing it to a terminal that is recorded.`,
		Example: `  cubecli auth token
  cubecli auth token personal
  CUBE_API_TOKEN="$(cubecli auth token work --min-validity 15m)" tofu apply`,
		Args: cobra.MaximumNArgs(1),
		RunE: runTokenCmd,
	}
	cmd.Flags().Duration("min-validity", 0, "Refresh a browser session token that expires sooner than this (e.g. 15m)")
	return cmd
}

// tokenResult is what `auth token` prints in --json.
type tokenResult struct {
	Profile   string     `json:"profile"`
	Auth      string     `json:"auth"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func runTokenCmd(cmd *cobra.Command, args []string) error {
	minValidity, _ := cmd.Flags().GetDuration("min-validity")
	if minValidity < 0 {
		return fmt.Errorf("--min-validity cannot be negative")
	}
	explicit, err := explicitProfileName(cmd, args)
	if err != nil {
		return err
	}

	res, err := resolveToken(cmd, explicit, minValidity)
	if err != nil {
		return err
	}

	if cmdutil.IsJSON(cmd) {
		b, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), string(b))
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), res.Token)
	return err
}

// explicitProfileName returns the profile named by the positional argument or
// --profile, or "" when none was named.
func explicitProfileName(cmd *cobra.Command, args []string) (string, error) {
	flagName, _ := cmd.Flags().GetString("profile")
	if len(args) == 0 {
		return flagName, nil
	}
	name := strings.TrimSpace(args[0])
	if name == "" {
		return "", fmt.Errorf("profile name cannot be empty")
	}
	if flagName != "" && flagName != name {
		return "", fmt.Errorf("conflicting profile names: %q and --profile %q", name, flagName)
	}
	return name, nil
}

func resolveToken(cmd *cobra.Command, explicit string, minValidity time.Duration) (*tokenResult, error) {
	if env := os.Getenv("CUBE_API_TOKEN"); env != "" && explicit == "" {
		return &tokenResult{Profile: "env", Auth: "token", Token: env}, nil
	}

	cfg := internalConfig.LoadOrEmpty()
	name := cfg.ActiveProfileName(explicit)
	p, ok := cfg.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("profile %q not found: run 'cubecli login %s'", name, name)
	}

	switch p.AuthMethod() {
	case "token":
		return &tokenResult{Profile: name, Auth: "token", Token: p.APIToken}, nil
	case "oauth":
		return oauthToken(cmd, name, p, minValidity)
	default:
		return nil, fmt.Errorf("profile %q has no credentials: run 'cubecli login %s'", name, name)
	}
}

func oauthToken(cmd *cobra.Command, name string, p *internalConfig.Profile, minValidity time.Duration) (*tokenResult, error) {
	if !oauth.ResourceIsAPI(p.OAuth.Resource, internalConfig.APIURL(p)) {
		return nil, fmt.Errorf("profile %q uses a browser login that the CubePath API does not accept yet; log it in with an API token: cubecli login %s --token", name, name)
	}

	ts := oauth.NewTokenSource(name, p.OAuth)
	token, err := ts.Token()
	if err != nil {
		return nil, err
	}
	if minValidity > 0 && time.Until(ts.ExpiresAt()) < minValidity {
		if token, err = ts.Refresh(token); err != nil {
			return nil, err
		}
	}

	expires := ts.ExpiresAt()
	if minValidity > 0 && time.Until(expires) < minValidity {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: the token of profile %q expires at %s, sooner than --min-validity %s\n",
			name, expires.Local().Format(time.RFC3339), minValidity)
	}
	return &tokenResult{Profile: name, Auth: "oauth", Token: token, ExpiresAt: &expires}, nil
}
