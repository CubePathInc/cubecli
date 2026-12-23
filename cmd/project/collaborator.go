package project

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CubePathInc/cubecli/internal/api"
)

// ProjectsManagedText is what a project collaborator is told when creating,
// renaming or deleting a project is refused.
const ProjectsManagedText = "Projects are managed by an organization administrator."

// ProjectsTokenText is what a token limited to projects is told when creating,
// renaming or deleting a project is refused.
const ProjectsTokenText = "A token limited to projects does not manage projects: " +
	"an organization owner or administrator does that with an unlimited token or a browser login."

// collaboratorError turns the 403/404 the API gives a project collaborator
// for create, update and delete of projects into a clear sentence. It looks
// at the X-CubePath-Limited header of the answer (a token limited to projects,
// whoever created it) and then at GET /account/me (project_access.mode "selected") so that the same status
// for any other account (a project that does not exist, say) keeps the
// server's own message.
func collaboratorError(client *api.Client, err error) error {
	var apiErr *api.APIError
	if err == nil || !errors.As(err, &apiErr) {
		return err
	}
	if apiErr.StatusCode != http.StatusForbidden && apiErr.StatusCode != http.StatusNotFound {
		return err
	}
	if client.Limited() {
		return errors.New(ProjectsTokenText)
	}
	raw, getErr := client.Get("/account/me")
	if getErr != nil {
		return err
	}
	var me struct {
		ProjectAccess struct {
			Mode string `json:"mode"`
		} `json:"project_access"`
	}
	if json.Unmarshal(raw, &me) != nil || me.ProjectAccess.Mode != "selected" {
		return err
	}
	return errors.New(ProjectsManagedText)
}
