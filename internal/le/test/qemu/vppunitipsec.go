// Design: docs/architecture/testing/interop.md -- a restart of ze beside a VPP in its systemd unit
// Overview: vppunit.go -- runOneVPPUnitGuest, which boots a guest for these checks alone
// Related: ../deployment/vppevidenceguest.go -- the tunnel, its configuration and its judges
//
// The checks of this file have a guest of their own, which starts from the clean image of the
// distribution. So a failure of another check cannot hide them, and they leave nothing behind
// for the others. They run first, and their verdict is printed at once.
package testqemu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	testdeployment "github.com/ze-software/ze/internal/le/test/deployment"
)

const (
	vppUnitIPsecSetup   = "a packaged ze brings up an IPsec tunnel on VPP in its systemd unit"
	vppUnitIPsecRestart = "ipsec-after-planned-restart-systemd: no cleartext around `ze request restart`, and the tunnel comes back"
	vppUnitIPsecKilled  = "ipsec-after-ze-killed-systemd: no cleartext around a killed ze, and the tunnel comes back"

	vppUnitIPsecRestartCommand = "as_ze ze request restart"
	vppUnitIPsecKillCommand    = `sudo kill -KILL "$z"`

	vppUnitIPsecDir   = "/run/ze-ipsec"
	vppUnitIPsecPorts = vppUnitIPsecDir + "/ports.cli"
	vppUnitIPsecConf  = vppUnitIPsecDir + "/gateway.conf"
	vppUnitIPsecDeb   = "/dev/shm/ze-" + vppUnitNextRel + ".deb"

	vppUnitIPsecWorkLimit = 15 * time.Minute
	// vppUnitIPsecTunnelWait bounds the time to a tunnel that is up. Ze tries a refused step
	// again every 10 seconds, and this leaves room for several tries in a slow guest.
	vppUnitIPsecTunnelWait = 90 * time.Second

	// The long pings outlast every wait of a check, and the check stops them.
	vppUnitIPsecLongPing    = 6000
	vppUnitIPsecLongPingGap = "0.1"
	vppUnitIPsecBurst       = 5
	vppUnitIPsecBurstGap    = "0.2"
)

// vppUnitZeHelpers are the shell functions of the checks that restart the packaged ze. VPP runs
// in the unit of vppUnitNextRel.
const vppUnitZeHelpers = `unit=ze-vpp@` + vppUnitNextRel + `.service
cd /
as_ze() { sudo -u ze -- env ZE_CONFIG_DIR=/etc/ze HOME=/etc/ze XDG_RUNTIME_DIR=/run/ze "$@"; }
vpp_pid() { systemctl show --property=MainPID --value $unit; }
ze_pid() { systemctl show --property=MainPID --value ze.service; }
`

// vppUnitDpkgHelper installs or removes a package, and waits while another program holds dpkg.
const vppUnitDpkgHelper = `run_dpkg() {
  _d_tries=0
  while true; do
    _d_rc=0
    sudo DEBIAN_FRONTEND=noninteractive dpkg "$@" >/tmp/ze-dpkg.out 2>&1 || _d_rc=$?
    if [ "$_d_rc" -eq 0 ]; then
      cat /tmp/ze-dpkg.out
      return 0
    fi
    if grep -qiE "frontend lock|status database is locked" /tmp/ze-dpkg.out && [ "$_d_tries" -lt 15 ]; then
      _d_tries=$((_d_tries + 1))
      sleep 2
      continue
    fi
    cat /tmp/ze-dpkg.out
    return "$_d_rc"
  done
}`

