// Design: docs/architecture/testing/interop.md -- real-VPP Docker + FRR 10.7.1 interop harness for failure lifecycle proofs.
// Related: report.go -- scenario registry and report types.
// Related: docker_lab.go -- shared container lab lifecycle, artifact build, and Ze control.

package vpplifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	frrPullTimeout      = 5 * time.Minute
	frrReadyTimeout     = 60 * time.Second
	frrStartupMarker    = "frr.go"
	frrExtStartupMarker = "frr-ext.go"
	vtyshConfContent    = "service integrated-vtysh-config\n"
	frrDaemonsContent   = "zebra=yes\nbgpd=yes\nospfd=yes\nospf6d=yes\nisisd=yes\nldpd=yes\nbfdd=yes\n" +
		"ripd=no\nripngd=no\npimd=no\npim6d=no\nnhrpd=no\neigrpd=no\nbabeld=no\n" +
		"sharpd=no\npbrd=no\nfabricd=no\nvrrpd=no\npathd=no\n"
	frrIfaceEventLogName   = "iface-events.jsonl"
	frrVPPEventLogName     = "vpp-events.jsonl"
	frrStateOperational    = "OPERATIONAL"
	frrBGPStateEstablished = "Established"
)

type frrLab struct {
	*execLab
	frr     string
	frrExt  string
	started []string
}

func ensureFRRImage(ctx context.Context, docker *interoplab.Docker, progress func(string)) error {
	present, err := docker.ImagePresent(ctx, interoplab.FRRImage)
	if err != nil {
		return err
	}
	if present {
		return nil
	}
	if progress != nil {
		progress("pulling " + interoplab.FRRImage + "...")
	}
	if err := docker.Pull(ctx, interoplab.FRRImage, frrPullTimeout); err != nil {
		return opererr.Wrap(err,
			"unable to pull pinned FRR image "+interoplab.FRRImage,
			"Pull or cache "+interoplab.FRRImage+" inside the Docker daemon before running FRR scenarios.",
			"docker pull "+interoplab.FRRImage)
	}
	return nil
}

func newFRRLab(ctx context.Context, root string, artifacts *builtArtifacts, scenario string, progress func(string)) (*frrLab, error) {
	base, err := newExecLab(ctx, root, artifacts, scenario, progress)
	if err != nil {
		return nil, err
	}
	base.ifaceEventLog = filepath.Join(base.work, frrIfaceEventLogName)
	return &frrLab{
		execLab: base,
		frr:     "ze-vpplife-" + scenario + "-frr-" + strconv.Itoa(os.Getpid()),
		frrExt:  "ze-vpplife-" + scenario + "-frrext-" + strconv.Itoa(os.Getpid()),
	}, nil
}

