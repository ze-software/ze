// Design: docs/architecture/testing/interop.md -- VPP v26.06 L3VPN PE peer preparation and on-demand image resolution.
// Related: register_l3vpn_pe_vpp_frr.go -- link, capability, and peer preparation registration.
// Related: check_l3vpn_pe_vpp_frr.go -- VPP DEAG/push FIB and end-to-end packet checks.
package bgp

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	buildvpp "github.com/ze-software/ze/internal/le/build/vpp"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	l3vpnVPPBackboneDev     = "eth1"
	l3vpnVPPBackboneZeIP    = "10.100.0.10"
	l3vpnVPPBackboneFRRIP   = "10.100.0.3"
	l3vpnVPPBackboneFRRCIDR = "10.100.0.3/24"
	l3vpnVPPBackboneFRRV6   = "fd00:100::3/64"
	l3vpnVPPCLISocket       = "/run/vpp/cli.sock"
	l3vpnVPPAPISocket       = "/run/vpp/api.sock"
	l3vpnVPPMountedStartup  = "/etc/vpp/startup.conf"
	l3vpnVPPZeBinaryTarget  = "/usr/local/bin/ze"
	l3vpnVPPZeRunDir        = "/run/ze"
	l3vpnVPPZeRunConfig     = "/run/ze/ze.conf"
	l3vpnVPPLogFile         = "/var/log/vpp/vpp.log"
	l3vpnVPPStdoutLogFile   = "/var/log/vpp/stdout.log"
	l3vpnVPPBin             = "/usr/bin/vpp"
	l3vpnVPPCtlBin          = "vppctl"
	l3vpnVPPMemlockFlag     = "--ulimit"
	l3vpnVPPMemlockLimit    = "memlock=536870912:536870912"
	vppCommandFIB           = "fib"
	vppFamilyIP6            = "ip6"
)

// vppDeploymentImages resolves the cached VPP v26.06 deployment image only
// when a selected scenario uses VPP. Non-VPP runs never pull or build it.
func vppDeploymentImages(root string, sources []interoplab.ScenarioSource) ([]interoplab.ImageBuild, error) {
	for _, source := range sources {
		if source.Name != l3vpnPEVPPFRRScenario && !regularFile(filepath.Join(source.Directory, vppStartupConfigFile)) {
			continue
		}
		images, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, []string{buildvpp.DeploymentImageName})
		if err != nil {
			return nil, err
		}
		for index := range images {
			images[index].Required = false
		}
		return images, nil
	}
	return nil, nil
}

// prepareL3VPNPEVPPFRRPeers prepares the VPP PE container and FRR peer for
// l3vpn-pe-vpp-frr. Prestart starts VPP, attaches host-eth1 on the VLAN link,
// copies ze.conf to /run/ze/ze.conf, and hands PID 1 to `ze`.
func prepareL3VPNPEVPPFRRPeers(peers []interoplab.PeerConfig, root, rendered string) ([]interoplab.PeerConfig, error) {
	zeAt := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if zeAt < 0 {
		return peers, errors.New(l3vpnPEVPPFRRScenario + " starts no ze peer to host VPP")
	}
	frrAt := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if frrAt < 0 {
		return peers, errors.New(l3vpnPEVPPFRRScenario + " starts no frr peer to configure VRFs " + l3vpnRedName + " and " + l3vpnBlueName)
	}
	if strings.TrimSpace(root) == "" {
		return peers, errors.New(l3vpnPEVPPFRRScenario + " requires a non-empty checkout root to mount staged ze")
	}
	stagedZe := interoplab.StagedZePath(root, LabBinaries())
	if stagedZe == "" {
		return peers, errors.New(l3vpnPEVPPFRRScenario + " could not resolve staged ze binary path")
	}
	stagedLe := stagedLePath(root)
	if stagedLe == "" {
		return peers, errors.New(l3vpnPEVPPFRRScenario + " could not resolve staged le binary path")
	}
	startupSource := filepath.Join(rendered, vppStartupConfigFile)

	zePeer := &peers[zeAt]
	zePeer.Image = buildvpp.DeploymentImageName
	zePeer.Devices = appendDevices(zePeer.Devices, "/dev/net/tun", "/dev/vhost-net")
	if !slices.Contains(zePeer.Capabilities, capabilityNetAdmin) {
		zePeer.Capabilities = append(zePeer.Capabilities, capabilityNetAdmin)
	}
	if !hasSecurityOpt(zePeer.Arguments) {
		zePeer.WritableNetSysctl = true
	}
	zePeer.Mounts = append(slices.Clone(zePeer.Mounts),
		interoplab.Mount{Source: stagedZe, Target: l3vpnVPPZeBinaryTarget, ReadOnly: true},
		interoplab.Mount{Source: startupSource, Target: l3vpnVPPMountedStartup, ReadOnly: true},
	)
	zePeer.Arguments = append(stripEntrypointArguments(zePeer.Arguments),
		l3vpnVPPMemlockFlag, l3vpnVPPMemlockLimit, dockerEntrypointFlag, l3vpnVPPZeBinaryTarget)
	zePeer.Command = []string{niBGPZeStartVerb, l3vpnVPPZeRunConfig}
	if zePeer.Prestart != "" {
		if !strings.HasSuffix(zePeer.Prestart, "\n") {
			zePeer.Prestart += "\n"
		}
	}
	zePeer.Prestart += l3vpnVPPPrestartScript()
	zePeer.LogFiles = append(slices.Clone(zePeer.LogFiles), l3vpnVPPLogFile, l3vpnVPPStdoutLogFile)
	zePeer.DiagnosticCommands = append(slices.Clone(zePeer.DiagnosticCommands),
		[]string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, "interface"},
		[]string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, "errors"},
		[]string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, "mpls", vppCommandFIB},
		[]string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, "ip", vppCommandFIB, ipOptionTable, l3vpnRedTable},
		[]string{l3vpnVPPCtlBin, "-s", l3vpnVPPCLISocket, ipActionShow, vppFamilyIP6, vppCommandFIB, ipOptionTable, l3vpnRedTable},
	)

	frrPeer := &peers[frrAt]
	frrPeer.WritableNetSysctl = true
	frrPeer.Arguments = append(slices.Clone(frrPeer.Arguments), l3vpnMPLSSysctlArguments()...)
	frrPeer.Mounts = append(slices.Clone(frrPeer.Mounts),
		interoplab.Mount{Source: stagedLe, Target: l3vpnLeBinaryTarget, ReadOnly: true},
	)
	if frrPeer.Prestart != "" {
		if !strings.HasSuffix(frrPeer.Prestart, "\n") {
			frrPeer.Prestart += "\n"
		}
	}
	frrPeer.Prestart += "ip -4 address add " + l3vpnVPPBackboneFRRCIDR + " dev " + l3vpnVPPBackboneDev + "\n" +
		"ip -6 address add " + l3vpnVPPBackboneFRRV6 + " dev " + l3vpnVPPBackboneDev + " nodad\n" +
		l3vpnFRRDisableTXOffloadScript(containerInterface, l3vpnVPPBackboneDev) +
		l3vpnFRRVRFPrestart(l3vpnVPPBackboneDev)

	return peers, nil
}