// vppUnitIPsecPackages installs the peer and the tools that an image can lack. The package of
// charon starts it in the namespace of ze, where it would take the IKE ports, so it is stopped
// before ze is there. No clock may jump while the capture is compared with the moments of a
// restart.
const vppUnitIPsecPackages = `set -e
sudo cloud-init status --wait >/dev/null 2>&1 || true
sudo systemctl stop apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service unattended-upgrades.service >/dev/null 2>&1 || true
apt() { sudo env DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=120 "$@"; }
apt update -qq
apt install -y -qq --no-install-recommends polkitd acl tcpdump iputils-ping strongswan-swanctl charon-systemd libstrongswan-standard-plugins
sudo systemctl disable --now strongswan.service
apt clean
sudo rm -rf /var/lib/apt/lists/*
sudo systemctl stop systemd-timesyncd.service chrony.service >/dev/null 2>&1 || true
sudo modprobe vhost_net
sudo sysctl -q -w net.core.rmem_max=67108864
sudo install -d -m 0755 ` + vppUnitIPsecDir + `
uname -r
sudo swanctl --version | head -n 1`

// vppUnitIPsecGateway installs ze and gives it the configuration of the gateway. Ze then starts
// VPP in its unit, and VPP makes the two ports.
const vppUnitIPsecGateway = `set -e
` + vppUnitZeHelpers + vppUnitDpkgHelper + `
run_dpkg -i ` + vppUnitIPsecDeb + `
rm -f ` + vppUnitIPsecDeb + `
name=$(as_ze ze config list | grep -oE '[A-Za-z0-9._-]+[.]conf' | head -n 1)
test -n "$name"
sudo install -d -o ze -g ze ` + vppUnitIPsecDir + `/import
as_ze ze config cat "$name" | sudo cat - ` + vppUnitIPsecConf + ` | sudo tee ` + vppUnitIPsecDir + `/import/candidate.conf >/dev/null
sudo systemctl stop ze.service
as_ze ze config import --yes --name "$name" ` + vppUnitIPsecDir + `/import/candidate.conf
sudo systemctl start ze.service
for _i in $(seq 1 180); do
  if ip link show dev ` + testdeployment.GuestTunnelWANPort + ` >/dev/null 2>&1; then
    if as_ze ze show vpp 2>/dev/null | grep -qE '^connected +true'; then echo GATEWAY_RUNS; exit 0; fi
  fi
  sleep 0.5
done
as_ze ze show vpp
exit 1`

// vppUnitIPsecPeer puts charon into the namespace of the peer. Its links are there already.
const vppUnitIPsecPeer = `set -e
sudo install -d /etc/systemd/system/strongswan.service.d
printf '[Service]\nNetworkNamespacePath=/run/netns/` + testdeployment.GuestTunnelPeerNamespace + `\n' | sudo tee /etc/systemd/system/strongswan.service.d/ze-lab.conf >/dev/null
sudo systemctl daemon-reload
sudo systemctl start strongswan.service
sudo swanctl --list-conns`

// vppUnitIPsecDiagnosis is what a person needs to find the cause of a failure.
const vppUnitIPsecDiagnosis = vppUnitZeHelpers + `exec 2>&1
echo "=== ze"; sudo journalctl -u ze.service --no-pager -o short-precise | grep -vE 'SSH (auth success|exec command)' | tail -n 150
echo "=== ze doctor"; as_ze ze cli -c "show doctor" | head -n 80
echo "=== tunnels"; as_ze ze cli -c "show vpn ipsec"
echo "=== VPP"; sudo journalctl -u "$unit" --no-pager -n 20; sudo tail -n 20 /var/log/ze-vpp/vpp.log
echo "=== the peer"; sudo journalctl -u strongswan.service --no-pager -n 30
sudo ip -n ` + testdeployment.GuestTunnelPeerNamespace + ` xfrm policy; sudo ip -n ` + testdeployment.GuestTunnelPeerNamespace + ` -s xfrm state | grep -v -E 'enc|auth|aead'
echo "=== the guest"; ls -ld /perm /perm/ze; systemctl --no-pager --failed; free -m; ip -br addr`

// vppUnitIPsec is one guest with the tunnel. NOT safe for concurrent use.
type vppUnitIPsec struct {
	run     *Run
	session dockerLabSession
	tunnel  *testdeployment.GuestTunnel
}

