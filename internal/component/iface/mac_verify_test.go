// Design: docs/architecture/iface/management.md -- live commit-verify MAC change capability seam tests
// Related: mac_verify.go -- verifyMACChanges and macConfigPath
// Related: adopted.go -- readHeld and readHeldFrom
// Related: config_apply.go -- applyConfig rollback on SetMACAddress refusal

package iface

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

type macVerifyCall struct {
	ifaceName  string
	mac        string
	configPath string
}

// macVerifyBackend wraps fakeBackend with optional MACChangeVerifier support
// and an optional apply-time SetMACAddress refusal hook.
type macVerifyBackend struct {
	*fakeBackend
	calls    []macVerifyCall
	verifyFn func(ifaceName, mac, configPath string) error
}

var _ MACChangeVerifier = (*macVerifyBackend)(nil)

func (b *macVerifyBackend) VerifyMACChange(ifaceName, mac, configPath string) error {
	b.calls = append(b.calls, macVerifyCall{
		ifaceName:  ifaceName,
		mac:        mac,
		configPath: configPath,
	})
	if b.verifyFn != nil {
		return b.verifyFn(ifaceName, mac, configPath)
	}
	return nil
}

// macRefusalApplyBackend wraps fakeBackend so successful SetMACAddress calls
// update live fakeIface.mac (enabling rollback verification) and targeted
// devices return a configured error.
type macRefusalApplyBackend struct {
	*fakeBackend
	refuseDevice string
	refuseErr    error
	macCalls     []string
}

func (b *macRefusalApplyBackend) SetMACAddress(name, mac string) error {
	b.macCalls = append(b.macCalls, name+"="+mac)
	if name == b.refuseDevice && b.refuseErr != nil {
		return b.refuseErr
	}
	if err := b.fakeBackend.SetMACAddress(name, mac); err != nil {
		return err
	}
	f := b.ifaces[name]
	f.mac = mac
	b.ifaces[name] = f
	return nil
}

