package rsvpte

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
)

// captureSample is trimmed from the egress capture of a run of
// transit-loose-ero-expansion. The objects are verbatim; the PATH header line
// is reconstructed because that run's tail cut it off.
const captureSample = `07:08:20.636990 IP (tos 0x0, ttl 254, id 0, offset 0, flags [none], proto RSVP (46), length 204, options (RA))
    198.51.100.2 > 198.51.100.4: 
	RSVPv1 Path Message (1), Flags: [none], length: 180, ttl: 254, checksum: 0x0
	  RSVP Hop Object (3) Flags: [reject if unknown], Class-Type: IPv4 (1), length: 12
	    Previous/Next Interface: 172.29.81.3, Logical Interface Handle: 0x00000000
	  ERO Object (20) Flags: [reject if unknown], Class-Type: IPv4 (1), length: 20
	    Subobject Type: IPv4 prefix, length 8, Strict, 172.29.81.14/32, Flags: [none]
	    Subobject Type: IPv4 prefix, length 8, Loose, 198.51.100.4/32, Flags: [none]
	    0x0000:  0108 ac1d 510e 2000 8108 c633 6404 2000
	  Label Request Object (19) Flags: [reject if unknown], Class-Type: without label range (1), length: 8
07:08:20.638990 IP (tos 0x0, ttl 255, id 0, offset 0, flags [none], proto RSVP (46), length 132, options (RA))
    172.29.81.14 > 172.29.81.3: 
	RSVPv1 Resv Message (2), Flags: [none], length: 108, ttl: 255, checksum: 0xc4e4
	  Label Object (16) Flags: [reject if unknown], Class-Type: Label (1), length: 8
`

// VALIDATES: the capture splits into one message per packet with tcpdump's
// addresses, and the ERO reads back in order with each hop's strict or loose
// bit. PREVENTS: a checker that matches text across two packets.
func TestParseCaptureAndExplicitRoute(t *testing.T) {
	messages := parseCapture(captureSample)
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	if messages[0].source != "198.51.100.2" || messages[0].target != "198.51.100.4" {
		t.Fatalf("PATH addresses %q > %q", messages[0].source, messages[0].target)
	}
	if !isMessage(messages[1], addressFreeRtrEgress, addressZeTransit, "Resv Message") {
		t.Fatalf("RESV not recognized: %+v", messages[1])
	}
	if isMessage(messages[0], addressFreeRtrEgress, addressZeTransit, "Resv Message") {
		t.Fatal("PATH matched as the egress RESV")
	}
	hops, err := explicitRoute(messages[0].text)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Subobject Type: IPv4 prefix, length 8, Strict, 172.29.81.14/32, Flags: [none]",
		"Subobject Type: IPv4 prefix, length 8, Loose, 198.51.100.4/32, Flags: [none]",
	}
	if !slices.Equal(hops, want) {
		t.Fatalf("ERO %q, want %q", hops, want)
	}
	if _, err := explicitRoute(messages[1].text); err == nil {
		t.Fatal("a RESV has no ERO, and explicitRoute must say so")
	}
}

// labeledSample is an MPLS-labeled PATH as tcpdump -vvv prints it: the label
// stack line and the IP header line come before the addresses.
const labeledSample = `07:08:21.000000 MPLS (label 16, tc 0, [S], ttl 63)
	IP (tos 0xc0, ttl 63, id 0, offset 0, flags [none], proto RSVP (46), length 204, options (RA))
    172.29.81.3 > 10.0.14.14: 
	RSVPv1 Path Message (1), Flags: [none], length: 180, ttl: 63, checksum: 0x0
	  RSVP Hop Object (3) Flags: [reject if unknown], Class-Type: IPv4 (1), length: 12
	    Previous/Next Interface: 172.29.81.3, Logical Interface Handle: 0x00000000
`

// VALIDATES: a labeled packet's addresses are read from the line after its
// IP header. PREVENTS: the backup PATH a bypass carries being dropped from the
// capture because its second line is the IP header, not "source > target".
func TestParseCaptureLabeled(t *testing.T) {
	messages := parseCapture(labeledSample)
	if len(messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(messages))
	}
	if messages[0].source != addressZeTransit || messages[0].target != addressProtectedMP {
		t.Fatalf("labeled PATH addresses %q > %q", messages[0].source, messages[0].target)
	}
}

// VALIDATES: every scenario directory has a checker and the catalog resolves
// through Discover. PREVENTS: a scenario directory the runner would refuse.
func TestScenarioCatalog(t *testing.T) {
	if got := ScenarioNames(); !slices.Equal(got, []string{scenarioImplicitNullPop, scenarioResvErrRelayed, scenarioBackupPathToMP, scenarioFFUnknownSender, scenarioLooseExpansion, scenarioIncreaseInPlace, scenarioResvExpires, scenarioResvTearRelayed, scenarioStrictForwarded, scenarioStrictRefused}) {
		t.Fatalf("scenario names %q", got)
	}
}

