// Design: docs/functional-tests.md -- the next ze beside the IPsec rules that a killed ze left in VPP.
// Related: register_vpp_ipsec_takeover.go -- registers the driver.
// Related: vpp_stub_bundle_helper.go -- starts the stand-in for VPP, which outlives the killed ze.
// Related: register_vpp_lifecycle.go -- process waits shared with the VPP loss fixtures.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppTakeoverInterface = "loop0"
	vppTakeoverPolicies  = "show vpn ipsec dataplane policy | json compact"
	// vppTakeoverFinals is one final entry for each family and direction.
	vppTakeoverFinals = 4

	vppMsgIPsecSPDAddDel  = "ipsec_spd_add_del"
	vppMsgIPsecSPDBinding = "ipsec_interface_add_del_spd"

	doctorIPsecSPDConflict  = "doctor-ipsec-spd-interface-conflict"
	doctorIPsecOldRulesKept = "doctor-ipsec-old-rules-kept"

	vppTakeoverPollDelay = 250 * time.Millisecond
)

// vppIPsecTakeoverDriver starts ze with IPsec rules in VPP, kills ze alone, and starts it
// again with the same configuration. The next ze MUST put the same rules in force in the
// same VPP process, with the one SPD that the first ze made, and without taking it off the
// WAN interface.
func vppIPsecTakeoverDriver(ctx context.Context, args []string) error {
	rig, err := newVPPTakeoverRig(ctx, "vpp/vpp-ipsec-takeover", args)
	if err != nil {
		return err
	}
	defer rig.end()
	if err := rig.startAndKill(ctx); err != nil {
		return err
	}
	next, err := rig.start(ctx, "ready-next")
	if err != nil {
		return err
	}
	if err := rig.awaitRules(ctx, next, "the next ze"); err != nil {
		return err
	}
	if err := rig.sameVPP(); err != nil {
		return err
	}
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := judgeVPPTakeoverLog(entries, rig.killedAt); err != nil {
		return err
	}
	if err := vppPollDoctorContains(ctx, rig.cliEnv, nil, []string{doctorIPsecSPDConflict, doctorIPsecOldRulesKept}); err != nil {
		return err
	}
	return importSay("the next ze took the IPsec rules over, and VPP holds one SPD")
}

// vppIPsecUnwantedDriver starts ze with IPsec rules in VPP, kills ze alone, and starts it
// again without `vpn ipsec`. The next ze MUST leave the rules in force in the same VPP process,
// and its doctor MUST report them.
func vppIPsecUnwantedDriver(ctx context.Context, args []string) error {
	rig, err := newVPPTakeoverRig(ctx, "vpp/vpp-ipsec-takeover-unwanted", args)
	if err != nil {
		return err
	}
	defer rig.end()
	if err := rig.startAndKill(ctx); err != nil {
		return err
	}
	rig.config = rig.base
	const nextReady = "ready-next"
	next, err := rig.start(ctx, nextReady)
	if err != nil {
		return err
	}
	if !waitForFile(ctx, filepath.Join(rig.dir, nextReady), WaitAttempts(30, 100*time.Millisecond, 300), 100*time.Millisecond) {
		return fmt.Errorf("the next ze did not finish its start: %s", next.output.String())
	}
	if err := vppPollDoctorContains(ctx, rig.cliEnv, []string{doctorIPsecOldRulesKept}, nil); err != nil {
		return err
	}
	if err := rig.sameVPP(); err != nil {
		return err
	}
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := judgeVPPTakeoverLog(entries, rig.killedAt); err != nil {
		return err
	}
	return importSay("the next ze left the IPsec rules in VPP, and its doctor reports them")
}

// newVPPTakeoverRig prepares a folder and a stand-in for VPP that outlives one ze. The caller
// MUST call end.
func newVPPTakeoverRig(ctx context.Context, name string, args []string) (*vppTakeoverRig, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	sshPort := fs.Int("ssh-port", 0, "SSH port of ze, for the policy view")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *sshPort == 0 {
		return nil, fmt.Errorf("%s requires --ssh-port", name)
	}
	dir, socket, stubLog, err := vppWorkPaths("vpp-ipsec-takeover-")
	if err != nil {
		return nil, err
	}
	rig := &vppTakeoverRig{base: vppTakeoverBaseConfig(*sshPort, socket), dir: dir, stubLog: stubLog}
	rig.config = rig.base + vppTakeoverIPsecConfig
	// The stand-in outlives one ze, so its own deadline lies past the whole test.
	if rig.bundle, err = installVPPStubBundle(dir, socket, "", stubLog, 600, false); err != nil {
		rig.end()
		return nil, err
	}
	if rig.cliEnv, err = vppInitSSHCLI(ctx, dir, *sshPort); err != nil {
		rig.end()
		return nil, err
	}
	return rig, nil
}

