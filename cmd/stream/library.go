package stream

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func libraryCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "library",
		Aliases: []string{"lib", "libraries"},
		Short:   "Manage video libraries",
	}
	c.AddCommand(libListCmd(), libShowCmd(), libCreateCmd(), libUpdateCmd(), libDeleteCmd(),
		libDomainsCmd(), libPlayerCmd(), libWatermarkCmd())
	return c
}

func getLibrary(cmd *cobra.Command, uuid string) (library, json.RawMessage, error) {
	var l library
	resp, err := cmdutil.GetClient(cmd).Get(libPath(uuid))
	if err != nil {
		return l, nil, err
	}
	return l, resp, parse(resp, &l)
}

func renderLibrary(title string, l library) {
	t := output.NewTable(title, []string{"Field", "Value"})
	t.AddRow("UUID", l.UUID)
	t.AddRow("Name", l.Name)
	t.AddRow("Status", output.FormatStatus(l.Status))
	if l.Error != "" {
		t.AddRow("Error", l.Error)
	}
	t.AddRow("Protection", l.Protection)
	t.AddRow("Qualities", joinInts(l.Resolutions, "p"))
	if l.ProjectID != nil {
		t.AddRow("Project", strconv.Itoa(*l.ProjectID))
	}
	if l.VideoCount != nil {
		t.AddRow("Videos", strconv.Itoa(*l.VideoCount))
	}
	t.AddRow("Delivery host", dash(l.DeliveryHost))
	t.AddRow("Embed base URL", dash(l.EmbedBaseURL))
	if l.AllowedDomains != nil {
		if len(l.AllowedDomains) == 0 {
			t.AddRow("Allowed domains", "none (any site can embed)")
		} else {
			t.AddRow("Allowed domains", strings.Join(l.AllowedDomains, ", "))
		}
	}
	if l.DRM != nil && l.DRM.Enabled {
		t.AddRow("DRM", strings.Join(l.DRM.Systems, ", "))
	}
	if l.Watermark != nil {
		t.AddRow("Watermark", fmt.Sprintf("%s, %d%% wide, %d%% opacity", l.Watermark.Position, l.Watermark.Scale, l.Watermark.Opacity))
	}
	if len(l.Player) > 0 && string(l.Player) != "null" && string(l.Player) != "{}" {
		t.AddRow("Player settings", string(l.Player))
	}
	t.AddRow("Created", dash(l.CreatedAt))
	t.Render()
}

// --- list ---

func libListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the video libraries of the organization",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching libraries...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get("/video/libraries")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var libs []library
			if err := parse(resp, &libs); err != nil {
				return err
			}
			t := output.NewTable("Video Libraries", []string{"UUID", "Name", "Status", "Protection", "Videos", "Qualities"})
			for _, l := range libs {
				n := "-"
				if l.VideoCount != nil {
					n = strconv.Itoa(*l.VideoCount)
				}
				t.AddRow(l.UUID, l.Name, output.FormatStatus(l.Status), l.Protection, n, joinInts(l.Resolutions, "p"))
			}
			t.Render()
			return nil
		},
	}
}

// --- show ---

func libShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <library>",
		Short: "Show a library: protection, qualities, allowed domains and player settings",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := call(cmd, "Fetching library...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Get(libPath(args[0]))
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var l library
			if err := parse(resp, &l); err != nil {
				return err
			}
			renderLibrary("Video Library", l)
			return nil
		},
	}
}

// --- create ---

func checkProtection(p string) error {
	if p != "signed" && p != "public" {
		return fmt.Errorf("--protection must be signed or public")
	}
	return nil
}

func libCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a video library",
		Long: `Create a video library. It is set up in the background (status "provisioning"
for about a minute, then "active"); a video can be uploaded once it is active.

--protection signed (default) serves the files only through the player page, with
short-lived signed URLs. --protection public serves them from the CDN zone as they
are: anyone with a file URL can watch it.

--resolutions picks the qualities every video is encoded to (240, 360, 480, 720,
1080, 1440, 2160; all of them by default). Nothing is encoded above the original.
--project chooses the project of the library (required with a token limited to
projects; default: the organization's first project). Each project with Stream
has its own storage, so libraries in different projects do not share files. A
library cannot be moved to another project afterwards.

Creating a library creates its storage and CDN zone, billed at Object Storage and
CDN prices.`,
		Example: `  cubecli stream library create "Courses"
  cubecli stream library create "Promo" --protection public --resolutions 480,720,1080`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			protection, _ := cmd.Flags().GetString("protection")
			if err := checkProtection(protection); err != nil {
				return err
			}
			body := map[string]interface{}{"name": args[0], "protection": protection}
			res, set, err := parseResolutions(cmd)
			if err != nil {
				return err
			}
			if set {
				body["resolutions"] = res
			}
			drm, drmSet, err := parseDRM(cmd)
			if err != nil {
				return err
			}
			if drmSet {
				body["drm"] = drm
			}
			if id, ok := intFlagValue(cmd, "project"); ok {
				body["project_id"] = id
			}
			resp, err := call(cmd, "Creating library...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Post("/video/libraries", body)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var l library
			if err := parse(resp, &l); err != nil {
				return err
			}
			renderLibrary("Video Library Created", l)
			output.PrintInfo("It is being set up; wait for status active: cubecli stream library show " + l.UUID)
			return nil
		},
	}
	cmd.Flags().String("protection", "signed", "signed (player page only) or public (files served by the CDN)")
	cmd.Flags().IntSlice("resolutions", nil, "Qualities to encode: 240,360,480,720,1080,1440,2160 (default all)")
	cmd.Flags().IntP("project", "p", 0, "Project ID of the library (required with a token limited to projects; default: the organization's first project)")
	addDRMFlags(cmd)
	return cmd
}

// --- update ---

func libUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <library>",
		Short: "Rename a library or change its protection or qualities",
		Long: `Rename a library, switch it between signed and public, or change the qualities.
New qualities apply to the videos encoded from then on: nothing already encoded is
encoded again (use "stream video reencode"). Switching to public makes the files
of every video reachable by anyone who has their URL; it asks for confirmation.

--drm turns on DRM (Widevine, PlayReady and FairPlay, or the ones in --drm-systems)
for the videos encoded from then on; --no-drm turns it off. It needs the video_drm
permission of the organization and signed protection. Every license has a cost.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				name, _ := cmd.Flags().GetString("name")
				body["name"] = name
			}
			if cmd.Flags().Changed("protection") {
				p, _ := cmd.Flags().GetString("protection")
				if err := checkProtection(p); err != nil {
					return err
				}
				body["protection"] = p
			}
			res, set, err := parseResolutions(cmd)
			if err != nil {
				return err
			}
			if set {
				body["resolutions"] = res
			}
			drm, drmSet, err := parseDRM(cmd)
			if err != nil {
				return err
			}
			if drmSet {
				body["drm"] = drm
			}
			if len(body) == 0 {
				return fmt.Errorf("nothing to change: pass --name, --protection, --resolutions, --drm or --no-drm")
			}
			if body["protection"] == "public" {
				if !cmdutil.CheckForce(cmd, "Make the files of library "+args[0]+" public? Anyone with a file URL can watch them.") {
					output.PrintWarning("Aborted")
					return nil
				}
			}
			resp, err := call(cmd, "Updating library...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Patch(libPath(args[0]), body)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var l library
			if err := parse(resp, &l); err != nil {
				return err
			}
			renderLibrary("Video Library", l)
			output.PrintSuccess("Library updated")
			return nil
		},
	}
	cmd.Flags().String("name", "", "New name")
	cmd.Flags().String("protection", "", "signed or public")
	cmd.Flags().IntSlice("resolutions", nil, "Qualities for the next encodings: 240,360,480,720,1080,1440,2160")
	addDRMFlags(cmd)
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- delete ---

func libDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <library>",
		Short: "Delete a library and every video in it",
		Long: `Delete a library. A library without videos goes at once; one with videos (also
those in the trash) stops playing immediately and its videos are purged for good in
the background. There is no restore.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, _, err := getLibrary(cmd, args[0])
			if err != nil {
				return err
			}
			videos := ""
			if l.VideoCount != nil && *l.VideoCount > 0 {
				videos = fmt.Sprintf(" and its %d videos", *l.VideoCount)
			}
			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Delete library %q%s? This cannot be undone.", l.Name, videos)) {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Deleting library...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Delete(libPath(args[0]))
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Status string `json:"status"`
			}
			_ = json.Unmarshal(resp, &r)
			if r.Status == "deleting" {
				output.PrintSuccess("Library is being deleted; its videos are purged in the background")
			} else {
				output.PrintSuccess("Library deleted")
			}
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// --- domains ---

func libDomainsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "domains <library>",
		Short: "Show or set the sites allowed to embed the player",
		Long: `Show the allowed domains of a library, or change them. With no domain the
player can be embedded anywhere. It is a soft lock: it makes browsers refuse the
embed on other sites (frame-ancestors, CORS and the Referer check), but it does not
stop anyone who is not using a browser, so it is not access control. For that, use
a signed library.

--set replaces the list, --add and --remove (together if you like) edit it, --clear
empties it. Domains are
host names only (no scheme, port, path or wildcard), at most 50.`,
		Example: `  cubecli stream library domains 7f3a...
  cubecli stream library domains 7f3a... --set example.com,www.example.com
  cubecli stream library domains 7f3a... --add blog.example.com`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			set, _ := cmd.Flags().GetStringSlice("set")
			add, _ := cmd.Flags().GetStringSlice("add")
			remove, _ := cmd.Flags().GetStringSlice("remove")
			clear, _ := cmd.Flags().GetBool("clear")
			modes := 0 // --add and --remove can go together; --set and --clear stand alone
			for _, f := range []string{"set", "clear"} {
				if cmd.Flags().Changed(f) {
					modes++
				}
			}
			edits := cmd.Flags().Changed("add") || cmd.Flags().Changed("remove")
			if modes > 1 || (modes == 1 && edits) {
				return fmt.Errorf("use --set, --clear, or --add and --remove: not a mix")
			}
			if edits {
				modes = 1
			}

			client := cmdutil.GetClient(cmd)
			var domains []string
			switch {
			case modes == 0:
				l, _, err := getLibrary(cmd, args[0])
				if err != nil {
					return err
				}
				if cmdutil.IsJSON(cmd) {
					return output.PrintJSON(map[string]interface{}{"domains": nonNil(l.AllowedDomains)})
				}
				printDomains(l.AllowedDomains)
				return nil
			case cmd.Flags().Changed("set"):
				domains = set
			case clear:
				domains = []string{}
			default:
				l, _, err := getLibrary(cmd, args[0])
				if err != nil {
					return err
				}
				domains = editDomains(l.AllowedDomains, add, remove)
			}
			domains = lowerAll(domains)
			resp, err := call(cmd, "Saving domains...", func() (json.RawMessage, error) {
				return client.Put(libPath(args[0])+"/allowed-domains", map[string]interface{}{"domains": nonNil(domains)})
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			var r struct {
				Domains []string `json:"domains"`
			}
			if err := parse(resp, &r); err != nil {
				return err
			}
			printDomains(r.Domains)
			output.PrintSuccess("Allowed domains saved")
			return nil
		},
	}
	cmd.Flags().StringSlice("set", nil, "Replace the list with these domains")
	cmd.Flags().StringSlice("add", nil, "Add these domains")
	cmd.Flags().StringSlice("remove", nil, "Remove these domains")
	cmd.Flags().Bool("clear", false, "Remove every domain: any site can embed")
	return cmd
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func lowerAll(s []string) []string {
	out := make([]string, 0, len(s))
	for _, d := range s {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			out = append(out, d)
		}
	}
	return out
}

