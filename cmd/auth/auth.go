package auth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	mcpcmd "github.com/CubePathInc/cubecli/cmd/mcp"
	orgcmd "github.com/CubePathInc/cubecli/cmd/org"
	skillscmd "github.com/CubePathInc/cubecli/cmd/skills"
	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	internalConfig "github.com/CubePathInc/cubecli/internal/config"
	"github.com/CubePathInc/cubecli/internal/mcp"
	"github.com/CubePathInc/cubecli/internal/oauth"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/CubePathInc/cubecli/internal/skills"
	"github.com/spf13/cobra"
)

// tokensPage is where API tokens are created in the dashboard.
const tokensPage = "https://my.cubepath.com/organization/tokens"

// NewCmd returns the `auth` command group.
func NewCmd() *cobra.Command {
	authCmd := &cobra.Command{
		Use:   "auth",
		Short: "Log in, log out and inspect credentials",
	}
	authCmd.AddCommand(NewLoginCmd(), NewLogoutCmd(), newStatusCmd())
	return authCmd
}

// NewLoginCmd returns `login`, registered both at the root and under `auth`.
func NewLoginCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "login [profile]",
		Short: "Log in to CubePath and store the credentials in a profile",
		Long: `Log in to CubePath and store the credentials in a profile.

cubecli login signs you in through the browser when the CubePath API supports
it; otherwise it asks for an API token, which you create at
https://my.cubepath.com/organization/tokens.

Browser sign-in opens the CubePath authorization page in your browser and
receives the result on a local 127.0.0.1 port. On a machine without a browser
(an SSH session, a server with no desktop) it prints that URL instead: open it
on any device, then paste the 127.0.0.1 URL the browser ends up on. This is
detected automatically; '--no-browser' forces it and '--no-browser=false'
forces opening a browser.

Each profile holds the credentials of one organization. Log in once per
organization and switch with 'cubecli profile use' or '--profile'.

Without a profile name, the active profile is used ('default' if none).

For CI and other non-interactive use, pass '--token' or set CUBE_API_TOKEN.`,
		Example: `  cubecli login
  cubecli login work
  cubecli login staging --api-url https://api.staging.cubepath.com
  cubecli login ci --token        # always use an API token`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := loginProfileName(cmd, args)
			if err != nil {
				return err
			}
			apiURL, _ := cmd.Flags().GetString("api-url")
			useToken, _ := cmd.Flags().GetBool("token")
			noBrowser := NoBrowser(cmd)
			makeActive, _ := cmd.Flags().GetBool("use")

			if useToken {
				return TokenLogin(cmd, name, apiURL, makeActive)
			}
			return BrowserLogin(cmd, name, apiURL, noBrowser, makeActive)
		},
	}
	cmd.Flags().String("api-url", "", "API URL for this profile (kept from the existing profile if omitted)")
	cmd.Flags().Bool("token", false, "Use an API token instead of the browser sign-in")
	cmd.Flags().Bool("no-browser", false, "For browser sign-in, print the authorization URL instead of opening a browser (automatic over SSH or without a desktop)")
	cmd.Flags().Bool("use", false, "Make this the active profile")
	cmd.Flags().Bool("skip-skills", false, "Do not offer to install the CubePath skills for AI agents")
	cmd.Flags().Bool("skip-mcp", false, "Do not offer to add the CubePath MCP server to AI agents")
	return cmd
}

// loginProfileName resolves the target profile: positional argument, then the
// global --profile flag, then CUBE_PROFILE / the active profile / "default".
func loginProfileName(cmd *cobra.Command, args []string) (string, error) {
	flagName, _ := cmd.Flags().GetString("profile")
	if len(args) == 1 {
		name := strings.TrimSpace(args[0])
		if name == "" {
			return "", fmt.Errorf("profile name cannot be empty")
		}
		if flagName != "" && flagName != name {
			return "", fmt.Errorf("conflicting profile names: %q and --profile %q", name, flagName)
		}
		return name, nil
	}
	return internalConfig.LoadOrEmpty().ActiveProfileName(flagName), nil
}

