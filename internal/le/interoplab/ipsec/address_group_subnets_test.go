// Design: docs/architecture/testing/interop.md -- unit discrimination for address-group traffic-selector checkers.
// Related: address_group_subnets.go -- checkResponderAddressGroupSubnets and checkInitiatorAddressGroupSubnets.
package ipsec

import (
	"context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	addressGroupSwanListSingleLine = "" +
		"ze: #1, ESTABLISHED, IKEv2, 0123456789abcdef_i* fedcba9876543210_r\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[500]\n" +
		"  ze-child: #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n" +
		"    local  10.1.0.0/24 10.3.0.0/24\n" +
		"    remote 10.2.0.0/24\n"

	addressGroupSwanListMultiLine = "" +
		"ze: #1, ESTABLISHED, IKEv2, 0123456789abcdef_i fedcba9876543210_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[500]\n" +
		"  ze-child: #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n" +
		"    local  10.1.0.0/24\n" +
		"    local  10.3.0.0/24\n" +
		"    remote 10.2.0.0/24\n"

	addressGroupTwoPairPolicy = "" +
		"src 10.2.0.0/24 dst 10.1.0.0/24\n\tdir out tmpl proto esp mode tunnel\n" +
		"src 10.1.0.0/24 dst 10.2.0.0/24\n\tdir in tmpl proto esp mode tunnel\n" +
		"src 10.2.0.0/24 dst 10.3.0.0/24\n\tdir out tmpl proto esp mode tunnel\n" +
		"src 10.3.0.0/24 dst 10.2.0.0/24\n\tdir in tmpl proto esp mode tunnel\n"

	addressGroupOnePairPolicy = "" +
		"src 10.2.0.0/24 dst 10.1.0.0/24\n\tdir out tmpl proto esp mode tunnel\n" +
		"src 10.1.0.0/24 dst 10.2.0.0/24\n\tdir in tmpl proto esp mode tunnel\n"

	addressGroupZeDataplanePoliciesJSON = `[` +
		`{"direction":"out","action":"protect","src":"10.2.0.0/24","dst":"10.1.0.0/24","owner":"swan","owner-known":true},` +
		`{"direction":"in","action":"protect","src":"10.1.0.0/24","dst":"10.2.0.0/24","owner":"swan","owner-known":true},` +
		`{"direction":"out","action":"protect","src":"10.2.0.0/24","dst":"10.3.0.0/24","owner":"swan","owner-known":true},` +
		`{"direction":"in","action":"protect","src":"10.3.0.0/24","dst":"10.2.0.0/24","owner":"swan","owner-known":true},` +
		`{"direction":"out","action":"discard","src":"0.0.0.0/0","dst":"0.0.0.0/0","owner":"catch-all","owner-known":true}` +
		`]`

	addressGroupFullLossPing = "3 packets transmitted, 0 received, 100% packet loss\n"
)

