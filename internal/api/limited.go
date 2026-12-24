package api

import (
	"net/http"
	"strings"
	"sync/atomic"
)

// LimitedHeader is sent by the API on every response to a credential that is
// an API token limited to projects (a token with a project list, or one
// created by a project collaborator). Sessions and OAuth never get it.
const LimitedHeader = "X-CubePath-Limited"

// limitedSeen is set once any response of this process carried LimitedHeader.
var limitedSeen atomic.Bool

// LimitedSeen reports whether this process has seen LimitedHeader on any
// response. It is sticky: the credential does not change during a run.
func LimitedSeen() bool { return limitedSeen.Load() }

// ResetLimitedSeen clears the process-wide flag (tests only).
func ResetLimitedSeen() { limitedSeen.Store(false) }

const (
	// OutsideTokenHint explains a 403/404 to a limited token.
	OutsideTokenHint = "the resource does not exist or is outside this token's projects " +
		"(a token limited to projects cannot use organization-wide commands either)"
	// ProjectFlagHint explains the 400 project.id_required of a limited token.
	ProjectFlagHint = "pass --project with one of the token's projects ('cubecli project list' shows them)"
)

// LimitedHint returns the sentence to print for an API error that came back to
// a token limited to projects: the server's message with a next step. It
// returns "" when the error is not one that needs a hint (the caller then
// prints the server's message untouched). It must be called only when the
// credential is known to be limited (LimitedSeen).
func LimitedHint(e *APIError) string {
	if e == nil {
		return ""
	}
	low := strings.ToLower(e.Detail)
	switch {
	case e.StatusCode == http.StatusBadRequest && isProjectIDRequired(low):
		return ProjectFlagHint
	case e.StatusCode == http.StatusForbidden && strings.Contains(low, "terraform-provider-cubepath"):
		// token.client_outdated: the server's message already says what to update.
		return ""
	case e.StatusCode == http.StatusForbidden && (strings.Contains(low, "collaborator tokens are paused") ||
		strings.Contains(low, "tokens de los colaboradores est")):
		return "the token works again when an organization owner or administrator allows collaborators to create tokens"
	case e.StatusCode == http.StatusForbidden && (strings.Contains(low, "not valid for this service") ||
		strings.Contains(low, "no es válido para este servicio")):
		// The AI Gateway answers 403 to a token limited to projects (it bills the whole organization): not an outside project.
		return "the AI Gateway does not accept tokens limited to projects: use a token without a project list"
	case isTokenManagement(low):
		// The rules of creating or editing a token (permissions, IP lists, limits, narrowing): the server's message is the whole story.
		return ""
	case e.StatusCode == http.StatusForbidden && (strings.Contains(low, "creating tokens is allowed") ||
		strings.Contains(low, "crear tokens lo permite")):
		return "ask an organization owner or administrator to allow it"
	case e.StatusCode == http.StatusForbidden || e.StatusCode == http.StatusNotFound:
		return OutsideTokenHint
	}
	return ""
}

// isTokenManagement recognises the messages of token.scopes_required, token.scope_not_allowed, token.ip_lists_not_allowed,
// token.collaborator_token_narrow_only and token.limit_reached_user/org (English and Spanish).
func isTokenManagement(low string) bool {
	for _, w := range []string{
		"permissions of this token", "permisos de este token", "permissions is not available to you", "permisos no está disponible",
		"lists of ips are not available", "listas de ip no están disponibles", "can be reduced here", "se pueden reducir aquí",
		"limit of 5 api tokens", "límite de 5 tokens", "limit of 50 api tokens", "límite de 50 tokens",
	} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

func isProjectIDRequired(low string) bool {
	return strings.Contains(low, "project id is required") || strings.Contains(low, "id del proyecto")
}

// LimitedMessage is the full text to print for err when the credential is a
// limited token: the server's message and the hint, or just the message.
func LimitedMessage(e *APIError) string {
	msg := e.Detail
	if msg == "" {
		msg = e.Error()
	}
	hint := LimitedHint(e)
	if hint == "" {
		return msg
	}
	if e.StatusCode == http.StatusBadRequest {
		// The server's "Project ID is required" is replaced by the actionable sentence.
		return "Project ID is required: " + hint
	}
	return msg + " (" + hint + ")"
}
