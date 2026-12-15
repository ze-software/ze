// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE engine policy-group wiring, doctor, and scoped startup
// Related: register.go -- ConfigReads, RegisterScopedTreeValidator, and ikeConfigStaging rollback
// Related: config.go -- policyLookupFromSections, parseVPNSections, parseIPsecSections, validateIPsecConfigTree
// Related: doctor_certurl.go -- checkIPsecCertURL
// Related: certurl.go -- certURLDialControl and fetchHashAndURL

package engine

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const testPeerPSKBlock = `
	ike-group ike1 {
		proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; }
	}
	esp-group esp1 {
		proposal 1 { encryption aes256gcm; }
	}`

// ensureTestKernelBackend registers a stub "kernel" interface backend once when
// running engine unit tests without the iface plugin package linked in, so
// config.ReadConfig and config.ReadConfigForStart accept the default interface
// backend ("kernel").
func ensureTestKernelBackend(t *testing.T) {
	t.Helper()
	if slices.Contains(iface.RegisteredBackends(), "kernel") {
		return
	}
	if err := iface.RegisterBackend("kernel", func() (iface.Backend, error) {
		return nil, errors.New("test stub kernel backend")
	}); err != nil && !slices.Contains(iface.RegisteredBackends(), "kernel") {
		t.Fatalf("register stub kernel backend: %v", err)
	}
}

