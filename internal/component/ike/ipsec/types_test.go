package ipsec

import (
	"slices"
	"testing"
)

func TestEncryptionAlgoString(t *testing.T) {
	tests := []struct {
		algo EncryptionAlgo
		want string
	}{
		{EncryptionAES128, "aes128"},
		{EncryptionAES256, "aes256"},
		{EncryptionAES128GCM, "aes128gcm"},
		{EncryptionAES256GCM, "aes256gcm"},
		{EncryptionChaCha20Poly, "chacha20poly1305"},
		{Encryption3DES, "3des"},
		{EncryptionUnknown, unknownEnum},
	}
	for _, tt := range tests {
		if got := tt.algo.String(); got != tt.want {
			t.Errorf("EncryptionAlgo(%d).String() = %q, want %q", tt.algo, got, tt.want)
		}
		if tt.algo == EncryptionUnknown {
			continue
		}
		parsed, ok := ParseEncryptionAlgo(tt.want)
		if !ok {
			t.Errorf("ParseEncryptionAlgo(%q) returned !ok", tt.want)
		}
		if parsed != tt.algo {
			t.Errorf("ParseEncryptionAlgo(%q) = %d, want %d", tt.want, parsed, tt.algo)
		}
	}
}

func TestEncryptionAlgoIsAEAD(t *testing.T) {
	aead := []EncryptionAlgo{EncryptionAES128GCM, EncryptionAES256GCM, EncryptionChaCha20Poly}
	nonAEAD := []EncryptionAlgo{EncryptionAES128, EncryptionAES256, Encryption3DES}

	for _, a := range aead {
		if !a.IsAEAD() {
			t.Errorf("%s.IsAEAD() = false, want true", a)
		}
	}
	for _, a := range nonAEAD {
		if a.IsAEAD() {
			t.Errorf("%s.IsAEAD() = true, want false", a)
		}
	}
}

func TestParseEncryptionAlgoInvalid(t *testing.T) {
	invalid := []string{"des", "aes512", "blowfish", ""}
	for _, s := range invalid {
		if _, ok := ParseEncryptionAlgo(s); ok {
			t.Errorf("ParseEncryptionAlgo(%q) returned ok, want !ok", s)
		}
	}
}

func TestHashAlgoString(t *testing.T) {
	tests := []struct {
		algo HashAlgo
		want string
	}{
		{HashSHA1, "sha1"},
		{HashSHA256, "sha256"},
		{HashSHA384, "sha384"},
		{HashSHA512, "sha512"},
		{HashUnknown, unknownEnum},
	}
	for _, tt := range tests {
		if got := tt.algo.String(); got != tt.want {
			t.Errorf("HashAlgo(%d).String() = %q, want %q", tt.algo, got, tt.want)
		}
		if tt.algo == HashUnknown {
			continue
		}
		parsed, ok := parseHashAlgo(tt.want)
		if !ok {
			t.Errorf("ParseHashAlgo(%q) returned !ok", tt.want)
		}
		if parsed != tt.algo {
			t.Errorf("ParseHashAlgo(%q) = %d, want %d", tt.want, parsed, tt.algo)
		}
	}
}

func TestDHGroupString(t *testing.T) {
	tests := []struct {
		group DHGroup
		valid bool
	}{
		{0, false},
		{1, true},
		{14, true},
		{31, true},
		{32, false},
		{99, false},
	}
	for _, tt := range tests {
		if got := ValidDHGroup(tt.group); got != tt.valid {
			t.Errorf("ValidDHGroup(%d) = %v, want %v", tt.group, got, tt.valid)
		}
	}
}

func TestPFSModeRoundTrip(t *testing.T) {
	for _, name := range []string{"enable", "disable"} {
		p, ok := parsePFSMode(name)
		if !ok {
			t.Fatalf("ParsePFSMode(%q) !ok", name)
		}
		if p.String() != name {
			t.Errorf("PFSMode round-trip: %q -> %d -> %q", name, p, p.String())
		}
	}
}

func TestAuthModeRoundTrip(t *testing.T) {
	for _, name := range []string{"pre-shared-secret", "x509", "eap-tls", "eap-mschapv2"} {
		m, ok := ParseAuthMode(name)
		if !ok {
			t.Fatalf("ParseAuthMode(%q) !ok", name)
		}
		if m.String() != name {
			t.Errorf("AuthMode round-trip: %q -> %d -> %q", name, m, m.String())
		}
	}
}

