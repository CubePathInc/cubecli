package manageddatabase

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func dashInt(v *int64, unit func(int64) string) string {
	if v == nil {
		return "default"
	}
	return unit(*v)
}

func plain(v int64) string { return strconv.FormatInt(v, 10) }

// --- topics ---

func topicCmd() *cobra.Command {
	topicCmd := &cobra.Command{
		Use:   "topic",
		Short: "Manage the topics of an Apache Kafka cluster",
		Long: `Manage the topics of an Apache Kafka cluster. Topics you create with your own
Kafka client are listed here as external; changes made here are applied in the
background: check the status with 'managed-database topic list'.`,
	}

	listCmd := &cobra.Command{
		Use:   "list <md_uuid>",
		Short: "List topics",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching topics...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/topics", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var items []struct {
				UUID              string `json:"uuid"`
				Name              string `json:"name"`
				Partitions        int    `json:"partitions"`
				ReplicationFactor int    `json:"replication_factor"`
				RetentionMs       *int64 `json:"retention_ms"`
				RetentionBytes    *int64 `json:"retention_bytes"`
				CleanupPolicy     string `json:"cleanup_policy"`
				MaxMessageBytes   *int64 `json:"max_message_bytes"`
				Source            string `json:"source"`
				Status            string `json:"status"`
			}
			if err := json.Unmarshal(resp, &items); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Topics", []string{"UUID", "Name", "Partitions", "Replicas", "Retention", "Retention bytes", "Cleanup", "Max message bytes", "Source", "Status"})
			for _, it := range items {
				t.AddRow(
					it.UUID,
					it.Name,
					strconv.Itoa(it.Partitions),
					strconv.Itoa(it.ReplicationFactor),
					dashInt(it.RetentionMs, formatDuration),
					dashInt(it.RetentionBytes, plain),
					it.CleanupPolicy,
					dashInt(it.MaxMessageBytes, plain),
					it.Source,
					output.FormatStatus(it.Status),
				)
			}
			t.Render()
			return nil
		},
	}

	createCmd := &cobra.Command{
		Use:   "create <md_uuid> <name>",
		Short: "Create a topic",
		Long: `Create a topic. The name is 1 to 249 letters, digits, dots, underscores or
hyphens. The number of partitions goes from 1 up to the limit of the plan, and
a cluster holds at most 6000 topics.
Whatever you leave out takes the default of the cluster.

--retention-ms goes from 3600000 (1 hour) to 31536000000 (365 days),
--retention-bytes is per partition and replica (at least 1048576),
--cleanup-policy is delete, compact or compact,delete and --max-message-bytes
goes from 1024 to 16777216.`,
		Example: `  cubecli mdb topic create <md_uuid> orders --partitions 6
  cubecli mdb topic create <md_uuid> state --partitions 3 --cleanup-policy compact --retention-ms 604800000`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			partitions, _ := cmd.Flags().GetInt("partitions")
			body := map[string]interface{}{"name": args[1], "partitions": partitions}
			addTopicSettings(cmd, body)

			s := output.NewSpinner("Creating topic...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/topics", args[0]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			printChange(resp, "Topic creation started")
			return nil
		},
	}
	createCmd.Flags().Int("partitions", 1, "Number of partitions")
	addTopicFlags(createCmd)

	updateCmd := &cobra.Command{
		Use:   "update <md_uuid> <topic_uuid>",
		Short: "Change a topic",
		Long: `Change a topic. The partitions can only grow. To put the default of the
cluster back on a setting use --reset with retention_ms, retention_bytes or
max_message_bytes.`,
		Example: `  cubecli mdb topic update <md_uuid> <topic_uuid> --partitions 12
  cubecli mdb topic update <md_uuid> <topic_uuid> --reset retention_ms,max_message_bytes`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			body := map[string]interface{}{}
			if cmd.Flags().Changed("partitions") {
				v, _ := cmd.Flags().GetInt("partitions")
				body["partitions"] = v
			}
			addTopicSettings(cmd, body)
			reset, _ := cmd.Flags().GetStringSlice("reset")
			for _, name := range reset {
				switch name {
				case "retention_ms", "retention_bytes", "max_message_bytes":
					if _, set := body[name]; set {
						return fmt.Errorf("--reset %s cannot go with a new value for it", name)
					}
					body[name] = nil
				default:
					return fmt.Errorf("--reset takes retention_ms, retention_bytes or max_message_bytes, not %q", name)
				}
			}
			if len(body) == 0 {
				return fmt.Errorf("at least one of --partitions, --retention-ms, --retention-bytes, --cleanup-policy, --max-message-bytes or --reset must be specified")
			}

			s := output.NewSpinner("Updating topic...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/managed-databases/%s/topics/%s", args[0], args[1]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			printChange(resp, "Topic update started")
			return nil
		},
	}
	updateCmd.Flags().Int("partitions", 0, "New number of partitions (can only grow)")
	addTopicFlags(updateCmd)
	updateCmd.Flags().StringSlice("reset", nil, "Settings to put back to the cluster default: retention_ms, retention_bytes, max_message_bytes")

	deleteCmd := &cobra.Command{
		Use:   "delete <md_uuid> <topic_uuid>",
		Short: "Delete a topic and its messages",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this topic? Its messages will be lost.") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting topic...")
			s.Start()
			resp, err := client.Delete(fmt.Sprintf("/managed-databases/%s/topics/%s", args[0], args[1]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Topic deletion started")
			return nil
		},
	}
	deleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	topicCmd.AddCommand(listCmd, createCmd, updateCmd, deleteCmd)
	return topicCmd
}

