// Design: docs/architecture/api/process-protocol.md -- per-peer OPEN-policy lifecycle test plugin
// VALIDATES: fakeopenpolicy registers its commands, declares per-peer RFC 9234 Role capability
// code 9 for TargetPeerAddr, accepts matching Customer OPENs, and rejects mismatched or absent
// Role capabilities with NOTIFICATION 2/11.
// PREVENTS: broken Stage 3 capability declarations or false-accept OPEN validation in tests.

package fakeopenpolicy

import (
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestRegistrationAndCapabilities(t *testing.T) {
	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("plugin %q not registered", Name)
	}
	if reg.RunEngine == nil {
		t.Fatalf("plugin %q has nil RunEngine", Name)
	}
	if reg.CLIHandler == nil {
		t.Fatalf("plugin %q has nil CLIHandler", Name)
	}
	want := commandDecls()
	if len(reg.Commands) != len(want) {
		t.Fatalf("registered command count = %d, want %d", len(reg.Commands), len(want))
	}

	decl, err := extractCapabilities(nil)
	if err != nil {
		t.Fatalf("extractCapabilities failed: %v", err)
	}
	if len(decl.Capabilities) != 1 {
		t.Fatalf("capability count = %d, want 1", len(decl.Capabilities))
	}
	cap := decl.Capabilities[0]
	if cap.Code != roleCapCode {
		t.Errorf("code = %d, want %d", cap.Code, roleCapCode)
	}
	if cap.Payload != localRoleHex {
		t.Errorf("payload = %q, want %q", cap.Payload, localRoleHex)
	}
	if len(cap.Peers) != 1 || cap.Peers[0] != TargetPeerAddr {
		t.Errorf("peers = %v, want [%s]", cap.Peers, TargetPeerAddr)
	}
}

func TestValidateOpen(t *testing.T) {
	accept := validateOpen(&sdk.ValidateOpenInput{
		Peer: TargetPeerAddr,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: expectedRemoteHex}},
		},
	})
	if !accept.Accept {
		t.Fatalf("matching Customer OPEN rejected: %+v", accept)
	}

	mismatch := validateOpen(&sdk.ValidateOpenInput{
		Peer: TargetPeerAddr,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: localRoleHex}},
		},
	})
	if mismatch.Accept {
		t.Fatalf("mismatched Provider OPEN accepted")
	}
	if mismatch.NotifyCode != notifyOpenMessage || mismatch.NotifySubcode != notifyRoleMismatch {
		t.Fatalf("mismatch notify = %d/%d, want 2/11", mismatch.NotifyCode, mismatch.NotifySubcode)
	}

	missing := validateOpen(&sdk.ValidateOpenInput{Peer: TargetPeerAddr})
	if missing.Accept {
		t.Fatalf("OPEN without Role capability accepted")
	}
	if missing.NotifyCode != notifyOpenMessage || missing.NotifySubcode != notifyRoleMismatch {
		t.Fatalf("missing notify = %d/%d, want 2/11", missing.NotifyCode, missing.NotifySubcode)
	}
}