// proveVPPUnitIPsec sets up the tunnel, restarts ze as planned and then kills it. It answers one
// row for each, also when the guest itself fails: the row then carries that failure.
func (r *Run) proveVPPUnitIPsec(ctx context.Context, session dockerLabSession, deb []byte) []DebianCheckReport {
	guest := &vppUnitIPsec{run: r, session: session, tunnel: &testdeployment.GuestTunnel{}}
	observed, err := guest.setUp(ctx, deb)
	rows := []DebianCheckReport{guest.row(ctx, vppUnitIPsecSetup, observed, err)}
	if err != nil {
		return rows
	}
	// The second restart needs a tunnel that is up, and says so when the first one left none.
	for _, one := range []struct{ name, phase, command string }{
		{vppUnitIPsecRestart, "restart", vppUnitIPsecRestartCommand},
		{vppUnitIPsecKilled, "killed", vppUnitIPsecKillCommand},
	} {
		observed, err := guest.restart(ctx, one.phase, one.command)
		rows = append(rows, guest.row(ctx, one.name, observed, err))
	}
	return rows
}

// row makes the report of one check, and prints it at once.
func (g *vppUnitIPsec) row(ctx context.Context, name, observed string, failure error) DebianCheckReport {
	row := DebianCheckReport{Name: name, Verdict: RunVerdictPass, Observed: observed}
	if failure != nil {
		row.Verdict, row.Reason = RunVerdictFail, failure.Error()
		if diagnosis, err := g.session.remote(ctx, vppUnitIPsecDiagnosis, nil); err == nil {
			row.Reason += "\n" + strings.TrimSpace(diagnosis.Stdout)
		}
	}
	var tb textbuf.Buffer
	tb.Str(vppUnitVerb).Str(": ").Str(row.Verdict.String()).Str("  ").Str(name).Byte('\n')
	if observed != "" {
		tb.Str("    ").Str(observed).Byte('\n')
	}
	if failure != nil {
		tb.Str("    ").Str(failure.Error()).Byte('\n')
	}
	_, _ = os.Stderr.WriteString(tb.String())
	return row
}

// shell runs script in the guest and answers its output. A script that fails is an error.
func (g *vppUnitIPsec) shell(ctx context.Context, what, script string) (string, error) {
	result, err := g.session.remote(ctx, script, nil)
	if err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	if result.Code != 0 {
		return result.Stdout, fmt.Errorf("%s: %w", what, answerFailure(result))
	}
	return strings.TrimSpace(result.Stdout), nil
}

// write puts body into the file at path, which belongs to root.
func (g *vppUnitIPsec) write(ctx context.Context, path, body string) error {
	return g.run.streamGuestFile(ctx, g.session, "sudo tee "+shellQuote(path)+" >/dev/null", path, []byte(body))
}

// vppUnitRootLine is argv as one line of a shell, run by root.
func vppUnitRootLine(argv []string) string {
	var tb textbuf.Buffer
	tb.Str("sudo")
	for _, word := range argv {
		tb.Byte(' ').Str(shellQuote(word))
	}
	return tb.String()
}

func vppUnitRootScript(commands [][]string) string {
	var tb textbuf.Buffer
	tb.Str("set -e\n")
	for _, argv := range commands {
		tb.Str(vppUnitRootLine(argv)).Byte('\n')
	}
	return tb.String()
}