func (l *frrLab) startContainers(frrConf string, links int) (cleanup func() string, err error) {
	l.started = make([]string, 0, 3)
	cleanup = func() string {
		l.stopZe()
		rmCtx := context.WithoutCancel(l.ctx)
		var errs []string
		for _, cname := range slices.Backward(l.started) {
			if rmErr := l.docker.RemoveContainer(rmCtx, cname); rmErr != nil {
				errs = append(errs, cname+": "+rmErr.Error())
			}
		}
		if rmErr := os.RemoveAll(l.work); rmErr != nil {
			errs = append(errs, "scratch "+l.work+": "+rmErr.Error())
		}
		return strings.Join(errs, "; ")
	}

	if err := writeFRRConfigFiles(l.work, frrConf); err != nil {
		return cleanup, err
	}

	vppMounts := []interoplab.Mount{
		{Source: l.root, Target: srcMount, ReadOnly: true},
		{Source: l.work, Target: labMount},
	}
	vppSpec := interoplab.DetachedContainer{
		Name:              l.vpp,
		Image:             l.artifacts.image,
		Platform:          l.artifacts.platform,
		Capabilities:      []string{capNetAdmin, capNetRaw, capSysAdmin},
		Devices:           []string{"/dev/net/tun", "/dev/vhost-net"},
		LockedMemoryBytes: labMemlockBytes,
		WritableNetSysctl: true,
		Mounts:            vppMounts,
		WorkingDirectory:  srcMount,
		Entrypoint:        sleepEntrypoint,
		Command:           []string{sleepForever},
	}
	if err := l.docker.RunDetached(l.ctx, vppSpec); err != nil {
		if interoplab.ContainerMayExist(err) {
			l.started = append(l.started, l.vpp)
		}
		return cleanup, fmt.Errorf("start vpp container: %w", err)
	}
	l.started = append(l.started, l.vpp)

	frrBoot := "while [ ! -f " + labMount + "/" + frrStartupMarker + " ]; do sleep 0.1; done && " +
		"sysctl -qw net.ipv6.conf.all.disable_ipv6=0 net.ipv6.conf.default.disable_ipv6=0 " +
		"net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0 " +
		"net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1 " +
		"net.mpls.platform_labels=1048575 net.mpls.conf.lo.input=1 && " +
		"exec /usr/lib/frr/docker-start"
	frrMounts := []interoplab.Mount{
		{Source: l.work, Target: labMount},
		{Source: filepath.Join(l.work, "frr.conf"), Target: "/etc/frr/frr.conf", ReadOnly: true},
		{Source: filepath.Join(l.work, "daemons"), Target: "/etc/frr/daemons", ReadOnly: true},
		{Source: filepath.Join(l.work, "vtysh.conf"), Target: "/etc/frr/vtysh.conf", ReadOnly: true},
	}
	frrSpec := interoplab.DetachedContainer{
		Name:              l.frr,
		Image:             interoplab.FRRImage,
		Capabilities:      []string{capNetAdmin, capNetRaw, capSysAdmin},
		WritableNetSysctl: true,
		Mounts:            frrMounts,
		Entrypoint:        "sh",
		Command:           []string{shDashEC, frrBoot},
	}
	if err := l.docker.RunDetached(l.ctx, frrSpec); err != nil {
		if interoplab.ContainerMayExist(err) {
			l.started = append(l.started, l.frr)
		}
		return cleanup, fmt.Errorf("start frr container: %w", err)
	}
	l.started = append(l.started, l.frr)

	if err := l.wireFRRCables(links); err != nil {
		return cleanup, err
	}
	if err := os.WriteFile(filepath.Join(l.work, frrStartupMarker), []byte("go\n"), 0o644); err != nil { //nolint:gosec // startup sync marker inside lab scratch
		return cleanup, err
	}
	if err := l.awaitFRRReady(l.frr); err != nil {
		return cleanup, err
	}
	if err := l.prepareZeSSHLogin(); err != nil {
		return cleanup, err
	}
	return cleanup, nil
}

// startExternalFRR starts a second FRR container wired via kernel-only veth
// keth2 (10.200.2.10/24 in VPP container) <-> eth1 (10.200.2.3/24 in frrExt),
// bypassing VPP so the external BGP peer remains reachable while VPP is dead.
func (l *frrLab) startExternalFRR(frrConf string) error {
	confPath := filepath.Join(l.work, "frr-ext.conf")
	if err := os.WriteFile(confPath, []byte(frrConf), 0o644); err != nil { //nolint:gosec // container read-only mount config
		return err
	}
	frrBoot := "while [ ! -f " + labMount + "/" + frrExtStartupMarker + " ]; do sleep 0.1; done && " +
		"sysctl -qw net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0 " +
		"net.ipv4.ip_forward=1 && exec /usr/lib/frr/docker-start"
	frrMounts := []interoplab.Mount{
		{Source: l.work, Target: labMount},
		{Source: confPath, Target: "/etc/frr/frr.conf", ReadOnly: true},
		{Source: filepath.Join(l.work, "daemons"), Target: "/etc/frr/daemons", ReadOnly: true},
		{Source: filepath.Join(l.work, "vtysh.conf"), Target: "/etc/frr/vtysh.conf", ReadOnly: true},
	}
	spec := interoplab.DetachedContainer{
		Name:              l.frrExt,
		Image:             interoplab.FRRImage,
		Capabilities:      []string{capNetAdmin, capNetRaw, capSysAdmin},
		WritableNetSysctl: true,
		Mounts:            frrMounts,
		Entrypoint:        "sh",
		Command:           []string{shDashEC, frrBoot},
	}
	if err := l.docker.RunDetached(l.ctx, spec); err != nil {
		if interoplab.ContainerMayExist(err) {
			l.started = append(l.started, l.frrExt)
		}
		return fmt.Errorf("start external frr container: %w", err)
	}
	l.started = append(l.started, l.frrExt)

	setupVeth := "ip link add keth2 type veth peer name exteth1 && " +
		"sysctl -qw net.ipv4.conf.keth2.rp_filter=0 && " +
		"ip -4 addr replace 10.200.2.10/24 dev keth2 && " +
		"ip link set keth2 up && " +
		"ethtool -K keth2 tx off rx off tso off gso off >/dev/null 2>&1 || true"
	if out, err := l.containerExec(l.vpp, "sh", shDashEC, setupVeth); err != nil {
		return fmt.Errorf("create kernel veth keth2: %w (%s)", err, out)
	}
	if err := l.moveDevToContainer("exteth1", l.frrExt); err != nil {
		return err
	}
	setupExt := "ip link set exteth1 name eth1 && " +
		"sysctl -qw net.ipv4.conf.eth1.rp_filter=0 && " +
		"ip -4 addr replace 10.200.2.3/24 dev eth1 && " +
		"ip link set eth1 up"
	if out, err := l.containerExec(l.frrExt, "sh", shDashEC, setupExt); err != nil {
		return fmt.Errorf("configure external frr eth1: %w (%s)", err, out)
	}
	if err := os.WriteFile(filepath.Join(l.work, frrExtStartupMarker), []byte("go\n"), 0o644); err != nil { //nolint:gosec // startup sync marker inside lab scratch
		return err
	}
	return l.awaitFRRReady(l.frrExt)
}