func TestConnectionTypeRoundTrip(t *testing.T) {
	for _, name := range []string{"initiate", "respond"} {
		c, ok := parseConnectionType(name)
		if !ok {
			t.Fatalf("ParseConnectionType(%q) !ok", name)
		}
		if c.String() != name {
			t.Errorf("ConnectionType round-trip: %q -> %d -> %q", name, c, c.String())
		}
	}
}

func TestCloseActionRoundTrip(t *testing.T) {
	for _, name := range []string{"none", "start", "restart"} {
		a, ok := parseCloseAction(name)
		if !ok {
			t.Fatalf("ParseCloseAction(%q) !ok", name)
		}
		if a.String() != name {
			t.Errorf("CloseAction round-trip: %q -> %d -> %q", name, a, a.String())
		}
	}
}

func TestDPDActionRoundTrip(t *testing.T) {
	for _, name := range []string{"restart", "hold", "clear"} {
		a, ok := parseDPDAction(name)
		if !ok {
			t.Fatalf("ParseDPDAction(%q) !ok", name)
		}
		if a.String() != name {
			t.Errorf("DPDAction round-trip: %q -> %d -> %q", name, a, a.String())
		}
	}
}

func TestKeyExchangeRoundTrip(t *testing.T) {
	for _, name := range []string{"ikev1", "ikev2"} {
		k, ok := parseKeyExchange(name)
		if !ok {
			t.Fatalf("ParseKeyExchange(%q) !ok", name)
		}
		if k.String() != name {
			t.Errorf("KeyExchange round-trip: %q -> %d -> %q", name, k, k.String())
		}
	}
}

// VALIDATES: spec-ipsec-12-esn AC-1 -- ESNMode zero value equals ESNDisabled,
// all three enum names round-trip through ParseESNMode and String, and unknown
// strings are rejected.
// PREVENTS: zero-value drift from the YANG default "disabled" or silent
// acceptance of non-enum ESN spellings.
func TestParseESNMode(t *testing.T) {
	var zero ESNMode
	if zero != ESNDisabled {
		t.Fatalf("zero ESNMode = %d, want ESNDisabled (%d)", zero, ESNDisabled)
	}
	if got := zero.String(); got != "disabled" {
		t.Errorf("zero ESNMode.String() = %q, want %q", got, "disabled")
	}

	valid := []struct {
		name string
		want ESNMode
	}{
		{"disabled", ESNDisabled},
		{"optional", ESNOptional},
		{"required", ESNRequired},
	}
	for _, tc := range valid {
		got, ok := ParseESNMode(tc.name)
		if !ok {
			t.Fatalf("ParseESNMode(%q) returned !ok", tc.name)
		}
		if got != tc.want {
			t.Errorf("ParseESNMode(%q) = %d, want %d", tc.name, got, tc.want)
		}
		if got.String() != tc.name {
			t.Errorf("ESNMode(%d).String() = %q, want %q", got, got.String(), tc.name)
		}
	}

	for _, bad := range []string{"", "yes", "no", "enable", "disable", "true", "false", "ESN"} {
		if got, ok := ParseESNMode(bad); ok {
			t.Errorf("ParseESNMode(%q) = (%d, true), want !ok", bad, got)
		}
	}

	if got := ESNMode(99).String(); got != unknownEnum {
		t.Errorf("ESNMode(99).String() = %q, want %q", got, unknownEnum)
	}
}

