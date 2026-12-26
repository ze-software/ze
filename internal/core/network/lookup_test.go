package network_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: LookupHost follows the exact Section 1 order (IP literal,
// localhost without /etc/hosts, /etc/hosts parsed by Ze with IPv4 before IPv6,
// then registered DNS client queried as written with IPv4 before IPv6 and
// context deadline propagation), plus LookupAddr and LookupTXT.
// PREVENTS: Falling back to Go's resolver, consulting /etc/resolv.conf,
// appending search domains, returning IPv6 ahead of IPv4, or hanging past a
// caller's deadline.
func TestLookupOrder(t *testing.T) {
	t.Run("ip_literals_bypass_hosts_and_dns", func(t *testing.T) {
		missingHosts := filepath.Join(t.TempDir(), "missing-hosts")
		t.Cleanup(network.SetHostsFilePath(missingHosts))

		dnsCalls := 0
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
			dnsCalls++
			return nil, 0, "", errors.New("DNS must not be queried for IP literals")
		})))

		cases := []struct {
			input string
			want  netip.Addr
		}{
			{input: "192.0.2.10", want: netip.MustParseAddr("192.0.2.10")},
			{input: "2001:db8::10", want: netip.MustParseAddr("2001:db8::10")},
			{input: "::ffff:192.0.2.10", want: netip.MustParseAddr("192.0.2.10")},
		}

		for _, tc := range cases {
			addrs, err := network.LookupHost(t.Context(), tc.input)
			require.NoError(t, err, "input %q", tc.input)
			assert.Equal(t, []netip.Addr{tc.want}, addrs)
		}
		assert.Zero(t, dnsCalls)
	})

	t.Run("localhost_resolves_without_hosts_file_or_dns_client", func(t *testing.T) {
		missingHosts := filepath.Join(t.TempDir(), "no-hosts")
		t.Cleanup(network.SetHostsFilePath(missingHosts))
		t.Cleanup(network.RegisterDNSClient(nil))

		want := []netip.Addr{
			netip.MustParseAddr("127.0.0.1"),
			netip.MustParseAddr("::1"),
		}
		for _, name := range []string{"localhost", "LOCALHOST", "localhost."} {
			addrs, err := network.LookupHost(t.Context(), name)
			require.NoError(t, err, "name %q", name)
			assert.Equal(t, want, addrs)
		}
	})

	t.Run("hosts_file_parses_comments_case_insensitive_v4_before_v6_dedup", func(t *testing.T) {
		hostsFile := filepath.Join(t.TempDir(), "hosts")
		hostsContent := strings.Join([]string{
			"# full line comment",
			"",
			"not-an-ip router1.example.net",
			"2001:db8::20 Router1.Example.Net r1 # inline comment",
			"2001:db8::21 router1.example.net",
			"2001:db8::20 router1.example.net",
			"192.0.2.20 ROUTER1.EXAMPLE.NET r1",
			"::ffff:192.0.2.21 router1.example.net",
			"192.0.2.20 router1.example.net",
		}, "\n")
		require.NoError(t, os.WriteFile(hostsFile, []byte(hostsContent), 0o600))
		t.Cleanup(network.SetHostsFilePath(hostsFile))

		dnsCalls := 0
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
			dnsCalls++
			return nil, 0, "", errors.New("DNS must not be queried when /etc/hosts matches")
		})))

		want := []netip.Addr{
			netip.MustParseAddr("192.0.2.20"),
			netip.MustParseAddr("192.0.2.21"),
			netip.MustParseAddr("2001:db8::20"),
			netip.MustParseAddr("2001:db8::21"),
		}
		addrs, err := network.LookupHost(t.Context(), "router1.example.net")
		require.NoError(t, err)
		assert.Equal(t, want, addrs)

		aliasAddrs, err := network.LookupHost(t.Context(), "R1")
		require.NoError(t, err)
		assert.Equal(t, []netip.Addr{
			netip.MustParseAddr("192.0.2.20"),
			netip.MustParseAddr("2001:db8::20"),
		}, aliasAddrs)

		reverseNames, err := network.LookupAddr(t.Context(), netip.MustParseAddr("192.0.2.20"))
		require.NoError(t, err)
		assert.Equal(t, []string{"ROUTER1.EXAMPLE.NET", "r1", "router1.example.net"}, reverseNames)

		assert.Zero(t, dnsCalls)
	})

	t.Run("registered_client_asked_as_written_v4_before_v6_and_ptr_txt", func(t *testing.T) {
		missingHosts := filepath.Join(t.TempDir(), "no-hosts")
		t.Cleanup(network.SetHostsFilePath(missingHosts))

		type query struct {
			name  string
			qtype uint16
		}
		var queries []query
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			queries = append(queries, query{name: name, qtype: qtype})
			switch {
			case name == "radius1" && qtype == network.DNSTypeA:
				return []string{"192.0.2.30", "192.0.2.31", "192.0.2.30"}, 60, "NOERROR", nil
			case name == "radius1" && qtype == network.DNSTypeAAAA:
				return []string{"2001:db8::30", "2001:db8::30"}, 60, "NOERROR", nil
			case name == "v6only.example.net" && qtype == network.DNSTypeA:
				return nil, 0, "NOERROR", nil
			case name == "v6only.example.net" && qtype == network.DNSTypeAAAA:
				return []string{"2001:db8::60"}, 60, "NOERROR", nil
			case name == "10.2.0.192.in-addr.arpa." && qtype == network.DNSTypePTR:
				return []string{"router1.example.net."}, 60, "NOERROR", nil
			case name == "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa." && qtype == network.DNSTypePTR:
				return []string{"router6.example.net."}, 60, "NOERROR", nil
			case name == "AS65001.asn.cymru.com" && qtype == network.DNSTypeTXT:
				return []string{"65001 | US | arin | 2020-01-01 | EXAMPLE-NET"}, 300, "NOERROR", nil
			default:
				return nil, 0, "NXDOMAIN", nil
			}
		})))

		addrs, err := network.LookupHost(t.Context(), "radius1")
		require.NoError(t, err)
		assert.Equal(t, []netip.Addr{
			netip.MustParseAddr("192.0.2.30"),
			netip.MustParseAddr("192.0.2.31"),
			netip.MustParseAddr("2001:db8::30"),
		}, addrs)
		require.Len(t, queries, 2)
		assert.Equal(t, query{name: "radius1", qtype: network.DNSTypeA}, queries[0])
		assert.Equal(t, query{name: "radius1", qtype: network.DNSTypeAAAA}, queries[1])

		v6Addrs, err := network.LookupHost(t.Context(), "v6only.example.net")
		require.NoError(t, err)
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("2001:db8::60")}, v6Addrs)

		ptrV4, err := network.LookupAddr(t.Context(), netip.MustParseAddr("192.0.2.10"))
		require.NoError(t, err)
		assert.Equal(t, []string{"router1.example.net."}, ptrV4)

		ptrV6, err := network.LookupAddr(t.Context(), netip.MustParseAddr("2001:db8::1"))
		require.NoError(t, err)
		assert.Equal(t, []string{"router6.example.net."}, ptrV6)

		txt, err := network.LookupTXT(t.Context(), "AS65001.asn.cymru.com")
		require.NoError(t, err)
		assert.Equal(t, []string{"65001 | US | arin | 2020-01-01 | EXAMPLE-NET"}, txt)

		_, err = network.LookupHost(t.Context(), "missing.example.net")
		require.ErrorIs(t, err, network.ErrHostNotFound)
	})

	t.Run("deadline_propagates_and_stops_lookup", func(t *testing.T) {
		missingHosts := filepath.Join(t.TempDir(), "no-hosts")
		t.Cleanup(network.SetHostsFilePath(missingHosts))

		calls := 0
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
			calls++
			<-ctx.Done()
			return nil, 0, "", ctx.Err()
		})))

		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		defer cancel()

		_, err := network.LookupHost(ctx, "slow.example.net")
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, 1, calls, "must stop after A hits deadline instead of waiting on AAAA")

		canceledCtx, cancelNow := context.WithCancel(t.Context())
		cancelNow()
		_, err = network.LookupHost(canceledCtx, "slow.example.net")
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 1, calls, "must not call client on pre-canceled context")
	})

	t.Run("registration_restore_is_one_shot", func(t *testing.T) {
		first := network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
			return []string{"192.0.2.1"}, 60, "NOERROR", nil
		})
		second := network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
			return []string{"192.0.2.2"}, 60, "NOERROR", nil
		})
		restoreOuter := network.RegisterDNSClient(nil)
		defer restoreOuter()

		restoreFirst := network.RegisterDNSClient(first)
		assert.NotNil(t, network.CurrentDNSClient())
		restoreFirst()
		assert.Nil(t, network.CurrentDNSClient())

		restoreSecond := network.RegisterDNSClient(second)
		defer restoreSecond()
		restoreFirst() // calling again must not clobber second
		assert.NotNil(t, network.CurrentDNSClient())
	})
}