func addressGroupScriptedLab(swanList string, isInitiator bool) *fakeCheckerLab {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{"swanctl", "--list-sas"}, swanList)
	fake.answer(zePeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "state"}, "proto esp spi 0x1\nproto esp spi 0x2\n")
	fake.answer(swanPeer, []string{"ip", "xfrm", "policy"}, addressGroupTwoPairPolicy)
	fake.answer(zePeer, []string{"ip", "xfrm", "policy"}, addressGroupTwoPairPolicy)

	role := "false"
	if isInitiator {
		role = "true"
	}
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec | json"),
		`[{"peer-name":"swan","state":"established","is-initiator":`+role+`}]`)
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec dataplane policy | json"),
		addressGroupZeDataplanePoliciesJSON)

	// Inner address and route setup.
	fake.answer(zePeer, []string{"ip", "address", "replace", addressGroupSiteInner + "/32", "dev", "lo"}, "")
	fake.answer(zePeer, []string{"ip", "route", "replace", addressGroupBranch1Inner + "/32", "via", swanIP, "dev", "eth0", "src", addressGroupSiteInner}, "")
	fake.answer(zePeer, []string{"ip", "route", "replace", addressGroupBranch2Inner + "/32", "via", swanIP, "dev", "eth0", "src", addressGroupSiteInner}, "")
	fake.answer(zePeer, []string{"ip", "route", "replace", addressGroupOffPolicyInner + "/32", "via", swanIP, "dev", "eth0", "src", addressGroupSiteInner}, "")
	fake.answer(swanPeer, []string{"ip", "address", "replace", addressGroupBranch1Inner + "/32", "dev", "lo"}, "")
	fake.answer(swanPeer, []string{"ip", "address", "replace", addressGroupBranch2Inner + "/32", "dev", "lo"}, "")
	fake.answer(swanPeer, []string{"ip", "address", "replace", addressGroupOffPolicyInner + "/32", "dev", "lo"}, "")
	fake.answer(swanPeer, []string{"ip", "route", "replace", addressGroupSiteInner + "/32", "via", zeIP, "dev", "eth0"}, "")

	// Four directional branch probes (lossless).
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", "-I", addressGroupSiteInner, addressGroupBranch1Inner}, losslessPing(4))
	fake.answer(swanPeer, []string{"ping", "-c", "4", "-W", "2", "-I", addressGroupBranch1Inner, addressGroupSiteInner}, losslessPing(4))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", "-I", addressGroupSiteInner, addressGroupBranch2Inner}, losslessPing(4))
	fake.answer(swanPeer, []string{"ping", "-c", "4", "-W", "2", "-I", addressGroupBranch2Inner, addressGroupSiteInner}, losslessPing(4))

	// Two off-policy probes (100% loss).
	fake.answer(zePeer, []string{"ping", "-c", "3", "-W", "2", "-I", addressGroupSiteInner, addressGroupOffPolicyInner}, addressGroupFullLossPing)
	fake.answer(swanPeer, []string{"ping", "-c", "3", "-W", "2", "-I", addressGroupOffPolicyInner, addressGroupSiteInner}, addressGroupFullLossPing)

	// 4 branch probes advance counters (8 snapshots), 2 off-policy probes leave them still (4 snapshots).
	counters := []string{
		espDump(100, 100), espDump(200, 200),
		espDump(200, 200), espDump(300, 300),
		espDump(300, 300), espDump(400, 400),
		espDump(400, 400), espDump(500, 500),
		espDump(500, 500), espDump(500, 500),
		espDump(500, 500), espDump(500, 500),
	}
	fake.answer(zePeer, []string{"ip", "-s", "xfrm", "state"}, counters...)
	fake.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"}, counters...)

	fake.answer(zePeer, []string{"cat", "/proc/net/xfrm_stat"},
		"XfrmOutPolBlock 0\nXfrmInPolBlock 0\n",
		"XfrmOutPolBlock 3\nXfrmInPolBlock 0\n",
		"XfrmOutPolBlock 3\nXfrmInPolBlock 0\n",
		"XfrmOutPolBlock 3\nXfrmInPolBlock 3\n",
	)
	return fake
}

// VALIDATES: Both responder and initiator address-group checkers pass when both
// selector pairs exist on both peers, all four directional branch probes advance
// every simplex SA counter, and both off-policy probes are blocked with counters still.
// PREVENTS: Checker regressions rejecting valid single-line or multi-line swanctl outputs.
func TestAddressGroupSubnetsCheckersAcceptCompleteHandshakeAndTraffic(t *testing.T) {
	for _, tc := range []struct {
		name     string
		swanList string
		initRole bool
		check    scenarioChecker
	}{
		{
			name:     "responder single-line swanctl",
			swanList: addressGroupSwanListSingleLine,
			initRole: false,
			check:    checkResponderAddressGroupSubnets,
		},
		{
			name:     "initiator multi-line swanctl",
			swanList: addressGroupSwanListMultiLine,
			initRole: true,
			check:    checkInitiatorAddressGroupSubnets,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := addressGroupScriptedLab(tc.swanList, tc.initRole)
			if err := tc.check(context.Background(), checkerFixture(fake)); err != nil {
				t.Fatalf("complete address-group scenario rejected: %v", err)
			}
		})
	}
}

