package testqemu

import (
	"os/exec"
	"strings"
	"testing"

	testdeployment "github.com/ze-software/ze/internal/le/test/deployment"
)

// VALIDATES: a failed IPsec check fails the report of a guest whose other checks all passed, and
// a passed one changes nothing.
// PREVENTS: a leak in the one guest under the verdict "pass" of the other.
func TestVPPUnitIPsecRowsDecideTheReport(t *testing.T) {
	passed := DebianCheckReport{Name: vppUnitIPsecRestart, Verdict: RunVerdictPass}
	failed := DebianCheckReport{Name: vppUnitIPsecKilled, Verdict: RunVerdictFail, Reason: "cleartext on the cable"}

	report := VPPUnitGuestReport{Verdict: RunVerdictPass}
	addVPPUnitIPsec(&report, []DebianCheckReport{passed})
	if report.Verdict != RunVerdictPass || report.Reason != "" || len(report.Checks) != 1 {
		t.Errorf("a passed check gives %s, %q and %d rows", report.Verdict, report.Reason, len(report.Checks))
	}
	addVPPUnitIPsec(&report, []DebianCheckReport{passed, failed})
	if report.Verdict != RunVerdictFail || !strings.Contains(report.Reason, "ipsec-after-ze-killed-systemd") {
		t.Errorf("a failed check gives %s and %q", report.Verdict, report.Reason)
	}
	if text := report.Checks[2].Reason; text != "cleartext on the cable" {
		t.Errorf("the row of the failed check says %q", text)
	}

	other := VPPUnitGuestReport{Verdict: RunVerdictFail, Reason: "polkit"}
	addVPPUnitIPsec(&other, []DebianCheckReport{passed})
	if other.Verdict != RunVerdictFail || other.Reason != "polkit" {
		t.Errorf("a passed IPsec check makes a failed report %s, %q", other.Verdict, other.Reason)
	}
}

// VALIDATES: bash reads each script that the guest gets.
// PREVENTS: a typing error that shows only after the packages are built and a guest is up.
func TestVPPUnitIPsecScriptsParse(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash on this host")
	}
	guest := &vppUnitIPsec{tunnel: &testdeployment.GuestTunnel{}}
	const capture = vppUnitIPsecDir + "/wire-restart.pcap"
	for name, script := range map[string]string{
		"packages":  vppUnitIPsecPackages,
		"far links": vppUnitRootScript(guest.tunnel.FarLinks()),
		"peer":      vppUnitIPsecPeer,
		"gateway":   vppUnitIPsecGateway,
		"traffic":   guest.trafficScript("restart", capture),
		"restart":   vppUnitIPsecRestartScript(vppUnitIPsecRestartCommand),
		"kill":      vppUnitIPsecRestartScript(vppUnitIPsecKillCommand),
		"read":      vppUnitIPsecReadScript("restart", guest.tunnel.ReadCapture(capture)),
		"VPP":       vppUnitVPPScript(testdeployment.GuestTunnelSACommand),
		"diagnosis": vppUnitIPsecDiagnosis,
	} {
		t.Run(name, func(t *testing.T) {
			check := exec.CommandContext(t.Context(), bash, "-n") //nolint:gosec // G204: the bash of this host reads a script of this package and runs nothing
			check.Stdin = strings.NewReader(script)
			if output, err := check.CombinedOutput(); err != nil {
				t.Errorf("bash refuses the script: %v: %s\n%s", err, output, script)
			}
		})
	}
}
