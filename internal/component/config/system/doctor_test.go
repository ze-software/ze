// Design: docs/features/ai-first.md -- the readiness checks this component owns
// Detail: doctor.go -- the four checks and their registration
//
// These cases arrived from internal/component/doctor with the checks they
// drive, case for case.

package system

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

func testPlatform(platformType host.PlatformType) *host.PlatformInfo {
	return &host.PlatformInfo{Type: platformType}
}

type dnsProbeCall struct {
	addr string
	src  network.SourceAddress
}

// withDNSProbe stands in the DNS probe for one test and records every server
// and source-address it was asked about.
func withDNSProbe(t *testing.T, responds bool) *[]dnsProbeCall {
	t.Helper()
	previous := dnsResolverResponds
	var asked []dnsProbeCall
	dnsResolverResponds = func(addr string, src network.SourceAddress) bool {
		asked = append(asked, dnsProbeCall{addr: addr, src: src})
		return responds
	}
	t.Cleanup(func() { dnsResolverResponds = previous })
	return &asked
}

// withUpdateCheckProbe stands in the HTTP HEAD probe for one test.
func withUpdateCheckProbe(t *testing.T, err error) {
	t.Helper()
	previous := updateCheckHTTPHead
	updateCheckHTTPHead = func(string, network.SourceAddress, time.Duration) error { return err }
	t.Cleanup(func() { updateCheckHTTPHead = previous })
}

func nameServerTree(servers ...string) *config.Tree {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	for _, addr := range servers {
		entry := config.NewTree()
		entry.Set("source-address", "auto")
		sys.AddListEntry("name-server", addr, entry)
	}
	return tree
}

func nameServerEntriesTree(entries ...NameServer) *config.Tree {
	tree := config.NewTree()
	sys := tree.GetOrCreateContainer("system")
	for _, ns := range entries {
		entry := config.NewTree()
		if ns.SourceAddress != "" {
			entry.Set("source-address", ns.SourceAddress)
		}
		sys.AddListEntry("name-server", ns.Address, entry)
	}
	return tree
}

func updateCheckTree(url string) *config.Tree {
	tree := config.NewTree()
	uc := tree.GetOrCreateContainer("system").GetOrCreateContainer("update-check")
	uc.Set("url", url)
	uc.Set("source-address", "auto")
	return tree
}

func resolvConfTree(path string) *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("system").GetOrCreateContainer("dns").Set("resolv-conf-path", path)
	return tree
}

func requireDiag(t *testing.T, diags []diagnostic.Diagnostic, code string, severity diagnostic.Severity) {
	t.Helper()
	for i := range diags {
		if diags[i].Code == code {
			assert.Equal(t, severity, diags[i].Severity, "severity for %s", code)
			return
		}
	}
	require.Failf(t, "missing diagnostic", "expected %s in %+v", code, diags)
}

func assertNoPlatformMismatch(t *testing.T, diags []diagnostic.Diagnostic) {
	t.Helper()
	for i := range diags {
		assert.NotEqual(t, codeConfigPlatformMismatch, diags[i].Code, "unexpected diagnostic: %+v", diags[i])
	}
}

// --- DNS resolver tests ---

func TestCheckDNSResolvers_NoSystemBlock(t *testing.T) {
	asked := withDNSProbe(t, false)
	assert.Empty(t, checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkDNSResolvers(diagnostic.DoctorCheckContext{}), "nil tree")
	assert.Empty(t, *asked)
}

func TestCheckDNSResolvers_NoNameServers(t *testing.T) {
	asked := withDNSProbe(t, false)
	tree := config.NewTree()
	tree.GetOrCreateContainer("system")
	assert.Empty(t, checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: tree}))
	assert.Empty(t, *asked)
}

func TestCheckDNSResolvers_UnreachableServer(t *testing.T) {
	asked := withDNSProbe(t, false)
	diags := checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: nameServerTree("192.0.2.254")})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDNSResolver, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Equal(t, []dnsProbeCall{{addr: "192.0.2.254", src: network.SourceAddressAuto()}}, *asked)
}

// TestCheckDNSResolvers_OneAnswerIsEnough pins the failover shape: the first
// server that answers ends the probe.
func TestCheckDNSResolvers_OneAnswerIsEnough(t *testing.T) {
	asked := withDNSProbe(t, true)
	assert.Empty(t, checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: nameServerTree("192.0.2.1", "192.0.2.2")}))
	assert.Equal(t, []dnsProbeCall{{addr: "192.0.2.1", src: network.SourceAddressAuto()}}, *asked)
}