func writeFRRConfigFiles(work, frrConf string) error {
	if err := os.WriteFile(filepath.Join(work, "frr.conf"), []byte(frrConf), 0o644); err != nil { //nolint:gosec // container read-only mount config
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "daemons"), []byte(frrDaemonsContent), 0o644); err != nil { //nolint:gosec // container read-only mount config
		return err
	}
	return os.WriteFile(filepath.Join(work, "vtysh.conf"), []byte(vtyshConfContent), 0o644) //nolint:gosec // container read-only mount config
}

func (l *frrLab) wireFRRCables(links int) error {
	if links < 1 {
		return errors.New("FRR lab requires at least 1 link")
	}
	if out, err := l.containerExec(l.vpp, "sh", shDashEC,
		"sysctl -qw net.ipv6.conf.all.disable_ipv6=0 net.ipv6.conf.default.disable_ipv6=0 "+
			"net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0 "+
			"net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1 "+
			"net.mpls.platform_labels=1048575 net.mpls.conf.lo.input=1"); err != nil {
		return fmt.Errorf("configure vpp container sysctls: %w (%s)", err, out)
	}
	for idx := 1; idx <= links; idx++ {
		idxStr := strconv.Itoa(idx)
		vppDev := "eth" + idxStr
		peerTmp := "frreth" + idxStr
		setupVeth := "ip link add " + vppDev + " type veth peer name " + peerTmp + " && " +
			"ip link set " + vppDev + " up && " +
			"ethtool -K " + vppDev + " tx off rx off tso off gso off >/dev/null 2>&1 || true && " +
			"ethtool -K " + peerTmp + " tx off rx off tso off gso off >/dev/null 2>&1 || true"
		if out, err := l.containerExec(l.vpp, "sh", shDashEC, setupVeth); err != nil {
			return fmt.Errorf("create veth pair %s<->%s: %w (%s)", vppDev, peerTmp, err, out)
		}
		if err := l.moveDevToContainer(peerTmp, l.frr); err != nil {
			return err
		}
		v4CIDR := "10.100." + idxStr + ".3/24"
		v6CIDR := "fd00:100:" + idxStr + "::3/64"
		setupFRRDev := "ip link set " + peerTmp + " name " + vppDev + " && " +
			"sysctl -qw net.ipv6.conf." + vppDev + ".disable_ipv6=0 " +
			"net.ipv4.conf." + vppDev + ".rp_filter=0 " +
			"net.mpls.conf." + vppDev + ".input=1 && " +
			"ip -4 addr replace " + v4CIDR + " dev " + vppDev + " && " +
			"ip -6 addr replace " + v6CIDR + " dev " + vppDev + " nodad && " +
			"ip link set " + vppDev + " up"
		if out, err := l.containerExec(l.frr, "sh", shDashEC, setupFRRDev); err != nil {
			return fmt.Errorf("configure frr interface %s: %w (%s)", vppDev, err, out)
		}
	}
	return nil
}