// VALIDATES: LookupHost, LookupAddr, LookupTXT, ClassifyDaemonNoServer,
// NoServerError, and StripRefusalFix produce the exact operator refusals from
// Sections 1, 4, and 5 (including all 5 daemon cases, received+configured
// first-usable with sourceless server, fleet-frozen 5- and 6-line fixes,
// offline command 3-way fix, managed first start, and clean stripping of
// 1-, 2-, 3-, 5-, and 6-line fixes).
// PREVENTS: Falling back to /etc/resolv.conf when no DNS client is registered,
// printing unusable set lines on a fleet-frozen device, or leaking trailing
// lines of a multi-line fix when re-wrapping a refusal under another fix.
func TestLookupWithoutClientRefuses(t *testing.T) {
	missingHosts := filepath.Join(t.TempDir(), "no-hosts")
	t.Cleanup(network.SetHostsFilePath(missingHosts))
	t.Cleanup(network.RegisterDNSClient(nil))
	t.Cleanup(network.RegisterNoServerRefusal(nil))

	t.Run("default_refusal_when_nothing_registered", func(t *testing.T) {
		_, err := network.LookupHost(t.Context(), "radius.example.net")
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
		assert.Equal(t, "radius.example.net does not resolve: no DNS server is configured or learned", opErr.Problem())
		assert.Equal(t, "Ze asks only the DNS servers of its own configuration and those the network gave it", opErr.Why())
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", opErr.Fix())

		_, addrErr := network.LookupAddr(t.Context(), netip.MustParseAddr("192.0.2.40"))
		addrOp, ok := errors.AsType[*opererr.Error](addrErr)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.40 does not resolve: no DNS server is configured or learned", addrOp.Problem())

		_, txtErr := network.LookupTXT(t.Context(), "AS65001.asn.cymru.com")
		txtOp, ok := errors.AsType[*opererr.Error](txtErr)
		require.True(t, ok)
		assert.Equal(t, "AS65001.asn.cymru.com does not resolve: no DNS server is configured or learned", txtOp.Problem())
	})

	t.Run("offline_command_refusal", func(t *testing.T) {
		restore := network.RegisterNoServerRefusal(func(target string) *opererr.Error {
			return network.NoServerError(target, network.NoServerSpec{
				Reason: network.NoServerOfflineCommand,
			})
		})
		defer restore()

		_, err := network.LookupHost(t.Context(), "router1.example.net")
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Equal(t, "router1.example.net does not resolve: no DNS server is configured", opErr.Problem())
		assert.Equal(t, "Ze does not use the DNS servers of this computer (/etc/resolv.conf)", opErr.Why())
		wantFix := strings.Join([]string{
			"ze cli --host 192.0.2.1",
			` or: ze --system-name-server "192.0.2.53 source-address auto" cli --host router1.example.net`,
			" or: ze config import-host-dns   (one-shot import into local ze.conf)",
		}, "\n")
		assert.Equal(t, wantFix, opErr.Fix())
	})

	t.Run("managed_first_start_refusal", func(t *testing.T) {
		plain := network.NoServerError("hub.example.net", network.NoServerSpec{
			Reason: network.NoServerManagedFirstStart,
		})
		assert.Equal(t, "hub.example.net does not resolve: no DNS server was given", plain.Problem())
		assert.Equal(t, "this device has no configuration yet, so Ze knows no DNS server", plain.Why())
		assert.Equal(t, `ze --system-name-server "192.0.2.53 source-address auto" start`, plain.Fix())

		withServer := network.NoServerError("hub.example.net", network.NoServerSpec{
			Reason:            network.NoServerManagedFirstStart,
			ManagedServerFlag: "hub.example.net:1791",
		})
		assert.Equal(t, `ze --server hub.example.net:1791 --system-name-server "192.0.2.53 source-address auto" start`, withServer.Fix())
	})

	t.Run("daemon_five_cases_and_fleet_frozen_variants", func(t *testing.T) {
		const (
			daemonWhy      = "Ze asks only the DNS servers of its own configuration and those the network gave it"
			fleetFrozenWhy = daemonWhy + ". This device follows a hub, so it refuses a local change until it leaves the fleet"
		)

		cases := []struct {
			name        string
			state       network.DaemonDNSState
			wantReason  network.NoServerReason
			wantProblem string
			wantFix     []string
		}{
			{
				name: "default_none_configured_or_learned",
				state: network.DaemonDNSState{
					UsesConfigured: true,
					UsesReceived:   true,
				},
				wantReason:  network.NoServerNoneConfiguredOrLearned,
				wantProblem: "hub.example.net does not resolve: no DNS server is configured or learned",
				wantFix:     []string{"set system name-server 192.0.2.53 source-address auto"},
			},
			{
				name: "configured_sourceless_default_with_learned_present",
				state: network.DaemonDNSState{
					UsesConfigured:            true,
					UsesReceived:              true,
					FirstSourcelessConfigured: "198.51.100.53",
					HasLearned:                true,
				},
				wantReason:  network.NoServerConfiguredSourceless,
				wantProblem: "hub.example.net does not resolve: system name-server 198.51.100.53 states no source-address",
				wantFix:     []string{"set system name-server 198.51.100.53 source-address auto"},
			},
			{
				name: "configured_sourceless_received_configured_first_usable_no_learned",
				state: network.DaemonDNSState{
					UsesConfigured:            true,
					UsesReceived:              true,
					FirstSourcelessConfigured: "198.51.100.53",
					HasLearned:                false,
				},
				wantReason:  network.NoServerConfiguredSourceless,
				wantProblem: "hub.example.net does not resolve: system name-server 198.51.100.53 states no source-address",
				wantFix:     []string{"set system name-server 198.51.100.53 source-address auto"},
			},
			{
				name: "learned_only_with_usable_configured",
				state: network.DaemonDNSState{
					UsesReceived:        true,
					HasUsableConfigured: true,
				},
				wantReason:  network.NoServerLearnedOnlyWithConfigured,
				wantProblem: "hub.example.net does not resolve: system dns-source uses learned servers only, and none is learned",
				wantFix:     []string{"delete system dns-source"},
			},
			{
				name: "learned_only_without_any_configured",
				state: network.DaemonDNSState{
					UsesReceived: true,
				},
				wantReason:  network.NoServerLearnedOnlyWithoutConfigured,
				wantProblem: "hub.example.net does not resolve: system dns-source uses learned servers only, and none is learned",
				wantFix: []string{
					"delete system dns-source",
					"set system name-server 192.0.2.53 source-address auto",
				},
			},
			{
				name: "learned_only_with_sourceless_configured",
				state: network.DaemonDNSState{
					UsesReceived:              true,
					FirstSourcelessConfigured: "198.51.100.53",
				},
				wantReason:  network.NoServerLearnedOnlyWithoutConfigured,
				wantProblem: "hub.example.net does not resolve: system dns-source uses learned servers only, and none is learned",
				wantFix: []string{
					"delete system dns-source",
					"set system name-server 198.51.100.53 source-address auto",
				},
			},
			{
				name: "configured_only_none_configured",
				state: network.DaemonDNSState{
					UsesConfigured: true,
				},
				wantReason:  network.NoServerConfiguredOnlyNoneConfigured,
				wantProblem: "hub.example.net does not resolve: system dns-source uses configured servers only, and none is configured",
				wantFix:     []string{"set system name-server 192.0.2.53 source-address auto"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				spec := network.ClassifyDaemonNoServer(tc.state)
				assert.Equal(t, tc.wantReason, spec.Reason)

				restore := network.RegisterNoServerRefusal(func(target string) *opererr.Error {
					return network.NoServerError(target, spec)
				})
				_, err := network.LookupHost(t.Context(), "hub.example.net")
				restore()

				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok)
				assert.Equal(t, tc.wantProblem, opErr.Problem())
				assert.Equal(t, daemonWhy, opErr.Why())
				assert.Equal(t, strings.Join(tc.wantFix, "\n     "), opErr.Fix())

				// Fleet-frozen variant wraps the exact same daemon fix in the
				// 5-line (or 6-line for 2-line fixes) operational prompt sequence.
				frozenState := tc.state
				frozenState.FleetFrozen = true
				frozenSpec := network.ClassifyDaemonNoServer(frozenState)
				assert.Equal(t, tc.wantReason, frozenSpec.Reason)
				assert.True(t, frozenSpec.FleetFrozen)

				frozenErr := network.NoServerError("hub.example.net", frozenSpec)
				assert.Equal(t, tc.wantProblem, frozenErr.Problem())
				assert.Equal(t, fleetFrozenWhy, frozenErr.Why())
				wantFrozenLines := make([]string, 0, len(tc.wantFix)+4)
				wantFrozenLines = append(wantFrozenLines, "request fleet disable", "configure")
				wantFrozenLines = append(wantFrozenLines, tc.wantFix...)
				wantFrozenLines = append(wantFrozenLines, "commit now", "run request fleet enable")
				assert.Equal(t, strings.Join(wantFrozenLines, "\n     "), frozenErr.Fix())
			})
		}
	})

	t.Run("registered_client_returning_no_server_refusal_short_circuits_aaaa", func(t *testing.T) {
		calls := 0
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, _ uint16) ([]string, uint32, string, error) {
			calls++
			return nil, 0, "", network.NoServerError(name, network.NoServerSpec{
				Reason:                network.NoServerConfiguredSourceless,
				FirstSourcelessServer: "198.51.100.53",
			})
		}))
		defer restore()

		_, err := network.LookupHost(t.Context(), "radius.example.net")
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Equal(t, 1, calls, "must not send AAAA after A returns a no-server refusal")
		assert.Equal(t, "radius.example.net does not resolve: system name-server 198.51.100.53 states no source-address", opErr.Problem())
	})

	t.Run("strip_refusal_fix_drops_all_lines_of_multiline_fixes", func(t *testing.T) {
		refusals := []struct {
			name string
			err  *opererr.Error
		}{
			{
				name: "one_line_fix",
				err: network.NoServerError("radius.example.net", network.NoServerSpec{
					Reason: network.NoServerNoneConfiguredOrLearned,
				}),
			},
			{
				name: "two_line_fix",
				err: network.NoServerError("radius.example.net", network.NoServerSpec{
					Reason: network.NoServerLearnedOnlyWithoutConfigured,
				}),
			},
			{
				name: "three_line_offline_fix",
				err: network.NoServerError("router1.example.net", network.NoServerSpec{
					Reason: network.NoServerOfflineCommand,
				}),
			},
			{
				name: "five_line_fleet_frozen_fix",
				err: network.NoServerError("hub.example.net", network.NoServerSpec{
					Reason:      network.NoServerNoneConfiguredOrLearned,
					FleetFrozen: true,
				}),
			},
			{
				name: "six_line_fleet_frozen_two_line_fix",
				err: network.NoServerError("hub.example.net", network.NoServerSpec{
					Reason:                network.NoServerLearnedOnlyWithoutConfigured,
					FirstSourcelessServer: "198.51.100.53",
					FleetFrozen:           true,
				}),
			},
		}

		forbiddenFixFragments := []string{
			"fix:",
			"request fleet disable",
			"\n     configure",
			"set system name-server",
			"delete system dns-source",
			"commit now",
			"run request fleet enable",
			" or: ",
			"ze config import-host-dns",
			"ze cli --host 192.0.2.1",
		}

		for _, tc := range refusals {
			t.Run(tc.name, func(t *testing.T) {
				wantBase := tc.err.Problem() + ": " + tc.err.Why()
				inputs := []struct {
					form    string
					err     error
					wantWhy string
				}{
					{form: "native", err: tc.err, wantWhy: wantBase},
					{form: "wrapped", err: fmt.Errorf("reload radius: %w", tc.err), wantWhy: "reload radius: " + wantBase},
					{form: "rendered_wire", err: errors.New(tc.err.Error()), wantWhy: wantBase},
				}

				for _, in := range inputs {
					stripped := network.StripRefusalFix(in.err)
					outer := opererr.New("reload failed", stripped, "ze config edit")

					assert.Equal(t, "reload failed", outer.Problem())
					assert.Equal(t, "ze config edit", outer.Fix())
					assert.Equal(t, in.wantWhy, outer.Why(), "form %s must keep only problem and why", in.form)
					assert.NotContains(t, outer.Why(), "\n", "form %s must leave no continuation lines", in.form)

					for line := range strings.SplitSeq(outer.Why(), "\n") {
						assert.NotEqual(t, "configure", strings.TrimSpace(line), "form %s leaked standalone configure fix line", in.form)
					}
					for _, forbidden := range forbiddenFixFragments {
						assert.NotContains(t, outer.Why(), forbidden, "form %s leaked fix fragment %q", in.form, forbidden)
					}
				}
			})
		}
	})
}