// TestDoctorProbeSource proves AC-33 for system name-server: an entry with a
// missing or unusable source-address is never probed and reports
// doctor-service-not-started with the auto fix, while a sibling with a
// concrete source-address is probed from that exact source.
//
// VALIDATES: AC-33 (system name-server doctor probe source).
// PREVENTS: ze doctor probing from an OS-chosen address or reporting a missing
// source-address as unreachable.
func TestDoctorProbeSource(t *testing.T) {
	asked := withDNSProbe(t, true)
	tree := nameServerEntriesTree(
		NameServer{Address: "192.0.2.53"},
		NameServer{Address: "192.0.2.54", SourceAddress: "192.0.2.1"},
	)
	diags := checkDNSResolvers(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
	assert.Equal(t, "system/name-server/192.0.2.53/source-address", diags[0].Path)
	assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diags[0].Fix)

	wantSrc, err := network.ParseSourceAddress("192.0.2.1")
	require.NoError(t, err)
	assert.Equal(t, []dnsProbeCall{{addr: "192.0.2.54", src: wantSrc}}, *asked)

	// Unstated source directly at dnsServerResponds sends no probe.
	assert.False(t, dnsServerResponds("192.0.2.254", network.SourceAddress{}))
}

func TestDNSServerResponds_Unreachable(t *testing.T) {
	if testing.Short() {
		t.Skip("requires network timeout")
	}
	assert.False(t, dnsServerResponds("192.0.2.254", network.SourceAddressAuto()))
}

// --- update-check tests ---

func TestDoctorUpdateCheckURL_Unreachable(t *testing.T) {
	withUpdateCheckProbe(t, errors.New("connection refused"))

	diags := checkUpdateCheckURL(diagnostic.DoctorCheckContext{
		Tree:     updateCheckTree("https://update.example.invalid/version.json"),
		Platform: testPlatform(host.PlatformPlainLinux),
	})
	require.Len(t, diags, 1)
	assert.Equal(t, codeUpdateCheckUnreachable, diags[0].Code)
	assert.Equal(t, "https://update.example.invalid/version.json", diags[0].Path)
}

func TestDoctorUpdateCheckURL_NoConfig(t *testing.T) {
	withUpdateCheckProbe(t, errors.New("connection refused"))
	assert.Empty(t, checkUpdateCheckURL(diagnostic.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkUpdateCheckURL(diagnostic.DoctorCheckContext{}), "nil tree")
}

// TestDoctorUpdateCheckURL_GokrazySkipsTheProbe pins the platform split: on
// gokrazy the block is ignored, so its URL is not probed and the backend
// check reports the block instead.
func TestDoctorUpdateCheckURL_GokrazySkipsTheProbe(t *testing.T) {
	withUpdateCheckProbe(t, errors.New("connection refused"))
	assert.Empty(t, checkUpdateCheckURL(diagnostic.DoctorCheckContext{
		Tree:     updateCheckTree("https://update.example.invalid/version.json"),
		Platform: testPlatform(host.PlatformGokrazy),
	}))
}

// TestDoctorProbeSourceUpdateCheck proves AC-33 for system update-check: missing or
// unspecified source-address emits doctor-service-not-started without calling
// the probe, and a concrete loopback source IP reaches the server.
//
// VALIDATES: AC-33 -- checkUpdateCheckURL skips unusable sources with no probe
// and binds 127.0.0.2 on live HEAD probes.
// PREVENTS: doctor update-check probes falling back to OS-chosen addresses or
// misreporting missing sources as unreachable.
func TestDoctorProbeSourceUpdateCheck(t *testing.T) {
	t.Run("missing and unspecified skip probe", func(t *testing.T) {
		var calls atomic.Int32
		prev := updateCheckHTTPHead
		updateCheckHTTPHead = func(string, network.SourceAddress, time.Duration) error {
			calls.Add(1)
			return nil
		}
		t.Cleanup(func() { updateCheckHTTPHead = prev })

		for _, rawSrc := range []string{"", "0.0.0.0"} {
			tree := config.NewTree()
			uc := tree.GetOrCreateContainer("system").GetOrCreateContainer("update-check")
			uc.Set("url", "https://update.example.invalid/version.json")
			if rawSrc != "" {
				uc.Set("source-address", rawSrc)
			}
			diags := checkUpdateCheckURL(diagnostic.DoctorCheckContext{
				Tree:     tree,
				Platform: testPlatform(host.PlatformPlainLinux),
			})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Contains(t, diags[0].Fix, "set system update-check source-address auto")
		}
		assert.Zero(t, calls.Load())
	})

	t.Run("probe binds configured source", func(t *testing.T) {
		var seen atomic.Value
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen.Store(r.RemoteAddr)
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)

		tree := config.NewTree()
		uc := tree.GetOrCreateContainer("system").GetOrCreateContainer("update-check")
		uc.Set("url", srv.URL+"/version.json")
		uc.Set("source-address", "127.0.0.2")

		diags := checkUpdateCheckURL(diagnostic.DoctorCheckContext{
			Tree:     tree,
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		assert.Empty(t, diags)
		remote, _ := seen.Load().(string)
		assert.True(t, strings.HasPrefix(remote, "127.0.0.2:"), "got remote %q, want 127.0.0.2:*", remote)
		_, err := network.SourceAddressFromAddr(netip.MustParseAddr("127.0.0.2"))
		require.NoError(t, err)
	})
}

func TestDoctorGokrazyWarnsIgnoredConfig(t *testing.T) {
	// VALIDATES: AC-10 ze doctor on gokrazy with update-check config warns that Ze self-update config is ignored.
	// PREVENTS: operators believing update-check config controls gokrazy image updates.
	diags := checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
		Tree:     updateCheckTree("https://update.example.com/version.json"),
		Platform: testPlatform(host.PlatformGokrazy),
	})
	require.Len(t, diags, 1)
	assert.Equal(t, codeConfigPlatformMismatch, diags[0].Code)
	assert.Contains(t, diags[0].Message, "ignored on gokrazy")
}

