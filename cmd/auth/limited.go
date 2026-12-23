package auth

import (
	"encoding/json"
	"fmt"

	"github.com/CubePathInc/cubecli/internal/api"
)

// LimitedTokenNote tells what a token limited to projects cannot do.
const LimitedTokenNote = "A token limited to projects reaches only those projects: organization-wide commands " +
	"(billing, team, API tokens, floating IPs, DNS of the organization) answer 403 and other projects' resources 404."

// tokenAccess is what an API token reaches: all of the organization, or only
// some projects (X-CubePath-Limited on any answer to the token).
type tokenAccess struct {
	Limited bool
	// Projects is the number of projects the token reaches; Counted is false
	// when GET /account/me could not say (a token without the account:read scope).
	Projects int
	Counted  bool
}

// Text is the "Access:" line, "" for a token that is not limited.
func (a tokenAccess) Text() string {
	switch {
	case !a.Limited:
		return ""
	case !a.Counted:
		return "limited to some projects"
	case a.Projects == 1:
		return "limited to 1 project"
	default:
		return fmt.Sprintf("limited to %d projects", a.Projects)
	}
}

// readProjects takes the number of projects from a GET /account/me body of a
// limited token (project_access.mode "selected" and token_limited).
func (a *tokenAccess) readProjects(raw []byte) {
	var me struct {
		ProjectAccess struct {
			Mode         string            `json:"mode"`
			TokenLimited bool              `json:"token_limited"`
			Projects     []json.RawMessage `json:"projects"`
		} `json:"project_access"`
	}
	if json.Unmarshal(raw, &me) != nil || me.ProjectAccess.Mode != "selected" {
		return
	}
	a.Projects = len(me.ProjectAccess.Projects)
	a.Counted = true
}

// probeAccess works out what the token behind client reaches. The limit is read
// from the header of the calls the client already made (the validation call);
// GET /account/me is asked only for a limited token, to give the number of
// projects, and its 403 (no account:read) just leaves the number out.
func probeAccess(client *api.Client) tokenAccess {
	if !client.Limited() {
		return tokenAccess{}
	}
	_, _, access := accountMe(client)
	return access
}
