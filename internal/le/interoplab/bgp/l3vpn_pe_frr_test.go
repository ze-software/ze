package bgp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	buildvpp "github.com/ze-software/ze/internal/le/build/vpp"
	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: spec-vrf-8b-l3vpn-pe AC-4 -- both l3vpn-pe-frr and l3vpn-pe-vpp-frr
// are discovered, registered in checkers(), declare iface-vrf + mpls kernel
// capabilities, and l3vpn-pe-vpp-frr declares its pure L2 VLAN link.
// PREVENTS: silent scenario omission from suite discovery or running L3VPN PE
// interop on a host kernel lacking VRF/MPLS support.
func TestL3VPNPEScenariosRegisteredAndCapable(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout root: %v", err)
	}
	dir := filepath.Join(root, filepath.FromSlash(scenarioDirectory))
	allCheckers := checkers()

	for _, scenario := range []string{l3vpnPEFRRScenario, l3vpnPEVPPFRRScenario} {
		sources, discErr := interoplab.Discover(dir, scenario, allCheckers)
		if discErr != nil {
			t.Fatalf("Discover(%s): %v", scenario, discErr)
		}
		if len(sources) != 1 || sources[0].Name != scenario {
			t.Fatalf("Discover(%s) = %+v, want single scenario %q", scenario, sources, scenario)
		}
		caps := scenarioKernelCapabilities[scenario]
		for _, want := range []string{kernelCapIfaceVRF, kernelCapMPLS} {
			if !slices.Contains(caps, want) {
				t.Errorf("scenario %s missing kernel capability %q (got %v)", scenario, want, caps)
			}
		}
	}

	links := linkDeclarations[l3vpnPEVPPFRRScenario]
	if len(links) != 1 {
		t.Fatalf("%s links = %+v, want 1 VLAN link", l3vpnPEVPPFRRScenario, links)
	}
	if links[0].Name != l3vpnVPPBackboneLinkName || links[0].VLAN != l3vpnVPPBackboneVLAN {
		t.Errorf("%s link = %+v, want name=%q vlan=%d", l3vpnPEVPPFRRScenario, links[0], l3vpnVPPBackboneLinkName, l3vpnVPPBackboneVLAN)
	}
	if !slices.Equal(links[0].Members, []string{"ze", peerFRR}) {
		t.Errorf("%s link members = %v, want [ze %s]", l3vpnPEVPPFRRScenario, links[0].Members, peerFRR)
	}
}

// VALIDATES: spec-vrf-8b-l3vpn-pe AC-4 -- suiteFor resolves
// buildvpp.DeploymentImageName only when a VPP scenario is selected, so
// non-VPP scenarios never build or pull the VPP image.
// PREVENTS: general BGP or kernel L3VPN interop runs pulling/building VPP.
func TestVPPDeploymentImageResolvedOnDemandOnly(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout root: %v", err)
	}

	hasVPPImage := func(suite interoplab.Suite) (interoplab.ImageBuild, bool) {
		for _, img := range suite.Images {
			if img.Name == buildvpp.DeploymentImageName {
				return img, true
			}
		}
		return interoplab.ImageBuild{}, false
	}

	for _, nonVPP := range []string{l3vpnPEFRRScenario, "bgp-vpn-frr"} {
		suite, suiteErr := suiteFor(root, Options{Scenario: nonVPP, NoBuild: true})
		if suiteErr != nil {
			t.Fatalf("suiteFor(%s): %v", nonVPP, suiteErr)
		}
		if img, found := hasVPPImage(suite); found {
			t.Fatalf("suiteFor(%s) unexpectedly included VPP image %+v", nonVPP, img)
		}
	}

	vppSuite, err := suiteFor(root, Options{Scenario: l3vpnPEVPPFRRScenario, NoBuild: true})
	if err != nil {
		t.Fatalf("suiteFor(%s): %v", l3vpnPEVPPFRRScenario, err)
	}
	img, found := hasVPPImage(vppSuite)
	if !found {
		t.Fatalf("suiteFor(%s) omitted %q", l3vpnPEVPPFRRScenario, buildvpp.DeploymentImageName)
	}
	if img.Required {
		t.Errorf("%s VPP image Required = true, want false (optional per-scenario)", l3vpnPEVPPFRRScenario)
	}
	if !img.Cache {
		t.Errorf("%s VPP image Cache = false, want true", l3vpnPEVPPFRRScenario)
	}
}