// vppTakeoverRig is what both ze share: one folder and one VPP. base is the configuration
// without `vpn ipsec`, and config the one that the next start gets.
type vppTakeoverRig struct {
	base     string
	config   string
	started  []*fixtureProcess
	dir      string
	stubLog  string
	bundle   *vppStubBundle
	cliEnv   []string
	stubPID  int
	killedAt int // How many lines the log of the stand-in had when ze was killed.
}

// end stops each ze, the newest first, and the stand-in, and removes the folder.
func (rig *vppTakeoverRig) end() {
	for _, ze := range slices.Backward(rig.started) {
		stopVPPZeAndBundle(ze, rig.bundle)
	}
	if rig.bundle != nil {
		rig.bundle.stopRunningStub(false)
	}
	os.RemoveAll(rig.dir) //nolint:errcheck // fixture scratch cleanup
}

// startFirst starts the first ze, and waits for its rules in VPP.
func (rig *vppTakeoverRig) startFirst(ctx context.Context) (*fixtureProcess, error) {
	const firstReady = "ready-first"
	first, err := rig.start(ctx, firstReady)
	if err != nil {
		return nil, err
	}
	if !waitForFile(ctx, filepath.Join(rig.dir, firstReady), WaitAttempts(30, 100*time.Millisecond, 300), 100*time.Millisecond) {
		return nil, fmt.Errorf("the first ze did not finish its start: %s", first.output.String())
	}
	if rig.stubPID, err = waitStubPID(ctx, rig.bundle.pidFile); err != nil {
		return nil, err
	}
	if err := rig.awaitRules(ctx, first, "the first ze"); err != nil {
		return nil, err
	}
	return first, nil
}

// startAndKill is startFirst, and then kills that ze alone.
func (rig *vppTakeoverRig) startAndKill(ctx context.Context) error {
	first, err := rig.startFirst(ctx)
	if err != nil {
		return err
	}

	// ze alone: the stand-in has a process group of its own. It also holds the output of ze
	// open, so first.done stays empty until the stand-in ends.
	zePID := first.command.Process.Pid
	if err := syscall.Kill(zePID, syscall.SIGKILL); err != nil {
		return fmt.Errorf("kill the first ze (pid %d): %w", zePID, err)
	}
	if !waitProcessExitedPID(ctx, zePID) {
		return fmt.Errorf("the first ze (pid %d) still runs after SIGKILL", zePID)
	}
	atKill, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	rig.killedAt = len(atKill)
	return rig.sameVPP()
}

func vppTakeoverBaseConfig(sshPort int, socket string) string {
	var tb textbuf.Buffer
	appendVPPEnvAndSSHHeader(&tb, sshPort)
	return tb.Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("vpp { enabled true; api-socket ").Str(socket).Str("; lcp { enabled false; } }\n").
		Str("interface { backend vpp; dummy ").Str(vppTakeoverInterface).
		Str(" { unit 0 { ipv4 { address [ 10.72.0.1/24 ]; } } } }\n").String()
}

const vppTakeoverIPsecConfig = "vpn { ipsec { backend vpp; interface " + vppTakeoverInterface +
	"; application-override allow; unmatched discard; } }\n"

func (rig *vppTakeoverRig) start(ctx context.Context, readyName string) (*fixtureProcess, error) {
	ze, err := startVPPZe(ctx, rig.config, vppBundleZeEnv(rig.bundle, map[string]string{
		envConfigDir:        rig.dir,
		envReadyFile:        filepath.Join(rig.dir, readyName),
		vppEnvXDGDataHome:   rig.dir,
		envLogVPP:           logLevelInfo,
		"ze.log.ike":        logLevelInfo, // vppIPsecRestartDriver reads the line of the takeover.
		envLogBGP:           logLevelWarn,
		envLogStderrEnabled: valueTrue,
		envLogDestination:   "",
	}))
	if err != nil {
		return nil, err
	}
	rig.started = append(rig.started, ze)
	return ze, nil
}