// VALIDATES: spec-ipsec-12-esn AC-10 -- changing esn on a peer's referenced
// esp-group or ike-group proposal marks that peer changed in IPsecConfig.Changed
// without spuriously marking an unrelated peer whose groups did not change.
// PREVENTS: reload skipping Child SA re-installation when an operator edits
// only a proposal's esn leaf inside a referenced group.
func TestConfigChangedESN(t *testing.T) {
	makeCfg := func(espAESN, espBESN, ikeAESN, espRAESN ESNMode) *IPsecConfig {
		return &IPsecConfig{
			Backend: "kernel",
			ESPGroups: map[string]ESPGroup{
				"ESP-A": {
					Name:     "ESP-A",
					Lifetime: 3600,
					PFS:      PFSEnable,
					Proposals: []ESPProposal{
						{Number: 1, Encryption: EncryptionAES256GCM, ESN: espAESN},
					},
				},
				"ESP-B": {
					Name:     "ESP-B",
					Lifetime: 3600,
					PFS:      PFSEnable,
					Proposals: []ESPProposal{
						{Number: 1, Encryption: EncryptionAES256GCM, ESN: espBESN},
					},
				},
				"ESP-RA": {
					Name:     "ESP-RA",
					Lifetime: 3600,
					PFS:      PFSEnable,
					Proposals: []ESPProposal{
						{Number: 1, Encryption: EncryptionAES256GCM, ESN: espRAESN},
					},
				},
			},
			IKEGroups: map[string]IKEGroup{
				"IKE-A": {
					Name:     "IKE-A",
					Lifetime: 28800,
					Proposals: []IKEProposal{
						{Number: 1, Encryption: EncryptionAES256GCM, Hash: HashSHA256, DHGroup: 14, ESN: ikeAESN},
					},
				},
				"IKE-B": {
					Name:     "IKE-B",
					Lifetime: 28800,
					Proposals: []IKEProposal{
						{Number: 1, Encryption: EncryptionAES256GCM, Hash: HashSHA256, DHGroup: 14},
					},
				},
			},
			Peers: map[string]SiteToSitePeer{
				"peer-a": {
					Name:          "peer-a",
					IKEGroup:      "IKE-A",
					ESPGroup:      "ESP-A",
					LocalAddress:  "192.0.2.1",
					RemoteAddress: "198.51.100.1",
				},
				"peer-b": {
					Name:          "peer-b",
					IKEGroup:      "IKE-B",
					ESPGroup:      "ESP-B",
					LocalAddress:  "192.0.2.1",
					RemoteAddress: "198.51.100.2",
				},
			},
			RemoteAccess: &RemoteAccessConfig{
				IKEGroup: "IKE-B",
				ESPGroup: "ESP-RA",
			},
		}
	}

	base := makeCfg(ESNDisabled, ESNDisabled, ESNDisabled, ESNDisabled)

	t.Run("unchanged configs report no changes", func(t *testing.T) {
		same := makeCfg(ESNDisabled, ESNDisabled, ESNDisabled, ESNDisabled)
		if got := same.Changed(base); len(got) != 0 {
			t.Errorf("Changed() = %v, want empty", got)
		}
	})

	t.Run("esp-group proposal esn required marks only affected peer", func(t *testing.T) {
		updated := makeCfg(ESNRequired, ESNDisabled, ESNDisabled, ESNDisabled)
		got := updated.Changed(base)
		if !slices.Contains(got, "peer-a") {
			t.Errorf("Changed() = %v, want to include peer-a", got)
		}
		if slices.Contains(got, "peer-b") {
			t.Errorf("Changed() = %v, must not include unrelated peer-b", got)
		}
		if slices.Contains(got, "remote-access") {
			t.Errorf("Changed() = %v, must not include unrelated remote-access", got)
		}
	})

	t.Run("esp-group proposal esn optional marks only affected peer", func(t *testing.T) {
		updated := makeCfg(ESNOptional, ESNDisabled, ESNDisabled, ESNDisabled)
		got := updated.Changed(base)
		if !slices.Contains(got, "peer-a") {
			t.Errorf("Changed() = %v, want to include peer-a", got)
		}
		if slices.Contains(got, "peer-b") {
			t.Errorf("Changed() = %v, must not include unrelated peer-b", got)
		}
	})

	t.Run("ike-group proposal esn change marks only affected peer", func(t *testing.T) {
		updated := makeCfg(ESNDisabled, ESNDisabled, ESNRequired, ESNDisabled)
		got := updated.Changed(base)
		if !slices.Contains(got, "peer-a") {
			t.Errorf("Changed() = %v, want to include peer-a", got)
		}
		if slices.Contains(got, "peer-b") {
			t.Errorf("Changed() = %v, must not include unrelated peer-b", got)
		}
	})

	t.Run("remote-access esp-group proposal esn change marks remote-access only", func(t *testing.T) {
		updated := makeCfg(ESNDisabled, ESNDisabled, ESNDisabled, ESNRequired)
		got := updated.Changed(base)
		if !slices.Contains(got, "remote-access") {
			t.Errorf("Changed() = %v, want to include remote-access", got)
		}
		if slices.Contains(got, "peer-a") || slices.Contains(got, "peer-b") {
			t.Errorf("Changed() = %v, must not include unrelated site-to-site peers", got)
		}
	})
}
