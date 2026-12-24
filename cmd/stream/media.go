package stream

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// --- subtitles ---

const maxSubtitleBytes = 1 * mib

func subtitlesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "subtitles",
		Aliases: []string{"subs"},
		Short:   "Manage the subtitles of a video",
		Long: `Subtitles are WebVTT or SRT files (UTF-8, or UTF-16 with a BOM; at most 1 MiB), one
per language, up to 20 per video. They are converted to plain WebVTT: only text and
bold, italic and underline are kept, no style or position. They start off unless one
is marked as the default.`,
	}
	c.AddCommand(subAddCmd(), subListCmd(), subUpdateCmd(), subDeleteCmd())
	return c
}

func subPath(lib, vid, lang string) string {
	return videoPath(lib, vid) + "/subtitles/" + lang
}

func subAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <library> <video> <lang> <file>",
		Short: "Add the subtitles of a language, or replace them",
		Long: `Add the subtitles of a language from a .vtt or .srt file. <lang> is a BCP 47 tag
such as es, en or pt-BR. If the language already has subtitles they are replaced,
keeping the label and default flag unless you pass them. --label is the name in the
player menu (default: the name of the language). --default makes these the ones that
start on and takes that from the others.`,
		Example: `  cubecli stream video subtitles add 7f3a... 91bc... es talk.es.srt --label "Español" --default`,
		Args:    cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			content, err := readLimited(args[3], maxSubtitleBytes, "subtitle")
			if err != nil {
				return err
			}
			fields := map[string]string{}
			if cmd.Flags().Changed("label") {
				fields["label"], _ = cmd.Flags().GetString("label")
			}
			if cmd.Flags().Changed("default") {
				d, _ := cmd.Flags().GetBool("default")
				fields["default"] = strconv.FormatBool(d)
			}
			resp, err := call(cmd, "Uploading subtitles...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Multipart("PUT", subPath(args[0], args[1], args[2]), fields, "file", baseName(args[3]), content)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var s subtitle
			if err := parse(resp, &s); err != nil {
				return err
			}
			output.PrintSuccess(fmt.Sprintf("Subtitles %s saved (%d cues)", s.Lang, s.Cues))
			return nil
		},
	}
	cmd.Flags().String("label", "", "Name shown in the player menu")
	cmd.Flags().Bool("default", false, "Start with these subtitles on (--default=false to clear)")
	return cmd
}

func subListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <library> <video>",
		Short: "List the subtitles of a video",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching subtitles...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(videoPath(args[0], args[1]) + "/subtitles")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var subs []subtitle
			if err := parse(resp, &subs); err != nil {
				return err
			}
			t := output.NewTable("Subtitles", []string{"Language", "Label", "Default", "Cues", "Size"})
			for _, s := range subs {
				t.AddRow(s.Lang, s.Label, cmdutil.YesNo(s.Default), strconv.Itoa(s.Cues), formatBytes(s.Bytes))
			}
			t.Render()
			return nil
		},
	}
}

func subUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <library> <video> <lang>",
		Short: "Rename the subtitles of a language or make them the default",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if cmd.Flags().Changed("label") {
				v, _ := cmd.Flags().GetString("label")
				body["label"] = v
			}
			if cmd.Flags().Changed("default") {
				v, _ := cmd.Flags().GetBool("default")
				body["default"] = v
			}
			if len(body) == 0 {
				return fmt.Errorf("nothing to change: pass --label or --default")
			}
			resp, err := call(cmd, "Updating subtitles...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Patch(subPath(args[0], args[1], args[2]), body)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Subtitles updated")
			return nil
		},
	}
	cmd.Flags().String("label", "", "Name shown in the player menu")
	cmd.Flags().Bool("default", false, "Start with these subtitles on (--default=false to clear)")
	return cmd
}

func subDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <library> <video> <lang>",
		Short: "Delete the subtitles of a language",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Delete the %s subtitles of video %s?", args[2], args[1])) {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Deleting subtitles...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Delete(subPath(args[0], args[1], args[2]))
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Subtitles deleted")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- chapters ---

func chaptersCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "chapters",
		Short: "Manage the chapters of a video",
		Long: `Chapters mark points of the timeline with a title. Up to 100 per video, starting
between 0 and 100 hours, at least one second apart, each title 1-100 characters.`,
	}
	c.AddCommand(chapShowCmd(), chapSetCmd())
	return c
}

func chapShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <library> <video>",
		Short: "List the chapters of a video",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching chapters...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(videoPath(args[0], args[1]) + "/chapters")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Chapters []chapter `json:"chapters"`
			}
			if err := parse(resp, &r); err != nil {
				return err
			}
			t := output.NewTable("Chapters", []string{"Start", "Title"})
			for _, c := range r.Chapters {
				t.AddRow(clock(c.StartSeconds), c.Title)
			}
			t.Render()
			return nil
		},
	}
}

func chapSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <library> <video>",
		Short: "Replace the chapters of a video from a file",
		Long: `Replace all the chapters with the ones in --file ("-" reads stdin). The file is
either JSON ({"chapters":[{"start_seconds":0,"title":"Intro"}]} or just the list) or
plain text with one chapter per line, a time and a title:

  0:00 Intro
  1:30 First topic
  1:02:15 Questions

--clear removes every chapter.`,
		Example: `  cubecli stream video chapters set 7f3a... 91bc... --file chapters.txt`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			file, _ := cmd.Flags().GetString("file")
			clear, _ := cmd.Flags().GetBool("clear")
			if (file == "") == !clear {
				return fmt.Errorf("pass --file or --clear")
			}
			chapters := []chapter{}
			if file != "" {
				data, err := readAll(file)
				if err != nil {
					return err
				}
				if chapters, err = parseChapters(data); err != nil {
					return err
				}
			} else if !cmdutil.CheckForce(cmd, "Remove every chapter of video "+args[1]+"?") {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Saving chapters...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Put(videoPath(args[0], args[1])+"/chapters", map[string]interface{}{"chapters": chapters})
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess(fmt.Sprintf("%d chapters saved", len(chapters)))
			return nil
		},
	}
	cmd.Flags().String("file", "", "JSON or text file with the chapters (\"-\" for stdin)")
	cmd.Flags().Bool("clear", false, "Remove every chapter")
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt (with --clear)")
	return cmd
}

func readAll(path string) ([]byte, error) {
	if path == "-" {
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			b.Write(buf[:n])
			if err != nil || b.Len() > 1*mib {
				break
			}
		}
		return []byte(b.String()), nil
	}
	return readLimited(path, 1*mib, "chapters")
}

var chapterLine = regexp.MustCompile(`^\s*(\d+(?::\d{1,2}){1,2})(?:\.\d+)?\s+(.+?)\s*$`)

func parseChapters(data []byte) ([]chapter, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{") {
		var wrapped struct {
			Chapters []chapter `json:"chapters"`
		}
		if strings.HasPrefix(text, "[") {
			if err := json.Unmarshal([]byte(text), &wrapped.Chapters); err != nil {
				return nil, fmt.Errorf("invalid chapters JSON: %w", err)
			}
		} else if err := json.Unmarshal([]byte(text), &wrapped); err != nil {
			return nil, fmt.Errorf("invalid chapters JSON: %w", err)
		}
		if wrapped.Chapters == nil {
			wrapped.Chapters = []chapter{}
		}
		return wrapped.Chapters, nil
	}
	out := []chapter{}
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := chapterLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			return nil, fmt.Errorf("line %d: expected a time and a title, like \"1:30 First topic\"", i+1)
		}
		secs := 0.0
		for _, part := range strings.Split(m[1], ":") {
			n, _ := strconv.Atoi(part)
			secs = secs*60 + float64(n)
		}
		out = append(out, chapter{StartSeconds: secs, Title: m[2]})
	}
	return out, nil
}

func clock(secs float64) string {
	s := int(secs)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// --- poster ---

const maxPosterBytes = 5 * mib

func posterCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "poster",
		Short: "Manage the poster image of a video",
		Long: `The poster is the picture shown before playback. By default it is a still taken
from the video; you can pick one of the six stills taken at 5, 10, 25, 50, 75 and
90% of it, or upload your own (JPEG, PNG or WebP, at most 5 MiB).`,
	}
	c.AddCommand(posterShowCmd(), posterSetCmd(), posterResetCmd())
	return c
}

func posterShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <library> <video>",
		Short: "Show the current poster and the stills you can pick",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching poster...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(videoPath(args[0], args[1]) + "/poster")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Current *struct {
					URL    string `json:"url"`
					Source string `json:"source"`
					Frame  *int   `json:"frame"`
				} `json:"current"`
				Candidates []struct {
					Index int `json:"index"`
				} `json:"candidates"`
			}
			if err := parse(resp, &r); err != nil {
				return err
			}
			switch {
			case r.Current == nil:
				fmt.Println("No poster yet.")
			case r.Current.Frame != nil:
				fmt.Printf("Poster: still %d\n", *r.Current.Frame)
			default:
				fmt.Printf("Poster source: %s\n", r.Current.Source)
			}
			if len(r.Candidates) > 0 {
				fmt.Printf("Stills available: 1 to %d (cubecli stream video poster set ... --frame N)\n", len(r.Candidates))
			}
			return nil
		},
	}
}

func posterSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <library> <video> [image]",
		Short: "Use an uploaded image or one of the stills as the poster",
		Example: `  cubecli stream video poster set 7f3a... 91bc... cover.jpg
  cubecli stream video poster set 7f3a... 91bc... --frame 3`,
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			frame, hasFrame := intFlagValue(cmd, "frame")
			if hasFrame == (len(args) == 3) {
				return fmt.Errorf("give an image file or --frame 1-6")
			}
			client := cmdutil.GetClient(cmd)
			path := videoPath(args[0], args[1]) + "/poster"
			var resp json.RawMessage
			var err error
			if hasFrame {
				if frame < 1 || frame > 6 {
					return fmt.Errorf("--frame must be between 1 and 6")
				}
				resp, err = call(cmd, "Saving poster...", func() (json.RawMessage, error) {
					return client.Put(path, map[string]interface{}{"frame": frame})
				})
			} else {
				content, rerr := readLimited(args[2], maxPosterBytes, "poster")
				if rerr != nil {
					return rerr
				}
				resp, err = call(cmd, "Uploading poster...", func() (json.RawMessage, error) {
					return client.Multipart("PUT", path, nil, "file", baseName(args[2]), content)
				})
			}
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Poster saved")
			return nil
		},
	}
	cmd.Flags().Int("frame", 0, "Use still 1-6 of the video instead of a file")
	return cmd
}

func posterResetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset <library> <video>",
		Short: "Go back to the automatic poster",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete the chosen poster of video "+args[1]+"?") {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Resetting poster...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Delete(videoPath(args[0], args[1]) + "/poster")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Poster back to automatic")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- embed ---

func embedCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "embed <library> <video>",
		Short: "Print the code to embed a video in a web page",
		Long: `Print the iframe that embeds the player page of a video. It works for signed and
public libraries alike: the player page issues the short-lived access itself, so
there is no signed URL to make or renew, and a video that is not ready yet answers
an error page until it is.

If the library has allowed domains, only those sites can show the player (a soft lock
that browsers enforce). --component prints the <cubepath-player> web component
instead, which plays the files straight from the CDN, so it only works for videos of
a public library and counts no analytics.`,
		Example: `  cubecli stream video embed 7f3a... 91bc...
  cubecli stream video embed 7f3a... 91bc... --width 960 --height 540
  cubecli stream video embed 7f3a... 91bc... --component`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			v, _, err := getVideo(cmd, args[0], args[1])
			if err != nil {
				return err
			}
			l, _, err := getLibrary(cmd, args[0])
			if err != nil {
				return err
			}
			comp, _ := cmd.Flags().GetBool("component")
			width, _ := cmd.Flags().GetInt("width")
			height, _ := cmd.Flags().GetInt("height")
			if width < 1 || height < 1 {
				return fmt.Errorf("--width and --height must be positive")
			}
			if v.EmbedURL == "" {
				return fmt.Errorf("the API gave no embed URL for this video")
			}
			iframe := fmt.Sprintf(`<iframe src="%s" width="%d" height="%d" style="border:0" allow="autoplay; fullscreen; picture-in-picture" allowfullscreen loading="lazy"></iframe>`,
				html.EscapeString(v.EmbedURL), width, height)
			snippet := iframe
			if comp {
				if l.Protection != "public" {
					return fmt.Errorf("the web component plays the files from the CDN without the player page's signature, so it only works for public libraries; this one is %s: use the iframe", l.Protection)
				}
				if l.DeliveryHost == "" || v.Attempt < 1 {
					return fmt.Errorf("the video is not ready to be played from the CDN yet")
				}
				src := fmt.Sprintf("https://%s/%s/%d/master.m3u8", l.DeliveryHost, v.UUID, v.Attempt)
				snippet = `<script type="module" src="https://player.cubepath.stream/static/v1/cubepath-player.js"></script>` + "\n" +
					fmt.Sprintf(`<cubepath-player src="%s"`, html.EscapeString(src))
				if v.PosterURL != "" {
					snippet += fmt.Sprintf("\n  poster=\"%s\"", html.EscapeString(v.PosterURL))
				}
				snippet += `></cubepath-player>`
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(map[string]interface{}{
					"embed_url":       v.EmbedURL,
					"snippet":         snippet,
					"component":       comp,
					"status":          v.Status,
					"allowed_domains": nonNil(l.AllowedDomains),
				})
			}
			fmt.Println(snippet)
			if v.Status != "ready" {
				output.PrintWarning("The video is " + v.Status + ": the player shows an error until it is ready")
			}
			if len(l.AllowedDomains) > 0 {
				output.PrintInfo("Only these sites can embed it: " + strings.Join(l.AllowedDomains, ", "))
			}
			return nil
		},
	}
	cmd.Flags().Bool("component", false, "Print the <cubepath-player> web component (public libraries only)")
	cmd.Flags().Int("width", 640, "iframe width in pixels")
	cmd.Flags().Int("height", 360, "iframe height in pixels")
	return cmd
}
