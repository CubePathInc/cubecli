package dns

import (
	"encoding/json"

	"github.com/CubePathInc/cubecli/internal/output"
)

// ownershipTXT returns the TXT record a zone has to publish to prove it owns its domain,
// read from a zone or from a create/import/scan response. ok is false when no proof is needed.
func ownershipTXT(resp json.RawMessage) (name, value string, ok bool) {
	var r struct {
		Name  *string `json:"verification_txt_name"`
		Value *string `json:"verification_txt_value"`
	}
	if err := json.Unmarshal(resp, &r); err != nil || r.Name == nil || r.Value == nil {
		return "", "", false
	}
	if *r.Name == "" || *r.Value == "" {
		return "", "", false
	}
	return *r.Name, *r.Value, true
}

// printOwnershipTXT tells the user which TXT record to publish before verifying the zone.
// It prints nothing when the zone needs no proof.
func printOwnershipTXT(resp json.RawMessage) {
	name, value, ok := ownershipTXT(resp)
	if !ok {
		return
	}
	t := output.NewTable("Ownership TXT record", []string{"Field", "Value"})
	t.AddRow("Name", name)
	t.AddRow("Value", value)
	t.Render()
	output.PrintInfo("Publish this TXT record in the DNS that serves the domain now (not CubePath's), then run: cubecli dns zone verify <zone_uuid>")
}

// verifyMessage reads the explanation of a verify response. The API sends it as "detail" (a
// string, the first error's "msg" of a list, or "message" inside an object); "message" is
// only a fallback.
func verifyMessage(resp json.RawMessage) string {
	var r struct {
		Detail  json.RawMessage `json:"detail"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return ""
	}
	if m := detailText(r.Detail); m != "" {
		return m
	}
	return r.Message
}

func detailText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &list) == nil {
		for _, e := range list {
			if e.Msg != "" {
				return e.Msg
			}
		}
		return ""
	}
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Message
	}
	return ""
}
