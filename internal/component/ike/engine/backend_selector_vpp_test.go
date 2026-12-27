// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- VPP data-plane selector and static capability verification
// Related: backend_selector_test.go -- build-independent selector and reload backend-switch tests
// Related: ../dataplane/register_vpp.go -- VPP production backend and static BackendCapabilities registration

//go:build ze_vpp

package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-ipsec-dataplane-selector AC-3 -- in a ze_vpp build,
// `vpn ipsec backend vpp` is accepted under `interface backend vpp` when VPP
// requirements are met and refused as a cross-plane mismatch under
// `interface backend kernel`.
// PREVENTS: VPP IPsec being refused when paired with VPP interfaces or accepted
// when paired with kernel interfaces.
func TestIKEVPPSelectorVerdict(t *testing.T) {
	isolateSelectorRegistry(t, true)

	const validVPP = `
interface {
    backend vpp;
}
vpn {
    ipsec {
        backend vpp;
        interface wan0;
        unmatched bypass;
    }
}
`
	if _, err := config.ReadConfig(validVPP, selectorTestConfPath, nil); err != nil {
		t.Fatalf("ReadConfig(vpp/vpp) failed: %v", err)
	}
	parsedValid, err := config.ParseTreeForValidation(validVPP)
	if err != nil {
		t.Fatalf("ParseTreeForValidation(vpp/vpp): %v", err)
	}
	if errs := config.VerifyPluginConfig(parsedValid); len(errs) != 0 {
		t.Fatalf("VerifyPluginConfig(vpp/vpp) = %v, want none", errs)
	}

	const crossPlaneMismatch = `
interface {
    backend kernel;
}
vpn {
    ipsec {
        backend vpp;
        interface wan0;
        unmatched bypass;
    }
}
`
	if _, err := config.ReadConfig(crossPlaneMismatch, selectorTestConfPath, nil); err == nil {
		t.Fatal("ReadConfig(kernel iface + vpp ipsec) succeeded, want mismatch refusal")
	} else if !strings.Contains(err.Error(), selectorWantFixKernel) {
		t.Errorf("ReadConfig(kernel iface + vpp ipsec) = %q, want %q", err.Error(), selectorWantFixKernel)
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-4 -- offline validateIPsecSections
// enforces VPP's registered static BackendCapabilities: refuses missing
// `vpn ipsec interface`, `unmatched discard` (explicit and default), non-zero
// `life-bytes`/`life-packets`, `icmp-error-check true` (explicit and default),
// and `df-bit set`, while accepting a valid VPP configuration and preserving
// kernel offline `dscp-map 63` validation (test/parse/ipsec-dscp-map.ci).
// PREVENTS: VPP-unsupported options slipping past `ze config validate` or
// breaking kernel offline validation.
func TestValidateIPsecSectionsEnforcesVPPBackendCapabilities(t *testing.T) {
	origOverride := ikeDataplaneFn
	ikeDataplaneFn = func() string { return "" }
	_ = dataplane.CloseBackend() //nolint:errcheck // ensure offline validate path
	t.Cleanup(func() {
		ikeDataplaneFn = origOverride
		_ = dataplane.CloseBackend() //nolint:errcheck // best-effort cleanup
	})

	sectionOf := func(body string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: configRootVPN, Data: `{"vpn":{"ipsec":` + body + `}}`}}
	}

	const groupsJSON = `"ike-group":{"IKE-VPP":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},` +
		`"esp-group":{"ESP-VPP":{"proposal":{"1":{"encryption":"aes256gcm"}}}}`
	const peerAuthJSON = `"ike-group":"IKE-VPP","esp-group":"ESP-VPP","local-address":"auto","remote-address":"203.0.113.2",` +
		`"authentication":{"mode":"pre-shared-secret","pre-shared-secret":"example-key"}`

	// 1. Missing `vpn ipsec interface` refused.
	err := validateIPsecSections(sectionOf(`{"backend":"vpp","unmatched":"bypass"}`))
	if err == nil {
		t.Fatal("backend vpp without interface accepted, want refusal")
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); !ok || opErr.Fix() != "set vpn ipsec interface <name>" {
		t.Errorf("missing interface error = %v, want *opererr.Error with fix `set vpn ipsec interface <name>`", err)
	}

	// 2. Explicit and default `unmatched discard` refused.
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "explicit unmatched discard", body: `{"backend":"vpp","interface":"wan0","unmatched":"discard"}`},
		{name: "default unmatched discard", body: `{"backend":"vpp","interface":"wan0"}`},
	} {
		err := validateIPsecSections(sectionOf(tc.body))
		if err == nil {
			t.Errorf("%s: accepted, want refusal", tc.name)
			continue
		}
		if !errors.Is(err, dataplane.ErrNoNodeWideSPD) {
			t.Errorf("%s: error %v does not wrap ErrNoNodeWideSPD", tc.name, err)
		}
		if opErr, ok := errors.AsType[*opererr.Error](err); !ok || opErr.Fix() != "set vpn ipsec unmatched bypass" {
			t.Errorf("%s: error = %v, want fix `set vpn ipsec unmatched bypass`", tc.name, err)
		}
	}

	// 3. Non-zero life-bytes and life-packets refused.
	err = validateIPsecSections(sectionOf(`{"backend":"vpp","interface":"wan0","unmatched":"bypass",` +
		`"esp-group":{"ESP-VPP":{"life-bytes":"65536","proposal":{"1":{"encryption":"aes256gcm"}}}}}`))
	if err == nil {
		t.Fatal("backend vpp with life-bytes accepted, want refusal")
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); !ok || !strings.Contains(opErr.Fix(), "life-bytes") {
		t.Errorf("life-bytes error = %v, want *opererr.Error naming life-bytes fix", err)
	}

	err = validateIPsecSections(sectionOf(`{"backend":"vpp","interface":"wan0","unmatched":"bypass",` +
		`"esp-group":{"ESP-VPP":{"life-packets":"100","proposal":{"1":{"encryption":"aes256gcm"}}}}}`))
	if err == nil {
		t.Fatal("backend vpp with life-packets accepted, want refusal")
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); !ok || !strings.Contains(opErr.Fix(), "life-packets") {
		t.Errorf("life-packets error = %v, want *opererr.Error naming life-packets fix", err)
	}

	// 4. `icmp-error-check true` (both default and explicit) refused.
	err = validateIPsecSections(sectionOf(`{"backend":"vpp","interface":"wan0","unmatched":"bypass",` +
		groupsJSON + `,"site-to-site":{"peer":{"branch-1":{` + peerAuthJSON + `}}}}`))
	if err == nil {
		t.Fatal("backend vpp with default icmp-error-check true accepted, want refusal")
	}
	if !errors.Is(err, dataplane.ErrSAOptionRefused) {
		t.Errorf("icmp-error-check error = %v, want ErrSAOptionRefused", err)
	}

	// 5. `df-bit set` refused.
	err = validateIPsecSections(sectionOf(`{"backend":"vpp","interface":"wan0","unmatched":"bypass",` +
		groupsJSON + `,"site-to-site":{"peer":{"branch-1":{` + peerAuthJSON + `,"icmp-error-check":"false","df-bit":"set"}}}}`))
	if err == nil {
		t.Fatal("backend vpp with df-bit set accepted, want refusal")
	}
	if !errors.Is(err, dataplane.ErrSAOptionRefused) {
		t.Errorf("df-bit set error = %v, want ErrSAOptionRefused", err)
	}

	// 6. Valid VPP IPsec config accepted.
	if err := validateIPsecSections(sectionOf(`{"backend":"vpp","interface":"wan0","unmatched":"bypass",` +
		groupsJSON + `,"site-to-site":{"peer":{"branch-1":{` + peerAuthJSON + `,"icmp-error-check":"false","df-bit":"copy"}}}}`)); err != nil {
		t.Errorf("valid VPP IPsec config refused: %v", err)
	}

	// 7. Control: default kernel offline validation still accepts dscp-map 63,
	// omitted interface, unmatched discard, life-bytes, and icmp-error-check true
	// (preserving test/parse/ipsec-dscp-map.ci).
	if err := validateIPsecSections(sectionOf(`{"unmatched":"discard",` +
		`"ike-group":{"IKE-K":{"proposal":{"1":{"encryption":"aes256gcm","hash":"sha256","dh-group":"14"}}}},` +
		`"esp-group":{"ESP-K":{"life-bytes":"65536","proposal":{"1":{"encryption":"aes256gcm"}}}},` +
		`"site-to-site":{"peer":{"branch-k":{"ike-group":"IKE-K","esp-group":"ESP-K","local-address":"auto","remote-address":"203.0.113.2","dscp-map":"63","authentication":{"mode":"pre-shared-secret","pre-shared-secret":"example-key"}}}}}`)); err != nil {
		t.Errorf("kernel offline control config refused: %v", err)
	}
}
