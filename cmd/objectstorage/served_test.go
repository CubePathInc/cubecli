//go:build servedschema

package objectstorage

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/config"
	"github.com/CubePathInc/cubecli/internal/gqlschema"
)

// See TestTheServedAPIAcceptsEveryDocument in internal/gqlschema (make release-check).
func TestTheServedAPIAcceptsTheBucketMetricsQueries(t *testing.T) {
	client := &http.Client{Timeout: 30 * time.Second}
	for _, q := range bucketMetricsQueries() {
		if err := gqlschema.CheckServed(context.Background(), client, config.DefaultAPIURL+"/graphql", q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}
