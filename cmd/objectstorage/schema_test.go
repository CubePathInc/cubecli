package objectstorage

import (
	"testing"

	"github.com/CubePathInc/cubecli/internal/gqlschema"
)

// bucketMetricsQueries are the documents `s3 bucket metrics` can build: every part, and each one alone.
func bucketMetricsQueries() []string {
	queries := []string{bucketMetricsQuery(metricsParts)}
	for _, p := range metricsParts {
		queries = append(queries, bucketMetricsQuery([]string{p}))
	}
	return queries
}

// The literal of bucketMetricsQuery only starts a document, so the search of internal/gqlschema leaves it to this test.
func TestBucketMetricsQueriesValidateAgainstThePinnedSchema(t *testing.T) {
	for _, q := range bucketMetricsQueries() {
		if err := gqlschema.Validate(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}