// sameVPP checks that the stand-in that the first ze started still runs, and that no
// other one took its place.
func (rig *vppTakeoverRig) sameVPP() error {
	pid, err := readStubPID(rig.bundle.pidFile)
	if err != nil {
		return err
	}
	if pid != rig.stubPID {
		return fmt.Errorf("ze replaced VPP: pid %d, where the first ze started pid %d", pid, rig.stubPID)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return fmt.Errorf("VPP (pid %d) did not outlive ze: %w", pid, err)
	}
	return nil
}

// awaitRules waits until ze shows its rules in force on the WAN interface. It fails at once
// when ze ends, and when ze reports the SPD conflict, which no retry of ze can end. Ze can
// report the interface as unresolvable for a moment, while VPP has not shown it yet.
func (rig *vppTakeoverRig) awaitRules(ctx context.Context, ze *fixtureProcess, name string) error {
	const percent = 30
	bounded, cancel := context.WithTimeout(ctx, WaitBudget(percent, time.Minute))
	defer cancel()
	var failure error
	notYet := errors.New("ze was not asked")
	inForce := Poll(bounded, WaitAttempts(percent, vppTakeoverPollDelay, 240), vppTakeoverPollDelay, func() bool {
		if failure = vppShutdownRequirePendingExit(ze, name); failure != nil {
			return true
		}
		if strings.Contains(ze.output.String(), doctorIPsecSPDConflict) {
			failure = rig.conflict(name)
			return true
		}
		code, stdout, stderr, err := runCapturedTimeout(bounded, 20*time.Second, rig.cliEnv, "ze", "cli", "-c", vppTakeoverPolicies)
		if err != nil {
			notYet = fmt.Errorf("%s: %w", vppTakeoverPolicies, err)
			return false
		}
		if code != 0 {
			notYet = fmt.Errorf("%s: exit %d: %s", vppTakeoverPolicies, code, stderr)
			return false
		}
		notYet = judgeVPPTakeoverPolicies(stdout)
		return notYet == nil
	})
	if failure != nil {
		return failure
	}
	if !inForce {
		return fmt.Errorf("%s did not put its IPsec rules in force: %w (ze=%s)", name, notYet, ze.output.String())
	}
	return nil
}

// conflict says why ze reports the SPD conflict, from the answers of VPP.
func (rig *vppTakeoverRig) conflict(name string) error {
	if err := rig.sameVPP(); err != nil {
		return err
	}
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if len(entries) < rig.killedAt {
		return errVPPTakeoverLogShrank
	}
	refusal, err := lastVPPSPDRefusal(entries[rig.killedAt:])
	if err != nil {
		return err
	}
	if refusal == "" {
		return fmt.Errorf("%s reports %s, but VPP refused no SPD", name, doctorIPsecSPDConflict)
	}
	return fmt.Errorf("%s did not take the IPsec rules over: %s, and ze reports %s", name, refusal, doctorIPsecSPDConflict)
}

// judgeVPPTakeoverPolicies accepts the policy view of a ze whose rules are in force: every
// final entry, in the SPD on the WAN interface, and no entry that ze does not know. The
// view is read from VPP, and ze gives a role only to an entry that it holds as its own.
func judgeVPPTakeoverPolicies(answer string) error {
	var rows []struct {
		SPD  string `json:"spd"`
		Role string `json:"role"`
	}
	if err := json.Unmarshal([]byte(answer), &rows); err != nil {
		return fmt.Errorf("read the policy view %q: %w", answer, err)
	}
	finals := 0
	for _, row := range rows {
		if row.SPD != vppTakeoverInterface {
			return fmt.Errorf("an entry sits in the SPD %q, not on %s: %s", row.SPD, vppTakeoverInterface, answer)
		}
		if row.Role == valueUnknown {
			return fmt.Errorf("VPP holds an entry that ze does not know: %s", answer)
		}
		if row.Role == "catch-all" {
			finals++
		}
	}
	if finals != vppTakeoverFinals {
		return fmt.Errorf("the view has %d final entries, want %d: %s", finals, vppTakeoverFinals, answer)
	}
	return nil
}

var errVPPTakeoverLogShrank = errors.New("the log of VPP is shorter than when ze was killed: another VPP wrote it")

// vppIPsecHeld is what VPP holds after a part of its log.
type vppIPsecHeld struct {
	spds     map[uint32]bool
	bindings map[uint32]uint32 // The SPD on each interface.
	released int               // How often an SPD was taken off an interface, or deleted.
}

// vppSPDChange is one change of an SPD or of a binding, and the answer of VPP. swIfIndex is
// that of a binding.
type vppSPDChange struct {
	message   string
	isAdd     bool
	spdID     uint32
	swIfIndex uint32
	retval    int32
}

