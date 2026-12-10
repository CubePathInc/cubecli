package vps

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

func NewCmd() *cobra.Command {
	vpsCmd := &cobra.Command{
		Use:   "vps",
		Short: "Manage VPS instances",
	}

	vpsCreateCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new VPS instance",
		Long: `Create a new VPS instance from an OS template (--template) or from a
snapshot of your organization (--snapshot, see "cubecli snapshot list").

A snapshot can be deployed in any location, on a plan whose disk is at least
the snapshot disk. Custom cloud-init and apps are not available with a
snapshot: on Linux only the hostname, user, password and SSH keys are applied
and the machine-id is regenerated; Windows keeps the SID and licence of the
source server. Up to 3 servers can deploy from one snapshot at the same time.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			name, _ := cmd.Flags().GetString("name")
			plan, _ := cmd.Flags().GetString("plan")
			template, _ := cmd.Flags().GetString("template")
			projectID, _ := cmd.Flags().GetInt("project")
			location, _ := cmd.Flags().GetString("location")
			sshKeyIDs, _ := cmd.Flags().GetIntSlice("ssh")
			networkID, _ := cmd.Flags().GetInt("network")
			label, _ := cmd.Flags().GetString("label")
			password, _ := cmd.Flags().GetString("password")
			ipv4, _ := cmd.Flags().GetBool("ipv4")
			noIPv4, _ := cmd.Flags().GetBool("no-ipv4")
			if noIPv4 {
				ipv4 = false
			}
			ipv6, _ := cmd.Flags().GetBool("ipv6")
			noIPv6, _ := cmd.Flags().GetBool("no-ipv6")
			if noIPv6 {
				ipv6 = false
			}
			firewalls, _ := cmd.Flags().GetIntSlice("firewall")
			backups, _ := cmd.Flags().GetBool("backups")
			cloudinit, _ := cmd.Flags().GetString("cloudinit")
			availabilityGroup, _ := cmd.Flags().GetString("availability-group")
			snapshot, _ := cmd.Flags().GetString("snapshot")
			addons, _ := cmd.Flags().GetStringSlice("addon")

			if err := validateImageFlags(template, snapshot, cloudinit); err != nil {
				return err
			}
			if len(sshKeyIDs) == 0 && password == "" {
				return fmt.Errorf("either --ssh or --password must be provided")
			}

			// If cloudinit looks like a file path, try reading it
			if cloudinit != "" && !strings.HasPrefix(cloudinit, "#") {
				data, err := os.ReadFile(cloudinit)
				if err == nil {
					cloudinit = string(data)
				}
			}

			body := map[string]interface{}{
				"name":           name,
				"plan_name":      plan,
				"location_name":  location,
				"ipv4":           ipv4,
				"ipv6":           ipv6,
				"enable_backups": backups,
			}
			if snapshot != "" {
				body["snapshot_id"] = snapshot
			} else {
				body["template_name"] = template
			}
			if label != "" {
				body["label"] = label
			}
			if len(sshKeyIDs) > 0 {
				body["ssh_key_ids"] = sshKeyIDs
			}
			if networkID != 0 {
				body["network_id"] = networkID
			}
			if password != "" {
				body["password"] = password
			}
			if len(firewalls) > 0 {
				body["firewall_group_ids"] = firewalls
			}
			if cloudinit != "" {
				body["custom_cloudinit"] = cloudinit
			}
			if availabilityGroup != "" {
				body["availability_group_uuid"] = availabilityGroup
			}
			if len(addons) > 0 {
				list := make([]map[string]interface{}, 0, len(addons))
				for _, slug := range addons {
					list = append(list, map[string]interface{}{"slug": slug, "quantity": 1})
				}
				body["addons"] = list
			}

			s := output.NewSpinner("Creating VPS...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/vps/create/%d", projectID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("VPS created successfully")
			}
			return nil
		},
	}

	vpsListCmd := &cobra.Command{
		Use:   "list",
		Short: "List VPS instances",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			projectFilter, _ := cmd.Flags().GetInt("project")
			locationFilter, _ := cmd.Flags().GetString("location")

			s := output.NewSpinner("Fetching VPS instances...")
			s.Start()
			resp, err := client.Get("/projects/")
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var projects []struct {
				Project struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"project"`
				VPS []struct {
					ID          int    `json:"id"`
					Name        string `json:"name"`
					Status      string `json:"status"`
					Protected   bool   `json:"protected"`
					FloatingIPs struct {
						List []struct {
							Address string `json:"address"`
							Type    string `json:"type"`
						} `json:"list"`
					} `json:"floating_ips"`
					Plan struct {
						Name string `json:"plan_name"`
					} `json:"plan"`
					Spot     *spotBlock `json:"spot"`
					Template struct {
						Name   string `json:"template_name"`
						OSName string `json:"os_name"`
					} `json:"template"`
					Location struct {
						Name string `json:"location_name"`
					} `json:"location"`
					Network struct {
						AssignedIP string `json:"assigned_ip"`
					} `json:"network"`
				} `json:"vps"`
			}
			if err := json.Unmarshal(resp, &projects); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("VPS Instances", []string{"ID", "Name", "Project", "Status", "Protection", "Public IPs", "Private IP", "Plan", "Spot", "OS", "Location"})
			for _, p := range projects {
				if projectFilter != 0 && p.Project.ID != projectFilter {
					continue
				}
				for _, v := range p.VPS {
					if locationFilter != "" && v.Location.Name != locationFilter {
						continue
					}
					var ipv4s, ipv6s []string
					for _, f := range v.FloatingIPs.List {
						switch f.Type {
						case "IPv4":
							ipv4s = append(ipv4s, f.Address)
						case "IPv6":
							ipv6s = append(ipv6s, f.Address)
						}
					}
					publicIPs := append(ipv4s, ipv6s...)
					protection := "disabled"
					if v.Protected {
						protection = "enabled"
					}
					t.AddRow(
						strconv.Itoa(v.ID),
						v.Name,
						p.Project.Name,
						output.FormatStatus(v.Status),
						output.FormatStatus(protection),
						strings.Join(publicIPs, ", "),
						v.Network.AssignedIP,
						v.Plan.Name,
						v.Spot.summary(),
						v.Template.OSName,
						v.Location.Name,
					)
				}
			}
			t.Render()
			return nil
		},
	}

	vpsShowCmd := &cobra.Command{
		Use:   "show <vps_id>",
		Short: "Show VPS details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			s := output.NewSpinner("Fetching VPS details...")
			s.Start()
			resp, err := client.Get("/projects/")
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				raw, err := findVPSInProjects(resp, vpsID)
				if err != nil {
					return err
				}
				return output.PrintJSON(raw)
			}

			var projects []struct {
				Project struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"project"`
				VPS []struct {
					ID       int    `json:"id"`
					Name     string `json:"name"`
					Status   string `json:"status"`
					Username string `json:"username"`
					Label    string `json:"label"`
					SSHKeys  []struct {
						Name string `json:"name"`
					} `json:"ssh_keys"`
					FloatingIPs struct {
						List []struct {
							Address string `json:"address"`
						} `json:"list"`
					} `json:"floating_ips"`
					Plan struct {
						Name      string `json:"plan_name"`
						VCPUs     int    `json:"cpu"`
						RAM       int    `json:"ram"`
						Storage   int    `json:"storage"`
						Bandwidth int    `json:"bandwidth"`
					} `json:"plan"`
					Template struct {
						Name   string `json:"template_name"`
						OSName string `json:"os_name"`
					} `json:"template"`
					Location struct {
						Name string `json:"location_name"`
					} `json:"location"`
					Spot    *spotBlock `json:"spot"`
					DiskGB  *int       `json:"disk_gb"`
					IPv4    string     `json:"ipv4"`
					IPv6    string     `json:"ipv6"`
					Network struct {
						Name string `json:"name"`
					} `json:"network"`
					SourceSnapshotUUID *string `json:"source_snapshot_uuid"`
					DeployHealth       *string `json:"deploy_health"`
				} `json:"vps"`
			}
			if err := json.Unmarshal(resp, &projects); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			for _, p := range projects {
				for _, v := range p.VPS {
					if v.ID != vpsID {
						continue
					}

					sshKeyNames := make([]string, len(v.SSHKeys))
					for i, k := range v.SSHKeys {
						sshKeyNames[i] = k.Name
					}

					floatingIPs := make([]string, len(v.FloatingIPs.List))
					for i, f := range v.FloatingIPs.List {
						floatingIPs[i] = f.Address
					}

					t1 := output.NewTable("VPS Details", []string{"Field", "Value"})
					t1.AddRow("Name", v.Name)
					t1.AddRow("ID", strconv.Itoa(v.ID))
					t1.AddRow("Status", output.FormatStatus(v.Status))
					t1.AddRow("Project", p.Project.Name)
					t1.AddRow("Location", v.Location.Name)
					t1.AddRow("OS", v.Template.OSName)
					t1.AddRow("Username", v.Username)
					t1.AddRow("SSH Keys", strings.Join(sshKeyNames, ", "))
					t1.AddRow("Label", v.Label)
					if v.SourceSnapshotUUID != nil && *v.SourceSnapshotUUID != "" {
						t1.AddRow("From snapshot", *v.SourceSnapshotUUID)
					}
					if v.DeployHealth != nil && *v.DeployHealth != "" {
						t1.AddRow("Deploy health", output.FormatStatus(*v.DeployHealth))
					}
					t1.Render()

					t2 := output.NewTable("Resources & Network", []string{"Field", "Value"})
					t2.AddRow("Plan", v.Plan.Name)
					t2.AddRow("vCPUs", strconv.Itoa(v.Plan.VCPUs))
					t2.AddRow("RAM", fmt.Sprintf("%d MB", v.Plan.RAM))
					t2.AddRow("Storage", formatDisk(v.DiskGB, v.Plan.Storage))
					t2.AddRow("Bandwidth", fmt.Sprintf("%d GB", v.Plan.Bandwidth))
					if v.Spot != nil {
						t2.AddRow("Spot", "yes")
						t2.AddRow("Interruption risk", v.Spot.risk())
						if v.Spot.Interruption != nil {
							t2.AddRow("Interruption", "notice open, action "+v.Spot.Interruption.Action)
							t2.AddRow("Action at", v.Spot.Interruption.ActionAt)
						} else {
							t2.AddRow("Interruption", "none")
						}
					}
					t2.AddRow("IPv4", v.IPv4)
					t2.AddRow("IPv6", v.IPv6)
					t2.AddRow("Floating IPs", strings.Join(floatingIPs, ", "))
					t2.AddRow("Network", v.Network.Name)
					t2.Render()

					return nil
				}
			}

			return fmt.Errorf("VPS with ID %d not found", vpsID)
		},
	}

	vpsDestroyCmd := &cobra.Command{
		Use:   "destroy <vps_id>",
		Short: "Destroy a VPS instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			releaseIPs, _ := cmd.Flags().GetBool("release-ips")
			keepIPs, _ := cmd.Flags().GetBool("keep-ips")

			if keepIPs {
				releaseIPs = false
			}

			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Are you sure you want to destroy VPS %d?", vpsID)) {
				output.PrintInfo("Operation cancelled")
				return nil
			}

			body := map[string]interface{}{
				"release_ips": releaseIPs,
			}

			s := output.NewSpinner("Destroying VPS...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/vps/destroy/%d", vpsID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("VPS destroyed successfully")
			}
			return nil
		},
	}

	vpsUpdateCmd := &cobra.Command{
		Use:   "update <vps_id>",
		Short: "Update a VPS instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			label, _ := cmd.Flags().GetString("label")
			name, _ := cmd.Flags().GetString("name")

			if label == "" && name == "" {
				return fmt.Errorf("at least one of --label or --name must be provided")
			}

			body := map[string]interface{}{}
			if label != "" {
				body["label"] = label
			}
			if name != "" {
				body["name"] = name
			}

			s := output.NewSpinner("Updating VPS...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/vps/update/%d", vpsID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("VPS updated successfully")
			}
			return nil
		},
	}

	vpsResizeCmd := &cobra.Command{
		Use:   "resize <vps_id>",
		Short: "Resize a VPS instance",
		Long: `Move a VPS to another plan.

Without --grow-disk only CPU and RAM change and the disk stays as it is, so
the resize is reversible: you can go back to a smaller plan as long as its
included disk still fits the current disk. With --grow-disk the disk also
grows to the size the new plan includes. Growing the disk is permanent:
disks never shrink.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			plan, _ := cmd.Flags().GetString("plan")
			growDisk, _ := cmd.Flags().GetBool("grow-disk")

			prompt := fmt.Sprintf("Are you sure you want to resize VPS %d to plan %s? The disk stays as it is.", vpsID, plan)
			if growDisk {
				prompt = fmt.Sprintf("Are you sure you want to resize VPS %d to plan %s and grow its disk? Growing the disk cannot be undone.", vpsID, plan)
			}
			if !cmdutil.CheckForce(cmd, prompt) {
				output.PrintInfo("Operation cancelled")
				return nil
			}

			s := output.NewSpinner("Resizing VPS...")
			s.Start()
			resizePath := fmt.Sprintf("/vps/resize/vps_id/%d/resize_plan/%s", vpsID, plan)
			if growDisk {
				resizePath += "?grow_disk=true"
			}
			resp, err := client.Post(resizePath, nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("VPS resized successfully")
			}
			return nil
		},
	}

	vpsChangePasswordCmd := &cobra.Command{
		Use:   "change-password <vps_id>",
		Short: "Change VPS root password",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			password, _ := cmd.Flags().GetString("new-password")

			body := map[string]interface{}{
				"password": password,
			}

			s := output.NewSpinner("Changing password...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/vps/%d/change-password", vpsID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("Password changed successfully")
			}
			return nil
		},
	}

	vpsReinstallCmd := &cobra.Command{
		Use:   "reinstall <vps_id>",
		Short: "Reinstall a VPS with a new template",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)
			vpsID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid VPS ID: %s", args[0])
			}

			template, _ := cmd.Flags().GetString("template")

			if !cmdutil.CheckForce(cmd, fmt.Sprintf("Are you sure you want to reinstall VPS %d with template %s? This will destroy all data.", vpsID, template)) {
				output.PrintInfo("Operation cancelled")
				return nil
			}

			body := map[string]interface{}{
				"template_name": template,
			}

			s := output.NewSpinner("Reinstalling VPS...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/vps/reinstall/%d", vpsID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result map[string]interface{}
			if err := json.Unmarshal(resp, &result); err != nil {
				return err
			}
			if detail, ok := result["detail"].(string); ok {
				output.PrintSuccess(detail)
			} else {
				output.PrintSuccess("VPS reinstalled successfully")
			}
			return nil
		},
	}

	// vps create flags
	vpsCreateCmd.Flags().StringP("name", "n", "", "VPS name")
	vpsCreateCmd.Flags().StringP("plan", "p", "", "Plan name")
	vpsCreateCmd.Flags().StringP("template", "t", "", "Template name (required unless --snapshot)")
	vpsCreateCmd.Flags().String("snapshot", "", "UUID of a snapshot to deploy instead of a template (see cubecli snapshot list)")
	vpsCreateCmd.Flags().Int("project", 0, "Project ID")
	vpsCreateCmd.Flags().StringP("location", "l", "", "Location name")
	vpsCreateCmd.Flags().IntSliceP("ssh", "s", nil, "SSH key IDs (repeatable)")
	vpsCreateCmd.Flags().Int("network", 0, "Network ID")
	vpsCreateCmd.Flags().String("label", "", "VPS label")
	vpsCreateCmd.Flags().String("password", "", "Root password")
	vpsCreateCmd.Flags().Bool("ipv4", true, "Enable IPv4")
	vpsCreateCmd.Flags().Bool("no-ipv4", false, "Disable IPv4")
	vpsCreateCmd.Flags().Bool("ipv6", true, "Enable public IPv6")
	vpsCreateCmd.Flags().Bool("no-ipv6", false, "Disable public IPv6 (requires --network)")
	vpsCreateCmd.Flags().IntSlice("firewall", nil, "Firewall group IDs (repeatable)")
	vpsCreateCmd.Flags().Bool("backups", false, "Enable backups")
	vpsCreateCmd.Flags().Bool("no-backups", false, "Disable backups")
	vpsCreateCmd.Flags().StringP("cloudinit", "c", "", "Cloud-init configuration or file path")
	vpsCreateCmd.Flags().String("availability-group", "", "UUID of the availability group to place the VPS in")
	vpsCreateCmd.Flags().StringSlice("addon", nil, "Billing add-on to contract at deploy, by slug (repeatable), e.g. vps-port-10g")
	_ = vpsCreateCmd.MarkFlagRequired("name")
	_ = vpsCreateCmd.MarkFlagRequired("plan")
	_ = vpsCreateCmd.MarkFlagRequired("project")
	_ = vpsCreateCmd.MarkFlagRequired("location")

	// vps list flags
	vpsListCmd.Flags().IntP("project", "p", 0, "Filter by project ID")
	vpsListCmd.Flags().StringP("location", "l", "", "Filter by location")

	// vps destroy flags
	vpsDestroyCmd.Flags().Bool("release-ips", false, "Release floating IPs")
	vpsDestroyCmd.Flags().Bool("keep-ips", false, "Keep floating IPs")
	vpsDestroyCmd.Flags().BoolP("force", "f", false, "Skip confirmation")

	// vps update flags
	vpsUpdateCmd.Flags().String("label", "", "New label")
	vpsUpdateCmd.Flags().StringP("name", "n", "", "New name")

	// vps resize flags
	vpsResizeCmd.Flags().StringP("plan", "p", "", "New plan name")
	vpsResizeCmd.Flags().Bool("grow-disk", false, "Also grow the disk to the new plan's size (permanent); without it only CPU and RAM change and the disk stays")
	vpsResizeCmd.Flags().BoolP("force", "f", false, "Skip confirmation")
	_ = vpsResizeCmd.MarkFlagRequired("plan")

	// vps change-password flags
	vpsChangePasswordCmd.Flags().StringP("new-password", "p", "", "New root password")
	_ = vpsChangePasswordCmd.MarkFlagRequired("new-password")

	// vps reinstall flags
	vpsReinstallCmd.Flags().StringP("template", "t", "", "Template name")
	vpsReinstallCmd.Flags().BoolP("force", "f", false, "Skip confirmation")
	_ = vpsReinstallCmd.MarkFlagRequired("template")

	// Add subcommands to vps
	vpsCmd.AddCommand(
		vpsCreateCmd,
		vpsListCmd,
		vpsShowCmd,
		vpsDestroyCmd,
		vpsUpdateCmd,
		vpsResizeCmd,
		vpsChangePasswordCmd,
		vpsReinstallCmd,
	)

	// Add subcommands from other files
	addPowerCmd(vpsCmd)
	addPlanCmd(vpsCmd)
	addTemplateCmd(vpsCmd)
	addBackupCmd(vpsCmd)
	addISOCmd(vpsCmd)
	addManageCmds(vpsCmd)
	addAddonCmds(vpsCmd)
	addSpotCmd(vpsCmd)

	return vpsCmd
}

