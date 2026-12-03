package cdn

import (
	"encoding/json"
	"fmt"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

type cacheLimits struct {
	MaxObjectBytes    *int64 `json:"max_object_bytes"`
	MinRuleTTLSeconds *int64 `json:"min_rule_ttl_seconds"`
	CacheRules        struct {
		Max  *int64 `json:"max"`
		Used *int64 `json:"used"`
	} `json:"cache_rules"`
	CacheKey struct {
		Level          string `json:"level"`
		MaxQueryParams *int64 `json:"max_query_params"`
		MaxVaryHeaders *int64 `json:"max_vary_headers"`
	} `json:"cache_key"`
	Stale struct {
		MaxGrace        *int64 `json:"max_grace_seconds"`
		MaxStaleIfError *int64 `json:"max_stale_if_error_seconds"`
	} `json:"stale"`
	Purge struct {
		PerHour         *int64 `json:"per_hour"`
		HeavyPerHour    *int64 `json:"heavy_per_hour"`
		UsedLastHour    *int64 `json:"used_last_hour"`
		HeavyUsedLastHr *int64 `json:"heavy_used_last_hour"`
	} `json:"purge"`
	QuotaBytes     *int64 `json:"quota_bytes"`
	QuotaBytesUsed *int64 `json:"quota_bytes_used"`
	AnalyticsDays  *int64 `json:"analytics_days"`
}

func limitStr(p *int64, unit string) string {
	if p == nil {
		return "no limit"
	}
	return fmt.Sprintf("%d%s", *p, unit)
}

func usedStr(used, max *int64) string {
	if max == nil && used == nil {
		return "no limit"
	}
	u := "-"
	if used != nil {
		u = fmt.Sprint(*used)
	}
	return fmt.Sprintf("%s used of %s", u, limitStr(max, ""))
}

// newCacheLimitsCmd builds `cdn cache limits <zone_uuid>`: the read-only cache limits the zone has.
func newCacheLimitsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "limits <zone_uuid>",
		Short: "Show the cache limits of a zone (read only)",
		Long: `Show the limits that apply to the cache of a zone and how much of them is used.
"no limit" means nothing is capped. The limits are set by CubePath; a request
that exceeds one is refused with a cdn_cache_limit error that names it.`,
		Example: `  cubecli cdn cache limits <zone_uuid>
  cubecli cdn cache limits <zone_uuid> --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Fetching cache limits...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/cdn/zones/%s/cache-limits", args[0]))
			s.Stop()
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			var l cacheLimits
			if err := json.Unmarshal(resp, &l); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			level := l.CacheKey.Level
			if level == "" {
				level = "headers"
			}
			t := output.NewTable("Cache Limits", []string{"Limit", "Value"})
			t.AddRow("Largest cached object", limitStr(l.MaxObjectBytes, " bytes"))
			t.AddRow("Smallest cache rule TTL", limitStr(l.MinRuleTTLSeconds, " s"))
			t.AddRow("Cache rules", usedStr(l.CacheRules.Used, l.CacheRules.Max))
			t.AddRow("Cache key level", level)
			t.AddRow("Cache key query params", limitStr(l.CacheKey.MaxQueryParams, ""))
			t.AddRow("Cache key Vary headers", limitStr(l.CacheKey.MaxVaryHeaders, ""))
			t.AddRow("Longest grace", limitStr(l.Stale.MaxGrace, " s"))
			t.AddRow("Longest stale-if-error", limitStr(l.Stale.MaxStaleIfError, " s"))
			t.AddRow("Purges per hour", usedStr(l.Purge.UsedLastHour, l.Purge.PerHour))
			t.AddRow("Heavy purges per hour", usedStr(l.Purge.HeavyUsedLastHr, l.Purge.HeavyPerHour))
			t.AddRow("Disk quota", limitStr(l.QuotaBytes, " bytes"))
			t.AddRow("Analytics days", limitStr(l.AnalyticsDays, ""))
			t.Render()
			return nil
		},
	}
}