func TestDoctorUpdateBackendConfig_SilentOffGokrazy(t *testing.T) {
	tree := updateCheckTree("https://update.example.com/version.json")
	assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{Tree: tree, Platform: testPlatform(host.PlatformSystemd)}))
	assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{Tree: tree}), "nil platform")
	assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{Tree: config.NewTree(), Platform: testPlatform(host.PlatformGokrazy)}), "no block")
}

// VALIDATES: AC-11 -- ze doctor reports doctor-update-no-trusted-key with the
// trusted-key fix when update-check url is configured and no trusted key exists.
// PREVENTS: operators deploying update-check without any trusted key and only
// discovering fail-closed refusal at update time.
func TestDoctorUpdateNoTrustedKey(t *testing.T) {
	prevRelease := releaseUpdateKeys
	releaseUpdateKeys = func() []updatesig.PublicKey { return nil }
	t.Cleanup(func() { releaseUpdateKeys = prevRelease })

	tree := updateCheckTree("https://update.example.com/version.json")
	diags := checkUpdateTrustedKeys(diagnostic.DoctorCheckContext{
		Tree:     tree,
		Platform: testPlatform(host.PlatformPlainLinux),
	})
	require.Len(t, diags, 1)
	assert.Equal(t, codeUpdateNoTrustedKey, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Fix, "set system update-check trusted-key")

	// Silent once a trusted-key is configured.
	pub, _, err := updatesig.GenerateKey()
	require.NoError(t, err)
	treeWithKey := updateCheckTree("https://update.example.com/version.json")
	treeWithKey.GetContainer("system").GetContainer("update-check").SetSlice("trusted-key", []string{pub.AuthorizedKey()})
	assert.Empty(t, checkUpdateTrustedKeys(diagnostic.DoctorCheckContext{
		Tree:     treeWithKey,
		Platform: testPlatform(host.PlatformPlainLinux),
	}))

	// Silent when compiled-in release keys are non-empty.
	releaseUpdateKeys = func() []updatesig.PublicKey { return []updatesig.PublicKey{pub} }
	assert.Empty(t, checkUpdateTrustedKeys(diagnostic.DoctorCheckContext{
		Tree:     tree,
		Platform: testPlatform(host.PlatformPlainLinux),
	}))

	// Silent on gokrazy and when no URL is configured.
	releaseUpdateKeys = func() []updatesig.PublicKey { return nil }
	assert.Empty(t, checkUpdateTrustedKeys(diagnostic.DoctorCheckContext{
		Tree:     tree,
		Platform: testPlatform(host.PlatformGokrazy),
	}))
	assert.Empty(t, checkUpdateTrustedKeys(diagnostic.DoctorCheckContext{
		Tree:     config.NewTree(),
		Platform: testPlatform(host.PlatformPlainLinux),
	}))
}