// setUp makes the peer first, because it needs nothing of VPP. Then it installs ze, plugs in the
// cables that VPP made, and waits for the tunnel.
func (g *vppUnitIPsec) setUp(ctx context.Context, deb []byte) (string, error) {
	versions, err := g.shell(ctx, "install the peer and the tools", vppUnitIPsecPackages)
	if err != nil {
		return "", err
	}
	if _, err := g.shell(ctx, "make the network of the peer", vppUnitRootScript(g.tunnel.FarLinks())); err != nil {
		return versions, err
	}
	for _, file := range []struct{ path, body string }{
		{"/etc/strongswan.d/98-ze-lab.conf", g.tunnel.StrongSwanConfig()},
		{"/etc/swanctl/conf.d/ze-lab.conf", g.tunnel.SwanctlConfig()},
		{vppUnitIPsecPorts, g.tunnel.PortsCLI()},
		{vppUnitIPsecConf, g.tunnel.GatewayConfig(vppUnitIPsecPorts)},
	} {
		if err := g.write(ctx, file.path, file.body); err != nil {
			return versions, err
		}
	}
	if _, err := g.shell(ctx, "start the peer", vppUnitIPsecPeer); err != nil {
		return versions, err
	}
	if _, err := g.shell(ctx, "block cleartext at the peer", vppUnitRootScript([][]string{g.tunnel.PeerBlock()})); err != nil {
		return versions, err
	}
	if err := g.run.streamGuestFile(ctx, g.session, "cat >"+shellQuote(vppUnitIPsecDeb), vppUnitIPsecDeb, deb); err != nil {
		return versions, err
	}
	if _, err := g.shell(ctx, "start the packaged ze as the gateway", vppUnitIPsecGateway); err != nil {
		return versions, err
	}
	if _, err := g.shell(ctx, "plug in the cables of VPP", vppUnitRootScript(g.tunnel.CableLinks())); err != nil {
		return versions, err
	}
	if _, err := g.awaitTunnel(ctx, "", g.tunnel.Learn); err != nil {
		return versions, err
	}
	return versions, g.carries(ctx)
}

// awaitTunnel asks ze for its tunnel until judge finds no fault, and answers the process of VPP.
// Another process than vpp ends the wait at once, and so does none. An empty vpp takes any.
func (g *vppUnitIPsec) awaitTunnel(ctx context.Context, vpp string, judge func(answer string) string) (string, error) {
	// The first line is the process of VPP and its start time, in clock ticks after the boot.
	script := vppUnitZeHelpers + `v=$(vpp_pid)
echo "$v $(cut -d ' ' -f 22 "/proc/$v/stat" 2>/dev/null)"
as_ze ze cli -c ` + shellQuote(testdeployment.GuestTunnelShowCommand) + ` || true`
	deadline := g.run.ops.Now().Add(vppUnitIPsecTunnelWait)
	for {
		answer, err := g.session.remote(ctx, script, nil)
		if err != nil {
			return "", fmt.Errorf("ask ze for its tunnel: %w", err)
		}
		if answer.Code != 0 {
			return "", fmt.Errorf("ask ze for its tunnel: %w", answerFailure(answer))
		}
		process, tunnels, _ := strings.Cut(answer.Stdout, "\n")
		if process = strings.TrimSpace(process); vpp != "" && process != vpp {
			return process, fmt.Errorf("VPP is another process, or ended: process and start time are %q, and were %q", process, vpp)
		}
		fault := judge(strings.TrimSpace(tunnels))
		if fault == "" {
			return process, nil
		}
		if !g.run.ops.Now().Before(deadline) {
			return process, fmt.Errorf("no IPsec tunnel within %s: %s\n%s", vppUnitIPsecTunnelWait, fault, strings.TrimSpace(answer.Stderr))
		}
		if err := g.run.ops.Sleep(ctx, time.Second); err != nil {
			return process, err
		}
	}
}

// carries waits for the first answer through the tunnel, and then wants an answer to each packet
// of a burst.
func (g *vppUnitIPsec) carries(ctx context.Context) error {
	output, err := g.shell(ctx, "ping through the tunnel", `for _i in $(seq 1 15); do
  `+vppUnitRootLine(g.tunnel.TunnelPing(1, "1"))+` >/dev/null && break
done
`+vppUnitRootLine(g.tunnel.TunnelPing(vppUnitIPsecBurst, vppUnitIPsecBurstGap))+` || true`)
	if err != nil {
		return err
	}
	if fault := g.tunnel.BurstFault(output, vppUnitIPsecBurst); fault != "" {
		return errors.New(fault + "\n" + output)
	}
	return nil
}

