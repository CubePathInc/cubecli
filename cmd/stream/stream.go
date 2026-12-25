// Package stream is the `cubecli stream` command group: CubePath Stream, video on demand.
package stream

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func NewCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "stream",
		Aliases: []string{"video"},
		Short:   "Manage CubePath Stream: video libraries, uploads, player and analytics",
		Long: `Manage CubePath Stream, video on demand. A library holds videos that are
encoded to HLS in several qualities and played from a CubePath player page you
can embed in an iframe. Libraries and videos are identified by their uuid.

A library is "signed" (default: the files are only reachable through the player
page, with short-lived signed URLs) or "public" (the files are served by the CDN
as they are). Storage and delivery are billed at Object Storage and CDN prices;
encoding is free within the monthly quota of the plan.

The commands need the login scopes video:read (reads) and video:write
(everything else, deleting included). Stream is open to every organization.`,
	}
	c.AddCommand(libraryCmd(), videoCmd(), usageCmd(), analyticsCmd())
	return c
}

// --- API shapes ---

type library struct {
	UUID           string          `json:"uuid"`
	Name           string          `json:"name"`
	Protection     string          `json:"protection"`
	Resolutions    []int           `json:"resolutions"`
	Status         string          `json:"status"`
	Error          string          `json:"error"`
	ProjectID      *int            `json:"project_id"`
	DeliveryHost   string          `json:"delivery_host"`
	EmbedBaseURL   string          `json:"embed_base_url"`
	CreatedAt      string          `json:"created_at"`
	VideoCount     *int            `json:"video_count"`
	AllowedDomains []string        `json:"allowed_domains"`
	Player         json.RawMessage `json:"player"`
	DRM            *struct {
		Enabled bool     `json:"enabled"`
		Systems []string `json:"systems"`
	} `json:"drm"`
	Watermark *struct {
		Position string `json:"position"`
		Scale    int    `json:"scale_pct"`
		Opacity  int    `json:"opacity"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
	} `json:"watermark"`
}

type video struct {
	UUID           string `json:"uuid"`
	EmbedURL       string `json:"embed_url"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	Attempt        int    `json:"attempt"`
	SourceBytes    *int64 `json:"source_bytes"`
	Width          *int   `json:"width"`
	Height         *int   `json:"height"`
	DurationMS     *int64 `json:"duration_ms"`
	CreatedAt      string `json:"created_at"`
	ReadyAt        string `json:"ready_at"`
	PosterURL      string `json:"poster_url"`
	EncodeProgress *int   `json:"encode_progress"`
	DeletedAt      string `json:"deleted_at"`
	PurgeAfter     string `json:"purge_after"`
	Error          string `json:"error"`
	ErrorMessage   string `json:"error_message"`
	Reencoding     bool   `json:"reencoding"`
	DRM            *bool  `json:"drm"`
	Description    string `json:"description"`
	Renditions     []struct {
		Height  int   `json:"height"`
		Bitrate int64 `json:"bitrate"`
		Bytes   int64 `json:"bytes"`
	} `json:"renditions"`
	Subtitles []subtitle `json:"subtitles"`
	Chapters  []chapter  `json:"chapters"`
}

type subtitle struct {
	Lang      string `json:"lang"`
	Label     string `json:"label"`
	Default   bool   `json:"default"`
	Bytes     int64  `json:"bytes"`
	Cues      int    `json:"cues"`
	UpdatedAt string `json:"updated_at"`
}

type chapter struct {
	StartSeconds float64 `json:"start_seconds"`
	Title        string  `json:"title"`
}

// --- paths ---

func libPath(lib string) string { return "/video/libraries/" + url.PathEscape(lib) }

func videoPath(lib, vid string) string {
	return libPath(lib) + "/videos/" + url.PathEscape(vid)
}

// --- helpers ---

func parse(resp json.RawMessage, v interface{}) error {
	if err := json.Unmarshal(resp, v); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	return nil
}

// call runs one request behind a spinner (never with --json, so the output stays parseable).
func call(cmd *cobra.Command, spin string, do func() (json.RawMessage, error)) (json.RawMessage, error) {
	if cmdutil.IsJSON(cmd) {
		return do()
	}
	s := output.NewSpinner(spin)
	s.Start()
	resp, err := do()
	s.Stop()
	return resp, err
}

const (
	kib = 1024
	mib = 1024 * kib
	gib = 1024 * mib
)

func formatBytes(b int64) string {
	f := float64(b)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.2f GiB", f/gib)
	case b >= mib:
		return fmt.Sprintf("%.1f MiB", f/mib)
	case b >= kib:
		return fmt.Sprintf("%.1f KiB", f/kib)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func bytesPtr(b *int64) string {
	if b == nil {
		return "-"
	}
	return formatBytes(*b)
}

func formatDuration(ms *int64) string {
	if ms == nil {
		return "-"
	}
	d := time.Duration(*ms) * time.Millisecond
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatSize(w, h *int) string {
	if w == nil || h == nil {
		return "-"
	}
	return fmt.Sprintf("%dx%d", *w, *h)
}

func joinInts(v []int, suffix string) string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n) + suffix
	}
	return strings.Join(parts, ", ")
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// videoStatus colours the states a video goes through.
func videoStatus(s string) string {
	switch s {
	case "ready":
		return output.FormatStatus("active")
	case "created", "uploading", "fetching", "uploaded", "encoding":
		return output.FormatStatus("pending")
	default:
		return output.FormatStatus(s)
	}
}

func intFlagValue(cmd *cobra.Command, name string) (int, bool) {
	if !cmd.Flags().Changed(name) {
		return 0, false
	}
	v, _ := cmd.Flags().GetInt(name)
	return v, true
}

// validResolutions are the heights the API encodes.
var validResolutions = map[int]bool{240: true, 360: true, 480: true, 720: true, 1080: true, 1440: true, 2160: true}

func parseResolutions(cmd *cobra.Command) ([]int, bool, error) {
	if !cmd.Flags().Changed("resolutions") {
		return nil, false, nil
	}
	vals, _ := cmd.Flags().GetIntSlice("resolutions")
	seen := map[int]bool{}
	for _, v := range vals {
		if !validResolutions[v] {
			return nil, false, fmt.Errorf("invalid resolution %d: choose from 240, 360, 480, 720, 1080, 1440, 2160", v)
		}
		if seen[v] {
			return nil, false, fmt.Errorf("resolution %d is repeated", v)
		}
		seen[v] = true
	}
	if len(vals) == 0 {
		return nil, false, fmt.Errorf("--resolutions needs at least one height")
	}
	return vals, true, nil
}

var validDRMSystems = map[string]bool{"widevine": true, "playready": true, "fairplay": true}

// parseDRM reads --drm, --no-drm and --drm-systems into the "drm" field of a library body: an object to turn it on,
// nil to turn it off. set is false when none of the flags was given.
func parseDRM(cmd *cobra.Command) (value interface{}, set bool, err error) {
	on, _ := cmd.Flags().GetBool("drm")
	off, _ := cmd.Flags().GetBool("no-drm")
	systems, _ := cmd.Flags().GetStringSlice("drm-systems")
	switch {
	case on && off:
		return nil, false, fmt.Errorf("--drm and --no-drm cannot be used together")
	case off && len(systems) > 0:
		return nil, false, fmt.Errorf("--drm-systems only goes with --drm")
	case off:
		return nil, true, nil
	case len(systems) > 0 && !on:
		return nil, false, fmt.Errorf("--drm-systems only goes with --drm")
	case !on:
		return nil, false, nil
	}
	drm := map[string]interface{}{"enabled": true}
	if len(systems) > 0 {
		seen := map[string]bool{}
		for i, sys := range systems {
			sys = strings.ToLower(strings.TrimSpace(sys))
			if !validDRMSystems[sys] {
				return nil, false, fmt.Errorf("invalid DRM system %q: choose from widevine, playready, fairplay", sys)
			}
			if seen[sys] {
				return nil, false, fmt.Errorf("DRM system %q is repeated", sys)
			}
			seen[sys] = true
			systems[i] = sys
		}
		drm["systems"] = systems
	}
	return drm, true, nil
}

func addDRMFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("drm", false, "Encrypt the videos encoded from now on with DRM (needs the video_drm permission and signed protection; licenses have a cost)")
	cmd.Flags().Bool("no-drm", false, "Turn DRM off for the videos encoded from now on")
	cmd.Flags().StringSlice("drm-systems", nil, "DRM systems with --drm: widevine,playready,fairplay (default all)")
}
