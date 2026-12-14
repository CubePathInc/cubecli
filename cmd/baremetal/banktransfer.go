package baremetal

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CubePathInc/cubecli/internal/output"
)

// newIdempotencyKey returns a random UUID (version 4) for the Idempotency-Key header.
func newIdempotencyKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type bankTransferAnswer struct {
	Status        string  `json:"status"`
	InvoiceNumber string  `json:"invoice_number"`
	DueDate       string  `json:"due_date"`
	Total         float64 `json:"total"`
	Currency      string  `json:"currency"`
	Hostname      string  `json:"hostname"`
	Model         string  `json:"model"`
	Location      string  `json:"location"`
	BillingPeriod string  `json:"billing_period"`
	BankInfo      *struct {
		Beneficiary string `json:"beneficiary"`
		Reference   string `json:"reference"`
		Accounts    []struct {
			Currency string `json:"currency"`
			Fields   []struct {
				Label string `json:"label"`
				Value string `json:"value"`
			} `json:"fields"`
		} `json:"accounts"`
	} `json:"bank_info"`
}

// printBankTransfer prints the awaiting-payment answer of a bank transfer order.
func printBankTransfer(resp json.RawMessage) {
	var a bankTransferAnswer
	if err := json.Unmarshal(resp, &a); err != nil {
		output.PrintSuccess("Baremetal server order created, awaiting payment")
		return
	}
	output.PrintSuccess("Baremetal server order created: awaiting payment by bank transfer")
	fmt.Printf("  Status:         awaiting payment\n")
	fmt.Printf("  Server:         %s (%s, %s)\n", a.Hostname, a.Model, a.Location)
	fmt.Printf("  Billing period: %s\n", a.BillingPeriod)
	fmt.Printf("  Invoice:        %s\n", a.InvoiceNumber)
	fmt.Printf("  Total:          %.2f %s\n", a.Total, a.Currency)
	fmt.Printf("  Due date:       %s\n", a.DueDate)
	if a.BankInfo == nil {
		fmt.Println("  Bank details:   not available yet, see the invoice in the panel")
	} else {
		fmt.Println("  Bank details:")
		if a.BankInfo.Beneficiary != "" {
			fmt.Printf("    Beneficiary:  %s\n", a.BankInfo.Beneficiary)
		}
		for _, acc := range a.BankInfo.Accounts {
			if acc.Currency != "" {
				fmt.Printf("    Account (%s)\n", strings.ToUpper(acc.Currency))
			}
			for _, f := range acc.Fields {
				fmt.Printf("    %-13s %s\n", f.Label+":", f.Value)
			}
		}
		ref := a.BankInfo.Reference
		if ref == "" {
			ref = a.InvoiceNumber
		}
		fmt.Printf("    Reference:    %s\n", ref)
	}
	fmt.Println("  The server is delivered when the payment is received.")
}