// VALIDATES: AC-23 -- ze doctor on gokrazy reports doctor-image-verification-inactive
// with the build/push fix when /update/features lacks ze-signed, and stays silent
// when ze-signed is advertised or off gokrazy.
// PREVENTS: appliances silently running pre-spec unsigned OTA images without warning.
func TestDoctorImageVerificationInactive(t *testing.T) {
	prevProbe := gokrazyFeaturesProbe
	t.Cleanup(func() { gokrazyFeaturesProbe = prevProbe })

	gokrazyFeaturesProbe = func(context.Context) ([]string, error) {
		return []string{"gpt", "partuuid", "updatehash"}, nil
	}
	diags := checkImageVerification(diagnostic.DoctorCheckContext{
		Platform: testPlatform(host.PlatformGokrazy),
	})
	require.Len(t, diags, 1)
	assert.Equal(t, codeImageVerificationInactive, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Fix, "ze appliance build")
	assert.Contains(t, diags[0].Fix, "ze appliance push")

	// Silent once ze-signed is advertised.
	gokrazyFeaturesProbe = func(context.Context) ([]string, error) {
		return []string{"gpt", "partuuid", "updatehash", GokrazyFeatureSigned}, nil
	}
	assert.Empty(t, checkImageVerification(diagnostic.DoctorCheckContext{
		Platform: testPlatform(host.PlatformGokrazy),
	}))

	// Silent when probe fails or off gokrazy.
	gokrazyFeaturesProbe = func(context.Context) ([]string, error) {
		return nil, errors.New("socket unavailable")
	}
	assert.Empty(t, checkImageVerification(diagnostic.DoctorCheckContext{
		Platform: testPlatform(host.PlatformGokrazy),
	}))
	gokrazyFeaturesProbe = func(context.Context) ([]string, error) {
		return []string{"gpt"}, nil
	}
	assert.Empty(t, checkImageVerification(diagnostic.DoctorCheckContext{
		Platform: testPlatform(host.PlatformSystemd),
	}))
}

// --- resolv.conf path tests ---

func TestCheckResolvConfMismatchSystemd(t *testing.T) {
	// VALIDATES: AC-10 /tmp/resolv.conf on systemd emits doctor-config-platform-mismatch.
	// PREVENTS: gokrazy DNS defaults being silently used on standard Linux.
	diags := checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: resolvConfTree("/tmp/resolv.conf"), Platform: testPlatform(host.PlatformSystemd)})

	requireDiag(t, diags, codeConfigPlatformMismatch, diagnostic.SeverityWarning)
	assert.Equal(t, "set system dns resolv-conf-path /etc/resolv.conf", diags[0].Fix)
}

func TestCheckResolvConfMismatchGokrazy(t *testing.T) {
	// VALIDATES: AC-11 /etc/resolv.conf on gokrazy emits doctor-config-platform-mismatch.
	// PREVENTS: writing DNS config into a read-only gokrazy rootfs path.
	diags := checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: resolvConfTree("/etc/resolv.conf"), Platform: testPlatform(host.PlatformGokrazy)})

	requireDiag(t, diags, codeConfigPlatformMismatch, diagnostic.SeverityWarning)
	assert.Equal(t, "delete system dns resolv-conf-path", diags[0].Fix)
}

func TestCheckResolvConfMatchGokrazy(t *testing.T) {
	// VALIDATES: plan/records/ruling-appliance-no-resolv-conf.md -- unset or empty
	// resolv-conf-path on gokrazy emits no mismatch, while /tmp/resolv.conf emits
	// doctor-config-platform-mismatch because the appliance operates without resolv.conf.
	// PREVENTS: appliance defaults warning or non-empty resolv-conf-path going unreported on gokrazy.
	assertNoPlatformMismatch(t, checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: config.NewTree(), Platform: testPlatform(host.PlatformGokrazy)}))
	assertNoPlatformMismatch(t, checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: resolvConfTree(""), Platform: testPlatform(host.PlatformGokrazy)}))

	diags := checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: resolvConfTree("/tmp/resolv.conf"), Platform: testPlatform(host.PlatformGokrazy)})
	requireDiag(t, diags, codeConfigPlatformMismatch, diagnostic.SeverityWarning)
	assert.Equal(t, "", diags[0].Expected)
	assert.Equal(t, "/tmp/resolv.conf", diags[0].Actual)
	assert.Equal(t, "delete system dns resolv-conf-path", diags[0].Fix)
}

func TestCheckResolvConfNilPlatform(t *testing.T) {
	// VALIDATES: AC-15 nil platform preserves current behavior without new coherence diagnostics.
	// PREVENTS: platform detection failures from crashing or inventing platform-specific warnings.
	diags := checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: resolvConfTree("/tmp/resolv.conf")})

	assertNoPlatformMismatch(t, diags)
	assert.Empty(t, checkResolvConfPath(diagnostic.DoctorCheckContext{Platform: testPlatform(host.PlatformSystemd)}), "nil tree")
}

// TestCheckResolvConfDefaultOnSystemd pins the case an operator meets most: no
// dns block at all on standard Linux, where the YANG default is empty (writing
// disabled), so no platform mismatch is reported.
func TestCheckResolvConfDefaultOnSystemd(t *testing.T) {
	diags := checkResolvConfPath(diagnostic.DoctorCheckContext{Tree: config.NewTree(), Platform: testPlatform(host.PlatformSystemd)})
	assertNoPlatformMismatch(t, diags)
}