// VALIDATES: a scenario's files decide each role's implementation, a role with
// no file is absent, and nodes start downstream first. PREVENTS: a Ze node
// started from a freeRouter role's files, or an ingress that signals before
// its downstream listens.
func TestScenarioPlanRolesFromFiles(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"ingress.conf", "relay-hw.txt", "relay-sw.txt", "egress.conf"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := scenarioPlan("t", interoplab.ScenarioSource{Name: "s", Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, peer := range plan.Peers {
		got = append(got, peer.Name+"="+peer.Image)
	}
	want := []string{"egress=" + imageZe, "relay=" + imageFreeRtr, "ingress=" + imageZe}
	if !slices.Equal(got, want) {
		t.Fatalf("peers %q, want %q", got, want)
	}
	if len(plan.Containers) != len(plan.Peers) {
		t.Fatalf("containers %q for %d peers", plan.Containers, len(plan.Peers))
	}
}

// VALIDATES: a freeRouter role's <role>-env.txt reaches that container as its
// environment, comments and blank lines skipped, and a line that is not
// NAME=value refuses the plan. PREVENTS: a mistyped knob that silently runs a
// scenario against an unaltered peer.
func TestScenarioPlanFreeRtrEnvironment(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"egress-hw.txt", "egress-sw.txt", "transit.conf"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := filepath.Join(directory, "egress-env.txt")
	if err := os.WriteFile(env, []byte("# knob\n\nFREERTR_ZE_RESV_RATE_AT=4:125000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := scenarioPlan("t", interoplab.ScenarioSource{Name: "s", Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	want := []interoplab.EnvironmentVariable{{Name: "FREERTR_ZE_RESV_RATE_AT", Value: "4:125000000"}}
	for _, peer := range plan.Peers {
		switch peer.Name {
		case peerEgress:
			if !slices.Equal(peer.Environment, want) {
				t.Fatalf("egress environment %v, want %v", peer.Environment, want)
			}
		case peerTransit:
			for _, variable := range peer.Environment {
				if variable.Name == "FREERTR_ZE_RESV_RATE_AT" {
					t.Fatal("the Ze transit received the freeRouter egress's knob")
				}
			}
		}
	}
	if err := os.WriteFile(env, []byte("FREERTR_ZE_RESV_FF_EXTRA_SENDER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := scenarioPlan("t", interoplab.ScenarioSource{Name: "s", Directory: directory}); err == nil {
		t.Fatal("a line that is not NAME=value was accepted")
	}
}

// TestLSPIDs proves the checker reads every LSP-ID tcpdump prints, in order,
// so the FF scenario can tell the known sender from the unknown one.
func TestLSPIDs(t *testing.T) {
	text := "\t    Source Address: 198.51.100.2, LSP-ID: 0x0001\n\t  Label Object (16)\n\t    Source Address: 198.51.100.2, LSP-ID: 0x0002\n"
	if got := lspIDs(text); !slices.Equal(got, []string{"0x0001", "0x0002"}) {
		t.Fatalf("lspIDs %q", got)
	}
	if got := lspIDs("\t  Label Object (16)\n"); got != nil {
		t.Fatalf("a message with no sender answered %q", got)
	}
}

// TestErrorSpec proves the checker reads the ERROR_SPEC code and value from
// the numbers tcpdump prints, both where tcpdump names the code and where it
// prints Admission Control failure as "unknown", and refuses a message with no
// ERROR_SPEC rather than answering an empty code.
func TestErrorSpec(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		code  string
		value string
	}{
		{"admission control printed unknown", "\t    Error Node Address: 172.29.81.2, Flags: [0x00]\n\t    Error Code: unknown (1), Unknown Error Value (2)\n", "1", "2"},
		{"routing problem named", "\t    Error Code: Routing Problem (24), Error Value: Bad Strict Node (2)\n", "24", "2"},
	}
	for _, tc := range cases {
		code, value, err := errorSpec(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if code != tc.code {
			t.Errorf("%s: code %q, want %q", tc.name, code, tc.code)
		}
		if value != tc.value {
			t.Errorf("%s: value %q, want %q", tc.name, value, tc.value)
		}
	}
	if _, _, err := errorSpec("\t  Label Object (16)\n"); err == nil {
		t.Error("a message with no ERROR_SPEC answered a code")
	}
	if _, _, err := errorSpec("\t    Error Code: garbled\n"); err == nil {
		t.Error("an ERROR_SPEC line with no numbers answered a code")
	}
}

// TestSenderIs proves the checker finds a sender in both forms tcpdump prints
// it: a PATH's SENDER_TEMPLATE and a RESV's FILTER_SPEC (lines verbatim from a
// plr-backup-path-to-egress-merge-point capture), and refuses another address,
// including one the wanted address is a prefix of.
func TestSenderIs(t *testing.T) {
	template := "\t    IPv4 Tunnel Sender Address: 172.29.81.3, LSP-ID: 0x0001\n"
	filter := "\t    Source Address: 172.29.81.3, LSP-ID: 0x0001\n"
	for _, text := range []string{template, filter} {
		if !senderIs(text, "172.29.81.3") {
			t.Errorf("sender 172.29.81.3 not found in %q", text)
		}
		if senderIs(text, "172.29.81.2") {
			t.Errorf("sender 172.29.81.2 found in %q", text)
		}
		if senderIs(text, "172.29.81.") {
			t.Errorf("a prefix of the sender matched in %q", text)
		}
	}
}

// TestIsZeResvWithFilterSpec proves the transit-loose-ero-expansion RESV wait
// accepts Ze's RESV only when tcpdump heads its sender object as an
// LSP_TUNNEL_IPv4 FILTER_SPEC (RFC 3209 Section 4.6.3.1, class 10 C-Type 7,
// headed as print-rsvp.c rsvp_obj_print prints it), and refuses the same RESV
// naming its sender with a SENDER_TEMPLATE (class 11), one with no LABEL, and
// one another node sent.
func TestIsZeResvWithFilterSpec(t *testing.T) {
	const (
		header   = "\tRSVPv1 Resv Message (2), Flags: [none], length: 132, ttl: 254, checksum: 0x0000\n"
		filter   = "\t  FilterSpec Object (10) Flags: [reject if unknown], Class-Type: Tunnel IPv4 (7), length: 12\n\t    Source Address: 172.29.81.11, LSP-ID: 0x0001\n"
		template = "\t  Sender Template Object (11) Flags: [reject if unknown], Class-Type: Tunnel IPv4 (7), length: 12\n\t    IPv4 Tunnel Sender Address: 172.29.81.11, LSP-ID: 0x0001\n"
		label    = "\t  Label Object (16) Flags: [reject if unknown], Class-Type: Label (1), length: 8\n\t    Label: 16\n"
	)
	resv := func(source, text string) rsvpMessage {
		return rsvpMessage{source: source, target: addressFreeRtrIngress, text: text}
	}
	if !isZeResvWithFilterSpec(resv(addressZeTransit, header+filter+label)) {
		t.Error("Ze's RESV with an LSP_TUNNEL_IPv4 FILTER_SPEC and a LABEL was refused")
	}
	refused := []struct {
		name    string
		message rsvpMessage
	}{
		{"a SENDER_TEMPLATE in place of the FILTER_SPEC", resv(addressZeTransit, header+template+label)},
		{"no LABEL", resv(addressZeTransit, header+filter)},
		{"another node as its source", resv(addressFreeRtrIngress, header+filter+label)},
	}
	for _, refusal := range refused {
		if isZeResvWithFilterSpec(refusal.message) {
			t.Errorf("a RESV with %s was accepted", refusal.name)
		}
	}
}

// TestResvLabels proves the checker reads the LABEL object's value as tcpdump
// prints it (print-rsvp.c, "Label: %u" under the object header) and nothing
// from another object, so egress-implicit-null-penultimate-pop can tell
// Implicit NULL from an ordinary label.
func TestResvLabels(t *testing.T) {
	text := "\t  Label Object (16) Flags: [reject if unknown], Class-Type: Label (1), length: 8\n\t    Label: 3\n" +
		"\t  Record Route Object (21) Flags: [reject if unknown], Class-Type: IPv4 (1), length: 12\n\t    Label: 99\n"
	if got := resvLabels(text); !slices.Equal(got, []string{labelImplicitNull}) {
		t.Fatalf("resvLabels %q, want [3]", got)
	}
	if got := resvLabels("\t  Session Object (1)\n"); got != nil {
		t.Fatalf("a message with no LABEL object answered %q", got)
	}
}

// TestIsPop proves the checker tells a pop from a swap in iproute2's MPLS
// table, and that a pop of another label, or toward another hop, does not count.
func TestIsPop(t *testing.T) {
	pop := "16 via inet 172.29.81.14 dev eth0 \n"
	swap := "16 as to 3 via inet 172.29.81.14 dev eth0 \n"
	other := "17 via inet 172.29.81.14 dev eth0 \n160 via inet 172.29.81.12 dev eth0 \n"
	if !isPop(pop, "16") {
		t.Errorf("pop of 16 not found in %q", pop)
	}
	if isPop(swap, "16") {
		t.Errorf("a swap counted as a pop in %q", swap)
	}
	if isPop(other, "16") {
		t.Errorf("another label or hop counted as the pop of 16 in %q", other)
	}
	if isPop(other, "160") {
		t.Errorf("a pop toward the ingress counted in %q", other)
	}
}

// TestEgressRouterLSALinked proves the PLR check reads the egress's router-LSA
// out of the reply Ze's `show ospf database | limit type router` produces, built
// here from the producer's own snapshot types so a renamed JSON key fails the test. A
// router-LSA carrying the stub alone (36 octets) is the state the lab cut the
// link in; one more link (48 octets) is what attributes the egress's eth0
// address, and another router's long LSA does not count.
func TestEgressRouterLSALinked(t *testing.T) {
	reply := func(lsas ...ospflsdb.LSASnapshot) *ospfRouterDatabase {
		t.Helper()
		encoded, err := json.Marshal(ospflsdb.Snapshot{
			Areas:      []ospflsdb.AreaSnapshot{{LSAs: lsas}},
			ASExternal: []ospflsdb.LSASnapshot{},
		})
		if err != nil {
			t.Fatal(err)
		}
		var decoded ospfRouterDatabase
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Areas == nil {
			t.Fatal("decoded ospfRouterDatabase missing areas key")
		}
		return &decoded
	}
	plr := ospflsdb.LSASnapshot{Type: "router", AdvertisingRouter: "10.0.0.3", Length: 60}
	stubOnly := ospflsdb.LSASnapshot{Type: "router", AdvertisingRouter: addressProtectedMP, Length: 36}
	linked := ospflsdb.LSASnapshot{Type: "router", AdvertisingRouter: addressProtectedMP, Length: routerLSAWithLinkOctets}
	if egressRouterLSALinked(reply(plr, stubOnly)) {
		t.Error("an egress router-LSA with its stub alone counted as linked")
	}
	if egressRouterLSALinked(reply(plr)) {
		t.Error("another router's router-LSA counted as the egress's")
	}
	if !egressRouterLSALinked(reply(plr, linked)) {
		t.Error("the egress router-LSA with its point-to-point link was not found")
	}
}

// TestUpstreamRefreshHandled proves the PLR check gives its verdict on the
// ingress's PATH refresh of the protected LSP only after enough refreshes, and
// that only a Routing Problem PathErr for that LSP is the refusal. The Notify
// "Tunnel locally repaired" for it (RFC 4090 Section 6.5.1) and a Routing
// Problem for a new LSP-ID, both captured in the green lab run, are not.
func TestUpstreamRefreshHandled(t *testing.T) {
	newLSP := "Tunnel Sender Address: " + addressZeIngress + ", LSP-ID: 0x0002\n"
	refresh := rsvpMessage{source: addressZeIngress, target: addressProtectedMP, text: "RSVPv1 Path Message (1)\n" + protectedTunnel + "\n" + protectedLSP + "\n"}
	notify := rsvpMessage{source: addressZeTransit, target: addressZeIngress, text: "RSVPv1 PathErr Message (3)\n" + protectedTunnel + "\nError Code: Notify Error (25)\n" + protectedLSP + "\n"}
	refusal := rsvpMessage{source: addressZeTransit, target: addressZeIngress, text: "RSVPv1 PathErr Message (3)\n" + protectedTunnel + "\nError Code: Routing Problem (24)\n" + protectedLSP + "\n"}
	newRefused := rsvpMessage{source: addressZeTransit, target: addressZeIngress, text: "RSVPv1 PathErr Message (3)\n" + protectedTunnel + "\nError Code: Routing Problem (24)\n" + newLSP}
	otherTunnel := rsvpMessage{source: addressZeTransit, target: addressZeIngress, text: "RSVPv1 PathErr Message (3)\nTunnel ID: 0x0002\nError Code: Routing Problem (24)\n" + protectedLSP + "\n"}
	handled, refused := upstreamRefreshHandled([]rsvpMessage{refresh, notify, otherTunnel, newRefused, refresh})
	if handled {
		t.Error("a verdict was given before enough refreshes")
	}
	if refused != nil {
		t.Errorf("a PathErr that is not the refusal was taken as one: %q", refused.text)
	}
	handled, refused = upstreamRefreshHandled([]rsvpMessage{refresh, notify, refresh, newRefused, refresh})
	if !handled {
		t.Error("no verdict after the refreshes")
	}
	if refused != nil {
		t.Errorf("a refusal was reported with none captured: %q", refused.text)
	}
	handled, refused = upstreamRefreshHandled([]rsvpMessage{refresh, refusal})
	if !handled {
		t.Error("the PLR's refusal gave no verdict")
	}
	if refused == nil {
		t.Fatal("the PLR's Routing Problem PathErr for the protected LSP was not returned")
	}
}
