package hosts

import "testing"

func TestVMName(t *testing.T) {
	tests := map[string]string{
		"Web server":         "oblak-h7-web-server",
		"  Moja trgovina!! ": "oblak-h7-moja-trgovina",
		"šđčćž":              "oblak-h7",
		"api_v2.prod":        "oblak-h7-api-v2-prod",
		"a---b":              "oblak-h7-a-b",
		// Cut to 40 characters.
		"x0123456789012345678901234567890123456789-tail": "oblak-h7-x012345678901234567890123456789012345678",
	}
	for name, want := range tests {
		if got := vmName(7, name); got != want {
			t.Errorf("vmName(%q) = %q, want %q", name, got, want)
		}
	}
}