// vppSPDChanges reads the changes of SPDs and of their bindings out of the log, with those
// that VPP refused.
func vppSPDChanges(entries []plugin16VPPEntry) ([]vppSPDChange, error) {
	var changes []vppSPDChange
	for _, entry := range entries {
		binding := entry.Message == vppMsgIPsecSPDBinding
		if !binding && entry.Message != vppMsgIPsecSPDAddDel {
			continue
		}
		change := vppSPDChange{message: entry.Message}
		isAdd, ok := entry.Fields["is_add"].(bool)
		if !ok {
			return nil, fmt.Errorf("%s is logged without is_add: %v", entry.Message, entry.Fields)
		}
		change.isAdd = isAdd
		spdID, ok := entry.Fields["spd_id"].(float64)
		if !ok {
			return nil, fmt.Errorf("%s is logged without spd_id: %v", entry.Message, entry.Fields)
		}
		change.spdID = uint32(spdID)
		retval, ok := entry.Fields[vppFieldRetval].(float64)
		if !ok {
			return nil, fmt.Errorf("%s is logged without retval: %v", entry.Message, entry.Fields)
		}
		change.retval = int32(retval)
		if binding {
			swIfIndex, ok := entry.Fields["sw_if_index"].(float64)
			if !ok {
				return nil, fmt.Errorf("%s is logged without sw_if_index: %v", entry.Message, entry.Fields)
			}
			change.swIfIndex = uint32(swIfIndex)
		}
		changes = append(changes, change)
	}
	return changes, nil
}

func replayVPPIPsecLog(entries []plugin16VPPEntry) (vppIPsecHeld, error) {
	held := vppIPsecHeld{spds: make(map[uint32]bool), bindings: make(map[uint32]uint32)}
	changes, err := vppSPDChanges(entries)
	if err != nil {
		return held, err
	}
	for _, change := range changes {
		if change.retval != 0 {
			continue
		}
		switch {
		case change.isAdd && change.message == vppMsgIPsecSPDAddDel:
			held.spds[change.spdID] = true
		case change.isAdd:
			held.bindings[change.swIfIndex] = change.spdID
		case change.message == vppMsgIPsecSPDAddDel:
			held.released++
			delete(held.spds, change.spdID)
			maps.DeleteFunc(held.bindings, func(_, spdID uint32) bool { return spdID == change.spdID })
		default:
			held.released++
			delete(held.bindings, change.swIfIndex)
		}
	}
	return held, nil
}

// lastVPPSPDRefusal describes the last SPD, or binding of one, that VPP refused to add, and
// answers "" when it refused none.
func lastVPPSPDRefusal(entries []plugin16VPPEntry) (string, error) {
	changes, err := vppSPDChanges(entries)
	if err != nil {
		return "", err
	}
	refusal := ""
	for _, change := range changes {
		if change.isAdd && change.retval != 0 {
			var tb textbuf.Buffer
			refusal = tb.Str("VPP refused ").Str(change.message).Str(" for SPD ").Uint32(change.spdID).
				Str(" with retval ").Int(int64(change.retval)).String()
		}
	}
	return refusal, nil
}

// judgeVPPTakeoverLog checks that VPP held one SPD on one interface when ze was killed, that
// it holds the same ones now, and that the next ze never took the SPD off.
func judgeVPPTakeoverLog(entries []plugin16VPPEntry, killedAt int) error {
	if len(entries) < killedAt {
		return errVPPTakeoverLogShrank
	}
	before, err := replayVPPIPsecLog(entries[:killedAt])
	if err != nil {
		return err
	}
	if len(before.spds) != 1 {
		return fmt.Errorf("VPP held the SPDs %v when ze was killed, want one", before.spds)
	}
	if len(before.bindings) != 1 {
		return fmt.Errorf("VPP had SPDs on the interfaces %v when ze was killed, want one", before.bindings)
	}
	after, err := replayVPPIPsecLog(entries)
	if err != nil {
		return err
	}
	if after.released != before.released {
		return errors.New("the next ze took the SPD off the WAN interface, and VPP judged no packet there until it was back")
	}
	if !maps.Equal(after.spds, before.spds) {
		return fmt.Errorf("VPP holds the SPDs %v, want the one of the killed ze %v", after.spds, before.spds)
	}
	if !maps.Equal(after.bindings, before.bindings) {
		return fmt.Errorf("VPP has SPDs on the interfaces %v, want those of the killed ze %v", after.bindings, before.bindings)
	}
	return nil
}
