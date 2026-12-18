// Design: docs/architecture/testing/interop.md -- labelled traffic to Ze's own Prefix-SID.
// Related: prepare_sr_own_sid.go -- the verdict and the preparation judged here.
package bgp

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: a ping counts only when its request arrived with Ze's own label and Ze sent
// an answer.
// PREVENTS: an unlabelled ping, which Ze answers with or without the pop, passing for a
// labelled one, and a labelled request the kernel dropped passing for a delivered one.
func TestSROwnSIDEchoVerdict(t *testing.T) {
	const (
		labelled   = "07:08:21.000000 MPLS (label 16200, tc 0, [S], ttl 255) IP6 2001:db8:cafe::14 > 2001:db8:cafe::2: ICMP6, echo request, id 1, seq 1, length 64\n"
		unlabelled = "07:08:21.000000 IP6 2001:db8:cafe::14 > 2001:db8:cafe::2: ICMP6, echo request, id 1, seq 1, length 64\n"
		reply      = "07:08:21.000100 MPLS (label 30100, tc 0, [S], ttl 64) IP6 2001:db8:cafe::2 > 2001:db8:cafe::14: ICMP6, echo reply, id 1, seq 1, length 64\n"
		solicit    = "07:08:20.000000 IP6 fe80::14 > ff02::1:ff00:2: ICMP6, neighbor solicitation, who has fe80::2, length 32\n"
	)
	for _, row := range []struct {
		name, capture string
		passes        bool
	}{
		{"labelled and answered", solicit + labelled + reply, true},
		{"answered without a label", solicit + labelled + strings.Replace(reply, "MPLS (label 30100, tc 0, [S], ttl 64) ", "", 1), true},
		{"no packet", solicit, false},
		{"empty capture", "", false},
		{"dropped", labelled, false},
		{"request without a label", unlabelled + reply, false},
		{"one request without a label", labelled + unlabelled + reply, false},
		{"another label", strings.Replace(labelled, "16200", "162000", 1) + reply, false},
		{"another target", strings.Replace(labelled, "cafe::2:", "cafe::22:", 1) + reply, false},
		{"answer to another peer", labelled + strings.Replace(reply, "cafe::14:", "cafe::15:", 1), false},
	} {
		t.Run(row.name, func(t *testing.T) {
			err := srOwnSIDEchoVerdict(row.capture, ospfv3SRZeLabel, ospfv3SRFreeRtrHost, ospfv3SRZeHost)
			if (err == nil) != row.passes {
				t.Fatalf("verdict %v, want passes=%v", err, row.passes)
			}
		})
	}
}

// VALIDATES: both scenarios put the Prefix-SID's prefix on lo, let eth0 take labels and
// start the capture before Ze, under the grant the sysctl write needs.
// PREVENTS: a labelled packet the kernel drops for a lab reason being read as Ze's defect.
func TestSROwnSIDPreparation(t *testing.T) {
	for _, row := range []struct {
		scenario, address, filter string
	}{
		{ospfSRScenario, "ip address add 10.255.255.2/32 dev lo\n", "'mpls'"},
		{ospfv3SRScenario, "ip -6 address add 2001:db8:cafe::2/128 dev lo nodad\n", "'icmp6 or mpls'"},
	} {
		t.Run(row.scenario, func(t *testing.T) {
			peers := []interoplab.PeerConfig{{Name: peerFRR}, {Name: "ze", Arguments: []string{"--sysctl", "net.mpls.platform_labels=1048575"}}}
			prepared, err := prepareRegisteredPeers(peers, "", row.scenario)
			if err != nil {
				t.Fatal(err)
			}
			ze := prepared[1]
			for _, want := range []string{row.address, "sysctl -w net.mpls.conf.eth0.input=1\n", "tcpdump -i eth0 -nn -l " + row.filter + " > " + srOwnSIDCapture} {
				if !strings.Contains(ze.Prestart, want) {
					t.Errorf("Prestart %q lacks %q", ze.Prestart, want)
				}
			}
			if ze.AppArmorProfile != interoplab.NetSysctlAppArmorProfileName {
				t.Errorf("AppArmor profile %q, want %q", ze.AppArmorProfile, interoplab.NetSysctlAppArmorProfileName)
			}
			for _, argument := range append([]string{"net.mpls.platform_labels=1048575"}, interoplab.NetSysctlWriteArguments()...) {
				if !slices.Contains(ze.Arguments, argument) {
					t.Errorf("arguments %q lack %q", ze.Arguments, argument)
				}
			}
			if prepared[0].Prestart != "" {
				t.Errorf("the other peer gained a Prestart: %q", prepared[0].Prestart)
			}
			if _, err := prepareRegisteredPeers([]interoplab.PeerConfig{{Name: peerFRR}}, "", row.scenario); err == nil {
				t.Error("a lab with no ze peer was accepted")
			}
		})
	}
}
