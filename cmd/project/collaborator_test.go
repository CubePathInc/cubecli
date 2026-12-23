package project

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

const collaboratorMe = `{"email":"c@example.com","project_access":{"mode":"selected","projects":[{"id":7,"name":"web","role":"member"}]}}`
const ownerMe = `{"email":"o@example.com","project_access":{"mode":"all","projects":[]}}`

func responder(me string, status int) cmdtest.Responder {
	return func(method, path string) (int, string) {
		if path == "/account/me" {
			return http.StatusOK, me
		}
		return status, `{"detail":"Not found"}`
	}
}

func TestCollaboratorProjectWritesSayAnAdminManagesThem(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		for _, args := range [][]string{
			{"create", "--name", "x1"},
			{"update", "7", "--name", "renamed"},
			{"delete", "7", "--force"},
		} {
			_, _, err := cmdtest.Run(t, NewCmd(), responder(collaboratorMe, status), args...)
			if err == nil || err.Error() != ProjectsManagedText {
				t.Fatalf("%v with %d: got %v", args, status, err)
			}
		}
	}
}

func TestOtherAccountsKeepTheServerMessage(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), responder(ownerMe, http.StatusNotFound), "delete", "7", "--force")
	if err == nil || !strings.Contains(err.Error(), "Not found") {
		t.Fatalf("got %v", err)
	}
}

func TestCollaboratorOtherErrorsAreNotRewritten(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), responder(collaboratorMe, http.StatusConflict), "delete", "7", "--force")
	if err == nil || err.Error() == ProjectsManagedText {
		t.Fatalf("got %v", err)
	}
}

var limitedHeader = http.Header{"X-Cubepath-Limited": []string{"projects"}}

// A token limited to projects (any creator) gets the token sentence from the header alone, with no
// GET /account/me, and 409 and the like keep the server's message.
func TestLimitedTokenProjectWritesSayTokensDoNotManageProjects(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		for _, args := range [][]string{
			{"create", "--name", "x1"},
			{"update", "7", "--name", "renamed"},
			{"delete", "7", "--force"},
		} {
			_, reqs, err := cmdtest.RunH(t, NewCmd(), responder(ownerMe, status), limitedHeader, args...)
			if err == nil || err.Error() != ProjectsTokenText {
				t.Fatalf("%v with %d: got %v", args, status, err)
			}
			for _, r := range reqs {
				if r.Path == "/account/me" {
					t.Fatalf("%v: asked /account/me although the header says limited", args)
				}
			}
		}
	}
	_, _, err := cmdtest.RunH(t, NewCmd(), responder(ownerMe, http.StatusConflict), limitedHeader, "delete", "7", "--force")
	if err == nil || err.Error() == ProjectsTokenText {
		t.Fatalf("got %v", err)
	}
}