// TestReadHeldRefusesUnsupportedVPPMACChange proves live commit verify walks
// registeredKinds, invokes MACChangeVerifier with the resolved live device and
// exact CLI configPath, refuses unsupported changes before any apply mutation,
// skips unchanged/absent/disabled/bond-member entries, and is a no-op on
// backends that do not implement MACChangeVerifier.
//
// VALIDATES: AC-1, AC-4, and AC-5.
// PREVENTS: unsupported MAC changes passing live commit verify, hardcoded kind
// lists missing L2 tunnels, wrong configPath on os-name/mac-match bindings, and
// regressions on kernel/stub backends.
func TestReadHeldRefusesUnsupportedVPPMACChange(t *testing.T) {
	const (
		reqMAC  = "02:aa:bb:cc:dd:ee"
		curMAC  = "02:00:00:00:00:11"
		zeroMAC = "00:00:00:00:00:00"
	)

	makeRefusal := func(ifaceName, mac, configPath string) error {
		return opererr.New(
			"interface "+ifaceName+" (VPP IPIP tunnel device) cannot set MAC address "+mac+": interface has no L2 hardware address",
			"VPP refuses MAC address changes on this interface type, so the commit is rejected before any interface is modified",
			"delete "+configPath+" mac address",
		)
	}

	t.Run("refuses ethernet direct, os-name, and mac match bindings with logical configPath", func(t *testing.T) {
		cases := []struct {
			name           string
			live           fakeIface
			candidateJSON  string
			wantDevice     string
			wantConfigPath string
		}{
			{
				name:           "direct name",
				live:           fakeIface{name: "ipip0", linkType: zeTypeEthernet, index: 2, mac: zeroMAC, state: LinkStateUp},
				candidateJSON:  `{"interface":{"backend":"test","ethernet":{"ipip0":{"mac":{"address":"` + reqMAC + `"}}}}}`,
				wantDevice:     "ipip0",
				wantConfigPath: "interface ethernet ipip0",
			},
			{
				name:           "os-name binding",
				live:           fakeIface{name: "ipip0", linkType: zeTypeEthernet, index: 2, mac: zeroMAC, state: LinkStateUp},
				candidateJSON:  `{"interface":{"backend":"test","ethernet":{"wan0":{"os-name":"ipip0","mac":{"address":"` + reqMAC + `"}}}}}`,
				wantDevice:     "ipip0",
				wantConfigPath: "interface ethernet wan0",
			},
			{
				name:           "mac match binding",
				live:           fakeIface{name: "xe0", linkType: zeTypeEthernet, index: 2, mac: curMAC, permMAC: curMAC, state: LinkStateUp},
				candidateJSON:  `{"interface":{"backend":"test","ethernet":{"uplink0":{"mac":{"match":"` + curMAC + `","address":"` + reqMAC + `"}}}}}`,
				wantDevice:     "xe0",
				wantConfigPath: "interface ethernet uplink0",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fb := &fakeBackend{ifaces: map[string]fakeIface{tc.live.name: tc.live}}
				b := &macVerifyBackend{
					fakeBackend: fb,
					verifyFn:    makeRefusal,
				}
				useAsRunning(t, b, nil)
				running := parsedConfig(t, noInterfaces, networkNone)
				candidate := parsedConfig(t, tc.candidateJSON, networkNone)

				err := candidate.readHeld(running)
				require.Error(t, err)

				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "error type = %T, want *opererr.Error", err)
				assert.Equal(t, "delete "+tc.wantConfigPath+" mac address", opErr.Fix())
				assert.Contains(t, opErr.Problem(), tc.wantDevice)
				assert.Contains(t, opErr.Problem(), reqMAC)
				require.Len(t, b.calls, 1)
				assert.Equal(t, macVerifyCall{
					ifaceName:  tc.wantDevice,
					mac:        reqMAC,
					configPath: tc.wantConfigPath,
				}, b.calls[0])
				assert.Empty(t, fb.macSet, "verify refusal MUST NOT issue SetMACAddress")
			})
		}
	})

	t.Run("refuses L2 tunnel gretap via registeredKinds with encapsulation configPath", func(t *testing.T) {
		const candidateJSON = `{"interface":{"backend":"test","tunnel":{"gt0":{"encapsulation":{"gretap":{` +
			`"local":{"ip":"10.0.0.1"},"remote":{"ip":"10.0.0.2"},"mac":{"address":"` + reqMAC + `"}}}}}}}`
		fb := &fakeBackend{ifaces: map[string]fakeIface{
			"gt0": {name: "gt0", linkType: kernelLinkGRETap, index: 5, mac: zeroMAC, state: LinkStateUp},
		}}
		b := &macVerifyBackend{
			fakeBackend: fb,
			verifyFn:    makeRefusal,
		}
		useAsRunning(t, b, nil)
		running := parsedConfig(t, noInterfaces, networkNone)
		candidate := parsedConfig(t, candidateJSON, networkNone)

		err := candidate.readHeld(running)
		require.Error(t, err)

		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "error type = %T, want *opererr.Error", err)
		const wantPath = "interface tunnel gt0 encapsulation gretap"
		assert.Equal(t, "delete "+wantPath+" mac address", opErr.Fix())
		require.Len(t, b.calls, 1)
		assert.Equal(t, macVerifyCall{
			ifaceName:  "gt0",
			mac:        reqMAC,
			configPath: wantPath,
		}, b.calls[0])
		assert.Empty(t, fb.macSet, "verify refusal MUST NOT issue SetMACAddress")
	})

	t.Run("skips unchanged MAC, absent device, disabled entry, and bond member", func(t *testing.T) {
		fb := &fakeBackend{ifaces: map[string]fakeIface{
			"eth0":  {name: "eth0", linkType: zeTypeEthernet, index: 2, mac: strings.ToUpper(curMAC), state: LinkStateUp},
			"eth1":  {name: "eth1", linkType: zeTypeEthernet, index: 3, mac: curMAC, state: LinkStateUp},
			"eth2":  {name: "eth2", linkType: zeTypeEthernet, index: 4, mac: curMAC, state: LinkStateUp},
			"bond0": {name: "bond0", linkType: TypeBond, index: 5, mac: curMAC, state: LinkStateUp},
		}}
		b := &macVerifyBackend{
			fakeBackend: fb,
			verifyFn:    makeRefusal,
		}
		useAsRunning(t, b, nil)
		running := parsedConfig(t, noInterfaces, networkNone)
		const candidateJSON = `{"interface":{"backend":"test",` +
			`"ethernet":{` +
			`"eth0":{"mac":{"address":"` + curMAC + `"}},` +
			`"eth1":{"disable":[null],"mac":{"address":"` + reqMAC + `"}},` +
			`"eth2":{},` +
			`"missing0":{"mac":{"address":"` + reqMAC + `"}}` +
			`},` +
			`"dummy":{"newdum0":{"mac":{"address":"` + reqMAC + `"}}},` +
			`"bond":{"bond0":{"member":["eth2"]}}}}`
		candidate := parsedConfig(t, candidateJSON, networkNone)
		// Set MACAddress on the bond member entry directly to prove
		// verifyMACChanges enforces the bondMembers guard independently of
		// static bond validation.
		for i := range candidate.Ethernet {
			if candidate.Ethernet[i].Name == "eth2" {
				candidate.Ethernet[i].MACAddress = reqMAC
			}
		}

		err := candidate.readHeld(running)
		require.NoError(t, err)
		assert.Empty(t, b.calls, "unchanged, disabled, absent, and bond-member entries MUST be skipped")
	})

	t.Run("no-op on backend without MACChangeVerifier", func(t *testing.T) {
		fb := &fakeBackend{ifaces: map[string]fakeIface{
			"ipip0": {name: "ipip0", linkType: zeTypeEthernet, index: 2, mac: zeroMAC, state: LinkStateUp},
		}}
		useAsRunning(t, fb, nil)
		running := parsedConfig(t, noInterfaces, networkNone)
		candidate := parsedConfig(t,
			`{"interface":{"backend":"test","ethernet":{"ipip0":{"mac":{"address":"`+reqMAC+`"}}}}}`,
			networkNone)

		require.NoError(t, candidate.readHeld(running))
	})
}

