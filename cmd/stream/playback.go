package stream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

const (
	playbackMinExpires = 300
	playbackMaxExpires = 21600
	componentScript    = `<script type="module" src="https://player.cubepath.stream/static/v1/cubepath-player.js"></script>`
)

// playback is the answer of GET .../videos/<video>/playback: what the web component needs, signed when the library is.
type playback struct {
	Video          string          `json:"video"`
	Library        string          `json:"library"`
	Protection     string          `json:"protection"`
	Src            string          `json:"src"`
	Storyboard     string          `json:"storyboard"`
	Poster         string          `json:"poster"`
	Token          string          `json:"token"`
	ExpiresAt      string          `json:"expires_at"`
	AllowedDomains []string        `json:"allowed_domains"`
	Meta           json.RawMessage `json:"meta"`
}

func getPlayback(cmd *cobra.Command, lib, vid string, expiresIn int) (playback, json.RawMessage, error) {
	var p playback
	path := videoPath(lib, vid) + "/playback"
	if expiresIn > 0 {
		path += "?expires_in=" + url.QueryEscape(fmt.Sprint(expiresIn))
	}
	resp, err := call(cmd, "Getting the playback link...", func() (json.RawMessage, error) {
		return cmdutil.GetClient(cmd).Get(path)
	})
	if err != nil {
		return p, nil, err
	}
	return p, resp, parse(resp, &p)
}

// componentHTML renders the script and the <cubepath-player> element. Every value is HTML escaped, the meta JSON
// included: it carries text the library owner writes (title, subtitle labels, chapters).
func componentHTML(p playback) string {
	var b strings.Builder
	b.WriteString(componentScript + "\n\n")
	fmt.Fprintf(&b, `<cubepath-player src="%s"`, html.EscapeString(p.Src))
	if p.Poster != "" {
		fmt.Fprintf(&b, "\n  poster=\"%s\"", html.EscapeString(p.Poster))
	}
	if p.Storyboard != "" {
		fmt.Fprintf(&b, "\n  storyboard=\"%s\"", html.EscapeString(p.Storyboard))
	}
	if meta := bytes.TrimSpace(p.Meta); len(meta) > 0 && !bytes.Equal(meta, []byte("null")) {
		var compact bytes.Buffer
		if json.Compact(&compact, meta) == nil {
			fmt.Fprintf(&b, "\n  meta=\"%s\"", html.EscapeString(compact.String()))
		}
	}
	b.WriteString("></cubepath-player>")
	return b.String()
}

func expiryNote(p playback) string {
	if p.ExpiresAt == "" {
		return ""
	}
	return "this link expires at " + p.ExpiresAt + ": generate it on your server for each visit"
}

func playbackCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "playback <library> <video>",
		Short: "Get the playback link of a video for the <cubepath-player> web component",
		Long: `Ask the API for what the <cubepath-player> web component needs on your own page:
the manifest URL, poster, storyboard and the player settings (meta). In a signed
library the manifest URL carries a playback token that expires; in a public library
there is no token and the link does not expire.

--html prints the script and the <cubepath-player> element with the values escaped.
Without it the command prints the manifest URL and when the link expires. --json
prints the API answer as it is.

Use it to try the component. On a real site your server calls the same route
(GET /video/libraries/<library>/videos/<video>/playback, API key with video:read)
for each visit and writes the answer into the page; do not paste an expiring link
into a static page. The component sends no analytics. Only the first request for a
quality list needs the token: chunks already loading keep working for up to about
seven hours whatever --expires-in is.`,
		Example: `  cubecli stream video playback 7f3a... 91bc...
  cubecli stream video playback 7f3a... 91bc... --html
  cubecli stream video playback 7f3a... 91bc... --expires-in 3600 --json`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			expires, _ := cmd.Flags().GetInt("expires-in")
			if expires < playbackMinExpires || expires > playbackMaxExpires {
				return fmt.Errorf("--expires-in must be between %d and %d seconds", playbackMinExpires, playbackMaxExpires)
			}
			asHTML, _ := cmd.Flags().GetBool("html")
			p, resp, err := getPlayback(cmd, args[0], args[1], expires)
			if err != nil {
				return err
			}
			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(resp)
			}
			if asHTML {
				fmt.Println(componentHTML(p))
			} else {
				fmt.Println(p.Src)
			}
			if note := expiryNote(p); note != "" {
				output.PrintWarning("Signed library: " + note + ". Chunks already loading can keep going for up to about 7 hours.")
			} else {
				output.PrintInfo("Public library: the link does not expire")
			}
			output.PrintInfo("The web component sends no analytics; the iframe player does")
			return nil
		},
	}
	cmd.Flags().Int("expires-in", playbackMaxExpires, "Seconds the playback token is valid, 300 to 21600 (signed libraries)")
	cmd.Flags().Bool("html", false, "Print the <cubepath-player> element instead of the URL")
	return cmd
}
