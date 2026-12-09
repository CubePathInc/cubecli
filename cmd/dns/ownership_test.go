package dns

import (
	"encoding/json"
	"testing"
)

func TestOwnershipTXT(t *testing.T) {
	name, value, ok := ownershipTXT(json.RawMessage(`{"uuid":"z","verification_txt_name":"_cubepath-verify.example.com","verification_txt_value":"cubepath-verify=abc"}`))
	if !ok || name != "_cubepath-verify.example.com" || value != "cubepath-verify=abc" {
		t.Errorf("got %q %q %v", name, value, ok)
	}
	for _, in := range []string{
		`{"uuid":"z"}`,
		`{"verification_txt_name":null,"verification_txt_value":null}`,
		`{"verification_txt_name":"_x","verification_txt_value":null}`,
		`not json`,
	} {
		if _, _, ok := ownershipTXT(json.RawMessage(in)); ok {
			t.Errorf("%s: want no proof", in)
		}
	}
}

func TestVerifyMessage(t *testing.T) {
	cases := map[string]string{
		`{"verified":false,"detail":"TXT record not found"}`:         "TXT record not found",
		`{"detail":[{"msg":"bad domain","type":"x"},{"msg":"two"}]}`: "bad domain",
		`{"detail":{"message":"nested"}}`:                            "nested",
		`{"verified":false,"message":"legacy"}`:                      "legacy",
		`{"verified":true}`:                                          "",
	}
	for in, want := range cases {
		if got := verifyMessage(json.RawMessage(in)); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}