// VALIDATES: spec-release-build AC-24 -- ze doctor reports the install method
// (deb, rpm, homebrew, or direct when absent) as an info finding, reports an
// unknown or unreadable install-method marker as an error under
// doctor-install-method-unknown, and skips the check on gokrazy.
// PREVENTS: broken or unrecognized install-method markers going undetected in
// ze doctor, or operators being unable to confirm how Ze was installed.
func TestDoctorReportsInstallMethod(t *testing.T) {
	known := []struct {
		name   string
		marker string
		want   string
	}{
		{name: "deb", marker: "deb\n", want: "deb"},
		{name: "rpm", marker: "rpm\n", want: "rpm"},
		{name: "homebrew", marker: "homebrew\n", want: "homebrew"},
		{name: "direct", marker: "", want: "direct"},
	}

	for _, tc := range known {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(t.TempDir(), "usr")
			binPath := stageVersionedBinary(t, prefix, "26.48.61")
			if tc.marker != "" {
				writeInstallMethodMarker(t, prefix, tc.marker)
			}
			withRunningBinary(t, binPath)

			diags := checkInstallMethod(diagnostic.DoctorCheckContext{
				Platform: testPlatform(host.PlatformSystemd),
			})
			require.Len(t, diags, 1)
			assert.Equal(t, codeInstallMethod, diags[0].Code)
			assert.Equal(t, diagnostic.SeverityInfo, diags[0].Severity)
			assert.Contains(t, diags[0].Message, tc.want)
			assert.NotEmpty(t, diags[0].Fix)
		})
	}

	t.Run("unknown-value", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		markerPath := writeInstallMethodMarker(t, prefix, "flatpak\n")
		withRunningBinary(t, binPath)

		diags := checkInstallMethod(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeInstallMethodUnknown, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Equal(t, markerPath, diags[0].Path)
		assert.Contains(t, diags[0].Message, markerPath)
		assert.Contains(t, diags[0].Message, "flatpak")
		assert.NotEmpty(t, diags[0].Fix)
	})

	t.Run("unreadable-marker", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		markerPath := installlayout.InstallMethodPath(prefix)
		require.NoError(t, os.MkdirAll(markerPath, 0o755))
		withRunningBinary(t, binPath)

		diags := checkInstallMethod(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeInstallMethodUnknown, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Equal(t, markerPath, diags[0].Path)
		assert.Contains(t, diags[0].Message, markerPath)
		assert.NotEmpty(t, diags[0].Fix)
	})

	t.Run("gokrazy-skipped", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		writeInstallMethodMarker(t, prefix, "bogus\n")
		withRunningBinary(t, binPath)

		assert.Empty(t, checkInstallMethod(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformGokrazy),
		}))
	})
}

// VALIDATES: spec-release-build AC-51 -- ze doctor on a /usr/local versioned
// install whose Ze home is not writable by the service emits
// doctor-ze-home-not-writable naming the directory, its owner, that automatic
// updates cannot install there, and the fix command; stays silent when writable
// and skips gokrazy and package-managed installs.
// PREVENTS: automatic updates failing only at maintenance-window apply time
// because /usr/local/lib/ze is still owned by root, or false warnings on
// gokrazy and package-managed hosts.
func TestDoctorReportsUnwritableHome(t *testing.T) {
	t.Run("unwritable-with-ze-user", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		zeHome := installlayout.ZeHome(prefix)
		withRunningBinary(t, binPath)

		prevProbe := probeZeHomeWritable
		probeZeHomeWritable = func(gotHome string) (bool, string, bool, error) {
			assert.Equal(t, zeHome, gotHome)
			return false, "root", true, nil
		}
		t.Cleanup(func() { probeZeHomeWritable = prevProbe })

		diags := checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeZeHomeNotWritable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, zeHome, diags[0].Path)
		assert.Contains(t, diags[0].Message, zeHome)
		assert.Contains(t, diags[0].Message, "root")
		assert.Contains(t, diags[0].Message, "automatic updates cannot install")
		assert.Equal(t, "sudo chown -R ze:ze "+zeHome, diags[0].Fix)
	})

	t.Run("unwritable-before-systemd-install", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		zeHome := installlayout.ZeHome(prefix)
		withRunningBinary(t, binPath)

		prevProbe := probeZeHomeWritable
		probeZeHomeWritable = func(string) (bool, string, bool, error) {
			return false, "root", false, errors.New("permission denied")
		}
		t.Cleanup(func() { probeZeHomeWritable = prevProbe })

		diags := checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeZeHomeNotWritable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, zeHome, diags[0].Path)
		assert.Contains(t, diags[0].Message, zeHome)
		assert.Contains(t, diags[0].Message, "root")
		assert.Equal(t, fixInstallSystemd, diags[0].Fix)
	})

	t.Run("writable-is-silent", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		withRunningBinary(t, binPath)

		prevProbe := probeZeHomeWritable
		probeZeHomeWritable = func(string) (bool, string, bool, error) {
			return true, "ze", true, nil
		}
		t.Cleanup(func() { probeZeHomeWritable = prevProbe })

		assert.Empty(t, checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		}))
	})

	t.Run("real-readonly-home-detected", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		zeHome := installlayout.ZeHome(prefix)
		require.NoError(t, os.Chmod(zeHome, 0o555))
		t.Cleanup(func() { _ = os.Chmod(zeHome, 0o755) })
		withRunningBinary(t, binPath)

		diags := checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeZeHomeNotWritable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, zeHome)
		assert.NotEmpty(t, diags[0].Fix)
	})

	t.Run("skipped-on-gokrazy-and-package-managed", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.48.61")
		writeInstallMethodMarker(t, prefix, "deb\n")
		withRunningBinary(t, binPath)

		prevProbe := probeZeHomeWritable
		probeZeHomeWritable = func(string) (bool, string, bool, error) {
			return false, "root", true, nil
		}
		t.Cleanup(func() { probeZeHomeWritable = prevProbe })

		assert.Empty(t, checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		}), "package-managed install must skip Ze home writability check")

		assert.Empty(t, checkZeHomeWritable(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformGokrazy),
		}), "gokrazy must skip Ze home writability check")
	})
}

