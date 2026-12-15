//go:build servedschema

package gqlschema

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/config"
)

// TestTheServedAPIAcceptsEveryDocument is the check before a release (make release-check): every document of the
// client, sent without a credential to the API the release talks to, is one that API accepts. A client is released
// only once the server it needs is deployed: a document with a field the served schema lacks fails here, as it would
// fail for every user.
func TestTheServedAPIAcceptsEveryDocument(t *testing.T) {
	client := &http.Client{Timeout: 30 * time.Second}
	for _, d := range clientDocuments(t) {
		if err := CheckServed(context.Background(), client, config.DefaultAPIURL+"/graphql", d.Text); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
}