func (l *frrLab) awaitFRRReady(container string) error {
	return l.await("FRR daemons ready in "+container, frrReadyTimeout, func() (bool, string) {
		out, err := l.containerExec(container, "vtysh", "-c", "show daemons")
		if err != nil {
			return false, out + ": " + err.Error()
		}
		for _, daemon := range []string{"zebra", "ospfd", "ospf6d", "isisd", "ldpd", "bfdd"} {
			if !strings.Contains(out, daemon) {
				return false, "waiting for daemon " + daemon + " in: " + out
			}
		}
		return true, ""
	})
}

func (l *frrLab) buildZeHeader(recoveryBlock string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("    endpoint vpp-event-obs {\n        external { run \"").
		Str(l.leBinaryInContainer()).
		Str(" test fixture vpp/vpp-event-sub-observer ").
		Str(labMount).Byte('/').Str(frrVPPEventLogName).Byte(' ').
		Str(labMount).Str("/obs.ready\"; }\n        encoding json;\n    }\n").
		Str("    endpoint vpp-iface-obs {\n        external { run \"").
		Str(l.leBinaryInContainer()).
		Str(" test fixture vpp/vpp-lifecycle-iface-observer ").
		Str(labMount).Byte('/').Str(frrIfaceEventLogName).
		Str("\"; }\n        encoding json;\n    }\n").
		Str("}\n").
		Str("vpp {\n    enabled true;\n    api-socket ").Str(vppAPISocket).Str(";\n").
		Str("    stats { socket-path ").Str(vppStatsSocket).Str("; }\n").
		Str("    lcp { enabled true; }\n").
		Str("    cpu { poll-sleep 1ms; }\n").
		Str("    memory { main-heap 64M; buffers 2048; hugepage-size default; }\n").
		Str("    plugins { dpdk false; af-packet true; }\n").
		Str("    startup-cli-file ").Str(labMount).Str("/ports.cli;\n")
	if recoveryBlock != "" {
		tb.Str("    ").Str(recoveryBlock).Str("\n")
	}
	tb.Str("}\nconnected {\n}\nfib {\n    vpp { }\n    kernel { }\n}\n")
	return tb.String()
}

func (l *frrLab) vtysh(container, cmd string) (string, error) {
	out, err := l.containerExec(container, "vtysh", "-c", cmd)
	if err != nil {
		return out, fmt.Errorf("vtysh %q in %s: %w (%s)", cmd, container, err, out)
	}
	return out, nil
}

func (l *frrLab) diagnosticContext() string {
	var tb textbuf.Buffer
	tb.Str(l.execLab.diagnosticContext())
	if out, err := l.containerExec(l.vpp, "ip", "-6", "addr", "show", "dev", "port0"); err == nil {
		if strings.TrimSpace(out) != "" {
			tb.Str("\n--- vpp port0 ipv6 ---\n").Str(out)
		}
	}
	if out, err := l.containerExec(l.vpp, "ip", "-4", "addr", "show", "dev", "port0"); err == nil {
		if strings.TrimSpace(out) != "" {
			tb.Str("\n--- vpp port0 ipv4 ---\n").Str(out)
		}
	}
	for _, cmd := range []string{"show lcp osi-proto", "show ip mfib 224.0.0.2"} {
		if out, err := l.vppctl(cmd); err == nil {
			if strings.TrimSpace(out) != "" {
				tb.Str("\n--- vppctl ").Str(cmd).Str(" ---\n").Str(out)
			}
		}
	}
	for _, cmd := range []string{
		"show ospf ipv6 interface",
		"show isis interface",
		"show isis neighbor",
		"show ldp neighbor",
		"show ldp binding",
	} {
		if out, err := l.zeCLI(cmd); err == nil {
			if strings.TrimSpace(out) != "" {
				tb.Str("\n--- ze ").Str(cmd).Str(" ---\n").Str(out)
			}
		}
	}
	for _, cmd := range []string{
		"show ipv6 ospf6 interface",
		"show ipv6 ospf6 neighbor",
		"show isis interface",
		"show isis neighbor detail",
		"show mpls ldp discovery",
		"show mpls ldp ipv4 interface",
		"show mpls ldp neighbor",
		"show bfd peers",
	} {
		if out, err := l.vtysh(l.frr, cmd); err == nil {
			if strings.TrimSpace(out) != "" {
				tb.Str("\n--- frr ").Str(cmd).Str(" ---\n").Str(out)
			}
		}
	}
	if out, err := l.containerExec(l.frr, "sh", shDashEC, "grep -iE 'ldp|vtysh|error' /tmp/frr.log | tail -n 80 || tail -n 40 /tmp/frr.log"); err == nil {
		if strings.TrimSpace(out) != "" {
			tb.Str("\n--- frr.log (ldp/error) ---\n").Str(out)
		}
	}
	if out, err := l.vtysh(l.frrExt, "show bgp ipv4 unicast"); err == nil {
		if strings.TrimSpace(out) != "" {
			tb.Str("\n--- frrExt show bgp ipv4 unicast ---\n").Str(out)
		}
	}
	if raw, err := os.ReadFile(l.ifaceEventLog); err == nil { //nolint:gosec // lab scratch iface event log
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
			tb.Str("\n--- iface-events.jsonl ---\n").Str(trimmed)
		}
	}
	return tb.String()
}