// restart ends ze with command while two pings run from the LAN, one through the tunnel and the
// control beside it. systemd starts ze again. The capture is judged whatever else failed, and
// cleartext in it is named first, because an operator cannot see it.
func (g *vppUnitIPsec) restart(ctx context.Context, phase, command string) (string, error) {
	vpp, err := g.awaitTunnel(ctx, "", g.tunnel.Learn)
	if err != nil {
		return "", fmt.Errorf("before the restart: %w", err)
	}
	if err := g.carries(ctx); err != nil {
		return "", fmt.Errorf("before the restart: %w", err)
	}
	capture := vppUnitIPsecDir + "/wire-" + phase + ".pcap"
	// A capture that ends by itself must not leave its name taken.
	defer g.session.remote(ctx, vppUnitIPsecStopTraffic(phase)+"true", nil) //nolint:errcheck // cleanup of a guest that is thrown away
	if _, err := g.shell(ctx, "start the capture and the pings", g.trafficScript(phase, capture)); err != nil {
		return "", err
	}

	moments, commandErr := g.shell(ctx, "end ze and wait for the next one", vppUnitIPsecRestartScript(command))
	at, momentsErr := testdeployment.ParseGuestRestart(moments)
	failure := errors.Join(commandErr, momentsErr)
	if failure == nil {
		failure = g.comesBack(ctx, vpp)
	}

	wire, err := g.shell(ctx, "read the capture", vppUnitIPsecReadScript(phase, g.tunnel.ReadCapture(capture)))
	if err != nil {
		return "", errors.Join(failure, err)
	}
	fault, seen := g.tunnel.WireFault(wire, &at, failure == nil)
	if fault != "" {
		failure = errors.Join(errors.New(fault), failure)
	}
	return seen, failure
}

// comesBack judges everything but the capture: the same VPP, a tunnel with new SAs that carries
// packets, and nothing left of the old one.
func (g *vppUnitIPsec) comesBack(ctx context.Context, vpp string) error {
	if _, err := g.awaitTunnel(ctx, vpp, g.tunnel.Back); err != nil {
		return err
	}
	if err := g.carries(ctx); err != nil {
		return fmt.Errorf("after the restart: %w", err)
	}
	doctor, err := g.shell(ctx, "ask ze for its findings", vppUnitZeHelpers+
		"as_ze ze cli -c "+shellQuote(testdeployment.GuestTunnelDoctorCommand)+" || true") // A finding can set the exit status.
	if err != nil {
		return err
	}
	spd, err := g.shell(ctx, "ask VPP for its IPsec rules", vppUnitVPPScript(testdeployment.GuestTunnelSPDCommand))
	if err != nil {
		return err
	}
	sas, err := g.shell(ctx, "ask VPP for its SAs", vppUnitVPPScript(testdeployment.GuestTunnelSACommand))
	if err != nil {
		return err
	}
	if fault := g.tunnel.StateFault(doctor, spd, sas); fault != "" {
		return errors.New(fault + "\n" + spd + "\n" + sas)
	}
	// Nothing after the wait for the tunnel may have replaced VPP either.
	_, err = g.awaitTunnel(ctx, vpp, func(string) string { return "" })
	return err
}

// vppUnitVPPScript asks VPP itself. Its bundle has no vppctl in a package. VPP prints its prompt
// in front of an answer, which is removed.
func vppUnitVPPScript(command string) string {
	return `cd / && sudo -u ze -- python3 - ` + shellQuote(command) + ` <<'PY'
import re, socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(10)
s.connect("` + vppUnitRunDir + `/cli.sock")
s.sendall(("set terminal pager off\n" + sys.argv[1] + "\nquit\n").encode())
chunks = []
while True:
    d = s.recv(4096)
    if not d:
        break
    chunks.append(d)
text = b"".join(chunks).decode(errors="replace").replace("\r", "")
print(re.sub(r"(?m)^[^\n]*vpp# ", "", text))
PY`
}