// NoBrowser resolves the --no-browser flag of a login command: what the user
// passed, otherwise whether this machine has no browser to open.
func NoBrowser(cmd *cobra.Command) bool {
	if cmd.Flags().Changed("no-browser") {
		v, _ := cmd.Flags().GetBool("no-browser")
		return v
	}
	return !oauth.HasLocalBrowser()
}

// LimitedAccessText tells a project collaborator what the session reaches.
const LimitedAccessText = "Limited to your projects ('cubecli project list') and to your level on each."

// BrowserLogin runs the OAuth login and stores the session in profile `name`.
func BrowserLogin(cmd *cobra.Command, name, apiURL string, noBrowser, makeActive bool) error {
	cfg := internalConfig.LoadOrEmpty()
	existing := cfg.Profiles[name]
	if apiURL == "" && existing != nil {
		apiURL = existing.APIURL
	}
	target := &internalConfig.Profile{APIURL: apiURL}
	baseURL := internalConfig.APIURL(target)

	out := cmd.OutOrStdout()
	if cmdutil.IsJSON(cmd) {
		// Keep stdout clean for the JSON result.
		out = cmd.ErrOrStderr()
	}
	fmt.Fprintf(out, "Logging in profile %q (%s)\n", name, baseURL)

	res, err := oauth.Login(cmd.Context(), oauth.LoginOptions{
		APIURL: baseURL,
		LookupClient: func(issuer string) string {
			return cfg.OAuthClients[issuer]
		},
		NoBrowser: noBrowser,
		In:        os.Stdin,
		Out:       out,
		ClientRegistered: func(issuer, clientID string) {
			_ = internalConfig.Update(func(c *internalConfig.Config) error {
				if c.OAuthClients == nil {
					c.OAuthClients = map[string]string{}
				}
				c.OAuthClients[issuer] = clientID
				return nil
			})
		},
	})
	if errors.Is(err, oauth.ErrBrowserLoginUnsupported) {
		if cmdutil.IsJSON(cmd) || !cmdutil.StdinIsTerminal() {
			return fmt.Errorf("browser login is not available yet: run 'cubecli login %s --token' with an API token from %s", name, tokensPage)
		}
		return TokenLogin(cmd, name, apiURL, makeActive)
	}
	if err != nil {
		return err
	}

	creds := &internalConfig.OAuthCredentials{
		Issuer:          res.Meta.Issuer,
		TokenEndpoint:   res.Meta.TokenEndpoint,
		RevokeEndpoint:  res.Meta.RevocationEndpoint,
		ClientID:        res.ClientID,
		Resource:        res.Resource,
		AccessToken:     res.Token.AccessToken,
		RefreshToken:    res.Token.RefreshToken,
		AccessExpiresAt: res.Token.ExpiresAt(),
		Scopes:          res.Token.Scopes(),
	}
	var limited bool
	creds.Email, creds.Organization, limited = whoami(baseURL, res.Token.AccessToken)

	var previous *internalConfig.OAuthCredentials
	var active string
	err = internalConfig.Update(func(c *internalConfig.Config) error {
		if c.Profiles == nil {
			c.Profiles = map[string]*internalConfig.Profile{}
		}
		if old := c.Profiles[name]; old != nil && old.OAuth != nil {
			previous = old.OAuth
		}
		c.Profiles[name] = &internalConfig.Profile{APIURL: apiURL, OAuth: creds}
		if c.OAuthClients == nil {
			c.OAuthClients = map[string]string{}
		}
		c.OAuthClients[res.Meta.Issuer] = res.ClientID
		if makeActive || c.CurrentProfile == "" {
			c.CurrentProfile = name
		}
		active = c.CurrentProfile
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	// A re-login into a different organization leaves the old grant alive on the
	// server. It is no longer reachable from here, so revoke it.
	if previous != nil && previous.RefreshToken != creds.RefreshToken {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = oauth.Revoke(ctx, previous.RevokeEndpoint, previous.ClientID, previous.RefreshToken, "refresh_token")
		cancel()
	}

	if cmdutil.IsJSON(cmd) {
		return output.PrintJSON(map[string]interface{}{
			"profile":      name,
			"auth":         "oauth",
			"email":        creds.Email,
			"organization": creds.Organization,
			"scopes":       creds.Scopes,
			"active":       active == name,
		})
	}

	switch {
	case creds.Email != "" && creds.Organization != "":
		output.PrintSuccess(fmt.Sprintf("Logged in as %s (%s), profile %q", creds.Email, creds.Organization, name))
	case creds.Email != "":
		output.PrintSuccess(fmt.Sprintf("Logged in as %s, profile %q", creds.Email, name))
	default:
		output.PrintSuccess(fmt.Sprintf("Logged in, profile %q", name))
	}
	if msg := accessNotice(name, hasWriteScope(creds.Scopes), limited); msg != "" {
		output.PrintWarning(msg)
	}
	if active == name {
		output.PrintInfo(fmt.Sprintf("Active profile: %s", name))
	} else {
		output.PrintInfo(fmt.Sprintf("Run 'cubecli profile use %s' to switch, or pass --profile %s", name, name))
	}
	warnEnvToken()
	offerSkills(cmd)
	offerMCP(cmd, baseURL)
	return nil
}

// TokenLogin asks for an API token, validates it and stores it in profile `name`.
func TokenLogin(cmd *cobra.Command, name, apiURL string, makeActive bool) error {
	cfg := internalConfig.LoadOrEmpty()
	existing := cfg.Profiles[name]
	if apiURL == "" && existing != nil {
		apiURL = existing.APIURL
	}

	fmt.Fprintf(cmd.ErrOrStderr(), "Create an API token at %s\n", tokensPage)
	fmt.Fprintf(cmd.ErrOrStderr(), "Enter the CubePath API token for profile %q: ", name)
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		return fmt.Errorf("failed to read input")
	}
	token := strings.TrimSpace(scanner.Text())
	if token == "" {
		return fmt.Errorf("API token cannot be empty")
	}

	profile := &internalConfig.Profile{APIToken: token, APIURL: apiURL}

	s := output.NewSpinner("Validating API token...")
	s.Start()
	client := api.NewClient(internalConfig.APIURL(profile), token)
	_, err := client.Get("/sshkey/user/sshkeys")
	var access tokenAccess
	if err == nil {
		access = probeAccess(client)
	}
	s.Stop()
	if err != nil {
		return err
	}

	var previous *internalConfig.OAuthCredentials
	var active string
	err = internalConfig.Update(func(c *internalConfig.Config) error {
		if c.Profiles == nil {
			c.Profiles = map[string]*internalConfig.Profile{}
		}
		if old := c.Profiles[name]; old != nil {
			previous = old.OAuth
		}
		c.Profiles[name] = profile
		if makeActive || c.CurrentProfile == "" {
			c.CurrentProfile = name
		}
		active = c.CurrentProfile
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	if previous != nil {
		RevokeSession(previous)
	}

	output.PrintSuccess(fmt.Sprintf("API token saved in profile %q", name))
	if text := access.Text(); text != "" {
		output.PrintInfo("Access: " + text)
		output.PrintInfo(LimitedTokenNote)
	}
	if active == name {
		output.PrintInfo(fmt.Sprintf("Active profile: %s", name))
	} else {
		output.PrintInfo(fmt.Sprintf("Run 'cubecli profile use %s' to switch", name))
	}
	warnEnvToken()
	offerSkills(cmd)
	offerMCP(cmd, internalConfig.APIURL(profile))
	return nil
}

// offerMCP asks once, after the first interactive login, whether to add the
// CubePath MCP server to the AI agents found on this machine.
func offerMCP(cmd *cobra.Command, apiURL string) {
	skip, _ := cmd.Flags().GetBool("skip-mcp")
	if skip || cmdutil.IsJSON(cmd) || !cmdutil.StdinIsTerminal() {
		return
	}
	if internalConfig.LoadOrEmpty().MCPPrompted {
		return
	}
	detected := mcp.Detected()
	if len(detected) == 0 {
		return
	}
	url := mcp.ResolveURL(cmd.Context(), apiURL)
	var pending []mcp.Client
	var names []string
	for _, c := range detected {
		if ok, _ := c.Configured(url); !ok {
			pending = append(pending, c)
			names = append(names, c.Name)
		}
	}
	markPrompted := func() {
		_ = internalConfig.Update(func(c *internalConfig.Config) error {
			c.MCPPrompted = true
			return nil
		})
	}
	if len(pending) == 0 {
		markPrompted()
		return
	}

	fmt.Println()
	ok := cmdutil.ConfirmDefaultYes(fmt.Sprintf("Add the CubePath MCP server to %s?", strings.Join(names, ", ")))
	markPrompted()
	if !ok {
		output.PrintInfo("You can add it later with 'cubecli mcp install'.")
		return
	}
	if err := mcpcmd.Install(cmd, pending, url); err != nil {
		output.PrintWarning(fmt.Sprintf("%v. Retry with 'cubecli mcp install'.", err))
	}
}

// offerSkills asks once, after the first interactive login, whether to install
// the CubePath skills for the AI agents found on this machine.
func offerSkills(cmd *cobra.Command) {
	skip, _ := cmd.Flags().GetBool("skip-skills")
	if skip || cmdutil.IsJSON(cmd) || !cmdutil.StdinIsTerminal() {
		return
	}
	if internalConfig.LoadOrEmpty().SkillsPrompted {
		return
	}
	targets := skills.DefaultTargets()
	if len(targets) == 0 {
		return // no agent here; ask again after one is installed
	}
	markPrompted := func() {
		_ = internalConfig.Update(func(c *internalConfig.Config) error {
			c.SkillsPrompted = true
			return nil
		})
	}
	var names []string
	for _, t := range targets {
		if dir, err := t.Dir(false); err == nil {
			if installed, _ := skills.List(dir); len(installed) > 0 {
				markPrompted() // already installed, 'cubecli skills update' keeps them current
				return
			}
		}
		names = append(names, t.Name)
	}

	fmt.Println()
	ok := cmdutil.ConfirmDefaultYes(fmt.Sprintf("Install the CubePath skills for your AI agents (%s)?", strings.Join(names, "; ")))
	markPrompted()
	if !ok {
		output.PrintInfo("You can install them later with 'cubecli skills install'.")
		return
	}
	if err := skillscmd.Run(cmd, targets, false, "", false); err != nil {
		output.PrintWarning(fmt.Sprintf("Could not install the skills: %v. Retry with 'cubecli skills install'.", err))
	}
}

// NewLogoutCmd returns `logout`, registered both at the root and under `auth`.
func NewLogoutCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout [profile]",
		Short: "Revoke the session of a profile and remove its credentials",
		Long: `Revoke the browser session of a profile on CubePath and remove its stored
credentials. The profile itself (name, API URL) is kept, so 'cubecli login
<profile>' logs it back in. Use 'cubecli profile delete' to remove it entirely.

API tokens are only removed locally: revoke them in the dashboard.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			all, _ := cmd.Flags().GetBool("all")
			if all && len(args) > 0 {
				return fmt.Errorf("pass a profile name or --all, not both")
			}

			var names []string
			if all {
				names = internalConfig.LoadOrEmpty().ProfileNames()
			} else {
				name, err := loginProfileName(cmd, args)
				if err != nil {
					return err
				}
				names = []string{name}
			}

			var revoke []*internalConfig.OAuthCredentials
			var loggedOut []string
			err := internalConfig.Update(func(c *internalConfig.Config) error {
				for _, n := range names {
					p, ok := c.Profiles[n]
					if !ok {
						if all {
							continue
						}
						return fmt.Errorf("profile %q not found", n)
					}
					if p.AuthMethod() == "" {
						continue
					}
					if p.OAuth != nil {
						revoke = append(revoke, p.OAuth)
					}
					p.OAuth = nil
					p.APIToken = ""
					loggedOut = append(loggedOut, n)
				}
				return nil
			})
			if err != nil {
				return err
			}
			for _, creds := range revoke {
				RevokeSession(creds)
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(map[string]interface{}{"logged_out": loggedOut})
			}
			if len(loggedOut) == 0 {
				output.PrintInfo("Nothing to log out")
				return nil
			}
			for _, n := range loggedOut {
				output.PrintSuccess(fmt.Sprintf("Logged out profile %q", n))
			}
			return nil
		},
	}
	cmd.Flags().Bool("all", false, "Log out every profile")
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show how each profile is authenticated",
		Long: `Show how each profile is authenticated.

For the active profile it also asks the API for the organization's plan (Free,
Pro, Business or Enterprise, with its renewal or end date). In --json the
active profile has "plan": null on Free, the plan block of /account/me
otherwise, and no "plan" key when the API could not be reached. See
'cubecli org plan' for the details.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := internalConfig.LoadOrEmpty()
			explicit, _ := cmd.Flags().GetString("profile")
			activeName := cfg.ActiveProfileName(explicit)
			envToken := os.Getenv("CUBE_API_TOKEN") != ""

			type row struct {
				Profile      string   `json:"profile"`
				Active       bool     `json:"active"`
				Auth         string   `json:"auth"`
				Email        string   `json:"email,omitempty"`
				Organization string   `json:"organization,omitempty"`
				APIURL       string   `json:"api_url"`
				Scopes       []string `json:"scopes,omitempty"`
				Access       string   `json:"access,omitempty"`
				// Only on the active token profile: the token is limited to projects.
				Limited bool `json:"limited,omitempty"`
				// Only on the active profile; a pointer to "null" means Free.
				Plan *json.RawMessage `json:"plan,omitempty"`
			}
			var rows []row
			for _, n := range cfg.ProfileNames() {
				p := cfg.Profiles[n]
				r := row{
					Profile: n,
					Active:  n == activeName && !envToken,
					Auth:    p.AuthMethod(),
					APIURL:  internalConfig.APIURL(p),
				}
				if r.Auth == "" {
					r.Auth = "logged out"
				}
				if p.OAuth != nil {
					r.Email = p.OAuth.Email
					r.Organization = p.OAuth.Organization
					r.Scopes = p.OAuth.Scopes
					r.Access = "read-only"
					if hasWriteScope(p.OAuth.Scopes) {
						r.Access = "read/write"
					}
					if !oauth.ResourceIsAPI(p.OAuth.Resource, r.APIURL) {
						r.Access = "unusable: log in again with --token"
					}
				}
				if r.Active && p.AuthMethod() != "" && !strings.HasPrefix(r.Access, "unusable") {
					raw, ok, access := accountMe(statusClient(n, p))
					if ok {
						r.Plan = &raw
					}
					if p.OAuth == nil && access.Limited {
						r.Limited = true
						r.Access = access.Text()
					}
				}
				rows = append(rows, r)
			}

			// CUBE_API_TOKEN makes an ephemeral profile: its access is worked out now.
			var envAccess tokenAccess
			if envToken {
				envProfile, _, _ := cfg.ActiveProfile(explicit)
				if envProfile != nil {
					_, _, envAccess = accountMe(statusClient("env", envProfile))
				}
			}
			if cmdutil.IsJSON(cmd) {
				out := map[string]interface{}{
					"env_token": envToken,
					"profiles":  rows,
				}
				if envAccess.Limited {
					out["env_token_limited"] = true
				}
				return output.PrintJSON(out)
			}
			if envToken {
				output.PrintWarning("CUBE_API_TOKEN is set: it overrides every profile.")
				if text := envAccess.Text(); text != "" {
					output.PrintInfo("CUBE_API_TOKEN access: " + text)
				}
			}
			if len(rows) == 0 {
				output.PrintWarning("No profiles configured. Run 'cubecli login'.")
				return nil
			}
			t := output.NewTable("Profiles", []string{"Active", "Profile", "Auth", "Account", "Organization", "Plan", "Access"})
			for _, r := range rows {
				active := ""
				if r.Active {
					active = "*"
				}
				t.AddRow(active, r.Profile, r.Auth, r.Email, r.Organization, planSummary(r.Plan), r.Access)
			}
			t.Render()
			return nil
		},
	}
}