// --- FRR 10.7.1 parsers ---

func isFullNeighborState(token string) bool {
	if token == "Full" {
		return true
	}
	return strings.HasPrefix(token, "Full/")
}

func frrOSPFNeighborFieldFull(raw, routerID string, stateCol int, label string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, fmt.Errorf("empty FRR %s neighbor output", label)
	}
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) <= stateCol {
			continue
		}
		if fields[0] != routerID {
			continue
		}
		if isFullNeighborState(fields[stateCol]) {
			return true, nil
		}
		return false, fmt.Errorf("%s neighbor %s state = %q, want Full", label, routerID, fields[stateCol])
	}
	return false, fmt.Errorf("%s neighbor %s not found", label, routerID)
}

// frrOSPFNeighborFull checks FRR's `show ip ospf neighbor` table for Ze in state Full.
func frrOSPFNeighborFull(raw string) (bool, error) {
	return frrOSPFNeighborFieldFull(raw, frrZeRouterID, 2, "OSPFv2")
}

// frrOSPF6NeighborFull checks FRR's `show ipv6 ospf6 neighbor` table for Ze in state Full.
func frrOSPF6NeighborFull(raw string) (bool, error) {
	return frrOSPFNeighborFieldFull(raw, frrZeRouterID, 3, "OSPFv3")
}

// frrISISNeighborUp checks FRR's `show isis neighbor detail` for ze-vpp in State: Up.
func frrISISNeighborUp(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, errors.New("empty FRR show isis neighbor detail output")
	}
	seenName := false
	prefix := frrZeISISName + " "
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == frrZeISISName {
			seenName = true
			continue
		}
		if strings.HasPrefix(trimmed, prefix) {
			seenName = true
			continue
		}
		if !seenName {
			continue
		}
		if strings.Contains(trimmed, "State: Up") {
			return true, nil
		}
		if strings.Contains(trimmed, "State:") {
			return false, fmt.Errorf("IS-IS neighbor %s line = %q, want State: Up", frrZeISISName, trimmed)
		}
	}
	if !seenName {
		return false, fmt.Errorf("IS-IS neighbor %s not found", frrZeISISName)
	}
	return false, fmt.Errorf("IS-IS neighbor %s missing State line", frrZeISISName)
}

// frrLDPNeighborState decodes FRR's `show mpls ldp neighbor json` for transportAddr.
func frrLDPNeighborState(raw, transportAddr string) (string, error) {
	var doc struct {
		Neighbors []struct {
			State            string `json:"state"`
			TransportAddress string `json:"transportAddress"`
		} `json:"neighbors"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "", fmt.Errorf("decode FRR show mpls ldp neighbor json: %w", err)
	}
	for _, nbr := range doc.Neighbors {
		if nbr.TransportAddress != transportAddr {
			continue
		}
		return nbr.State, nil
	}
	return "", fmt.Errorf("FRR LDP neighbor at transport %s not found", transportAddr)
}

// frrBFDPeerStatus decodes FRR's `show bfd peers json` for Ze's VPP transport peer.
func frrBFDPeerStatus(raw string) (string, error) {
	var peers []struct {
		Peer   string `json:"peer"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &peers); err != nil {
		return "", fmt.Errorf("decode FRR show bfd peers json: %w", err)
	}
	for _, p := range peers {
		if p.Peer != frrZeVPPTransport {
			continue
		}
		return p.Status, nil
	}
	return "", fmt.Errorf("FRR BFD peer %s not found", frrZeVPPTransport)
}