func addTopicFlags(cmd *cobra.Command) {
	cmd.Flags().Int64("retention-ms", 0, "How long messages are kept, in milliseconds (1 hour to 365 days)")
	cmd.Flags().Int64("retention-bytes", 0, "Maximum size of each partition replica in bytes (at least 1048576)")
	cmd.Flags().String("cleanup-policy", "", "delete, compact or compact,delete")
	cmd.Flags().Int("max-message-bytes", 0, "Largest message accepted, in bytes (1024 to 16777216)")
}

// addTopicSettings copies the topic flags that were set into the body.
func addTopicSettings(cmd *cobra.Command, body map[string]interface{}) {
	if cmd.Flags().Changed("retention-ms") {
		v, _ := cmd.Flags().GetInt64("retention-ms")
		body["retention_ms"] = v
	}
	if cmd.Flags().Changed("retention-bytes") {
		v, _ := cmd.Flags().GetInt64("retention-bytes")
		body["retention_bytes"] = v
	}
	if cmd.Flags().Changed("cleanup-policy") {
		v, _ := cmd.Flags().GetString("cleanup-policy")
		body["cleanup_policy"] = v
	}
	if cmd.Flags().Changed("max-message-bytes") {
		v, _ := cmd.Flags().GetInt("max-message-bytes")
		body["max_message_bytes"] = v
	}
}

// printChange prints "<message> (<uuid>)" with the uuid the API answered.
func printChange(resp []byte, message string) {
	var r struct {
		UUID string `json:"uuid"`
	}
	if json.Unmarshal(resp, &r) == nil && r.UUID != "" {
		output.PrintSuccess(fmt.Sprintf("%s (%s)", message, r.UUID))
		return
	}
	output.PrintSuccess(message)
}

// --- access rules ---