// whoami returns the account email, the organization of the session and
// whether the account reaches only some projects of it (a project
// collaborator: GET /account/me says project_access.mode "selected"). Empty
// values and false when they cannot be read.
func whoami(baseURL, accessToken string) (email, organization string, limited bool) {
	raw, err := api.NewClient(baseURL, accessToken).Get("/account/me")
	if err != nil {
		return "", "", false
	}
	return parseWhoami(raw)
}

func parseWhoami(raw []byte) (email, organization string, limited bool) {
	var me struct {
		Email         string `json:"email"`
		Organizations []struct {
			Name     string `json:"name"`
			IsActive bool   `json:"is_active"`
		} `json:"organizations"`
		ProjectAccess struct {
			Mode string `json:"mode"`
		} `json:"project_access"`
	}
	if json.Unmarshal(raw, &me) != nil {
		return "", "", false
	}
	for _, o := range me.Organizations {
		if o.IsActive {
			organization = o.Name
		}
	}
	return me.Email, organization, me.ProjectAccess.Mode == "selected"
}

// accessNotice is the warning printed after a login: the read-only hint when
// no write scope was granted, and for a project collaborator the sentence that
// the API limits the session to their projects and their level on each (the
// API decides per call with the level held at that moment). A collaborator is
// offered write permissions only with the Editor or Project lead level on one
// of their projects, so their read-only hint names the level, not the consent.
func accessNotice(profile string, write, limited bool) string {
	switch {
	case write && limited:
		return LimitedAccessText
	case write:
		return ""
	case limited:
		return "Read-only access granted: writing needs the Editor or Project lead level on one of your projects. " +
			"Once you have it, run 'cubecli login " + profile + "' again. " + LimitedAccessText
	default:
		return "Read-only access granted. To create or change resources, run 'cubecli login " + profile + "' again and allow write permissions."
	}
}