// frrRouteInstalledByProtocol checks FRR's `show ip route <prefix> json` or
// `show ipv6 route <prefix> json` for an installed route from protocol.
func frrRouteInstalledByProtocol(raw, prefix, protocol string) (bool, error) {
	var doc map[string][]struct {
		Prefix    string `json:"prefix"`
		Protocol  string `json:"protocol"`
		Selected  bool   `json:"selected"`
		Installed bool   `json:"installed"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false, fmt.Errorf("decode FRR route json: %w", err)
	}
	entries := doc[prefix]
	for _, entry := range entries {
		if entry.Protocol != protocol {
			continue
		}
		if !entry.Selected {
			continue
		}
		if entry.Installed {
			return true, nil
		}
	}
	return false, fmt.Errorf("FRR lacks installed %s route for %s", protocol, prefix)
}

func (l *frrLab) readIfaceEvents() ([]vppEventEntry, error) {
	return readJSONLEventFile(l.ifaceEventLog)
}

func (l *frrLab) ifaceIfIndex(dev string) (int, error) {
	out, err := l.containerExec(l.vpp, "cat", "/sys/class/net/"+dev+"/ifindex")
	if err != nil {
		return 0, fmt.Errorf("read ifindex of %s: %w (%s)", dev, err, out)
	}
	idx, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("parse ifindex %q of %s: %w", out, dev, err)
	}
	if idx <= 0 {
		return 0, fmt.Errorf("non-positive ifindex %d for %s", idx, dev)
	}
	return idx, nil
}

func (l *frrLab) readFRRLog(container string) (string, error) {
	out, err := l.containerExec(container, "cat", "/tmp/frr.log")
	if err != nil {
		return out, fmt.Errorf("read /tmp/frr.log in %s: %w", container, err)
	}
	return out, nil
}

type frrLDPInfo struct {
	State  string
	UpTime time.Duration
}

// frrLDPNeighborInfo decodes FRR's `show mpls ldp neighbor json` for Ze's VPP transport peer.
func frrLDPNeighborInfo(raw string) (frrLDPInfo, error) {
	var doc struct {
		Neighbors []struct {
			State            string `json:"state"`
			TransportAddress string `json:"transportAddress"`
			UpTime           string `json:"upTime"`
		} `json:"neighbors"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return frrLDPInfo{}, fmt.Errorf("decode FRR show mpls ldp neighbor json: %w", err)
	}
	for _, nbr := range doc.Neighbors {
		if nbr.TransportAddress != frrZeVPPTransport {
			continue
		}
		up, err := parseFRRColonDuration(nbr.UpTime)
		if err != nil {
			return frrLDPInfo{}, err
		}
		return frrLDPInfo{State: nbr.State, UpTime: up}, nil
	}
	return frrLDPInfo{}, fmt.Errorf("FRR LDP neighbor at transport %s not found", frrZeVPPTransport)
}

func parseFRRColonDuration(raw string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	fields := strings.Split(trimmed, ":")
	if len(fields) != 3 {
		return 0, fmt.Errorf("FRR duration %q is not HH:MM:SS", raw)
	}
	units := [3]time.Duration{time.Hour, time.Minute, time.Second}
	var total time.Duration
	for i := range units {
		v, err := strconv.Atoi(fields[i])
		if err != nil {
			return 0, fmt.Errorf("FRR duration %q: %w", raw, err)
		}
		if v < 0 {
			return 0, fmt.Errorf("FRR duration %q has negative field", raw)
		}
		total += time.Duration(v) * units[i]
	}
	return total, nil
}

// frrLDPBindingHasFEC checks FRR's `show mpls ldp ipv4 binding` text output for
// fec with a non-dash remote label.
func frrLDPBindingHasFEC(raw, fec string) bool {
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if fields[1] != fec {
			continue
		}
		// Columns: AF Destination Nexthop Local-Label Remote-Label [In-Use]
		if fields[4] != "-" {
			return true
		}
	}
	return false
}

type frrOSPF6Detail struct {
	HisIfIndex int
	State      string
	Duration   time.Duration
}