// VALIDATES: prepareL3VPNPEFRRPeers grants FRR writable net sysctls, MPLS
// platform_labels + forwarding sysctls, and VRF red/blue Prestart commands, and
// refuses a scenario missing the frr peer.
func TestPrepareL3VPNPEFRRPeers(t *testing.T) {
	prep, ok := rootedPeerPreparations[l3vpnPEFRRScenario]
	if !ok {
		t.Fatalf("%s has no registered rooted peer preparation", l3vpnPEFRRScenario)
	}
	const fakeRoot = "/checkout"
	peers, err := prep([]interoplab.PeerConfig{
		{Name: "ze"},
		{Name: peerFRR},
	}, fakeRoot, "")
	if err != nil {
		t.Fatalf("prepareL3VPNPEFRRPeers: %v", err)
	}
	frr := peers[1]
	if !frr.WritableNetSysctl {
		t.Error("FRR peer WritableNetSysctl = false, want true")
	}
	wantLeBin := stagedLePath(fakeRoot)
	if !slices.Contains(frr.Mounts, interoplab.Mount{Source: wantLeBin, Target: l3vpnLeBinaryTarget, ReadOnly: true}) {
		t.Errorf("frr.Mounts = %+v, missing staged le mount %q", frr.Mounts, wantLeBin)
	}
	joinedArgs := strings.Join(frr.Arguments, " ")
	for _, wantSysctl := range []string{
		"--sysctl net.mpls.platform_labels=1048575",
		"--sysctl net.mpls.conf.lo.input=1",
		"--sysctl net.ipv4.ip_forward=1",
		"--sysctl net.ipv4.conf.all.rp_filter=0",
		"--sysctl net.ipv6.conf.all.forwarding=1",
	} {
		if !strings.Contains(joinedArgs, wantSysctl) {
			t.Errorf("FRR arguments %q missing %q", joinedArgs, wantSysctl)
		}
	}
	for _, wantCmd := range []string{
		"sysctl -w net.mpls.conf.eth0.input=1",
		"ip link add red type vrf table 1001",
		"ip link add blue type vrf table 1002",
		l3vpnRedFRRV4CIDR,
		l3vpnOverlapFRRV6CIDR,
	} {
		if !strings.Contains(frr.Prestart, wantCmd) {
			t.Errorf("FRR Prestart missing %q:\n%s", wantCmd, frr.Prestart)
		}
	}

	if _, missingErr := prep([]interoplab.PeerConfig{{Name: "ze"}}, fakeRoot, ""); missingErr == nil {
		t.Fatal("prepareL3VPNPEFRRPeers accepted peers without frr")
	}
	if _, missingRoot := prep([]interoplab.PeerConfig{{Name: "ze"}, {Name: peerFRR}}, "", ""); missingRoot == nil {
		t.Fatal("prepareL3VPNPEFRRPeers accepted empty root")
	}
}