// TestCertURLAllowGroupDoctorAndFetcher verifies AC-7 across config parsing, the
// hash-and-url fetcher, and the ipsec-cert-url doctor check.
//
// VALIDATES:
//  1. With certificate-url-allow [ @cert-hosts ] where @cert-hosts holds 10.9.0.0/24,
//     both certURLDialControl and checkIPsecCertURL permit 10.9.0.4 and refuse 10.8.0.4.
//  2. With certificate-url-allow [ none ], both certURLDialControl, fetchHashAndURL,
//     and checkIPsecCertURL refuse 10.9.0.4 and 10.8.0.4.
//  3. End-to-end fetchHashAndURL against an httptest server succeeds when loopback is
//     permitted through a policy address-group and fails with errCertURLBlocked under none.
//
// PREVENTS: doctor and fetcher disagreeing on group-expanded certificate-url-allow
// entries, or a none sentinel inadvertently widening the SSRF deny list.
func TestCertURLAllowGroupDoctorAndFetcher(t *testing.T) {
	ensureTestKernelBackend(t)
	path := filepath.Join(t.TempDir(), "certurl.conf")

	const groupConfig = `policy {
	address-group cert-hosts { cidr [ 10.9.0.0/24 ]; }
	address-group loopback-certs { cidr [ 127.0.0.0/8 ::1/128 ]; }
}
vpn {
	ipsec {` + testPeerPSKBlock + `
		site-to-site {
			peer allow-ok {
				ike-group ike1;
				esp-group esp1;
				local-address 198.51.100.1;
				remote-address 198.51.100.2;
				authentication {
					mode x509;
					hash-and-url true;
					certificate-url "http://10.9.0.4/cert.der";
					certificate-url-allow [ @cert-hosts ];
				}
			}
			peer allow-blocked {
				ike-group ike1;
				esp-group esp1;
				local-address 198.51.100.1;
				remote-address 198.51.100.3;
				authentication {
					mode x509;
					hash-and-url true;
					certificate-url "http://10.8.0.4/cert.der";
					certificate-url-allow [ @cert-hosts ];
				}
			}
			peer allow-loopback {
				ike-group ike1;
				esp-group esp1;
				local-address 198.51.100.1;
				remote-address 198.51.100.4;
				authentication {
					mode x509;
					hash-and-url true;
					certificate-url "http://127.0.0.1/cert.der";
					certificate-url-allow [ @loopback-certs ];
				}
			}
		}
	}
}`

	res, err := config.ReadConfig(groupConfig, path, nil)
	if err != nil {
		t.Fatalf("ReadConfig(groupConfig): %v", err)
	}
	cfg, err := ipsec.ParseIPsecConfig(res.Tree)
	if err != nil {
		t.Fatalf("ParseIPsecConfig(groupConfig): %v", err)
	}

	// Doctor permits 10.9.0.4 (allow-ok) and 127.0.0.1 (allow-loopback), refuses 10.8.0.4.
	diags := checkIPsecCertURL(registry.DoctorCheckContext{Tree: res.Tree})
	if len(diags) != 1 {
		t.Fatalf("checkIPsecCertURL(groupConfig) = %d findings, want 1 (only allow-blocked): %+v", len(diags), diags)
	}
	if diags[0].Code != codeDoctorIPsecCertURLDenied || !strings.Contains(diags[0].Message, "10.8.0.4") {
		t.Errorf("unexpected doctor finding: %+v", diags[0])
	}

	// Fetcher dial control permits 10.9.0.4 and refuses 10.8.0.4 with the exact same group expansion.
	allow := cfg.Peers["allow-ok"].Auth.CertificateURLAllow
	ctrl := certURLDialControl(allow)
	if err := ctrl("tcp4", "10.9.0.4:80", nil); err != nil {
		t.Errorf("certURLDialControl(@cert-hosts) refused permitted 10.9.0.4: %v", err)
	}
	if err := ctrl("tcp4", "10.8.0.4:80", nil); !errors.Is(err, errCertURLBlocked) {
		t.Errorf("certURLDialControl(@cert-hosts) on 10.8.0.4 = %v, want errCertURLBlocked", err)
	}
	curlReset()
	if _, err := fetchHashAndURL(context.Background(), curlPayload([]byte("der"), "http://10.8.0.4/cert.der"), allow); !errors.Is(err, errCertURLBlocked) {
		t.Errorf("fetchHashAndURL(10.8.0.4, @cert-hosts) = %v, want errCertURLBlocked", err)
	}

	// End-to-end loopback fetch permitted by @loopback-certs.
	curlReset()
	der := []byte("group-allowed-DER-bytes")
	srv := httptest.NewServer(curlServe(der))
	defer srv.Close()
	loopbackAllow := cfg.Peers["allow-loopback"].Auth.CertificateURLAllow
	got, err := fetchHashAndURL(context.Background(), curlPayload(der, srv.URL), loopbackAllow)
	if err != nil {
		t.Fatalf("fetchHashAndURL(@loopback-certs): %v", err)
	}
	if !bytes.Equal(got, der) {
		t.Fatalf("fetchHashAndURL returned %q, want %q", got, der)
	}

	// Changing certificate-url-allow to none permits neither 10.9.0.4 nor 10.8.0.4 nor loopback.
	const noneConfig = `vpn {
	ipsec {` + testPeerPSKBlock + `
		site-to-site {
			peer p-nine {
				ike-group ike1;
				esp-group esp1;
				local-address 198.51.100.1;
				remote-address 198.51.100.2;
				authentication {
					mode x509;
					hash-and-url true;
					certificate-url "http://10.9.0.4/cert.der";
					certificate-url-allow [ none ];
				}
			}
			peer p-eight {
				ike-group ike1;
				esp-group esp1;
				local-address 198.51.100.1;
				remote-address 198.51.100.3;
				authentication {
					mode x509;
					hash-and-url true;
					certificate-url "http://10.8.0.4/cert.der";
					certificate-url-allow [ none ];
				}
			}
		}
	}
}`

	noneRes, err := config.ReadConfig(noneConfig, path, nil)
	if err != nil {
		t.Fatalf("ReadConfig(noneConfig): %v", err)
	}
	noneCfg, err := ipsec.ParseIPsecConfig(noneRes.Tree)
	if err != nil {
		t.Fatalf("ParseIPsecConfig(noneConfig): %v", err)
	}
	noneDiags := checkIPsecCertURL(registry.DoctorCheckContext{Tree: noneRes.Tree})
	if len(noneDiags) != 2 {
		t.Fatalf("checkIPsecCertURL(noneConfig) = %d findings, want 2: %+v", len(noneDiags), noneDiags)
	}
	noneAllow := noneCfg.Peers["p-nine"].Auth.CertificateURLAllow
	noneCtrl := certURLDialControl(noneAllow)
	for _, host := range []string{"10.9.0.4:80", "10.8.0.4:80"} {
		if err := noneCtrl("tcp4", host, nil); !errors.Is(err, errCertURLBlocked) {
			t.Errorf("certURLDialControl(none) on %s = %v, want errCertURLBlocked", host, err)
		}
	}
	curlReset()
	if _, err := fetchHashAndURL(context.Background(), curlPayload(der, srv.URL), noneAllow); !errors.Is(err, errCertURLBlocked) {
		t.Errorf("fetchHashAndURL(loopback, none) = %v, want errCertURLBlocked", err)
	}
}

