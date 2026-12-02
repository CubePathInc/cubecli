package cdn

import (
	"fmt"

	"github.com/spf13/cobra"
)

// addZoneSettingsFlags adds the HTTPS, HSTS, WebSockets, image and challenge flags of a zone update.
func addZoneSettingsFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("always-https", false, "Redirect plain HTTP requests to HTTPS (--always-https=false to turn it off)")
	cmd.Flags().String("min-tls", "", "Lowest TLS version the zone accepts: 1.2 or 1.3")
	cmd.Flags().Bool("hsts", false, "Send Strict-Transport-Security (--hsts=false sends max-age=0 so browsers forget it)")
	cmd.Flags().Int("hsts-max-age", 0, "HSTS max-age in seconds, 300 to 63072000")
	cmd.Flags().Bool("hsts-include-subdomains", false, "HSTS also applies to every subdomain")
	cmd.Flags().Bool("hsts-preload", false, "Mark the host for browser preload lists (needs --hsts-include-subdomains and a max-age of at least 31536000; hard to undo)")
	cmd.Flags().Bool("websockets", false, "Let WebSocket connections through to the origin (--websockets=false to refuse them)")
	cmd.Flags().Bool("image-transform", false, "Serve /cdn-cgi/image/<options>/<path> through the image service (--image-transform=false to turn it off)")
	cmd.Flags().Int("challenge-ttl", 0, "Minutes a visitor that solved the JS challenge is not asked again, 10 to 1440")
	cmd.Flags().Int("challenge-difficulty", 0, "Proof-of-work difficulty of the JS challenge, 12 to 20")
}

// zoneSettingsBody adds to body the fields of the settings flags that were set.
func zoneSettingsBody(cmd *cobra.Command, body map[string]interface{}) error {
	f := cmd.Flags()

	https := map[string]interface{}{}
	if f.Changed("always-https") {
		v, _ := f.GetBool("always-https")
		https["always_use_https"] = v
	}
	if f.Changed("min-tls") {
		v, _ := f.GetString("min-tls")
		if v != "1.2" && v != "1.3" {
			return fmt.Errorf("--min-tls must be 1.2 or 1.3")
		}
		https["min_tls_version"] = v
	}

	hsts := map[string]interface{}{}
	if f.Changed("hsts") {
		v, _ := f.GetBool("hsts")
		hsts["enabled"] = v
	}
	if f.Changed("hsts-max-age") {
		v, _ := f.GetInt("hsts-max-age")
		if v < 300 || v > 63072000 {
			return fmt.Errorf("--hsts-max-age must be between 300 and 63072000")
		}
		hsts["max_age"] = v
	}
	if f.Changed("hsts-include-subdomains") {
		v, _ := f.GetBool("hsts-include-subdomains")
		hsts["include_subdomains"] = v
	}
	if f.Changed("hsts-preload") {
		v, _ := f.GetBool("hsts-preload")
		hsts["preload"] = v
	}
	if len(hsts) > 0 {
		https["hsts"] = hsts
	}
	if len(https) > 0 {
		body["https"] = https
	}

	if f.Changed("websockets") {
		v, _ := f.GetBool("websockets")
		body["websockets_enabled"] = v
	}
	if f.Changed("image-transform") {
		v, _ := f.GetBool("image-transform")
		body["image_transform_enabled"] = v
	}

	challenge := map[string]interface{}{}
	if f.Changed("challenge-ttl") {
		v, _ := f.GetInt("challenge-ttl")
		if v < 10 || v > 1440 {
			return fmt.Errorf("--challenge-ttl must be between 10 and 1440 minutes")
		}
		challenge["ttl_minutes"] = v
	}
	if f.Changed("challenge-difficulty") {
		v, _ := f.GetInt("challenge-difficulty")
		if v < 12 || v > 20 {
			return fmt.Errorf("--challenge-difficulty must be between 12 and 20")
		}
		challenge["difficulty"] = v
	}
	if len(challenge) > 0 {
		body["challenge"] = challenge
	}
	return nil
}