// frrOSPF6NeighborDetail parses `show ipv6 ospf6 neighbor detail` for routerID.
func frrOSPF6NeighborDetail(raw, routerID string) (frrOSPF6Detail, error) {
	if strings.TrimSpace(raw) == "" {
		return frrOSPF6Detail{}, errors.New("empty FRR show ipv6 ospf6 neighbor detail output")
	}
	headerPrefix := "Neighbor " + routerID + "%"
	inBlock := false
	var detail frrOSPF6Detail
	foundIf := false
	foundState := false
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Neighbor ") {
			if inBlock {
				break
			}
			inBlock = strings.HasPrefix(trimmed, headerPrefix)
			continue
		}
		if !inBlock {
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "His IfIndex:"); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 {
				idx, err := strconv.Atoi(fields[0])
				if err != nil {
					return frrOSPF6Detail{}, fmt.Errorf("parse His IfIndex %q: %w", trimmed, err)
				}
				detail.HisIfIndex = idx
				foundIf = true
			}
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "State "); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 {
				detail.State = fields[0]
				foundState = true
			}
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] != "duration" {
					continue
				}
				if d, dErr := parseFRRColonDuration(fields[i+1]); dErr == nil {
					detail.Duration = d
				}
			}
		}
	}
	if !foundState {
		return frrOSPF6Detail{}, fmt.Errorf("OSPFv3 neighbor %s detail not found", routerID)
	}
	if !foundIf {
		return frrOSPF6Detail{}, fmt.Errorf("OSPFv3 neighbor %s detail missing His IfIndex", routerID)
	}
	return detail, nil
}

type frrISISDetail struct {
	State      string
	Flaps      int
	ExpiresSec int
}

// frrISISNeighborDetailInfo parses `show isis neighbor detail` for ze-vpp.
func frrISISNeighborDetailInfo(raw string) (frrISISDetail, error) {
	if strings.TrimSpace(raw) == "" {
		return frrISISDetail{}, errors.New("empty FRR show isis neighbor detail output")
	}
	seenName := false
	prefix := frrZeISISName + " "
	var out frrISISDetail
	foundState := false
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == frrZeISISName {
			seenName = true
			continue
		}
		if strings.HasPrefix(trimmed, prefix) {
			seenName = true
			continue
		}
		if !seenName {
			continue
		}
		if strings.HasPrefix(trimmed, "Interface:") {
			for part := range strings.SplitSeq(trimmed, ",") {
				kv := strings.TrimSpace(part)
				if after, ok := strings.CutPrefix(kv, "State:"); ok {
					out.State = strings.TrimSpace(after)
					foundState = true
				}
				if after, ok := strings.CutPrefix(kv, "Expires in "); ok {
					secStr := strings.TrimSuffix(strings.TrimSpace(after), "s")
					if sec, err := strconv.Atoi(secStr); err == nil {
						out.ExpiresSec = sec
					}
				}
			}
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "Adjacency flaps:"); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 {
				numStr := strings.TrimSuffix(fields[0], ",")
				if flaps, err := strconv.Atoi(numStr); err == nil {
					out.Flaps = flaps
				}
			}
			continue
		}
		if foundState {
			if !strings.Contains(line, ":") {
				break
			}
		}
	}
	if !foundState {
		return frrISISDetail{}, fmt.Errorf("IS-IS neighbor %s detail not found", frrZeISISName)
	}
	return out, nil
}

type frrBGPInfo struct {
	State                  string
	ConnectionsEstablished int64
	ConnectionsDropped     int64
}

