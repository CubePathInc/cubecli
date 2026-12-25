package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func videoCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "video",
		Aliases: []string{"videos"},
		Short:   "Upload and manage the videos of a library",
	}
	c.AddCommand(vidListCmd(), vidShowCmd(), uploadCmd(), importCmd(), vidUpdateCmd(), vidDeleteCmd(),
		vidRestoreCmd(), vidReencodeCmd(), vidAbortCmd(), waitCmd(), embedCmd(), playbackCmd(),
		subtitlesCmd(), chaptersCmd(), posterCmd())
	return c
}

func getVideo(cmd *cobra.Command, lib, vid string) (video, json.RawMessage, error) {
	var v video
	resp, err := cmdutil.GetClient(cmd).Get(videoPath(lib, vid))
	if err != nil {
		return v, nil, err
	}
	return v, resp, parse(resp, &v)
}

func renderVideo(title string, v video) {
	t := output.NewTable(title, []string{"Field", "Value"})
	t.AddRow("UUID", v.UUID)
	t.AddRow("Title", v.Title)
	status := videoStatus(v.Status)
	if v.Status == "encoding" && v.EncodeProgress != nil {
		status += fmt.Sprintf(" (%d%%)", *v.EncodeProgress)
	}
	t.AddRow("Status", status)
	if v.Error != "" {
		t.AddRow("Error", v.Error)
		if v.ErrorMessage != "" {
			t.AddRow("Reason", v.ErrorMessage)
		}
	}
	if v.Reencoding {
		t.AddRow("Re-encoding", "yes (the previous version keeps playing)")
	}
	if v.DRM != nil && *v.DRM {
		t.AddRow("DRM", "yes")
	}
	t.AddRow("Duration", formatDuration(v.DurationMS))
	t.AddRow("Resolution", formatSize(v.Width, v.Height))
	t.AddRow("Source size", bytesPtr(v.SourceBytes))
	if len(v.Renditions) > 0 {
		parts := make([]string, len(v.Renditions))
		for i, r := range v.Renditions {
			parts[i] = fmt.Sprintf("%dp (%s)", r.Height, formatBytes(r.Bytes))
		}
		t.AddRow("Qualities", strings.Join(parts, ", "))
	}
	if v.Description != "" {
		t.AddRow("Description", v.Description)
	}
	if len(v.Subtitles) > 0 {
		langs := make([]string, len(v.Subtitles))
		for i, s := range v.Subtitles {
			langs[i] = s.Lang
			if s.Default {
				langs[i] += " (default)"
			}
		}
		t.AddRow("Subtitles", strings.Join(langs, ", "))
	}
	if len(v.Chapters) > 0 {
		t.AddRow("Chapters", strconv.Itoa(len(v.Chapters)))
	}
	t.AddRow("Embed URL", dash(v.EmbedURL))
	if v.PosterURL != "" {
		t.AddRow("Poster", "set")
	}
	if v.DeletedAt != "" {
		t.AddRow("In trash since", v.DeletedAt)
		t.AddRow("Purged after", dash(v.PurgeAfter))
	}
	t.AddRow("Created", dash(v.CreatedAt))
	t.AddRow("Ready", dash(v.ReadyAt))
	t.Render()
}

// --- list ---

func vidListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <library>",
		Short: "List the videos of a library (newest first)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			if s, _ := cmd.Flags().GetString("status"); s != "" {
				q.Set("status", s)
			}
			if tr, _ := cmd.Flags().GetBool("trash"); tr {
				q.Set("trash", "true")
			}
			limit, _ := cmd.Flags().GetInt("limit")
			offset, _ := cmd.Flags().GetInt("offset")
			q.Set("limit", strconv.Itoa(limit))
			q.Set("offset", strconv.Itoa(offset))
			resp, err := call(cmd, "Fetching videos...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(libPath(args[0]) + "/videos?" + q.Encode())
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Videos []video `json:"videos"`
				Total  int     `json:"total"`
			}
			if err := parse(resp, &r); err != nil {
				return err
			}
			trash, _ := cmd.Flags().GetBool("trash")
			headers := []string{"UUID", "Title", "Status", "Duration", "Size", "Created"}
			if trash {
				headers[5] = "Purged after"
			}
			t := output.NewTable("Videos", headers)
			for _, v := range r.Videos {
				status := videoStatus(v.Status)
				if v.Status == "encoding" && v.EncodeProgress != nil {
					status += fmt.Sprintf(" %d%%", *v.EncodeProgress)
				}
				last := dash(v.CreatedAt)
				if trash {
					last = dash(v.PurgeAfter)
				}
				t.AddRow(v.UUID, v.Title, status, formatDuration(v.DurationMS), bytesPtr(v.SourceBytes), last)
			}
			t.Render()
			if offset+len(r.Videos) < r.Total {
				output.PrintInfo(fmt.Sprintf("%d of %d shown: use --offset %d for more", len(r.Videos), r.Total, offset+limit))
			}
			return nil
		},
	}
	cmd.Flags().String("status", "", "Only videos in this state: created, uploading, fetching, uploaded, encoding, ready or failed")
	cmd.Flags().Bool("trash", false, "List the videos in the trash instead")
	cmd.Flags().Int("limit", 50, "Videos per page (1-200)")
	cmd.Flags().Int("offset", 0, "Videos to skip")
	return cmd
}