func l3vpnVPPPrestartScript() string {
	var script textbuf.Buffer
	script.Str("mkdir -p /run/vpp /var/log/vpp ").Str(l3vpnVPPZeRunDir).Str(" /etc/ze\n").
		Str("cp ").Str(zeMountedConfig).Byte(' ').Str(l3vpnVPPZeRunConfig).Byte('\n').
		Str(l3vpnVPPBin).Str(" -c ").Str(l3vpnVPPMountedStartup).Str(" > ").Str(l3vpnVPPStdoutLogFile).Str(" 2>&1 &\n").
		Str("i=0\n").
		Str("while [ ! -S ").Str(l3vpnVPPAPISocket).Str(" ] || [ ! -S ").Str(l3vpnVPPCLISocket).Str(" ]; do\n").
		Str("  i=$((i + 1))\n").
		Str("  if [ \"$i\" -ge 150 ]; then\n").
		Str("    echo \"vpp sockets did not become ready\" >&2\n").
		Str("    cat ").Str(l3vpnVPPLogFile).Str(" >&2 || true\n").
		Str("    exit 1\n").
		Str("  fi\n").
		Str("  sleep 0.2\n").
		Str("done\n").
		Str("chmod 0666 ").Str(l3vpnVPPAPISocket).Byte('\n').
		Str(l3vpnVPPCtlBin).Str(" -s ").Str(l3vpnVPPCLISocket).Str(" create host-interface name ").Str(l3vpnVPPBackboneDev).Byte('\n').
		Str(l3vpnVPPCtlBin).Str(" -s ").Str(l3vpnVPPCLISocket).Str(" set interface state host-").Str(l3vpnVPPBackboneDev).Str(" up\n")
	return script.String()
}

// l3vpnFRRDisableTXOffloadScript disables TX checksum, SG, TSO, and GSO
// offloads on Docker veth/VLAN devices via SIOCETHTOOL (0x8946). Linux
// mpls_xmit preserves CHECKSUM_PARTIAL on veth devices advertising hardware
// checksum offload; VPP af_packet does not resolve checksum offloads inside
// 0x8847 MPLS frames, causing ip4-local to drop MPLS-encapsulated BGP TCP
// packets with "bad tcp checksum".
func l3vpnFRRDisableTXOffloadScript(devs ...string) string {
	var script textbuf.Buffer
	script.Str("python3 -c 'import array,fcntl,socket,struct; s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)\n")
	script.Str("for d in (")
	for i, dev := range devs {
		if i > 0 {
			script.Byte(',')
		}
		script.Byte('"').Str(dev).Byte('"')
	}
	script.Str(",):\n")
	script.Str("  for c in (0x17,0x19,0x1f,0x24):\n")
	script.Str("    b=array.array(\"I\",[c,0]); fcntl.ioctl(s.fileno(),0x8946,struct.pack(\"16sP16x\",d.encode(),b.buffer_info()[0]))\n")
	script.Str("'\n")
	return script.String()
}

func appendDevices(existing []string, extras ...string) []string {
	out := slices.Clone(existing)
	for _, dev := range extras {
		if !slices.Contains(out, dev) {
			out = append(out, dev)
		}
	}
	return out
}

func hasSecurityOpt(arguments []string) bool {
	for _, arg := range arguments {
		if arg == "--security-opt" {
			return true
		}
		if strings.HasPrefix(arg, "--security-opt=") {
			return true
		}
	}
	return false
}

func stripEntrypointArguments(arguments []string) []string {
	out := make([]string, 0, len(arguments))
	for i := 0; i < len(arguments); i++ {
		arg := arguments[i]
		if arg == dockerEntrypointFlag && i+1 < len(arguments) {
			i++
			continue
		}
		if strings.HasPrefix(arg, dockerEntrypointFlag+"=") {
			continue
		}
		out = append(out, arg)
	}
	return out
}
