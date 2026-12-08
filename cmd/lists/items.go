package lists

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

// maxItems is the most entries the API takes in one request.
const maxItems = 20000

type item struct {
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

func addItemFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "", `Read values from a file, one per line ("-" for stdin). Blank lines and lines starting with # are skipped; "value # comment" adds a comment`)
	cmd.Flags().String("comment", "", "Comment for the values given as arguments")
}

// parseLines reads one value per line. A "#" starts a comment: a whole line
// of it is skipped, after a value it becomes that entry's comment.
func parseLines(r io.Reader) ([]item, error) {
	var out []item
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		it := item{Value: line}
		if i := strings.Index(line, "#"); i >= 0 {
			it.Value = strings.TrimSpace(line[:i])
			it.Comment = strings.TrimSpace(line[i+1:])
		}
		out = append(out, it)
	}
	return out, sc.Err()
}

func readFile(path string) ([]item, error) {
	var r io.Reader
	if path == "-" {
		r = os.Stdin
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", path, err)
		}
		defer f.Close()
		r = f
	}
	return parseLines(r)
}

// collectItems joins the values of the arguments and of --file, in that order.
// A value repeated keeps its first place.
func collectItems(cmd *cobra.Command, args []string) ([]item, error) {
	comment, _ := cmd.Flags().GetString("comment")
	var items []item
	for _, a := range args {
		if a = strings.TrimSpace(a); a != "" {
			items = append(items, item{Value: a, Comment: comment})
		}
	}
	if path, _ := cmd.Flags().GetString("file"); path != "" {
		fromFile, err := readFile(path)
		if err != nil {
			return nil, err
		}
		items = append(items, fromFile...)
	}
	seen := map[string]bool{}
	out := make([]item, 0, len(items))
	for _, it := range items {
		if !seen[it.Value] {
			seen[it.Value] = true
			out = append(out, it)
		}
	}
	if len(out) > maxItems {
		return nil, fmt.Errorf("too many entries: %d (the most one request takes is %d)", len(out), maxItems)
	}
	return out, nil
}

func itemsCmd() *cobra.Command {
	itemsCmd := &cobra.Command{
		Use:     "items",
		Aliases: []string{"entries"},
		Short:   "Show and change the entries of a list",
	}

	showCmd := &cobra.Command{
		Use:     "list <uuid>",
		Aliases: []string{"ls"},
		Short:   "Show the entries of a list, a page at a time",
		Long:    "Show the entries of one of your lists ordered by value. The lists CubePath keeps never show their entries.",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			limit, _ := cmd.Flags().GetInt("limit")
			offset, _ := cmd.Flags().GetInt("offset")
			q.Set("limit", strconv.Itoa(limit))
			q.Set("offset", strconv.Itoa(offset))
			if v, _ := cmd.Flags().GetString("query"); v != "" {
				q.Set("q", v)
			}
			resp, err := fetch(cmd, "Fetching entries...", "/lists/"+url.PathEscape(args[0])+"/items?"+q.Encode())
			if err != nil || resp == nil {
				return err
			}
			var r struct {
				Items []struct {
					Value   string  `json:"value"`
					Comment *string `json:"comment"`
				} `json:"items"`
				Total int `json:"total"`
			}
			if err := json.Unmarshal(resp, &r); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Entries", []string{"Value", "Comment"})
			for _, it := range r.Items {
				c := ""
				if it.Comment != nil {
					c = *it.Comment
				}
				t.AddRow(it.Value, c)
			}
			t.Render()
			if r.Total > offset+len(r.Items) {
				output.PrintInfo(fmt.Sprintf("Showing %d-%d of %d, use --offset for more", offset+1, offset+len(r.Items), r.Total))
			}
			return nil
		},
	}
	showCmd.Flags().Int("limit", 100, "Entries per page (1-500)")
	showCmd.Flags().Int("offset", 0, "Entries to skip")
	showCmd.Flags().StringP("query", "q", "", "Only entries that start with this text")

	addCmd := &cobra.Command{
		Use:   "add <uuid> [values...]",
		Short: "Add IPs or prefixes to a list",
		Long: `Add IPs or CIDR prefixes to a list. Values come from the arguments, from --file
(one per line, "-" for stdin) or both. Entries already in the list are left as they are.
If the list is in use, the result is checked against each use first and a change
that breaks one is refused.`,
		Example: `  cubecli lists items add <uuid> 203.0.113.7 198.51.100.0/24 2001:db8::/48
  cubecli lists items add <uuid> --file ips.txt
  grep -v '^#' blocklist.txt | cubecli lists items add <uuid> --file -`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectItems(cmd, args[1:])
			if err != nil {
				return err
			}
			if len(items) == 0 {
				return fmt.Errorf("no values to add: pass them as arguments or with --file")
			}
			client := cmdutil.GetClient(cmd)
			return cmdutil.RunDetail(cmd, "Adding entries...", "Entries added", func() (json.RawMessage, error) {
				return client.Post("/lists/"+url.PathEscape(args[0])+"/items", map[string]interface{}{"items": items})
			})
		},
	}
	addItemFlags(addCmd)

	removeCmd := &cobra.Command{
		Use:     "remove <uuid> [values...]",
		Aliases: []string{"rm"},
		Short:   "Remove IPs or prefixes from a list",
		Long: `Remove IPs or CIDR prefixes from a list. Values come from the arguments, from
--file (one per line, "-" for stdin) or both. If one of them is not in the list
nothing is removed.`,
		Example: `  cubecli lists items remove <uuid> 203.0.113.7
  cubecli lists items remove <uuid> --file gone.txt`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectItems(cmd, args[1:])
			if err != nil {
				return err
			}
			if len(items) == 0 {
				return fmt.Errorf("no values to remove: pass them as arguments or with --file")
			}
			values := make([]string, len(items))
			for i, it := range items {
				values[i] = it.Value
			}
			client := cmdutil.GetClient(cmd)
			return cmdutil.RunDetail(cmd, "Removing entries...", "Entries removed", func() (json.RawMessage, error) {
				return client.DeleteWithBody("/lists/"+url.PathEscape(args[0])+"/items", map[string]interface{}{"values": values})
			})
		},
	}
	addItemFlags(removeCmd)
	_ = removeCmd.Flags().MarkHidden("comment")

	replaceCmd := &cobra.Command{
		Use:   "replace <uuid> [values...]",
		Short: "Make the entries of a list exactly the ones given",
		Long: `Replace all the entries of a list with the values given as arguments and/or
--file. With no values the list is emptied. Only the difference is written.`,
		Example: `  cubecli lists items replace <uuid> --file ips.txt
  cubecli lists items replace <uuid> --force   # empties the list`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectItems(cmd, args[1:])
			if err != nil {
				return err
			}
			msg := fmt.Sprintf("Replace all the entries of this list with %d entries?", len(items))
			if len(items) == 0 {
				msg = "Empty this list?"
			}
			if !cmdutil.CheckForce(cmd, msg) {
				output.PrintWarning("Aborted")
				return nil
			}
			client := cmdutil.GetClient(cmd)
			return cmdutil.RunDetail(cmd, "Replacing entries...", "Entries replaced", func() (json.RawMessage, error) {
				return client.Put("/lists/"+url.PathEscape(args[0])+"/items", map[string]interface{}{"items": items})
			})
		},
	}
	addItemFlags(replaceCmd)
	replaceCmd.Flags().BoolP("force", "y", false, "Skip confirmation prompt")

	itemsCmd.AddCommand(showCmd, addCmd, removeCmd, replaceCmd)
	return itemsCmd
}
