package cdn

import (
	"encoding/json"
	"fmt"
	"os"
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

The content goes to standard output, or to --out (created with mode 0600; an existing file is refused unless
--force). A CSV cell that starts with = + - @ is already prefixed with ' by the server so a spreadsheet does not
run it; control characters other than tab and line breaks are escaped (\xNN).`,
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
	if outPath != "" && !force {
		if _, err := os.Stat(outPath); err == nil {
			return fmt.Errorf("%s exists: use --force to overwrite it", outPath)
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
	content := output.SafeExport(exp.Content)

	if cmdutil.IsJSON(cmd) {
		exp.Content = content
		return output.PrintJSON(exp)
	}
	if outPath != "" {
		flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		f, err := os.OpenFile(outPath, flags, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(content); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "Wrote %d rows to %s\n", exp.Rows, outPath)
	} else {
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
