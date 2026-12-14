package baremetal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/bmref"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/spf13/cobra"
)

func NewCmd() *cobra.Command {
	baremetalCmd := &cobra.Command{
		Use:   "baremetal",
		Short: "Manage baremetal servers (a server is named by its uuid)",
		Long: `Manage baremetal servers.

Wherever a command takes a server <uuid>, give the uuid shown in the ID column
of "cubecli baremetal list" (8-4-4-4-12 hex). Server numbers are not accepted.`,
	}

	baremetalDeployCmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy a new baremetal server",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			projectID, _ := cmd.Flags().GetInt("project")
			location, _ := cmd.Flags().GetString("location")
			model, _ := cmd.Flags().GetString("model")
			hostname, _ := cmd.Flags().GetString("hostname")
			password, _ := cmd.Flags().GetString("password")
			user, _ := cmd.Flags().GetString("user")
			label, _ := cmd.Flags().GetString("label")
			osName, _ := cmd.Flags().GetString("os")
			diskLayout, _ := cmd.Flags().GetString("disk-layout")
			sshKeyIDs, _ := cmd.Flags().GetIntSlice("ssh")
			billingPeriod, _ := cmd.Flags().GetString("billing-period")
			paymentMethod, _ := cmd.Flags().GetString("payment-method")
			idemKey, _ := cmd.Flags().GetString("idempotency-key")

			paymentMethod = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(paymentMethod)), "-", "_")
			billingPeriod = strings.ToLower(strings.TrimSpace(billingPeriod))

			body := map[string]interface{}{
				"location_name": location,
				"model_name":    model,
				"hostname":      hostname,
				"user":          user,
				"password":      password,
			}
			if label != "" {
				body["label"] = label
			}
			if osName != "" {
				body["os_name"] = osName
			}
			if diskLayout != "" {
				body["disk_layout_name"] = diskLayout
			}
			if len(sshKeyIDs) > 0 {
				body["ssh_key_ids"] = sshKeyIDs
			}

			if billingPeriod != "" {
				body["billing_period"] = billingPeriod
			}
			if paymentMethod != "" {
				body["payment_method"] = paymentMethod
			}

			var headers map[string]string
			generatedKey := false
			if paymentMethod == "bank_transfer" {
				if idemKey == "" {
					idemKey = newIdempotencyKey()
					generatedKey = true
				}
			}
			if idemKey != "" {
				headers = map[string]string{"Idempotency-Key": idemKey}
			}

			s := output.NewSpinner("Deploying baremetal server...")
			s.Start()
			resp, err := client.PostWithHeaders(fmt.Sprintf("/baremetal/deploy/%d", projectID), body, headers)
			s.Stop()
			if generatedKey && !cmdutil.IsJSON(cmd) {
				fmt.Fprintf(os.Stderr, "Idempotency-Key: %s (pass it with --idempotency-key to retry this order safely)\n", idemKey)
			}
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			if paymentMethod == "bank_transfer" {
				printBankTransfer(resp)
				return nil
			}

			output.PrintSuccess("Baremetal server deployment initiated")
			return nil
		},
	}

	baremetalListCmd := &cobra.Command{
		Use:   "list",
		Short: "List baremetal servers",
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			filterProject, _ := cmd.Flags().GetInt("project")
			filterLocation, _ := cmd.Flags().GetString("location")

			s := output.NewSpinner("Fetching baremetal servers...")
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
				Baremetals []struct {
					ID          string `json:"id"`
					Hostname    string `json:"hostname"`
					Status      string `json:"status"`
					FloatingIPs []struct {
						Type           string `json:"type"`
						Address        string `json:"address"`
						ProtectionType string `json:"protection_type"`
					} `json:"floating_ips"`
					BaremetalModel struct {
						ModelName string `json:"model_name"`
					} `json:"baremetal_model"`
					OS struct {
						Name string `json:"name"`
					} `json:"os"`
					MonitoringEnable bool `json:"monitoring_enable"`
					Location         struct {
						LocationName string `json:"location_name"`
					} `json:"location"`
					Network struct {
						AssignedIP string `json:"assigned_ip"`
					} `json:"network"`
				} `json:"baremetals"`
			}
			if err := json.Unmarshal(resp, &projects); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			t := output.NewTable("Baremetal Servers", []string{"ID", "Hostname", "Project", "Status", "Public IPs", "Private IP", "Model", "OS", "Monitoring", "Location"})
			for _, p := range projects {
				if filterProject > 0 && p.Project.ID != filterProject {
					continue
				}
				for _, bm := range p.Baremetals {
					if filterLocation != "" && !strings.EqualFold(bm.Location.LocationName, filterLocation) {
						continue
					}
					monitoring := "disabled"
					if bm.MonitoringEnable {
						monitoring = "enabled"
					}
					var ipv4s, ipv6s []string
					for _, fip := range bm.FloatingIPs {
						switch fip.Type {
						case "IPv4":
							ipv4s = append(ipv4s, fip.Address)
						case "IPv6":
							ipv6s = append(ipv6s, fip.Address)
						}
					}
					publicIPs := append(ipv4s, ipv6s...)
					privateIP := bm.Network.AssignedIP
					if i := strings.Index(privateIP, "/"); i >= 0 {
						privateIP = privateIP[:i]
					}
					t.AddRow(
						bm.ID,
						bm.Hostname,
						p.Project.Name,
						output.FormatStatus(bm.Status),
						strings.Join(publicIPs, ", "),
						privateIP,
						bm.BaremetalModel.ModelName,
						bm.OS.Name,
						output.FormatStatus(monitoring),
						bm.Location.LocationName,
					)
				}
			}
			t.Render()
			return nil
		},
	}

	baremetalShowCmd := &cobra.Command{
		Use:   "show <uuid>",
		Short: "Show baremetal server details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			s := output.NewSpinner("Fetching baremetal details...")
			s.Start()
			resp, err := client.Get("/projects/")
			s.Stop()
			if err != nil {
				return err
			}

			var projects []struct {
				Project struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"project"`
				Baremetals []struct {
					ID          string `json:"id"`
					UUID        string `json:"uuid,omitempty"`
					Hostname    string `json:"hostname"`
					Status      string `json:"status"`
					Label       string `json:"label"`
					FloatingIPs []struct {
						Type           string `json:"type"`
						Address        string `json:"address"`
						ProtectionType string `json:"protection_type"`
					} `json:"floating_ips"`
					BaremetalModel struct {
						ModelName string  `json:"model_name"`
						CPU       string  `json:"cpu"`
						CPUSpecs  string  `json:"cpu_specs"`
						CPUBench  float64 `json:"cpu_bench"`
						RAMSize   int     `json:"ram_size"`
						RAMType   string  `json:"ram_type"`
						DiskSize  string  `json:"disk_size"`
						DiskType  string  `json:"disk_type"`
						Port      int     `json:"port"`
						KVM       string  `json:"kvm"`
						Price     float64 `json:"price"`
					} `json:"baremetal_model"`
					OS struct {
						Name string `json:"name"`
					} `json:"os"`
					MonitoringEnable bool   `json:"monitoring_enable"`
					SSHUsername      string `json:"ssh_username"`
					SSHKey           struct {
						Name string `json:"name"`
					} `json:"ssh_key"`
					Location struct {
						LocationName string `json:"location_name"`
					} `json:"location"`
				} `json:"baremetals"`
			}
			if err := json.Unmarshal(resp, &projects); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			for _, p := range projects {
				for _, bm := range p.Baremetals {
					if bmref.Matches(bmID, bm.ID) {
						if cmdutil.IsJSON(cmd) {
							return output.PrintJSON(bm)
						}

						monitoring := "disabled"
						if bm.MonitoringEnable {
							monitoring = "enabled"
						}

						// Basic Info
						basic := output.NewTable("Basic Info", []string{"Field", "Value"})
						basic.AddRow("ID", bm.ID)
						basic.AddRow("Hostname", bm.Hostname)
						basic.AddRow("Project", p.Project.Name)
						basic.AddRow("Status", output.FormatStatus(bm.Status))
						basic.AddRow("Label", bm.Label)
						basic.AddRow("OS", bm.OS.Name)
						basic.AddRow("Monitoring", output.FormatStatus(monitoring))
						basic.AddRow("SSH Username", bm.SSHUsername)
						basic.AddRow("SSH Key", bm.SSHKey.Name)
						basic.AddRow("Location", bm.Location.LocationName)
						basic.Render()

						// Hardware Specs
						hw := output.NewTable("Hardware Specs", []string{"Field", "Value"})
						hw.AddRow("Model", bm.BaremetalModel.ModelName)
						hw.AddRow("CPU", bm.BaremetalModel.CPU)
						hw.AddRow("CPU Specs", bm.BaremetalModel.CPUSpecs)
						hw.AddRow("CPU Bench", fmt.Sprintf("%.0f", bm.BaremetalModel.CPUBench))
						hw.AddRow("RAM", fmt.Sprintf("%d GB %s", bm.BaremetalModel.RAMSize, bm.BaremetalModel.RAMType))
						hw.AddRow("Disk", fmt.Sprintf("%s %s", bm.BaremetalModel.DiskSize, bm.BaremetalModel.DiskType))
						hw.AddRow("Port", fmt.Sprintf("%d Mbps", bm.BaremetalModel.Port))
						hw.AddRow("KVM", bm.BaremetalModel.KVM)
						hw.AddRow("Price", fmt.Sprintf("$%.2f/mo", bm.BaremetalModel.Price))
						hw.Render()

						// Network Info
						net := output.NewTable("Network Info", []string{"Type", "Address", "Protection"})
						for _, fip := range bm.FloatingIPs {
							net.AddRow(fip.Type, fip.Address, fip.ProtectionType)
						}
						net.Render()

						return nil
					}
				}
			}

			return fmt.Errorf("baremetal server with ID %s not found", bmID)
		},
	}

	baremetalSensorsCmd := &cobra.Command{
		Use:   "sensors <uuid>",
		Short: "Show BMC sensor data for a baremetal server",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			s := output.NewSpinner("Fetching sensor data...")
			s.Start()
			data, err := client.GraphQL(
				`query($id: ID!) { baremetal(id: $id) { sensors { ipmiAvailable powerOn lastSeen temperatures { name value unit } fans { name value unit } } } }`,
				map[string]interface{}{"id": bmID},
			)
			s.Stop()
			var apiErr *api.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
				return fmt.Errorf("%s (BMC sensors are read through the GraphQL API, which does not accept browser logins yet: use an API token, for example CUBE_API_TOKEN=<token> cubecli baremetal sensors %s)", apiErr.Detail, bmID)
			}
			if err != nil {
				return err
			}

			type reading struct {
				Name  string  `json:"name"`
				Value float64 `json:"value"`
				Unit  string  `json:"unit"`
			}
			var result struct {
				Baremetal *struct {
					Sensors struct {
						IPMIAvailable *bool     `json:"ipmiAvailable"`
						PowerOn       *bool     `json:"powerOn"`
						LastSeen      *int64    `json:"lastSeen"`
						Temperatures  []reading `json:"temperatures"`
						Fans          []reading `json:"fans"`
					} `json:"sensors"`
				} `json:"baremetal"`
			}
			if err := json.Unmarshal(data, &result); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			if result.Baremetal == nil {
				return fmt.Errorf("baremetal server with ID %s not found", bmID)
			}
			in := result.Baremetal.Sensors

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(in)
			}

			var sensors struct {
				IPMIAvailable bool
				PowerOn       bool
				Sensors       struct {
					Temperatures []reading
					Fans         []reading
				}
			}
			sensors.IPMIAvailable = in.IPMIAvailable != nil && *in.IPMIAvailable
			sensors.PowerOn = in.PowerOn != nil && *in.PowerOn
			sensors.Sensors.Temperatures = in.Temperatures
			sensors.Sensors.Fans = in.Fans

			ipmiStatus := "unavailable"
			if sensors.IPMIAvailable {
				ipmiStatus = "available"
			}
			powerStatus := "off"
			if sensors.PowerOn {
				powerStatus = "on"
			}

			lastSeen := "never"
			if in.LastSeen != nil {
				lastSeen = time.Unix(*in.LastSeen, 0).UTC().Format("2006-01-02 15:04:05 UTC")
			}

			info := output.NewTable("BMC Status", []string{"Field", "Value"})
			info.AddRow("IPMI", output.FormatStatus(ipmiStatus))
			info.AddRow("Power", output.FormatStatus(powerStatus))
			info.AddRow("Last seen", lastSeen)
			info.Render()

			if len(sensors.Sensors.Temperatures) > 0 {
				tt := output.NewTable("Temperatures", []string{"Sensor", "Value"})
				for _, temp := range sensors.Sensors.Temperatures {
					tt.AddRow(temp.Name, fmt.Sprintf("%.1f °C", temp.Value))
				}
				tt.Render()
			}

			if len(sensors.Sensors.Fans) > 0 {
				ft := output.NewTable("Fans", []string{"Sensor", "Value"})
				for _, fan := range sensors.Sensors.Fans {
					ft.AddRow(fan.Name, fmt.Sprintf("%.0f RPM", fan.Value))
				}
				ft.Render()
			}

			return nil
		},
	}

	baremetalRescueCmd := &cobra.Command{
		Use:   "rescue <uuid>",
		Short: "Boot baremetal server into rescue mode",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			s := output.NewSpinner("Activating rescue mode...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/baremetal/%s/rescue", bmID), nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result struct {
				Detail   string `json:"detail"`
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if err := json.Unmarshal(resp, &result); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			output.PrintSuccess("Rescue mode activated")
			t := output.NewTable("Rescue Credentials", []string{"Field", "Value"})
			t.AddRow("Detail", result.Detail)
			t.AddRow("Username", result.Username)
			t.AddRow("Password", result.Password)
			t.Render()

			return nil
		},
	}

	baremetalResetBMCCmd := &cobra.Command{
		Use:   "reset-bmc <uuid>",
		Short: "Reset the BMC of a baremetal server",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			if !cmdutil.CheckForce(cmd, "Are you sure you want to reset the BMC?") {
				output.PrintWarning("Aborted")
				return nil
			}

			s := output.NewSpinner("Resetting BMC...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/baremetal/%s/reset-bmc", bmID), nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			output.PrintSuccess("BMC reset successfully")
			return nil
		},
	}

	baremetalUpdateCmd := &cobra.Command{
		Use:   "update <uuid>",
		Short: "Update a baremetal server",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			body := map[string]interface{}{}
			if cmd.Flags().Changed("hostname") {
				hostname, _ := cmd.Flags().GetString("hostname")
				body["hostname"] = hostname
			}
			if cmd.Flags().Changed("tags") {
				tags, _ := cmd.Flags().GetString("tags")
				body["tags"] = tags
			}

			if len(body) == 0 {
				return fmt.Errorf("at least one of --hostname or --tags must be specified")
			}

			s := output.NewSpinner("Updating baremetal server...")
			s.Start()
			resp, err := client.Patch(fmt.Sprintf("/baremetal/update/%s", bmID), body)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			output.PrintSuccess("Baremetal server updated successfully")
			return nil
		},
	}

	baremetalIPMICmd := &cobra.Command{
		Use:   "ipmi <uuid>",
		Short: "Open the remote console (IPMI or KVM) with a temporary username and password",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := cmdutil.GetClient(cmd)

			bmID, err := bmref.Parse(args[0])
			if err != nil {
				return err
			}

			s := output.NewSpinner("Creating IPMI session...")
			s.Start()
			resp, err := client.Post(fmt.Sprintf("/ipmi-proxy/create-session/%s", bmID), nil)
			s.Stop()
			if err != nil {
				return err
			}

			if cmdutil.IsJSON(cmd) {
				return output.PrintJSON(json.RawMessage(resp))
			}

			var result struct {
				ProxyURL    string `json:"proxy_url"`
				Credentials struct {
					Username string `json:"username"`
					Password string `json:"password"`
				} `json:"credentials"`
			}
			if err := json.Unmarshal(resp, &result); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}

			output.PrintSuccess("IPMI session created")
			t := output.NewTable("IPMI Session", []string{"Field", "Value"})
			t.AddRow("Proxy URL", result.ProxyURL)
			t.AddRow("Username", result.Credentials.Username)
			t.AddRow("Password", result.Credentials.Password)
			t.Render()

			return nil
		},
	}

	// deploy flags
	baremetalDeployCmd.Flags().IntP("project", "p", 0, "Project ID")
	baremetalDeployCmd.Flags().StringP("location", "l", "", "Location name")
	baremetalDeployCmd.Flags().StringP("model", "m", "", "Model name")
	baremetalDeployCmd.Flags().String("hostname", "", "Hostname for the server")
	baremetalDeployCmd.Flags().String("password", "", "Password for the server")
	baremetalDeployCmd.Flags().StringP("user", "u", "root", "Username")
	baremetalDeployCmd.Flags().String("label", "", "Optional label")
	baremetalDeployCmd.Flags().String("os", "", "OS name")
	baremetalDeployCmd.Flags().String("disk-layout", "", "Disk layout name")
	baremetalDeployCmd.Flags().IntSliceP("ssh", "s", nil, "SSH key IDs")
	baremetalDeployCmd.Flags().String("billing-period", "monthly", "Billing period: monthly, quarterly, semiannually or yearly")
	baremetalDeployCmd.Flags().String("payment-method", "card", "Payment method: card or bank_transfer")
	baremetalDeployCmd.Flags().String("idempotency-key", "", "Idempotency key for bank transfer orders (generated and printed when omitted)")
	baremetalDeployCmd.MarkFlagRequired("project")
	baremetalDeployCmd.MarkFlagRequired("location")
	baremetalDeployCmd.MarkFlagRequired("model")
	baremetalDeployCmd.MarkFlagRequired("hostname")
	baremetalDeployCmd.MarkFlagRequired("password")

	// list flags
	baremetalListCmd.Flags().IntP("project", "p", 0, "Filter by project ID")
	baremetalListCmd.Flags().StringP("location", "l", "", "Filter by location")

	// update flags
	baremetalUpdateCmd.Flags().String("hostname", "", "New hostname")
	baremetalUpdateCmd.Flags().String("tags", "", "Tags for the server")

	// reset-bmc flags
	baremetalResetBMCCmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")

	baremetalCmd.AddCommand(
		baremetalDeployCmd,
		baremetalListCmd,
		baremetalShowCmd,
		baremetalSensorsCmd,
		baremetalRescueCmd,
		baremetalResetBMCCmd,
		baremetalUpdateCmd,
		baremetalIPMICmd,
	)

	addPowerCmd(baremetalCmd)
	addReinstallCmd(baremetalCmd)
	addMonitoringCmd(baremetalCmd)
	addModelCmd(baremetalCmd)
	addManageCmds(baremetalCmd)

	return baremetalCmd
}