// VALIDATES: prepareL3VPNPEVPPFRRPeers configures the VPP deployment container
// with tun/vhost-net devices, NET_ADMIN, writable net sysctls, staged ze mount,
// vpp-startup.conf mount, VPP daemon + host-eth1 prestart, and FRR VRFs on eth1.
func TestPrepareL3VPNPEVPPFRRPeers(t *testing.T) {
	prep, ok := rootedPeerPreparations[l3vpnPEVPPFRRScenario]
	if !ok {
		t.Fatalf("%s has no registered rooted peer preparation", l3vpnPEVPPFRRScenario)
	}
	const fakeRoot = "/checkout"
	const fakeRendered = "/tmp/rendered/l3vpn-pe-vpp-frr"

	peers, err := prep([]interoplab.PeerConfig{
		{Name: "ze", Prestart: "ip link add link eth0 name eth1 type vlan id 103\n"},
		{Name: peerFRR},
	}, fakeRoot, fakeRendered)
	if err != nil {
		t.Fatalf("prepareL3VPNPEVPPFRRPeers: %v", err)
	}
	ze := peers[0]
	if ze.Image != buildvpp.DeploymentImageName {
		t.Errorf("ze.Image = %q, want %q", ze.Image, buildvpp.DeploymentImageName)
	}
	if !slices.Equal(ze.Devices, []string{"/dev/net/tun", "/dev/vhost-net"}) {
		t.Errorf("ze.Devices = %v, want [/dev/net/tun /dev/vhost-net]", ze.Devices)
	}
	if !slices.Contains(ze.Capabilities, capabilityNetAdmin) {
		t.Errorf("ze.Capabilities = %v, missing %s", ze.Capabilities, capabilityNetAdmin)
	}
	if !ze.WritableNetSysctl {
		t.Error("ze.WritableNetSysctl = false, want true")
	}
	memlockAt := slices.Index(ze.Arguments, l3vpnVPPMemlockFlag)
	if memlockAt < 0 {
		t.Fatalf("ze.Arguments = %v, missing %s %s", ze.Arguments, l3vpnVPPMemlockFlag, l3vpnVPPMemlockLimit)
	}
	if memlockAt+1 >= len(ze.Arguments) {
		t.Fatalf("ze.Arguments = %v, missing value after %s", ze.Arguments, l3vpnVPPMemlockFlag)
	}
	if ze.Arguments[memlockAt+1] != l3vpnVPPMemlockLimit {
		t.Errorf("ze.Arguments memlock = %q, want %q", ze.Arguments[memlockAt+1], l3vpnVPPMemlockLimit)
	}
	wantZeBin := interoplab.StagedZePath(fakeRoot, LabBinaries())
	if !slices.Contains(ze.Mounts, interoplab.Mount{Source: wantZeBin, Target: l3vpnVPPZeBinaryTarget, ReadOnly: true}) {
		t.Errorf("ze.Mounts = %+v, missing staged ze mount %q", ze.Mounts, wantZeBin)
	}
	wantStartup := filepath.Join(fakeRendered, vppStartupConfigFile)
	if !slices.Contains(ze.Mounts, interoplab.Mount{Source: wantStartup, Target: l3vpnVPPMountedStartup, ReadOnly: true}) {
		t.Errorf("ze.Mounts = %+v, missing startup.conf mount %q", ze.Mounts, wantStartup)
	}
	if !slices.Equal(ze.Command, []string{"start", l3vpnVPPZeRunConfig}) {
		t.Errorf("ze.Command = %v, want [start %s]", ze.Command, l3vpnVPPZeRunConfig)
	}
	for _, wantPre := range []string{
		"/usr/bin/vpp -c /etc/vpp/startup.conf",
		"vppctl -s /run/vpp/cli.sock create host-interface name eth1",
		"vppctl -s /run/vpp/cli.sock set interface state host-eth1 up",
	} {
		if !strings.Contains(ze.Prestart, wantPre) {
			t.Errorf("ze.Prestart missing %q:\n%s", wantPre, ze.Prestart)
		}
	}
	vlanPos := strings.Index(ze.Prestart, "type vlan id 103")
	hostPos := strings.Index(ze.Prestart, "create host-interface name eth1")
	if vlanPos < 0 || hostPos < 0 || vlanPos > hostPos {
		t.Errorf("ze.Prestart created host-interface before VLAN link (vlan=%d, host=%d):\n%s", vlanPos, hostPos, ze.Prestart)
	}

	frr := peers[1]
	if !frr.WritableNetSysctl {
		t.Error("FRR peer WritableNetSysctl = false, want true")
	}
	wantLeBin := stagedLePath(fakeRoot)
	if !slices.Contains(frr.Mounts, interoplab.Mount{Source: wantLeBin, Target: l3vpnLeBinaryTarget, ReadOnly: true}) {
		t.Errorf("frr.Mounts = %+v, missing staged le mount %q", frr.Mounts, wantLeBin)
	}
	for _, wantPre := range []string{
		"10.100.0.3/24 dev eth1",
		"0x8946",
		"sysctl -w net.mpls.conf.eth1.input=1",
		"ip link add blue type vrf table 1002",
	} {
		if !strings.Contains(frr.Prestart, wantPre) {
			t.Errorf("FRR Prestart missing %q:\n%s", wantPre, frr.Prestart)
		}
	}
	if !slices.ContainsFunc(ze.DiagnosticCommands, func(cmd []string) bool {
		return slices.Equal(cmd, []string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, "errors"})
	}) {
		t.Errorf("ze.DiagnosticCommands missing `vppctl show errors`: %+v", ze.DiagnosticCommands)
	}

	if _, missingRoot := prep([]interoplab.PeerConfig{{Name: "ze"}, {Name: peerFRR}}, "", fakeRendered); missingRoot == nil {
		t.Fatal("prepareL3VPNPEVPPFRRPeers accepted empty root")
	}
}