func editDomains(current, add, remove []string) []string {
	drop := map[string]bool{}
	for _, d := range lowerAll(remove) {
		drop[d] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, d := range append(lowerAll(current), lowerAll(add)...) {
		if drop[d] || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func printDomains(d []string) {
	if len(d) == 0 {
		fmt.Println("No allowed domains: any site can embed the player.")
		return
	}
	t := output.NewTable("Allowed Domains", []string{"Domain"})
	for _, x := range d {
		t.AddRow(x)
	}
	t.Render()
}

// --- player settings ---

func libPlayerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "player <library>",
		Short: "Show or set the player appearance of a library",
		Long: `Show the player settings of a library, or replace them. The settings are applied
as a whole: what you pass here replaces the previous settings, so anything left out
goes back to its default. --reset clears them all.

The keys are lang (auto, es, en), color (#rgb or #rrggbb), controls (show or hide
each of play, big_play, volume, time_current, duration, progress, captions,
settings, pip, airplay, cast, fullscreen), controls_off, rates (1 to 12 playback
speeds from 0.25 to 4 in steps of 0.05, including 1) and compact. --file takes a
JSON object with those keys (or {"ui": {...}}).`,
		Example: `  cubecli stream library player 7f3a...
  cubecli stream library player 7f3a... --color "#ff5500" --lang en --rates 0.5,1,1.5,2
  cubecli stream library player 7f3a... --control pip=false --control airplay=false
  cubecli stream library player 7f3a... --reset`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ui, reset, err := buildUI(cmd)
			if err != nil {
				return err
			}
			if ui == nil && !reset {
				l, resp, err := getLibrary(cmd, args[0])
				if err != nil {
					return err
				}
				if cmdutil.IsJSON(cmd) {
					var raw map[string]json.RawMessage
					_ = json.Unmarshal(resp, &raw)
					p := raw["player"]
					if len(p) == 0 {
						p = json.RawMessage("{}")
					}
					return output.PrintJSON(p)
				}
				if len(l.Player) == 0 || string(l.Player) == "{}" || string(l.Player) == "null" {
					fmt.Println("The player uses its default settings.")
				} else {
					fmt.Println(string(l.Player))
				}
				return nil
			}
			var payload interface{}
			if reset {
				payload = map[string]interface{}{"ui": nil}
			} else {
				payload = map[string]interface{}{"ui": ui}
			}
			resp, err := call(cmd, "Saving player settings...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Patch(libPath(args[0])+"/player", payload)
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Player settings saved")
			return nil
		},
	}
	cmd.Flags().String("file", "", "JSON with the settings (\"-\" for stdin); replaces the other flags")
	cmd.Flags().String("lang", "", "Player language: auto, es or en")
	cmd.Flags().String("color", "", "Main colour, #rgb or #rrggbb")
	cmd.Flags().Float64Slice("rates", nil, "Playback speeds, 1 included: 0.5,1,1.5,2")
	cmd.Flags().StringArray("control", nil, "Show or hide a control: <id>=true|false (repeatable)")
	cmd.Flags().Bool("controls-off", false, "Hide every control")
	cmd.Flags().Bool("compact", false, "Compact layout")
	cmd.Flags().Bool("reset", false, "Back to the default settings")
	return cmd
}

func buildUI(cmd *cobra.Command) (map[string]interface{}, bool, error) {
	reset, _ := cmd.Flags().GetBool("reset")
	file, _ := cmd.Flags().GetString("file")
	anyFlag := false
	for _, f := range []string{"lang", "color", "rates", "control", "controls-off", "compact"} {
		if cmd.Flags().Changed(f) {
			anyFlag = true
		}
	}
	if reset && (anyFlag || file != "") {
		return nil, false, fmt.Errorf("--reset cannot be combined with other settings")
	}
	if reset {
		return nil, true, nil
	}
	if file != "" {
		if anyFlag {
			return nil, false, fmt.Errorf("--file replaces the other flags: use one or the other")
		}
		var doc map[string]interface{}
		if err := cmdutil.ReadJSONFile(file, &doc); err != nil {
			return nil, false, err
		}
		if inner, ok := doc["ui"].(map[string]interface{}); ok && len(doc) == 1 {
			doc = inner
		}
		return doc, false, nil
	}
	if !anyFlag {
		return nil, false, nil
	}
	ui := map[string]interface{}{}
	if v, _ := cmd.Flags().GetString("lang"); cmd.Flags().Changed("lang") {
		ui["lang"] = v
	}
	if v, _ := cmd.Flags().GetString("color"); cmd.Flags().Changed("color") {
		ui["color"] = v
	}
	if cmd.Flags().Changed("rates") {
		rates, _ := cmd.Flags().GetFloat64Slice("rates")
		ui["rates"] = rates
	}
	if cmd.Flags().Changed("controls-off") {
		v, _ := cmd.Flags().GetBool("controls-off")
		ui["controls_off"] = v
	}
	if cmd.Flags().Changed("compact") {
		v, _ := cmd.Flags().GetBool("compact")
		ui["compact"] = v
	}
	if cmd.Flags().Changed("control") {
		raw, _ := cmd.Flags().GetStringArray("control")
		controls := map[string]bool{}
		for _, item := range raw {
			id, val, ok := strings.Cut(item, "=")
			b, err := strconv.ParseBool(val)
			if !ok || id == "" || err != nil {
				return nil, false, fmt.Errorf("invalid --control %q: use <id>=true or <id>=false", item)
			}
			controls[id] = b
		}
		ui["controls"] = controls
	}
	return ui, false, nil
}

// --- watermark ---

func libWatermarkCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "watermark",
		Short: "Manage the watermark laid over the videos of a library",
		Long: `The watermark is an image (PNG, JPEG or WebP, at most 1 MiB) laid over every
quality of the videos encoded from then on. Videos already encoded keep their
files until they are encoded again ("stream video reencode").`,
	}
	c.AddCommand(wmSetCmd(), wmRemoveCmd())
	return c
}