// VALIDATES: spec-release-build AC-55 -- ze doctor compares <prefix>/bin/ze
// against installlayout.LauncherScript on versioned installs, emits a warning
// under doctor-launcher-outdated with the root refresh command when the on-disk
// launcher differs, stays silent when bytes match, and skips gokrazy and
// non-versioned binaries.
// PREVENTS: an outdated launcher left behind after an unprivileged self-update
// going unreported.
func TestDoctorReportsOlderLauncher(t *testing.T) {
	t.Run("older-launcher-warns", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.49.41")
		launcherPath := installlayout.LauncherPath(prefix)
		require.NoError(t, os.MkdirAll(filepath.Dir(launcherPath), 0o755))
		require.NoError(t, os.WriteFile(launcherPath, []byte("#!/bin/sh\n# old launcher\n"), 0o755))
		withRunningBinary(t, binPath)

		diags := checkLauncherOutdated(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeLauncherOutdated, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, launcherPath, diags[0].Path)
		assert.Contains(t, diags[0].Message, launcherPath)
		assert.Contains(t, diags[0].Fix, "sudo ze install release ze_26.49.41_")
	})

	t.Run("matching-launcher-is-silent", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.49.41")
		launcherPath := installlayout.LauncherPath(prefix)
		require.NoError(t, os.MkdirAll(filepath.Dir(launcherPath), 0o755))
		require.NoError(t, os.WriteFile(launcherPath, installlayout.LauncherScript, 0o755))
		withRunningBinary(t, binPath)

		assert.Empty(t, checkLauncherOutdated(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformSystemd),
		}))
	})

	t.Run("gokrazy-and-non-versioned-skipped", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.49.41")
		launcherPath := installlayout.LauncherPath(prefix)
		require.NoError(t, os.MkdirAll(filepath.Dir(launcherPath), 0o755))
		require.NoError(t, os.WriteFile(launcherPath, []byte("#!/bin/sh\n# old\n"), 0o755))
		withRunningBinary(t, binPath)

		assert.Empty(t, checkLauncherOutdated(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformGokrazy),
		}))

		withRunningBinary(t, launcherPath)
		assert.Empty(t, checkLauncherOutdated(diagnostic.DoctorCheckContext{
			Platform: testPlatform(host.PlatformPlainLinux),
		}), "non-versioned binary at <prefix>/bin/ze must not be compared against LauncherScript")
	})
}

func updateCheckAutoApplyTree(value string) *config.Tree {
	tree := config.NewTree()
	uc := tree.GetOrCreateContainer("system").GetOrCreateContainer("update-check")
	if value != "" {
		uc.Set("auto-apply", value)
	}
	return tree
}