// VALIDATES: ParseNameServerSpecs accepts IPv4/IPv6 addresses with optional
// ports and source-address specifications (inline or braced) and refuses
// hostnames, unspecified/multicast/broadcast addresses, invalid ports, and
// source-address family mismatches; HostRequiresDNS distinguishes hostnames
// from IP literals and localhost.
// PREVENTS: DNS servers specified by hostname from entering managed first-start
// storage or CLI overrides.
func TestParseNameServerSpecsAndHostRequiresDNS(t *testing.T) {
	t.Run("host_requires_dns", func(t *testing.T) {
		assert.False(t, network.HostRequiresDNS(""))
		assert.False(t, network.HostRequiresDNS("10.0.0.1"))
		assert.False(t, network.HostRequiresDNS("2001:db8::1"))
		assert.False(t, network.HostRequiresDNS("localhost"))
		assert.False(t, network.HostRequiresDNS("LOCALHOST."))
		assert.True(t, network.HostRequiresDNS("hub.example.net"))
		assert.True(t, network.HostRequiresDNS("router1"))
	})

	t.Run("valid_specs", func(t *testing.T) {
		specs, err := network.ParseNameServerSpecs("192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto, 127.0.0.1:5353")
		require.NoError(t, err)
		require.Len(t, specs, 3)
		assert.Equal(t, "192.0.2.53", specs[0].Address)
		assert.Equal(t, "192.0.2.1", specs[0].Source.String())
		assert.Equal(t, "2001:db8::53", specs[1].Address)
		assert.True(t, specs[1].Source.IsAuto())
		assert.Equal(t, "127.0.0.1:5353", specs[2].Address)
		assert.True(t, specs[2].Source.IsAuto())

		assert.Equal(t,
			"192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto, 127.0.0.1:5353 source-address auto",
			network.FormatNameServerSpecs(specs),
		)

		braced, err := network.ParseNameServerSpecs("[::1]:5353 { source-address auto; }")
		require.NoError(t, err)
		require.Len(t, braced, 1)
		assert.Equal(t, "[::1]:5353", braced[0].Address)
		assert.True(t, braced[0].Source.IsAuto())
	})

	t.Run("refused_specs", func(t *testing.T) {
		bad := []string{
			"",
			"dns.example.net",
			"dns.example.net source-address auto",
			"dns.example.net:53 source-address auto",
			"0.0.0.0 source-address auto",
			"224.0.0.1 source-address auto",
			"255.255.255.255 source-address auto",
			"192.0.2.53:0 source-address auto",
			"192.0.2.53:70000 source-address auto",
			"192.0.2.53 source-address listener",
			"192.0.2.53 source-address 2001:db8::1",
			"192.0.2.53 unknown foo",
			"192.0.2.53,",
		}
		for _, raw := range bad {
			_, err := network.ParseNameServerSpecs(raw)
			require.Error(t, err, "input %q must be refused", raw)
		}
	})
}