// --- show ---

func vidShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <library> <video>",
		Short: "Show a video: state, qualities, subtitles and embed URL",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching video...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(videoPath(args[0], args[1]))
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var v video
			if err := parse(resp, &v); err != nil {
				return err
			}
			renderVideo("Video", v)
			return nil
		},
	}
}

// --- import ---

func importCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <library> --url <url>",
		Short: "Create a video from a public URL",
		Long: `Create a video by having CubePath download a file from a public http(s) URL. The
video is "fetching", then "encoding", then "ready"; a URL that cannot be downloaded
leaves it "failed". The URL must be on the default port, without credentials, and
resolve to public addresses only. The size is not known until it is downloaded, so
the storage quota can only be checked against what you already use.`,
		Example: `  cubecli stream video import 7f3a... --url https://example.com/talk.mp4 --title "Talk" --wait`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			u, _ := cmd.Flags().GetString("url")
			body := map[string]interface{}{"url": u}
			if t, _ := cmd.Flags().GetString("title"); t != "" {
				body["title"] = t
			}
			resp, err := call(cmd, "Starting import...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Post(libPath(args[0])+"/videos/fetch", body)
			})
			if err != nil {
				return err
			}
			var v video
			if err := parse(resp, &v); err != nil {
				return err
			}
			if shouldWait(cmd) {
				return waitAndReport(cmd, args[0], v.UUID)
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			renderVideo("Video Import Started", v)
			output.PrintInfo("Follow it with: cubecli stream video wait " + args[0] + " " + v.UUID)
			return nil
		},
	}
	cmd.Flags().String("url", "", "http(s) address of the file")
	_ = cmd.MarkFlagRequired("url")
	cmd.Flags().String("title", "", "Title (default: the file name in the URL)")
	addWaitFlags(cmd)
	return cmd
}

// --- update ---

func vidUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <library> <video>",
		Short: "Change the title or the description of a video",
		Long: `Change the title (1-255 characters) and/or the description (plain text, up to
1000 characters). An empty --description removes it.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if cmd.Flags().Changed("title") {
				v, _ := cmd.Flags().GetString("title")
				body["title"] = v
			}
			if cmd.Flags().Changed("description") {
				v, _ := cmd.Flags().GetString("description")
				if v == "" {
					body["description"] = nil
				} else {
					body["description"] = v
				}
			}
			if len(body) == 0 {
				return fmt.Errorf("nothing to change: pass --title or --description")
			}
			resp, err := call(cmd, "Updating video...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Patch(videoPath(args[0], args[1]), body)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Video updated")
			return nil
		},
	}
	cmd.Flags().String("title", "", "New title")
	cmd.Flags().String("description", "", "New description (\"\" removes it)")
	return cmd
}

// --- delete / restore ---

func vidDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <library> <video>",
		Short: "Move a video to the trash (kept 7 days)",
		Long: `Move a video to the trash. It stops playing and listing at once and its files
leave the CDN; they are kept seven days, during which "stream video restore" brings
it back, and then purged for good.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			label := args[1]
			if v, _, err := getVideo(cmd, args[0], args[1]); err == nil && v.Title != "" {
				label = fmt.Sprintf("%q", v.Title)
			}
			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Delete video %s? It stops playing now and is purged after 7 days.", label)) {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Deleting video...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Delete(videoPath(args[0], args[1]))
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Video moved to the trash for 7 days")
			output.PrintInfo("Bring it back with: cubecli stream video restore " + args[0] + " " + args[1])
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

func vidRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restore <library> <video>",
		Short: "Take a video out of the trash (within its 7 days)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Restoring video...", func() (json.RawMessage, error) {
				return restoreVideo(cmdutil.GetClient(cmd), videoPath(args[0], args[1])+"/restore", restorePause)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Video restored")
			return nil
		},
	}
}