// statusClient builds the API client of a profile the same way the root
// command does, with a short timeout: auth status must not hang offline.
func statusClient(name string, p *internalConfig.Profile) *api.Client {
	var client *api.Client
	if p.OAuth != nil {
		client = api.NewClientWithAuth(internalConfig.APIURL(p), oauth.NewTokenSource(name, p.OAuth))
	} else {
		client = api.NewClient(internalConfig.APIURL(p), p.APIToken)
	}
	client.HTTPClient.Timeout = 5 * time.Second
	return client
}

// accountPlan returns the raw `plan` block of GET /account/me ("null" on
// Free), or false when it cannot be read.
func accountPlan(client *api.Client) (json.RawMessage, bool) {
	plan, ok, _ := accountMe(client)
	return plan, ok
}

// accountMe is one GET /account/me: the plan block (as accountPlan) and what a
// token limited to projects reaches. The limit comes from the
// X-CubePath-Limited header of the answer, which the API also sends on a 403
// (a token without account:read), where the number of projects is unknown.
func accountMe(client *api.Client) (json.RawMessage, bool, tokenAccess) {
	raw, err := client.Get("/account/me")
	access := tokenAccess{Limited: client.Limited()}
	if err != nil {
		return nil, false, access
	}
	access.readProjects(raw)
	var me struct {
		Plan json.RawMessage `json:"plan"`
	}
	if json.Unmarshal(raw, &me) != nil {
		return nil, false, access
	}
	if len(me.Plan) == 0 {
		// An API without the plan block: unknown, not Free.
		return nil, false, access
	}
	return me.Plan, true, access
}

// planSummary renders the plan cell of auth status ("" when not looked up).
func planSummary(raw *json.RawMessage) string {
	if raw == nil {
		return ""
	}
	var plan *orgcmd.AccountPlan
	if json.Unmarshal(*raw, &plan) != nil {
		return ""
	}
	return plan.Summary()
}

func hasWriteScope(scopes []string) bool {
	for _, s := range scopes {
		if strings.HasSuffix(s, ":write") {
			return true
		}
	}
	return false
}

// RevokeSession revokes a browser session on the server. Failures are only
// reported as a warning.
func RevokeSession(creds *internalConfig.OAuthCredentials) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := oauth.Revoke(ctx, creds.RevokeEndpoint, creds.ClientID, creds.RefreshToken, "refresh_token"); err != nil {
		output.PrintWarning(fmt.Sprintf("Could not revoke the session on the server (%v). Disconnect it at https://my.cubepath.com/account/connections.", err))
	}
}

func warnEnvToken() {
	if os.Getenv("CUBE_API_TOKEN") != "" {
		output.PrintWarning("CUBE_API_TOKEN is set and overrides every profile until you unset it.")
	}
}
