package kubernetes

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

// Polling knobs; variables so tests can shorten them.
var (
	regeneratePollInterval = 3 * time.Second
	regenerateTimeout      = 5 * time.Minute
)

type clusterCredential struct {
	Generation       int     `json:"generation"`
	IssuedAt         *string `json:"issued_at"`
	ExpiresAt        *string `json:"expires_at"`
	Regenerating     bool    `json:"regenerating"`
	RevokePending    bool    `json:"revoke_pending"`
	LegacyValidUntil *string `json:"legacy_valid_until"`
}

type clusterCredentialView struct {
	Name       string             `json:"name"`
	Credential *clusterCredential `json:"credential"`
}

func kubeconfigRegenerateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "regenerate <cluster_uuid>",
		Short: "Issue a new kubeconfig and revoke the current one",
		Long: `Issue a new client certificate for the cluster and revoke the previous one.

The kubeconfig you use today stops working within seconds, and so does every
tool or CI job that uses it. The organization's owners, admins and members get
a security email. The new kubeconfig is downloaded when the regeneration ends:
saved to the file given with -o (permissions 0600) or printed to stdout.
With --json nothing is downloaded unless -o is given; the result is printed as JSON.`,
		Args: cobra.ExactArgs(1),
		RunE: runKubeconfigRegenerate,
	}
	cmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	cmd.Flags().StringP("output", "o", "", "Save the new kubeconfig to file (mode 0600)")
	return cmd
}

func runKubeconfigRegenerate(cmd *cobra.Command, args []string) error {
	client := cmdutil.GetClient(cmd)
	uuid := args[0]
	asJSON := cmdutil.IsJSON(cmd)
	outputPath, _ := cmd.Flags().GetString("output")
	yes, _ := cmd.Flags().GetBool("yes")

	var before clusterCredentialView
	resp, err := client.Get("/kubernetes/" + uuid)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(resp, &before); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if !yes {
		// Messages go to stderr: without -o the kubeconfig itself is written to stdout.
		fmt.Fprintf(os.Stderr, "This issues a new kubeconfig for cluster %s and revokes the current one.\n", before.Name)
		fmt.Fprintln(os.Stderr, "The current kubeconfig, and every tool or CI job that uses it, stops working in seconds.")
		fmt.Fprintf(os.Stderr, "Type the cluster name (%s) to confirm: ", before.Name)
		scanner := bufio.NewScanner(os.Stdin)
		answer := ""
		if scanner.Scan() {
			answer = strings.TrimSpace(scanner.Text())
		}
		if before.Name == "" || answer != before.Name {
			fmt.Fprintln(os.Stderr, "Cancelled: the name did not match.")
			return nil
		}
	}

	s := output.NewSpinner("Starting kubeconfig regeneration...")
	s.Start()
	resp, err = client.Post("/kubernetes/"+uuid+"/kubeconfig/regenerate", nil)
	s.Stop()
	if err != nil {
		return regenerateError(err)
	}
	var started struct {
		Mode           string `json:"mode"`
		BaseGeneration int    `json:"base_generation"`
	}
	if err := json.Unmarshal(resp, &started); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	s = output.NewSpinner("Regenerating kubeconfig (the previous one is being revoked)...")
	s.Start()
	cred, err := waitForRegeneration(client, uuid, started.BaseGeneration)
	s.Stop()
	if err != nil {
		return err
	}

	if asJSON {
		out := map[string]interface{}{
			"detail":          "Kubeconfig regenerated",
			"mode":            started.Mode,
			"base_generation": started.BaseGeneration,
			"credential":      cred,
		}
		if outputPath != "" {
			if err := downloadKubeconfig(client, uuid, outputPath); err != nil {
				return err
			}
			out["output"] = outputPath
		}
		return output.PrintJSON(out)
	}

	printStderrSuccess(fmt.Sprintf("Kubeconfig regenerated (generation %d). The previous kubeconfig no longer works.", cred.Generation))
	if cred.ExpiresAt != nil && *cred.ExpiresAt != "" {
		fmt.Fprintf(os.Stderr, "  Expires: %s\n", *cred.ExpiresAt)
	}
	if outputPath != "" {
		if err := downloadKubeconfig(client, uuid, outputPath); err != nil {
			return err
		}
		printStderrSuccess(fmt.Sprintf("New kubeconfig saved to %s", outputPath))
		return nil
	}
	body, err := client.Get("/kubernetes/" + uuid + "/kubeconfig")
	if err != nil {
		return err
	}
	fmt.Print(kubeconfigText(body))
	return nil
}

// regenerateError adds the wait time to a 429.
func regenerateError(err error) error {
	var apiErr *api.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == 429 {
		msg := "Too many kubeconfig regenerations"
		if apiErr.Detail != "" {
			msg = apiErr.Detail
		}
		if secs, convErr := strconv.Atoi(strings.TrimSpace(apiErr.RetryAfter)); convErr == nil && secs > 0 {
			return fmt.Errorf("%s (try again in %s)", msg, (time.Duration(secs) * time.Second).String())
		}
		if apiErr.RetryAfter != "" {
			return fmt.Errorf("%s (try again in %s seconds)", msg, apiErr.RetryAfter)
		}
	}
	return err
}

// waitForRegeneration polls the cluster until the new generation is active.
// Not regenerating with the same generation means the regeneration failed and
// the previous kubeconfig is still the valid one; it must be seen twice in a
// row so a lagging read right after the POST is not taken for a failure.
func waitForRegeneration(client *api.Client, uuid string, base int) (*clusterCredential, error) {
	deadline := time.Now().Add(regenerateTimeout)
	unchanged := 0
	for {
		time.Sleep(regeneratePollInterval)
		resp, err := client.Get("/kubernetes/" + uuid)
		if err != nil {
			return nil, err
		}
		var v clusterCredentialView
		if err := json.Unmarshal(resp, &v); err != nil {
			return nil, fmt.Errorf("failed to parse response: %w", err)
		}
		c := v.Credential
		if c != nil && !c.Regenerating {
			if c.Generation > base {
				return c, nil
			}
			unchanged++
			if unchanged >= 2 {
				return nil, errors.New("kubeconfig regeneration failed; the previous kubeconfig is still valid. Check the cluster and try again later")
			}
		} else {
			unchanged = 0
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out after %s waiting for the regeneration; check with `cubecli kubernetes show %s`", regenerateTimeout, uuid)
		}
	}
}

func kubeconfigText(resp []byte) string {
	var result struct {
		Kubeconfig string `json:"kubeconfig"`
	}
	if err := json.Unmarshal(resp, &result); err == nil && result.Kubeconfig != "" {
		return result.Kubeconfig
	}
	return string(resp)
}

func downloadKubeconfig(client *api.Client, uuid, path string) error {
	body, err := client.Get("/kubernetes/" + uuid + "/kubeconfig")
	if err != nil {
		return err
	}
	// An existing file keeps its mode on open: restrict it before the credential is written into it.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return fmt.Errorf("failed to set permissions on kubeconfig: %w", err)
	}
	if _, err := f.WriteString(kubeconfigText(body)); err != nil {
		f.Close()
		return fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	return nil
}

func printStderrSuccess(msg string) {
	color.New(color.FgGreen).Fprintf(os.Stderr, "✓ %s\n", msg)
}