// restoreAttempts bounds the repeats of a restore: the API moves the files back for up to 20 s per call and answers 503
// while some are left, so a big video takes a few calls.
const restoreAttempts = 10

var restorePause = 2 * time.Second

func restoreVideo(c *api.Client, path string, pause time.Duration) (json.RawMessage, error) {
	var resp json.RawMessage
	var err error
	for attempt := 1; attempt <= restoreAttempts; attempt++ {
		resp, err = c.Post(path, nil)
		var apiErr *api.APIError
		if err == nil || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable {
			return resp, err
		}
		time.Sleep(pause)
	}
	return resp, err
}

// --- reencode ---

func vidReencodeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reencode <library> <video>",
		Short: "Encode a ready or failed video again",
		Long: `Start a new encoding of a video from its stored original, with the qualities and
watermark the library has now. A ready video keeps playing the old version until
the new one is ready. It counts against the monthly encoding quota.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Starting encoding...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Post(videoPath(args[0], args[1])+"/reencode", nil)
			})
			if err != nil {
				return err
			}
			if shouldWait(cmd) {
				return waitAndReport(cmd, args[0], args[1])
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Encoding started")
			output.PrintInfo("Follow it with: cubecli stream video wait " + args[0] + " " + args[1])
			return nil
		},
	}
	addWaitFlags(cmd)
	return cmd
}

// --- abort ---

func vidAbortCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "abort <library> <video>",
		Short: "Cancel an upload that is still open",
		Long: `Cancel the upload of a video that has not been completed (one a crashed or killed
"stream video upload" left behind). The video is left "failed". An upload open for
24 hours is cancelled by the platform on its own.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Cancel the open upload of video "+args[1]+"?") {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Cancelling upload...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Post(videoPath(args[0], args[1])+"/upload/abort", nil)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Upload cancelled")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- wait ---

// pollEvery is how often `wait` asks the API; tests lower it.
var pollEvery = 3 * time.Second

func addWaitFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("wait", false, "Wait until the video is ready or failed")
	cmd.Flags().Duration("timeout", 2*time.Hour, "How long --wait waits before giving up")
}

func shouldWait(cmd *cobra.Command) bool {
	w, _ := cmd.Flags().GetBool("wait")
	return w
}

func waitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "wait <library> <video>",
		Short: "Wait until a video is ready or failed",
		Long: `Wait until a video has been encoded. Exits 0 when it is ready and with an error
when it fails or --timeout passes, so it can gate a script.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return waitAndReport(cmd, args[0], args[1])
		},
	}
	cmd.Flags().Duration("timeout", 2*time.Hour, "How long to wait before giving up")
	return cmd
}

func waitAndReport(cmd *cobra.Command, lib, vid string) error {
	timeout, _ := cmd.Flags().GetDuration("timeout")
	ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()
	v, resp, err := waitForVideo(ctx, cmd, lib, vid)
	if err != nil {
		return err
	}
	if cmdutil.IsJSON(cmd) {
		if perr := output.PrintJSON(resp); perr != nil {
			return perr
		}
	} else {
		renderVideo("Video", v)
	}
	if v.Status == "failed" {
		reason := v.Error
		if reason == "" {
			reason = "no reason given"
		}
		if v.ErrorMessage != "" {
			reason += " (" + v.ErrorMessage + ")"
		}
		return fmt.Errorf("video %s failed: %s", vid, reason)
	}
	if !cmdutil.IsJSON(cmd) {
		output.PrintSuccess("Video is ready")
	}
	return nil
}

// waitForVideo polls until the video is ready or failed. It prints a line whenever the state or the
// progress moves, except with --json.
func waitForVideo(ctx context.Context, cmd *cobra.Command, lib, vid string) (video, json.RawMessage, error) {
	last := ""
	for {
		var v video
		resp, err := cmdutil.GetClient(cmd).Get(videoPath(lib, vid))
		if err == nil {
			err = parse(resp, &v)
		}
		if err != nil {
			return v, nil, err
		}
		if v.Status == "ready" || v.Status == "failed" {
			return v, resp, nil
		}
		line := v.Status
		if v.Status == "encoding" && v.EncodeProgress != nil {
			line = fmt.Sprintf("encoding %d%%", (*v.EncodeProgress/10)*10)
		}
		if line != last && !cmdutil.IsJSON(cmd) {
			output.PrintInfo("Video is " + line)
		}
		last = line
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return v, nil, fmt.Errorf("timed out waiting for video %s (still %s); follow it with: cubecli stream video wait %s %s", vid, v.Status, lib, vid)
			}
			return v, nil, ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}