func wmFields(cmd *cobra.Command) map[string]interface{} {
	body := map[string]interface{}{}
	if cmd.Flags().Changed("position") {
		v, _ := cmd.Flags().GetString("position")
		body["position"] = v
	}
	if v, ok := intFlagValue(cmd, "scale"); ok {
		body["scale_pct"] = v
	}
	if v, ok := intFlagValue(cmd, "opacity"); ok {
		body["opacity"] = v
	}
	return body
}

func wmSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <library> [image]",
		Short: "Set the watermark image, or change how it is laid",
		Long: `With an image file, upload it as the watermark of the library (replacing the
previous one). Without a file, change the position, size or opacity of the one it
has. Position: top-left, top-right, bottom-left, bottom-right (default) or center.
--scale is the percent of the width of each quality (5-30, default 15) and
--opacity 10-100 (default 80). The image needs at least 16 px on its short side and
no more than 10:1 between its sides.`,
		Example: `  cubecli stream library watermark set 7f3a... logo.png --position top-right
  cubecli stream library watermark set 7f3a... --opacity 50`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			fields := wmFields(cmd)
			client := cmdutil.GetClient(cmd)
			var resp json.RawMessage
			var err error
			if len(args) == 2 {
				content, rerr := readLimited(args[1], 1*mib, "watermark")
				if rerr != nil {
					return rerr
				}
				text := map[string]string{}
				for k, v := range fields {
					text[k] = fmt.Sprint(v)
				}
				resp, err = call(cmd, "Uploading watermark...", func() (json.RawMessage, error) {
					return client.Multipart("PUT", libPath(args[0])+"/watermark", text, "file", baseName(args[1]), content)
				})
			} else {
				if len(fields) == 0 {
					return fmt.Errorf("give an image file, or --position, --scale or --opacity")
				}
				resp, err = call(cmd, "Updating watermark...", func() (json.RawMessage, error) {
					return client.Patch(libPath(args[0])+"/watermark", fields)
				})
			}
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Watermark saved. It applies to the videos encoded from now on.")
			return nil
		},
	}
	cmd.Flags().String("position", "", "top-left, top-right, bottom-left, bottom-right or center")
	cmd.Flags().Int("scale", 0, "Percent of the width of each quality (5-30)")
	cmd.Flags().Int("opacity", 0, "Opacity in percent (10-100)")
	return cmd
}

func wmRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <library>",
		Short: "Remove the watermark",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Remove the watermark of library "+args[0]+"?") {
				output.PrintWarning("Aborted")
				return nil
			}
			resp, err := call(cmd, "Removing watermark...", func() (json.RawMessage, error) {
				return cmdutil.GetClient(cmd).Delete(libPath(args[0]) + "/watermark")
			})
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			output.PrintSuccess("Watermark removed. Videos already encoded keep it until they are encoded again.")
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}

// readLimited reads a small file whole, refusing one over max bytes before reading it.
func readLimited(path string, max int64, what string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s file: %w", what, err)
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	if st.Size() > max {
		return nil, fmt.Errorf("%s file is %s: the limit is %s", what, formatBytes(st.Size()), formatBytes(max))
	}
	return os.ReadFile(path)
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
