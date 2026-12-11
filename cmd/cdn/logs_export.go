package cdn

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

const logsExportQuery = `query CubecliCdnLogsExport($dataset: LogDataset!, $scope: LogScope, $range: LogRange!, $q: String, $fields: [String!], $format: LogFormat!) {
  cdnLogsExport(dataset: $dataset, scope: $scope, range: $range, q: $q, fields: $fields, format: $format) {
    filename contentType content rows truncated
  }
}`

type logsExport struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
	Rows        int    `json:"rows"`
	Truncated   bool   `json:"truncated"`
}

func newLogsExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export <zone_uuid|all>",
		Short: "Export the matching log rows as CSV or NDJSON",
		Long: `Export the rows that match --q as CSV or NDJSON. One export is at most 5000 rows and 8 MiB (whichever comes
first; the answer says when it was cut), and the window is at most 7 days (default 1h). Same query language and
permissions as "cdn logs"; an export that asks for visitor fields needs the cdn_visitors:view permission, is
charged to a lower budget and is always audited.

The content goes to standard output, or to --out (mode 0600, also on an existing file with --force; a symbolic
link is refused; with --json the file is written and the summary is printed). With --json and no --out the content is
a JSON string. A CSV cell that starts with = + - @ is already prefixed with ' by the server so a spreadsheet does not
run it; in CSV the control characters other than tab and line breaks are escaped (\xNN), in NDJSON they are JSON
\uXXXX escapes, so every line stays valid JSON.`,
		Example: `  cubecli cdn logs export <zone_uuid> --format csv --since 24h --out errors.csv --q 'status >= 500'
  cubecli cdn logs export <zone_uuid> --format ndjson --fields host,path,status | jq .`,
		Args: cobra.ExactArgs(1),
		RunE: runLogsExport,
	}
	addSelectionFlags(cmd)
	cmd.Flags().String("format", "csv", "csv or ndjson")
	cmd.Flags().String("out", "", "Write to this file instead of standard output")
	cmd.Flags().Bool("force", false, "Overwrite --out if it exists")
	return cmd
}

func runLogsExport(cmd *cobra.Command, args []string) error {
	sel, err := readSelection(cmd, args)
	if err != nil {
		return err
	}
	format, _ := cmd.Flags().GetString("format")
	switch strings.ToLower(format) {
	case "csv":
		format = "CSV"
	case "ndjson":
		format = "NDJSON"
	default:
		return fmt.Errorf("invalid --format %q: use csv or ndjson", output.SafeText(format, false))
	}
	if err := sel.checkWindow(time.Hour, logsMaxExportWin, "an export"); err != nil {
		return err
	}
	outPath, _ := cmd.Flags().GetString("out")
	force, _ := cmd.Flags().GetBool("force")
	if outPath != "" {
		// Lstat, not Stat: a symlink (even a dangling one) is never followed.
		if fi, err := os.Lstat(outPath); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link: choose the real path", outPath)
			}
			if !force {
				return fmt.Errorf("%s exists: use --force to overwrite it", outPath)
			}
		}
	}
	sel.warnVisitor(cmd.ErrOrStderr())

	vars := map[string]any{
		"dataset": sel.dataset, "scope": sel.scopeInput(), "range": sel.rangeInput(time.Hour), "format": format,
	}
	if sel.q != "" {
		vars["q"] = sel.q
	}
	if len(sel.fields) > 0 {
		vars["fields"] = sel.fields
	}
	client := cmdutil.GetClient(cmd)
	var out struct {
		Export logsExport `json:"cdnLogsExport"`
	}
	err = withRateLimitRetry(cmd.Context(), nil, func() error {
		data, qerr := client.Query(cmd.Context(), logsExportQuery, vars)
		if qerr != nil {
			return qerr
		}
		return json.Unmarshal(data, &out)
	})
	if err != nil {
		return decorateLogsError(err, sel.q)
	}
	exp := out.Export
	// NDJSON keeps its JSON escapes valid (\u202e, not \u{202e}); CSV has no escapes, so \xNN and \u{X} it is.
	content := output.SafeExport(exp.Content)
	if format == "NDJSON" {
		content = string(output.SafeJSON([]byte(exp.Content)))
	}

	if outPath != "" {
		if err := writeExportFile(outPath, content); err != nil {
			return err
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "Wrote %d rows to %s\n", exp.Rows, outPath)
	}
	if cmdutil.IsJSON(cmd) {
		if outPath != "" {
			exp.Content = "" // the data is in the file
		}
		if err := output.PrintJSONSafe(exp); err != nil {
			return err
		}
	} else if outPath == "" {
		fmt.Fprint(cmd.OutOrStdout(), content)
		if content != "" && !strings.HasSuffix(content, "\n") {
			fmt.Fprintln(cmd.OutOrStdout())
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "%d rows\n", exp.Rows)
	}
	if exp.Truncated {
		fmt.Fprintln(cmd.ErrOrStderr(), "The export was cut at 5000 rows or 8 MiB; narrow the window or the query to get the rest.")
	}
	return nil
}

// writeExportFile writes content to path with mode 0600, also when the file already existed (--force).
func writeExportFile(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		f.Close()
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