func aclCmd() *cobra.Command {
	aclCmd := &cobra.Command{
		Use:   "acl",
		Short: "Manage the access rules of the users of an Apache Kafka cluster",
		Long: `Manage the access rules of the users of an Apache Kafka cluster. A new user
has access to nothing until it gets a rule. A rule gives a user a role
(producer, consumer, producer_consumer or admin) on the topics that match a
pattern: the name of one topic (literal) or the start of a name (prefixed). A
single * with literal means every topic.

producer writes, consumer reads (and uses its consumer groups) and
producer_consumer does both. admin does both plus reading the configuration of
the topics and deleting their consumer groups; it does not create, change or
delete topics ('managed-database topic' does). With a prefixed pattern every
role but consumer can also create topics under the prefix with its own Kafka
client.`,
	}

	listCmd := &cobra.Command{
		Use:   "list <md_uuid>",
		Short: "List access rules",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			s := output.NewSpinner("Fetching access rules...")
			s.Start()
			resp, err := client.Get(fmt.Sprintf("/managed-databases/%s/acls", args[0]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var items []struct {
				UUID             string  `json:"uuid"`
				UserUUID         string  `json:"user_uuid"`
				Role             string  `json:"role"`
				TopicPatternType string  `json:"topic_pattern_type"`
				TopicPattern     string  `json:"topic_pattern"`
				GroupPatternType *string `json:"group_pattern_type"`
				GroupPattern     *string `json:"group_pattern"`
				Status           string  `json:"status"`
			}
			if err := json.Unmarshal(resp, &items); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			t := output.NewTable("Access Rules", []string{"UUID", "User", "Role", "Topics", "Groups", "Status"})
			for _, it := range items {
				groups := "same as topics"
				if it.GroupPatternType != nil && it.GroupPattern != nil {
					groups = fmt.Sprintf("%s %s", *it.GroupPatternType, *it.GroupPattern)
				}
				t.AddRow(
					it.UUID,
					it.UserUUID,
					it.Role,
					fmt.Sprintf("%s %s", it.TopicPatternType, it.TopicPattern),
					groups,
					output.FormatStatus(it.Status),
				)
			}
			t.Render()
			return nil
		},
	}

	createCmd := &cobra.Command{
		Use:   "create <md_uuid>",
		Short: "Give a user a role on topics",
		Long: `Give a user a role on the topics that match a pattern. The pattern is 1 to 249
letters, digits, dots, underscores or hyphens. The roles that read also need a
consumer group: with --group-pattern-type and --group-pattern you set the
groups, and without them the groups follow the topic pattern.`,
		Example: `  cubecli mdb acl create <md_uuid> --user <user_uuid> --role producer --topic-pattern orders
  cubecli mdb acl create <md_uuid> --user <user_uuid> --role consumer --topic-pattern-type prefixed --topic-pattern events-`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			user, _ := cmd.Flags().GetString("user")
			role, _ := cmd.Flags().GetString("role")
			topicType, _ := cmd.Flags().GetString("topic-pattern-type")
			topic, _ := cmd.Flags().GetString("topic-pattern")
			body := map[string]interface{}{
				"user_uuid":          user,
				"role":               role,
				"topic_pattern_type": topicType,
				"topic_pattern":      topic,
			}
			groupType, _ := cmd.Flags().GetString("group-pattern-type")
			group, _ := cmd.Flags().GetString("group-pattern")
			if (groupType == "") != (group == "") {
				return fmt.Errorf("--group-pattern-type and --group-pattern go together")
			}
			if group != "" {
				body["group_pattern_type"] = groupType
				body["group_pattern"] = group
			}

			s := output.NewSpinner("Creating access rule...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/managed-databases/%s/acls", args[0]), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			printChange(resp, "Access rule creation started")
			return nil
		},
	}
	createCmd.Flags().String("user", "", "UUID of the database user (see 'managed-database user list')")
	createCmd.Flags().String("role", "", "producer, consumer, producer_consumer or admin")
	createCmd.Flags().String("topic-pattern-type", "literal", "literal (one topic, or * for all) or prefixed (every topic that starts with the pattern)")
	createCmd.Flags().String("topic-pattern", "", "Topic name or the start of it")
	createCmd.Flags().String("group-pattern-type", "", "literal or prefixed (default: the topic pattern's)")
	createCmd.Flags().String("group-pattern", "", "Consumer group name or the start of it (default: the topic pattern)")
	_ = createCmd.MarkFlagRequired("user")
	_ = createCmd.MarkFlagRequired("role")
	_ = createCmd.MarkFlagRequired("topic-pattern")

	deleteCmd := &cobra.Command{
		Use:   "delete <md_uuid> <acl_uuid>",
		Short: "Delete an access rule",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmdutil.CheckForce(cmd, "Delete this access rule? The user loses that access.") {
				output.PrintWarning("Aborted")
				return nil
			}

			client := cmdutil.GetClient(cmd)
			s := output.NewSpinner("Deleting access rule...")
			s.Start()
			resp, err := client.Delete(fmt.Sprintf("/managed-databases/%s/acls/%s", args[0], args[1]))
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}
			output.PrintSuccess("Access rule deletion started")
			return nil
		},
	}
	deleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	aclCmd.AddCommand(listCmd, createCmd, deleteCmd)
	return aclCmd
}
