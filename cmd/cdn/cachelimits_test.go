package cdn

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func TestTopJA4(t *testing.T) {
	out, reqs, err := cmdtest.RunR(t, NewCmd(), gqlResponder(map[string]string{
		"cdnTopJa4": `{"data":{"cdnTopJa4":[{"ja4":"t13d1516h2_8daaf6152771_02713d6af862","requests":42,"userAgent":"curl/8"}]}}`,
	}, nil), "metrics", "top-ja4", "z1", "--minutes", "30", "--limit", "5")
	if err != nil {
		t.Fatal(err)
	}
	v := cmdtest.Last(reqs).Vars()
	if v["zoneUuid"] != "z1" || v["minutes"] != 30.0 || v["limit"] != 5.0 {
		t.Fatalf("variables %v", v)
	}
	if !strings.Contains(out, "t13d1516h2_8daaf6152771_02713d6af862") || !strings.Contains(out, "curl/8") {
		t.Fatalf("got %s", out)
	}
}

func TestCacheLimits(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"max_object_bytes":104857600,"min_rule_ttl_seconds":null,"cache_rules":{"max":10,"used":3},"cache_key":{"level":"lists","max_query_params":5,"max_vary_headers":1},"stale":{"max_grace_seconds":60,"max_stale_if_error_seconds":null},"purge":{"per_hour":100,"heavy_per_hour":5,"used_last_hour":2,"heavy_used_last_hour":0},"quota_bytes":null,"quota_bytes_used":null,"analytics_days":7}`
	}, "cache", "limits", "z1")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodGet || r.Path != "/cdn/zones/z1/cache-limits" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	for _, want := range []string{"104857600 bytes", "3 used of 10", "lists", "2 used of 100", "no limit"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}

func TestCacheLimitsJSON(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"max_object_bytes":null}`
	}, "cache", "limits", "z1", "--json")
	if err != nil || !strings.Contains(out, "max_object_bytes") {
		t.Fatalf("got %v %s", err, out)
	}
}
