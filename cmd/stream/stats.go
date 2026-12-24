package stream

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// --- usage ---

var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func usageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show what the organization used of Stream, per library and month",
		Long: `Show the encoding (attempts, videos, seconds of source and output) and the delivery
(bytes and requests served) of each library, per calendar month in UTC, up to 24
months. The current month also shows what each library holds now: storage, videos
and views of the last 30 days. It counts only; nothing is charged here. Storage and
delivery are billed as Object Storage and CDN usage, and encoding is free within the
monthly quota of the plan.`,
		Example: `  cubecli stream usage
  cubecli stream usage --from 2026-10 --to 2026-12`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			for _, f := range []string{"from", "to"} {
				v, _ := cmd.Flags().GetString(f)
				if v == "" {
					continue
				}
				if !monthRe.MatchString(v) {
					return fmt.Errorf("--%s must be a month like 2026-12", f)
				}
				q.Set(f, v)
			}
			path := "/video/usage"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			resp, err := call(cmd, "Fetching usage...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(path)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Months []struct {
					Month     string `json:"month"`
					Libraries []struct {
						UUID     string `json:"library_uuid"`
						Name     string `json:"name"`
						Encoding *struct {
							Videos        int   `json:"videos"`
							SourceSeconds int64 `json:"source_seconds"`
							OutputSeconds int64 `json:"output_seconds"`
						} `json:"encoding"`
						Delivery *struct {
							Bytes    int64 `json:"bytes"`
							Requests int64 `json:"requests"`
						} `json:"delivery"`
						StorageBytes *int64 `json:"storage_bytes"`
						VideosTotal  *int   `json:"videos_total"`
						Views        *int64 `json:"views"`
					} `json:"libraries"`
				} `json:"months"`
			}
			if err := parse(resp, &r); err != nil {
				return err
			}
			t := output.NewTable("Stream Usage", []string{"Month", "Library", "Encoded", "Delivered", "Requests", "Storage", "Videos", "Views (30d)"})
			for _, m := range r.Months {
				for _, l := range m.Libraries {
					enc, del, req := "-", "-", "-"
					if l.Encoding != nil {
						enc = fmt.Sprintf("%d videos, %s", l.Encoding.Videos, minutes(l.Encoding.SourceSeconds))
					}
					if l.Delivery != nil {
						del = formatBytes(l.Delivery.Bytes)
						req = strconv.FormatInt(l.Delivery.Requests, 10)
					}
					videos, views := "-", "-"
					if l.VideosTotal != nil {
						videos = strconv.Itoa(*l.VideosTotal)
					}
					if l.Views != nil {
						views = strconv.FormatInt(*l.Views, 10)
					}
					t.AddRow(m.Month, l.Name, enc, del, req, bytesPtr(l.StorageBytes), videos, views)
				}
			}
			t.Render()
			return nil
		},
	}
	cmd.Flags().String("from", "", "First month, YYYY-MM (default: the current one)")
	cmd.Flags().String("to", "", "Last month, YYYY-MM, included (default: the first one)")
	return cmd
}

func minutes(s int64) string {
	return fmt.Sprintf("%.1f min of source", float64(s)/60)
}

// --- analytics ---

func analyticsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "analytics <library> [video]",
		Short: "Show playback analytics of a library or one video",
		Long: `Show what the embedded player reported: loads, views, viewers, time watched,
startup time, rebuffering and errors, with the top videos, countries, embedding sites
and devices. For one video it also shows the qualities watched and the errors seen.

The window defaults to the last 7 days and reaches back at most 30 days. --since and
--until take an ISO 8601 time (UTC when it has no zone) or a span back from now such
as 24h or 7d. Only the player of the embed page reports: the <cubepath-player>
component on your own page sends nothing, and ?analytics=0 turns it off. The numbers
are for information; they are never used to bill.`,
		Example: `  cubecli stream analytics 7f3a...
  cubecli stream analytics 7f3a... 91bc... --since 24h
  cubecli stream analytics 7f3a... --since 2026-12-01 --until 2026-12-08 --json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			now := time.Now().UTC()
			for _, f := range []string{"since", "until"} {
				v, _ := cmd.Flags().GetString(f)
				if v == "" {
					continue
				}
				ts, err := parseWindow(v, now)
				if err != nil {
					return fmt.Errorf("--%s: %w", f, err)
				}
				q.Set(f, ts)
			}
			path := libPath(args[0])
			if len(args) == 2 {
				path = videoPath(args[0], args[1])
			}
			path += "/analytics"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			resp, err := call(cmd, "Fetching analytics...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(path)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			return renderAnalytics(resp, len(args) == 2)
		},
	}
	cmd.Flags().String("since", "", "Start of the window: ISO 8601 or a span back from now (24h, 7d)")
	cmd.Flags().String("until", "", "End of the window: ISO 8601 or a span back from now (default: now)")
	return cmd
}

var spanRe = regexp.MustCompile(`^(\d+)([hd])$`)

// parseWindow turns "24h", "7d" or an ISO 8601 time into the ISO time the API takes.
func parseWindow(v string, now time.Time) (string, error) {
	v = strings.TrimSpace(v)
	if m := spanRe.FindStringSubmatch(v); m != nil {
		n, _ := strconv.Atoi(m[1])
		d := time.Duration(n) * time.Hour
		if m[2] == "d" {
			d *= 24
		}
		return now.Add(-d).Format("2006-01-02T15:04:05Z"), nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if _, err := time.Parse(layout, v); err == nil {
			return v, nil
		}
	}
	return "", fmt.Errorf("%q is not an ISO 8601 time or a span like 24h or 7d", v)
}

type kv struct {
	Key          string  `json:"key"`
	Views        int64   `json:"views"`
	WatchSeconds float64 `json:"watch_seconds"`
}

func renderAnalytics(resp json.RawMessage, single bool) error {
	var r struct {
		Since   string `json:"since"`
		Until   string `json:"until"`
		Summary struct {
			Loads          int64    `json:"loads"`
			Views          int64    `json:"views"`
			Viewers        int64    `json:"viewers"`
			WatchSeconds   float64  `json:"watch_seconds"`
			AvgViewSeconds *float64 `json:"avg_view_seconds"`
			StartupP50     *float64 `json:"startup_p50_ms"`
			StartupP95     *float64 `json:"startup_p95_ms"`
			RebufferRatio  *float64 `json:"rebuffer_ratio"`
			ErrorSessions  int64    `json:"error_sessions"`
		} `json:"summary"`
		TopVideos []struct {
			UUID         string  `json:"uuid"`
			Title        string  `json:"title"`
			Views        int64   `json:"views"`
			WatchSeconds float64 `json:"watch_seconds"`
		} `json:"top_videos"`
		Countries []kv `json:"countries"`
		Hosts     []kv `json:"embed_hosts"`
		Devices   []kv `json:"devices"`
		Qualities []kv `json:"qualities"`
		Errors    []struct {
			Key   string `json:"key"`
			Views int64  `json:"views"`
		} `json:"errors"`
	}
	if err := parse(resp, &r); err != nil {
		return err
	}
	s := r.Summary
	t := output.NewTable("Playback Analytics", []string{"Metric", "Value"})
	t.AddRow("Window", r.Since+" to "+r.Until)
	t.AddRow("Loads", strconv.FormatInt(s.Loads, 10))
	t.AddRow("Views", strconv.FormatInt(s.Views, 10))
	t.AddRow("Viewers", strconv.FormatInt(s.Viewers, 10))
	t.AddRow("Time watched", (time.Duration(s.WatchSeconds) * time.Second).String())
	if s.AvgViewSeconds != nil {
		t.AddRow("Average view", fmt.Sprintf("%.0fs", *s.AvgViewSeconds))
	}
	if s.StartupP50 != nil && s.StartupP95 != nil {
		t.AddRow("Startup p50 / p95", fmt.Sprintf("%.0f ms / %.0f ms", *s.StartupP50, *s.StartupP95))
	}
	if s.RebufferRatio != nil {
		t.AddRow("Rebuffering", fmt.Sprintf("%.2f%%", *s.RebufferRatio*100))
	}
	t.AddRow("Sessions with errors", strconv.FormatInt(s.ErrorSessions, 10))
	t.Render()

	if !single && len(r.TopVideos) > 0 {
		tt := output.NewTable("Top Videos", []string{"Video", "Title", "Views", "Watched"})
		for _, v := range r.TopVideos {
			tt.AddRow(v.UUID, dash(v.Title), strconv.FormatInt(v.Views, 10), (time.Duration(v.WatchSeconds) * time.Second).String())
		}
		tt.Render()
	}
	breakdown := func(title string, rows []kv) {
		if len(rows) == 0 {
			return
		}
		bt := output.NewTable(title, []string{"Key", "Views", "Watched"})
		for _, k := range rows {
			bt.AddRow(dash(k.Key), strconv.FormatInt(k.Views, 10), (time.Duration(k.WatchSeconds) * time.Second).String())
		}
		bt.Render()
	}
	breakdown("Countries", r.Countries)
	breakdown("Embedding Sites", r.Hosts)
	breakdown("Devices", r.Devices)
	breakdown("Qualities Watched", r.Qualities)
	if len(r.Errors) > 0 {
		et := output.NewTable("Player Errors", []string{"Code", "Views"})
		for _, e := range r.Errors {
			et.AddRow(dash(e.Key), strconv.FormatInt(e.Views, 10))
		}
		et.Render()
	}
	return nil
}