// TestApplyConfigMACRefusalRollsBackWithOperErr proves an apply-time
// SetMACAddress refusal carrying a structured *opererr.Error (such as a DPDK
// PMD UNIMPLEMENTED refusal) preserves its *opererr.Error fields through
// applyConfig, rolls back earlier journal mutations, and allows a corrected
// commit to succeed immediately.
//
// VALIDATES: AC-3, AC-4, and R-3.
// PREVENTS: losing *opererr.Error structure in applyConfigPass's record wrap,
// leaving partial interface mutations behind on MAC failure, or blocking a
// subsequent corrected commit.
func TestApplyConfigMACRefusalRollsBackWithOperErr(t *testing.T) {
	const (
		origMAC   = "02:00:00:00:00:01"
		reqMAC    = "02:aa:bb:cc:dd:ee"
		wantFix   = "ze show interface | limit name xe0 | extensive"
		refusalOp = "interface xe0 (VPP dpdk) cannot set MAC address " + reqMAC +
			": VPP interface or driver does not support changing MAC address (UNIMPLEMENTED)"
	)

	refusalErr := opererr.New(
		refusalOp,
		"VPP refused the MAC address change, so the interface keeps its previous address and the commit rolls back",
		wantFix,
	)

	fb := &fakeBackend{ifaces: map[string]fakeIface{
		"xe0": {name: "xe0", linkType: zeTypeEthernet, index: 2, mtu: 1500, mac: origMAC, state: LinkStateUp},
	}}
	b := &macRefusalApplyBackend{
		fakeBackend:  fb,
		refuseDevice: "xe0",
		refuseErr:    refusalErr,
	}

	running := parsedConfig(t, noInterfaces, networkNone)
	failingCandidate := parsedConfig(t,
		`{"interface":{"backend":"test","dummy":{"dum0":{}},"ethernet":{"xe0":{"mtu":"9000","mac":{"address":"`+reqMAC+`"}}}}}`,
		networkNone)

	errs := applyConfig(failingCandidate, running, b)
	require.NotEmpty(t, errs, "applyConfig MUST fail when SetMACAddress returns refusal")

	opErr, ok := errors.AsType[*opererr.Error](errs[0])
	require.True(t, ok, "errs[0] (%T: %v) MUST unwrap to *opererr.Error", errs[0], errs[0])
	for _, want := range []string{"xe0", "(VPP dpdk)", reqMAC, "UNIMPLEMENTED"} {
		assert.Contains(t, opErr.Problem(), want)
	}
	assert.Equal(t, wantFix, opErr.Fix())
	assert.True(t, strings.HasSuffix(errs[0].Error(), "\nfix: "+wantFix),
		"rendered apply error %q MUST preserve fix line at the end", errs[0].Error())

	// Earlier journal steps (dummy creation and MTU change) MUST have rolled
	// back, leaving prior state untouched.
	assert.NotContains(t, fb.ifaces, "dum0", "newly created dummy MUST roll back")
	assert.Equal(t, 1500, fb.ifaces["xe0"].mtu, "MTU change MUST roll back to 1500")
	assert.Equal(t, origMAC, fb.ifaces["xe0"].mac, "MAC address MUST remain original")

	// A corrected commit without the unsupported MAC override MUST succeed
	// immediately on the same backend.
	correctedCandidate := parsedConfig(t,
		`{"interface":{"backend":"test","dummy":{"dum0":{}},"ethernet":{"xe0":{"mtu":"9000"}}}}`,
		networkNone)
	require.Empty(t, applyConfig(correctedCandidate, running, b))
	assert.Contains(t, fb.ifaces, "dum0")
	assert.Equal(t, 9000, fb.ifaces["xe0"].mtu)
	assert.Equal(t, origMAC, fb.ifaces["xe0"].mac)
}