// VALIDATES: spec-release-package-lifecycle AC-4 -- checkUpdateBackendConfig
// emits registered doctor-update-package-managed (with delete fix and package
// upgrade command) when system/update-check/auto-apply is enabled on deb, rpm,
// homebrew, or fail-closed package-managed installs, while staying silent when
// auto-apply is false/unset or on direct installs.
// PREVENTS: operators enabling incompatible auto-apply on package-managed
// systems without a doctor warning naming how to disable auto-apply and upgrade.
func TestDoctorUpdatePackageManagedWiring(t *testing.T) {
	packageCases := []struct {
		name        string
		platform    host.PlatformType
		prefixRel   string
		marker      string
		wantUpgrade string
	}{
		{
			name:        "deb",
			platform:    host.PlatformSystemd,
			prefixRel:   "usr",
			marker:      "deb\n",
			wantUpgrade: fixUpgradeDeb,
		},
		{
			name:        "rpm",
			platform:    host.PlatformPlainLinux,
			prefixRel:   "usr",
			marker:      "rpm\n",
			wantUpgrade: fixUpgradeRPM,
		},
		{
			name:        "homebrew",
			platform:    host.PlatformDarwin,
			prefixRel:   filepath.Join("opt", "homebrew", "Cellar", "ze", "26.49.71"),
			marker:      "homebrew\n",
			wantUpgrade: fixUpgradeHomebrew,
		},
	}

	for _, tc := range packageCases {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(t.TempDir(), tc.prefixRel)
			binPath := stageVersionedBinary(t, prefix, "26.49.71")
			writeInstallMethodMarker(t, prefix, tc.marker)
			withRunningBinary(t, binPath)

			diags := checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
				Tree:     updateCheckAutoApplyTree("true"),
				Platform: testPlatform(tc.platform),
			})
			require.Len(t, diags, 1)
			assert.Equal(t, codeUpdatePackageManaged, diags[0].Code)
			assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
			assert.Equal(t, "system/update-check/auto-apply", diags[0].Path)
			assert.Equal(t, fixDeleteUpdateAutoApply, diags[0].Fix)
			assert.Contains(t, diags[0].Message, "auto-apply")
			assert.Contains(t, diags[0].Message, tc.wantUpgrade)

			// Non-auto-apply (false or unset) stays clean on package-managed installs.
			assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
				Tree:     updateCheckAutoApplyTree("false"),
				Platform: testPlatform(tc.platform),
			}))
			assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
				Tree:     updateCheckAutoApplyTree(""),
				Platform: testPlatform(tc.platform),
			}))
		})
	}

	t.Run("fail-closed-unknown-marker-warns", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.49.71")
		writeInstallMethodMarker(t, prefix, "unknown-pkg\n")
		withRunningBinary(t, binPath)

		diags := checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
			Tree:     updateCheckAutoApplyTree("true"),
			Platform: testPlatform(host.PlatformSystemd),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeUpdatePackageManaged, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, fixDeleteUpdateAutoApply, diags[0].Fix)
	})

	t.Run("direct-install-auto-apply-is-silent", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.49.71")
		withRunningBinary(t, binPath)

		assert.Empty(t, checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
			Tree:     updateCheckAutoApplyTree("true"),
			Platform: testPlatform(host.PlatformSystemd),
		}))
	})

	t.Run("gokrazy-preserves-platform-mismatch", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.49.71")
		writeInstallMethodMarker(t, prefix, "deb\n")
		withRunningBinary(t, binPath)

		diags := checkUpdateBackendConfig(diagnostic.DoctorCheckContext{
			Tree:     updateCheckAutoApplyTree("true"),
			Platform: testPlatform(host.PlatformGokrazy),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeConfigPlatformMismatch, diags[0].Code)
	})

	t.Run("diagnostic-code-registered-for-show-diagnostic", func(t *testing.T) {
		diagnostic.RegisterBuiltinCodes()
		meta := diagnostic.Lookup(codeUpdatePackageManaged)
		require.NotNil(t, meta)
		assert.Equal(t, codeUpdatePackageManaged, meta.Code)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
		assert.Contains(t, meta.Examples, "ze show diagnostic doctor-update-package-managed")
	})
}

// TestSystemDoctorChecksRegistered asks the registry the doctor runner reads
// whether it holds every check this component declares, at the phase and
// order each declaration states, and whether every code they emit resolves
// for `ze show diagnostic`.
//
// VALIDATES: the init() in register.go installed the checks and the registry
// accepted them.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestSystemDoctorChecksRegistered(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()
	for i := range systemDoctorChecks {
		want := systemDoctorChecks[i]
		var found *diagnostic.DoctorCheck
		checks := diagnostic.DoctorChecksForPhase(want.Phase)
		for j := range checks {
			if checks[j].Name == want.Name {
				found = &checks[j]
				break
			}
		}
		require.NotNil(t, found, "doctor check %q is not registered for phase %q", want.Name, want.Phase)
		assert.Equal(t, want.Order, found.Order, "order of %s", want.Name)
		assert.Equal(t, want.Component, found.Component, "component of %s", want.Name)
		for _, code := range want.Codes {
			assert.NotNil(t, diagnostic.Lookup(code), "diagnostic code %q is not registered", code)
		}
	}
}