// VALIDATES: Both checkers discriminate missing negotiated branch selectors, wrong
// IKE role, stuck directional SA counters, and off-policy probes that touch the SA.
// PREVENTS: A handshake-only or single-subnet tunnel passing AC-9 or AC-10.
func TestAddressGroupSubnetsCheckersDiscriminateFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(f *fakeCheckerLab)
		want   string
	}{
		{
			name: "missing second branch in Ze kernel policy",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, []string{"ip", "xfrm", "policy"}, addressGroupOnePairPolicy)
			},
			want: "assertion 2",
		},
		{
			name: "missing second branch in strongSwan list-sas",
			mutate: func(f *fakeCheckerLab) {
				f.answer(swanPeer, []string{"swanctl", "--list-sas"},
					strings.ReplaceAll(addressGroupSwanListSingleLine, " 10.3.0.0/24", ""))
			},
			want: "local selectors",
		},
		{
			name: "missing second branch in Ze dataplane policy CLI",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec dataplane policy | json"),
					`[{"direction":"out","action":"protect","src":"10.2.0.0/24","dst":"10.1.0.0/24","owner":"swan","owner-known":true},`+
						`{"direction":"in","action":"protect","src":"10.1.0.0/24","dst":"10.2.0.0/24","owner":"swan","owner-known":true}]`)
			},
			want: "ze outbound protect policies",
		},
		{
			name: "wrong Ze initiator role",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec | json"),
					`[{"peer-name":"swan","state":"established","is-initiator":true}]`)
			},
			want: "is-initiator=true, want false",
		},
		{
			name: "branch 2 probe fails to advance strongSwan decrypt counter",
			mutate: func(f *fakeCheckerLab) {
				f.answer(swanPeer, []string{"ip", "-s", "xfrm", "state"},
					espDump(100, 100), espDump(200, 200),
					espDump(200, 200), espDump(300, 300),
					espDump(300, 300), espDump(300, 400),
					espDump(400, 400), espDump(500, 500),
				)
			},
			want: "strongSwan accepted no ESP from Ze",
		},
		{
			name: "off-policy probe advances SA counter",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, []string{"ip", "-s", "xfrm", "state"},
					espDump(100, 100), espDump(200, 200),
					espDump(200, 200), espDump(300, 300),
					espDump(300, 300), espDump(400, 400),
					espDump(400, 400), espDump(500, 500),
					espDump(500, 500), espDump(584, 500),
					espDump(584, 500), espDump(584, 500),
				)
			},
			want: "off-policy echoes",
		},
		{
			name: "off-policy probe does not increment Ze XfrmOutPolBlock",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, []string{"cat", "/proc/net/xfrm_stat"},
					"XfrmOutPolBlock 0\nXfrmInPolBlock 0\n",
					"XfrmOutPolBlock 0\nXfrmInPolBlock 0\n",
				)
			},
			want: "XfrmOutPolBlock rose from 0 to 0",
		},
		{
			name: "off-policy probe unexpectedly gets replies",
			mutate: func(f *fakeCheckerLab) {
				f.answer(zePeer, []string{"ping", "-c", "3", "-W", "2", "-I", addressGroupSiteInner, addressGroupOffPolicyInner}, losslessPing(3))
			},
			want: "want 100% loss",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := addressGroupScriptedLab(addressGroupSwanListSingleLine, false)
			tc.mutate(fake)
			err := checkResponderAddressGroupSubnets(context.Background(), checkerFixture(fake))
			if err == nil {
				t.Fatalf("expected failure containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}