// frrBGPNeighborState decodes `show bgp neighbor <peerIP> json`.
func frrBGPNeighborState(raw, peerIP string) (frrBGPInfo, error) {
	var doc map[string]struct {
		State                  string `json:"bgpState"`
		ConnectionsEstablished int64  `json:"connectionsEstablished"`
		ConnectionsDropped     int64  `json:"connectionsDropped"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return frrBGPInfo{}, fmt.Errorf("decode FRR show bgp neighbor %s json: %w", peerIP, err)
	}
	entry, ok := doc[peerIP]
	if !ok {
		return frrBGPInfo{}, fmt.Errorf("FRR BGP neighbor %s not found", peerIP)
	}
	return frrBGPInfo{
		State:                  entry.State,
		ConnectionsEstablished: entry.ConnectionsEstablished,
		ConnectionsDropped:     entry.ConnectionsDropped,
	}, nil
}

// frrBGPOpenFBitClear checks FRR's `debug bgp neighbor-events` log for peerIP
// having received F-bit NOT-SET and no F-bit SET.
func frrBGPOpenFBitClear(frrLogSlice, peerIP string) (bool, error) {
	const (
		fBitClearMarker = "F-bit NOT-SET for IPv4 Unicast"
		fBitSetMarker   = "F-bit SET for IPv4 Unicast"
	)
	sawClear := false
	for line := range strings.SplitSeq(frrLogSlice, "\n") {
		if !strings.Contains(line, peerIP) {
			continue
		}
		if strings.Contains(line, fBitSetMarker) {
			return false, errors.New("FRR logged Ze OPEN with Graceful Restart F-bit SET for IPv4 Unicast")
		}
		if strings.Contains(line, fBitClearMarker) {
			sawClear = true
		}
	}
	if !sawClear {
		return false, fmt.Errorf("FRR log missing %q for peer %s", fBitClearMarker, peerIP)
	}
	return true, nil
}

// frrBGPPrefixExists reports whether `show bgp ipv4 unicast <prefix> json` has
// at least one received/installed path.
func frrBGPPrefixExists(raw string) (bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false, nil
	}
	if trimmed == "{}" {
		return false, nil
	}
	var doc struct {
		Paths []json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return false, fmt.Errorf("decode FRR show bgp ipv4 unicast json: %w", err)
	}
	return len(doc.Paths) > 0, nil
}

const frrZeSystemID = "0000.0000.0001"

// parseISISLocalCircuitID extracts the Circuit ID / Extended Local Circuit ID
// from verbose tcpdump output for packets whose Source ID / src-id / source-id matches Ze.
func parseISISLocalCircuitID(tcpdumpOut string) (string, error) {
	inMatchingPacket := false
	for line := range strings.SplitSeq(tcpdumpOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "OSI (") {
			inMatchingPacket = strings.Contains(trimmed, frrZeSystemID)
		}
		if strings.Contains(trimmed, "IS-IS,") {
			inMatchingPacket = false
		}
		if strings.Contains(trimmed, "P2P IIH") {
			if strings.Contains(trimmed, frrZeSystemID) {
				inMatchingPacket = true
			}
		}
		if strings.Contains(trimmed, "Source ID:") {
			inMatchingPacket = strings.Contains(trimmed, frrZeSystemID)
		}
		if strings.Contains(trimmed, "source-id:") {
			inMatchingPacket = strings.Contains(trimmed, frrZeSystemID)
		}
		if !inMatchingPacket {
			continue
		}
		for _, marker := range []string{"Extended Local Circuit ID:", "Local Circuit ID:", "Circuit ID:", "circuit-id:"} {
			_, after, ok := strings.Cut(trimmed, marker)
			if !ok {
				continue
			}
			rest := strings.TrimSpace(after)
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				continue
			}
			val := strings.TrimSuffix(fields[0], ",")
			if val != "" {
				return val, nil
			}
		}
	}
	return "", fmt.Errorf("IS-IS P2P IIH from %s Circuit ID not found in tcpdump output", frrZeSystemID)
}

func isConfiguredVPPIfaceName(name string) bool {
	switch name {
	case "port0", "host-eth1", "lo0", "loospf", "loisis":
		return true
	default:
		return false
	}
}

// countPostFreezeIfaceViolations counts interface/down on configured interface
// names (ignoring pre-name sw_if_index_<N> VPP loopback creation noise) and
// addr-removed/instance-addr-removed on link ports or IPv4 addresses (ignoring
// VPP loopback IPv6 DAD self-echo removals).
func countPostFreezeIfaceViolations(events []vppEventEntry) (downs, addrRemovals int) {
	for i := range events {
		ev := &events[i]
		if ev.Namespace != "interface" {
			continue
		}
		switch ev.Event {
		case "down":
			var p struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil {
				if isConfiguredVPPIfaceName(p.Name) {
					downs++
				}
			}
		case "addr-removed", "instance-addr-removed":
			var p struct {
				Name   string `json:"name"`
				Family string `json:"family"`
			}
			if json.Unmarshal(ev.Payload, &p) == nil {
				switch p.Name {
				case "port0", "host-eth1":
					addrRemovals++
					continue
				}
				if p.Family == "ipv4" {
					addrRemovals++
				}
			}
		}
	}
	return downs, addrRemovals
}