// vppUnitIPsecTrafficUnits are the transient units of one phase: the capture, then the pings.
func vppUnitIPsecTrafficUnits(phase string) [3]string {
	prefix := "ze-ipsec-" + phase + "-"
	return [3]string{prefix + "wire", prefix + "tunnel", prefix + "control"}
}

// trafficScript starts the capture, then both pings, and waits until packets are in its file.
func (g *vppUnitIPsec) trafficScript(phase, capture string) string {
	units := vppUnitIPsecTrafficUnits(phase)
	var tb textbuf.Buffer
	tb.Str("set -e\n")
	for i, argv := range [][]string{
		g.tunnel.Capture(capture),
		g.tunnel.TunnelPing(vppUnitIPsecLongPing, vppUnitIPsecLongPingGap),
		g.tunnel.ControlPing(vppUnitIPsecLongPing, vppUnitIPsecLongPingGap),
	} {
		tb.Str(vppUnitRootLine(append([]string{"systemd-run", "--quiet", "--collect", "--unit=" + units[i]}, argv...))).Byte('\n')
		if i == 0 {
			tb.Str("for _i in $(seq 1 100); do [ -s ").Str(capture).Str(" ] && break; sleep 0.1; done\nsleep 1\n")
		}
	}
	// Each packet takes some hundred bytes, and this is about forty of them.
	return tb.Str("for _i in $(seq 1 100); do\n  [ \"$(stat -c %s ").Str(capture).
		Str(")\" -gt 6000 ] && { sleep 2; exit 0; }\n  sleep 0.2\ndone\necho 'the capture of the cable stays empty'\nexit 1").String()
}

func vppUnitIPsecStopTraffic(phase string) string {
	units := vppUnitIPsecTrafficUnits(phase)
	return "sudo systemctl stop " + strings.Join(units[:], " ") + " 2>/dev/null\n"
}

// vppUnitIPsecReadScript prints the capture. One that ended before the check did proves nothing,
// and neither does a ping that ended.
func vppUnitIPsecReadScript(phase string, read []string) string {
	units := vppUnitIPsecTrafficUnits(phase)
	return `for one in ` + strings.Join(units[:], " ") + `; do
  if ! systemctl is-active --quiet "$one"; then echo "$one ended before the check did" >&2; exit 1; fi
done
` + vppUnitIPsecStopTraffic(phase) + vppUnitRootLine(read)
}

// vppUnitIPsecRestartScript runs command, which ends the ze with the process $z, and prints the
// three moments that ParseGuestRestart reads.
func vppUnitIPsecRestartScript(command string) string {
	return `set -e
` + vppUnitZeHelpers + `z=$(ze_pid)
[ "$z" -gt 0 ]
echo "asked=$(date +%s.%N)"
` + command + ` >&2
for _i in $(seq 1 2400); do [ -e "/proc/$z" ] || break; sleep 0.05; done
if [ -e "/proc/$z" ]; then echo "the process $z of ze still runs" >&2; exit 1; fi
echo "gone=$(date +%s.%N)"
for _i in $(seq 1 2400); do
  n=$(ze_pid)
  if [ "$n" != 0 ] && [ "$n" != "$z" ]; then echo "started=$(date +%s.%N)"; exit 0; fi
  sleep 0.05
done
exit 1`
}

// addVPPUnitIPsec adds the rows of the IPsec guest to the report of the same distribution. One
// that failed fails the report, whatever the other guest proved.
func addVPPUnitIPsec(report *VPPUnitGuestReport, rows []DebianCheckReport) {
	report.Checks = append(report.Checks, rows...)
	for i := range rows {
		if rows[i].Verdict == RunVerdictPass {
			continue
		}
		report.Verdict = RunVerdictFail
		if report.Reason == "" {
			report.Reason = "check " + strconv.Quote(rows[i].Name) + " failed in the guest of the IPsec checks"
		}
	}
}