// VALIDATES: checker JSON and vppctl validators verify positive states and reject
// missing OpPop labels, missing DEAG target, wrong-block MPLS hits, and leaks.
func TestL3VPNCheckerPredicates(t *testing.T) {
	if err := requireZeLDPNeighborOperational(`[{"lsr-id":"10.255.0.3","transport-address":"172.30.0.3","state":"OPERATIONAL"}]`, "172.30.0.3"); err != nil {
		t.Errorf("requireZeLDPNeighborOperational valid failed: %v", err)
	}
	if err := requireZeLDPNeighborOperational(`[{"lsr-id":"10.255.0.3","transport-address":"172.30.0.3","state":"INITIALIZED"}]`, "172.30.0.3"); err == nil {
		t.Error("requireZeLDPNeighborOperational accepted non-OPERATIONAL state")
	}

	if err := requireFRRBGPNeighborEstablished(`{"10.255.0.2":{"bgpState":"Established"}}`, "10.255.0.2"); err != nil {
		t.Errorf("requireFRRBGPNeighborEstablished valid failed: %v", err)
	}
	if err := requireFRRBGPNeighborEstablished(`{"10.255.0.2":{"bgpState":"Active"}}`, "10.255.0.2"); err == nil {
		t.Error("requireFRRBGPNeighborEstablished accepted Active neighbor")
	}

	zePeerOK := `[{"name":"frr","address":"10.255.0.3","peer-state":"established","capabilities":{"families":["ipv4/mpls-vpn","ipv6/mpls-vpn"]}}]`
	if err := requireZeVPNPeerEstablished(zePeerOK, "10.255.0.3"); err != nil {
		t.Errorf("requireZeVPNPeerEstablished valid failed: %v", err)
	}
	zePeerNoV6 := `[{"name":"frr","address":"10.255.0.3","peer-state":"established","capabilities":{"families":["ipv4/mpls-vpn"]}}]`
	if err := requireZeVPNPeerEstablished(zePeerNoV6, "10.255.0.3"); err == nil {
		t.Error("requireZeVPNPeerEstablished accepted peer without ipv6/mpls-vpn")
	}

	fwdOK := `[` +
		`{"in-label":16,"operation":"pop","fec":"10.255.0.2/32"},` +
		`{"in-label":100000,"table-id":1001,"operation":"pop","fec":"0.0.0.0/0"},` +
		`{"in-label":100001,"table-id":1001,"operation":"pop","fec":"::/0"},` +
		`{"in-label":100002,"table-id":1002,"operation":"pop","fec":"0.0.0.0/0"},` +
		`{"in-label":100003,"table-id":1002,"operation":"pop","fec":"::/0"}` +
		`]`
	labels, err := requireZeMPLSForwardingL3VPN(fwdOK, 1001, 1002)
	if err != nil {
		t.Fatalf("requireZeMPLSForwardingL3VPN valid failed: %v", err)
	}
	if !slices.Equal(labels.redPop, []int{100000, 100001}) || !slices.Equal(labels.bluePop, []int{100002, 100003}) {
		t.Errorf("parsed OpPop labels = %+v, want red=[100000 100001] blue=[100002 100003]", labels)
	}
	fwdMissingRedV6 := `[{"in-label":16,"operation":"pop"},{"in-label":100000,"table-id":1001,"operation":"pop"},{"in-label":100002,"table-id":1002,"operation":"pop"},{"in-label":100003,"table-id":1002,"operation":"pop"}]`
	if _, missingErr := requireZeMPLSForwardingL3VPN(fwdMissingRedV6, 1001, 1002); missingErr == nil {
		t.Error("requireZeMPLSForwardingL3VPN accepted VRF red with only one AF OpPop label")
	}

	deagOK := "100000:eos/0 fib:0\n  unicast-ip4-chain\n    dpo-load-balance: [proto:ip4]\n      [0] ip4 deag-in-table:1001\n"
	if err := requireVPPDEAGEntry(deagOK, "100000"); err != nil {
		t.Errorf("requireVPPDEAGEntry valid failed: %v", err)
	}
	if err := requireVPPDEAGEntry("100000:eos/0 fib:0\n  drop\n", "100000"); err == nil {
		t.Error("requireVPPDEAGEntry accepted non-DEAG MPLS entry")
	}

	vppFibOK := "10.201.2.0/24\n  unicast-ip4-chain\n    mpls-label[0]:24\n10.99.2.0/24\n  unicast-ip4-chain\n    mpls-label[0]:25\n"
	if err := requireVPPFIBRouteMPLS(vppFibOK, "1001", "10.201.2.0/24", "10.202.2.0/24"); err != nil {
		t.Errorf("requireVPPFIBRouteMPLS valid failed: %v", err)
	}
	// First entry lacks mpls while next sibling carries mpls: block-scoped check must reject.
	vppFibFalsePos := "10.201.2.0/24\n  unicast-ip4-chain\n    dpo-drop\n10.99.2.0/24\n  unicast-ip4-chain\n    mpls-label[0]:25\n"
	if err := requireVPPFIBRouteMPLS(vppFibFalsePos, "1001", "10.201.2.0/24", "10.202.2.0/24"); err == nil {
		t.Error("requireVPPFIBRouteMPLS accepted unlabeled target followed by labeled sibling")
	}
	if err := requireVPPFIBRouteMPLS(vppFibOK+"10.202.2.0/24\n  mpls-label[0]:99\n", "1001", "10.201.2.0/24", "10.202.2.0/24"); err == nil {
		t.Error("requireVPPFIBRouteMPLS accepted cross-VRF route leak")
	}

	if err := requireKernelVRFRouteMPLS("10.201.2.0/24 encap mpls 80 via inet 172.30.0.3 dev eth0 proto 186\n", "red", "10.201.2.0/24", "10.202.2.0/24"); err != nil {
		t.Errorf("requireKernelVRFRouteMPLS valid failed: %v", err)
	}
	if err := requireKernelVRFRouteMPLS("10.201.2.0/24 via 172.30.0.3 dev eth0\n", "red", "10.201.2.0/24", "10.202.2.0/24"); err == nil {
		t.Error("requireKernelVRFRouteMPLS accepted unencapsulated route")
	}
	if err := requireFRRVRFTableRoutes(`{"routes":{"10.201.1.0/24":[{"valid":true}],"10.99.1.0/24":[{"valid":true}]}}`, "red", "10.201.1.0/24", "10.202.1.0/24"); err != nil {
		t.Errorf("requireFRRVRFTableRoutes valid failed: %v", err)
	}
	if err := requireFRRVRFTableRoutes(`{"routes":{"10.201.1.0/24":[{"valid":false}]}}`, "red", "10.201.1.0/24", "10.202.1.0/24"); err == nil {
		t.Error("requireFRRVRFTableRoutes accepted invalid path without best path")
	}
	if err := requireFRRVRFTableRoutes(`{"routes":{"10.201.1.0/24":[{"valid":true}],"10.202.1.0/24":[{"valid":true}]}}`, "red", "10.201.1.0/24", "10.202.1.0/24"); err == nil {
		t.Error("requireFRRVRFTableRoutes accepted sibling VRF prefix leak")
	}
	ldpActive := "ipv4 10.255.0.2/32        10.255.0.2      16          16                yes\n"
	if err := requireFRRLDPBindingInUse(ldpActive, "10.255.0.2/32"); err != nil {
		t.Errorf("requireFRRLDPBindingInUse active failed: %v", err)
	}
	ldpInactive := "ipv4 10.255.0.2/32        10.255.0.2      16          16                no\n"
	if err := requireFRRLDPBindingInUse(ldpInactive, "10.255.0.2/32"); err == nil {
		t.Error("requireFRRLDPBindingInUse accepted inactive binding")
	}
	zebraRecursive := "B>  10.201.1.0/24 [200/0] via 10.255.0.2 (vrf default), label 100002, 00:00:05\n" +
		"  *                       via 172.30.1.2, eth0 (vrf default), label 16/100002\n"
	if err := requireFRRZebraRouteInstalled(zebraRecursive, "10.201.1.0/24"); err != nil {
		t.Errorf("requireFRRZebraRouteInstalled recursive failed: %v", err)
	}
	zebraDirect := "B>* fd00:201:1::/64 [200/0] via fd00:1e:1::2, eth0, label 16/100003\n"
	if err := requireFRRZebraRouteInstalled(zebraDirect, "fd00:201:1::/64"); err != nil {
		t.Errorf("requireFRRZebraRouteInstalled direct failed: %v", err)
	}
	zebraRejected := "B>r fd00:201:1::/64 [200/0] via ::ffff:10.255.0.2 (recursive), label 100003\n" +
		"  r                           via 172.30.1.2, eth0, label 16/100003\n"
	if err := requireFRRZebraRouteInstalled(zebraRejected, "fd00:201:1::/64"); err == nil {
		t.Error("requireFRRZebraRouteInstalled accepted rejected route")
	}
}