// TestIKEGroupSectionsBothOrdersAndScopedStart verifies plugin ConfigReads, section
// order independence, fail-closed missing policy handling, deleted vpn root clearing,
// scoped startup validator deferral preserving ExcludedBlock.LeftOut, no-op unrelated
// policy reloads, and group-edit rollback.
//
// VALIDATES:
//  1. The "ike" plugin declares ConfigRoots ["vpn"] and ConfigReads ["pki", "policy"].
//  2. [vpn, policy] and [policy, vpn] produce identical parsed configs and pass verify.
//  3. Missing policy section fails closed with ErrPolicyGroupResolve when @group is used.
//  4. Empty vpn section ("{}") parses to ipsec.EmptyConfig().
//  5. Scoped startup validation defers broken policy/address-group errors so
//     excludeInvalidServiceBlocks leaves out the definition first and populates
//     vpn/ipsec's ExcludedBlock.LeftOut; consumer-specific invariants still exclude
//     vpn/ipsec at start and refuse strict ReadConfig.
//  6. Unrelated policy edits perform zero SPD writes and do not restart existing peer
//     sessions; referenced group edits reconcile cleanly and staging.rollback() restores
//     the prior SPD and peer state.
//
// PREVENTS: section-order bugs, fail-open @group parsing when policy is omitted,
// broken ExcludedBlock.LeftOut diagnostics on startup, tunnel flapping on unrelated
// policy edits, or broken rollback after a group edit.
func TestIKEGroupSectionsBothOrdersAndScopedStart(t *testing.T) {
	t.Run("ConfigReads and section order", func(t *testing.T) {
		roots := registry.ConfigRootsOf("ike")
		if !slices.Equal(roots, []string{configRootVPN}) {
			t.Fatalf("ConfigRootsOf(ike) = %v, want [%s]", roots, configRootVPN)
		}
		reads := registry.ConfigReadsOf("ike")
		if !slices.Contains(reads, configRootPKI) || !slices.Contains(reads, policy.RootName) {
			t.Fatalf("ConfigReadsOf(ike) = %v, want both %q and %q", reads, configRootPKI, policy.RootName)
		}

		vpnSec := marshalTestSection(t, configRootVPN, map[string]any{
			"vpn": map[string]any{
				"ipsec": map[string]any{
					"policy": map[string]any{
						"drop-g": map[string]any{
							"action":    "discard",
							"direction": "out",
							"order":     100,
							"local":     map[string]any{"prefix": "@lan"},
							"remote":    map[string]any{"prefix": "10.2.0.0/24"},
						},
					},
					"site-to-site": map[string]any{
						"peer": map[string]any{
							"branch": map[string]any{
								"local-address":  "198.51.100.1",
								"remote-address": "198.51.100.2",
								"authentication": map[string]any{
									"mode":              "pre-shared-secret",
									"pre-shared-secret": "s3cret-test-key",
								},
								"traffic-selector": map[string]any{
									"1": map[string]any{
										"local":  map[string]any{"prefix": "@lan"},
										"remote": map[string]any{"prefix": "10.3.0.0/24"},
									},
								},
							},
						},
					},
				},
			},
		})
		policySec := marshalTestSection(t, policy.RootName, map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"lan": map[string]any{"cidr": []string{"10.1.0.0/24", "10.1.1.0/24"}},
				},
			},
		})

		for _, tc := range []struct {
			name     string
			sections []sdk.ConfigSection
		}{
			{"vpn then policy", []sdk.ConfigSection{vpnSec, policySec}},
			{"policy then vpn", []sdk.ConfigSection{policySec, vpnSec}},
		} {
			if err := validateIPsecSections(tc.sections); err != nil {
				t.Fatalf("%s: validateIPsecSections: %v", tc.name, err)
			}
			cfg, err := parseVPNSections(tc.sections)
			if err != nil {
				t.Fatalf("%s: parseVPNSections: %v", tc.name, err)
			}
			if got := len(cfg.Policies["drop-g"].EffectivePairs()); got != 2 {
				t.Fatalf("%s: SPD effective pairs = %d, want 2", tc.name, got)
			}
			if got := len(cfg.Peers["branch"].TrafficSelectors); got != 2 {
				t.Fatalf("%s: peer traffic selectors = %d, want 2", tc.name, got)
			}
		}

		// Missing policy section fails closed when @group is referenced.
		if _, err := parseVPNSections([]sdk.ConfigSection{vpnSec}); !errors.Is(err, ipsec.ErrPolicyGroupResolve) {
			t.Fatalf("missing policy section: err = %v, want ipsec.ErrPolicyGroupResolve", err)
		}

		// Deleted vpn root ("{}") yields an empty config cleanly.
		emptyCfg, err := parseIPsecSections([]sdk.ConfigSection{
			{Root: configRootVPN, Data: "{}"},
			policySec,
		})
		if err != nil {
			t.Fatalf("deleted vpn root returned error: %v", err)
		}
		if len(emptyCfg.Peers) != 0 || len(emptyCfg.Policies) != 0 {
			t.Fatalf("deleted vpn root left peers=%d policies=%d, want 0/0", len(emptyCfg.Peers), len(emptyCfg.Policies))
		}
	})

	t.Run("scoped startup defers shared reference errors and enforces IPsec invariants", func(t *testing.T) {
		ensureTestKernelBackend(t)
		path := filepath.Join(t.TempDir(), "scoped.conf")

		// 1. Broken policy/address-group definition: scoped validator defers so startup
		// excludes policy/address-group[bad] first and links vpn/ipsec's LeftOut to it.
		const badGroupCfg = `policy {
	address-group bad { cidr [ 10.0.0.1/24 ]; }
	address-group good { cidr [ 10.1.0.0/24 ]; }
}
vpn {
	ipsec {` + testPeerPSKBlock + `
		policy drop-bad {
			action discard;
			direction out;
			order 100;
			local { prefix @bad; }
			remote { prefix 10.2.0.0/24; }
		}
	}
}`
		if _, err := config.ReadConfig(badGroupCfg, path, nil); !errors.Is(err, config.ErrCustomValidation) {
			t.Fatalf("strict ReadConfig(badGroupCfg): err = %v, want ErrCustomValidation", err)
		}
		res, err := config.ReadConfigForStart(badGroupCfg, path, nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart(badGroupCfg): %v", err)
		}
		if len(res.ExcludedBlocks) != 2 {
			t.Fatalf("ReadConfigForStart(badGroupCfg) excluded %d blocks, want 2: %+v", len(res.ExcludedBlocks), res.ExcludedBlocks)
		}
		defBlock, svcBlock := res.ExcludedBlocks[0], res.ExcludedBlocks[1]
		if !defBlock.Definition || defBlock.Path != "policy/address-group[bad]" {
			t.Fatalf("first excluded block = %+v, want definition policy/address-group[bad]", defBlock)
		}
		if svcBlock.Definition || svcBlock.Path != "vpn/ipsec" {
			t.Fatalf("second excluded block = %+v, want service vpn/ipsec", svcBlock)
		}
		if svcBlock.LeftOut == nil || *svcBlock.LeftOut != defBlock {
			t.Fatalf("vpn/ipsec LeftOut = %+v, want %+v", svcBlock.LeftOut, defBlock)
		}
		if res.Tree.GetContainerPath("vpn/ipsec") != nil {
			t.Fatal("excluded vpn/ipsec block remained in start tree")
		}
		if !slices.Equal(res.Tree.GetContainer("policy").ListKeys("address-group"), []string{"good"}) {
			t.Fatalf("remaining address groups = %v, want [good]", res.Tree.GetContainer("policy").ListKeys("address-group"))
		}

		// 2. Consumer-specific IPsec invariant (transport mode with 2-host group):
		// refused by strict ReadConfig and excluded as vpn/ipsec (not a broken group) at start.
		const badTransportCfg = `policy {
	address-group two-hosts { cidr [ 10.1.0.1/32 10.1.0.2/32 ]; }
}
vpn {
	ipsec {` + testPeerPSKBlock + `
		site-to-site {
			peer tr-peer {
				ike-group ike1;
				esp-group esp1;
				mode transport;
				local-address 198.51.100.1;
				remote-address 198.51.100.2;
				authentication { mode pre-shared-secret; pre-shared-secret "s3cret-test-key"; }
				traffic-selector 1 {
					local { prefix @two-hosts; }
					remote { prefix 10.2.0.1/32; }
				}
			}
		}
	}
}`
		if _, err := config.ReadConfig(badTransportCfg, path, nil); !errors.Is(err, config.ErrCustomValidation) {
			t.Fatalf("strict ReadConfig(badTransportCfg): err = %v, want ErrCustomValidation", err)
		}
		trRes, err := config.ReadConfigForStart(badTransportCfg, path, nil)
		if err != nil {
			t.Fatalf("ReadConfigForStart(badTransportCfg): %v", err)
		}
		if len(trRes.ExcludedBlocks) != 1 || trRes.ExcludedBlocks[0].Path != "vpn/ipsec" || trRes.ExcludedBlocks[0].LeftOut != nil {
			t.Fatalf("ReadConfigForStart(badTransportCfg) excluded = %+v, want single vpn/ipsec with nil LeftOut", trRes.ExcludedBlocks)
		}
		if !slices.Equal(trRes.Tree.GetContainer("policy").ListKeys("address-group"), []string{"two-hosts"}) {
			t.Fatal("healthy policy address-group was wrongly excluded by IPsec consumer error")
		}
	})

	t.Run("unrelated policy edit is no-op and group edit rollback restores previous state", func(t *testing.T) {
		resetSPDLeft(t)
		dp := &refusingSPDDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)

		staging := &ikeConfigStaging{
			apply: func(cfg *ipsec.IPsecConfig) error {
				return state.applyConfig(cfg, applyReload)
			},
		}

		vpnSec := marshalTestSection(t, configRootVPN, map[string]any{
			"vpn": map[string]any{
				"ipsec": map[string]any{
					"ike-group": map[string]any{
						"ike1": map[string]any{
							"proposal": map[string]any{
								"1": map[string]any{"encryption": "aes256gcm", "hash": "sha256", "dh-group": 14},
							},
						},
					},
					"esp-group": map[string]any{
						"esp1": map[string]any{
							"proposal": map[string]any{
								"1": map[string]any{"encryption": "aes256gcm"},
							},
						},
					},
					"policy": map[string]any{
						"drop-lan": map[string]any{
							"action":    "discard",
							"direction": "out",
							"order":     100,
							"local":     map[string]any{"prefix": "@lan"},
							"remote":    map[string]any{"prefix": "10.2.0.0/24"},
						},
					},
					"site-to-site": map[string]any{
						"peer": map[string]any{
							"branch": map[string]any{
								"ike-group":       "ike1",
								"esp-group":       "esp1",
								"connection-type": "respond",
								"local-address":   "127.0.0.1",
								"remote-address":  "127.0.0.9",
								"authentication": map[string]any{
									"mode":              "pre-shared-secret",
									"pre-shared-secret": "s3cret-test-key",
								},
								"traffic-selector": map[string]any{
									"1": map[string]any{
										"local":  map[string]any{"prefix": "@lan"},
										"remote": map[string]any{"prefix": "10.3.0.0/24"},
									},
								},
							},
						},
					},
				},
			},
		})
		policyV1 := marshalTestSection(t, policy.RootName, map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"lan":   map[string]any{"cidr": []string{"10.1.0.0/24"}},
					"other": map[string]any{"cidr": []string{"10.50.0.0/24"}},
				},
			},
		})

		// Initial startup apply followed by OnAllPluginsReady peer start.
		startCfg, err := parseIPsecSections([]sdk.ConfigSection{vpnSec, policyV1})
		if err != nil {
			t.Fatalf("parse startup sections: %v", err)
		}
		if err := state.applyConfig(startCfg, applyStartup); err != nil {
			t.Fatalf("startup applyConfig: %v", err)
		}
		staging.recordApplied(startCfg)
		if state.startupCfg != nil {
			plan := state.startupCfg
			state.startupCfg = nil
			state.reconcile(plan)
		}

		initialPeer := state.peers["branch"]
		if initialPeer == nil {
			t.Fatal("startup did not start branch peer session")
		}
		v1SPD := startCfg.Policies["drop-lan"]
		wantEntryHeld(t, dp, v1SPD)
		opsBeforeUnrelated := len(dp.ops)

		// Unrelated policy edit (@other changes, @lan unchanged): zero operator SPD
		// writes (only the catch-all is re-asserted by assertUnmatched per apply.go)
		// and no peer restart.
		policyUnrelated := marshalTestSection(t, policy.RootName, map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"lan":   map[string]any{"cidr": []string{"10.1.0.0/24"}},
					"other": map[string]any{"cidr": []string{"10.51.0.0/24"}},
				},
			},
		})
		if err := verifyIPsecCommit(state, staging, []sdk.ConfigSection{vpnSec, policyUnrelated}); err != nil {
			t.Fatalf("verify unrelated policy edit: %v", err)
		}
		if err := staging.commit(); err != nil {
			t.Fatalf("commit unrelated policy edit: %v", err)
		}
		for _, op := range dp.ops[opsBeforeUnrelated:] {
			if op.policy.Priority != dataplane.PriorityUnmatched {
				t.Fatalf("unrelated policy edit rewrote unchanged operator SPD entry: %+v", op)
			}
		}
		if state.peers["branch"] != initialPeer {
			t.Fatal("unrelated policy edit restarted unchanged branch peer session")
		}

		// Referenced group edit (@lan moves to 10.9.0.0/24): SPD updates cleanly, then rollback restores V1.
		policyV2 := marshalTestSection(t, policy.RootName, map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"lan": map[string]any{"cidr": []string{"10.9.0.0/24"}},
				},
			},
		})
		if err := verifyIPsecCommit(state, staging, []sdk.ConfigSection{vpnSec, policyV2}); err != nil {
			t.Fatalf("verify referenced group edit: %v", err)
		}
		if err := staging.commit(); err != nil {
			t.Fatalf("commit referenced group edit: %v", err)
		}
		v2Cfg, err := parseVPNSections([]sdk.ConfigSection{vpnSec, policyV2})
		if err != nil {
			t.Fatalf("parse V2: %v", err)
		}
		v2SPD := v2Cfg.Policies["drop-lan"]
		wantEntryHeld(t, dp, v2SPD)
		v1Key := keyOf(spdPolicyParams(v1SPD)[0])
		if _, still := dp.live[v1Key]; still {
			t.Fatal("old V1 SPD projection remained after group edit to V2")
		}
		if state.peers["branch"].peerCfg.TrafficSelectors[0].LocalPrefix.String() != "10.9.0.0/24" {
			t.Fatalf("peer selector after V2 = %v, want 10.9.0.0/24", state.peers["branch"].peerCfg.TrafficSelectors[0].LocalPrefix)
		}

		// Rollback restores V1 SPD and V1 peer selector cleanly.
		if err := staging.rollback(); err != nil {
			t.Fatalf("staging.rollback(): %v", err)
		}
		wantEntryHeld(t, dp, v1SPD)
		v2Key := keyOf(spdPolicyParams(v2SPD)[0])
		if _, still := dp.live[v2Key]; still {
			t.Fatal("V2 SPD projection remained after rollback to V1")
		}
		if state.peers["branch"].peerCfg.TrafficSelectors[0].LocalPrefix.String() != "10.1.0.0/24" {
			t.Fatalf("peer selector after rollback = %v, want 10.1.0.0/24", state.peers["branch"].peerCfg.TrafficSelectors[0].LocalPrefix)
		}
		// Keep dataplane package referenced cleanly via SPActionDiscard check.
		if v1SPD.Action != dataplane.SPActionDiscard {
			t.Fatalf("v1SPD action = %d, want SPActionDiscard", v1SPD.Action)
		}
	})
}