// TestDNSServerRespondsDirectUDP proves dnsEndpointResponds queries the target
// server directly via miekg/dns over network.DialUDPContext without consulting
// net.Resolver or /etc/resolv.conf, binds the configured source address, and
// treats NXDOMAIN, SERVFAIL, and NOERROR as a responsive server.
//
// VALIDATES: system doctor DNS probe bypasses net.Resolver and /etc/resolv.conf
// while honoring source-address binding and treating any DNS RCODE as responsive.
// PREVENTS: ze doctor opening /etc/resolv.conf via net.Resolver during DNS probes.
func TestDNSServerRespondsDirectUDP(t *testing.T) {
	t.Cleanup(network.EnforceNoResolvConf())

	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })

	var rcode atomic.Int32
	rcode.Store(mdns.RcodeNameError)
	var lastRemote atomic.Value

	mux := mdns.NewServeMux()
	mux.HandleFunc(".", func(w mdns.ResponseWriter, r *mdns.Msg) {
		lastRemote.Store(w.RemoteAddr().String())
		resp := new(mdns.Msg)
		resp.SetReply(r)
		resp.Rcode = int(rcode.Load())
		_ = w.WriteMsg(resp)
	})

	started := make(chan struct{})
	srv := &mdns.Server{
		PacketConn:        pc,
		Handler:           mux,
		NotifyStartedFunc: func() { close(started) },
	}
	go func() { _ = srv.ActivateAndServe() }()
	<-started
	t.Cleanup(func() { _ = srv.Shutdown() })

	addr := pc.LocalAddr().String()
	for _, rc := range []int{mdns.RcodeNameError, mdns.RcodeServerFailure, mdns.RcodeSuccess} {
		rcode.Store(int32(rc))
		assert.True(t, dnsEndpointResponds(addr, network.SourceAddressAuto()), "rcode %d must count as responsive", rc)
	}

	src, err := network.ParseSourceAddress("127.0.0.2")
	require.NoError(t, err)
	assert.True(t, dnsEndpointResponds(addr, src))
	remote, _ := lastRemote.Load().(string)
	assert.True(t, strings.HasPrefix(remote, "127.0.0.2:"), "expected query from 127.0.0.2, got %q", remote)

	assert.False(t, dnsEndpointResponds(addr, network.SourceAddress{}))
	assert.False(t, dnsEndpointResponds(addr, network.SourceAddressListener()))
}

// TestDoctorUpdateCheckURL_NoDNSServerNotChecked verifies checkUpdateCheckURL
// reports "not checked, ..." instead of "unreachable" when no DNS server is
// available for the update-check host name.
//
// VALIDATES: AC-17 -- update-check doctor probe reports "not checked, ..." on
// no-DNS-server refusals.
// PREVENTS: offline ze doctor reporting update-check URLs as unreachable when
// no DNS server is configured or configured servers state no source-address.
func TestDoctorUpdateCheckURL_NoDNSServerNotChecked(t *testing.T) {
	t.Cleanup(network.SetHostsFilePath(filepath.Join(t.TempDir(), "no-hosts")))
	t.Cleanup(network.EnforceNoResolvConf())

	t.Run("no dns server configured", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(nil))
		t.Cleanup(network.RegisterNoServerRefusal(nil))

		diags := checkUpdateCheckURL(diagnostic.DoctorCheckContext{
			Tree:     updateCheckTree("https://update.ze-unit.invalid/version.json"),
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeUpdateCheckUnreachable, diags[0].Code)
		assert.Contains(t, diags[0].Message, "not checked, no DNS server in the configuration")
		assert.NotContains(t, diags[0].Message, "unreachable")
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diags[0].Fix)
	})

	t.Run("sourceless configured name server", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(nil))
		t.Cleanup(network.RegisterNoServerRefusal(func(target string) *opererr.Error {
			return network.NoServerError(target, network.NoServerSpec{
				Reason:                network.NoServerConfiguredSourceless,
				FirstSourcelessServer: "198.51.100.53",
			})
		}))

		diags := checkUpdateCheckURL(diagnostic.DoctorCheckContext{
			Tree:     updateCheckTree("https://update.ze-unit.invalid/version.json"),
			Platform: testPlatform(host.PlatformPlainLinux),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeUpdateCheckUnreachable, diags[0].Code)
		assert.Contains(t, diags[0].Message, "not checked, system name-server 198.51.100.53 states no source-address")
		assert.NotContains(t, diags[0].Message, "unreachable")
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", diags[0].Fix)
	})
}