// validateImageFlags checks that exactly one of --template and --snapshot is
// set, and that --cloudinit is not combined with --snapshot (the API rejects
// custom cloud-init on snapshot deploys).
func validateImageFlags(template, snapshot, cloudinit string) error {
	switch {
	case template != "" && snapshot != "":
		return fmt.Errorf("--template and --snapshot are mutually exclusive: choose an OS template or a snapshot")
	case template == "" && snapshot == "":
		return fmt.Errorf("either --template or --snapshot is required")
	case snapshot != "" && cloudinit != "":
		return fmt.Errorf("--cloudinit can not be used with --snapshot: custom cloud-init is not available when deploying from a snapshot")
	}
	return nil
}

// findVPSInProjects returns the raw JSON of one VPS from a /projects/ response.
func findVPSInProjects(resp json.RawMessage, vpsID int) (json.RawMessage, error) {
	var projects []struct {
		VPS []json.RawMessage `json:"vps"`
	}
	if err := json.Unmarshal(resp, &projects); err != nil {
		return nil, err
	}
	for _, p := range projects {
		for _, raw := range p.VPS {
			var v struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(raw, &v) == nil && v.ID == vpsID {
				return raw, nil
			}
		}
	}
	return nil, fmt.Errorf("VPS %d not found", vpsID)
}

// formatDisk shows the real disk (disk_gb, the plan's storage when the API
// does not send it) and, when it is smaller than the plan's, that the plan
// includes more.
func formatDisk(diskGB *int, planStorage int) string {
	disk := planStorage
	if diskGB != nil {
		disk = *diskGB
	}
	if disk < planStorage {
		return fmt.Sprintf("%d GB (plan includes %d GB)", disk, planStorage)
	}
	return fmt.Sprintf("%d GB", disk)
}
