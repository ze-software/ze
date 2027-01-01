// Design: docs/architecture/vpp-direct-start.md -- the check of what VPP loaded, and who runs it.
package vpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const checkTestInode uint64 = 4242

// realAnswers are the answers of VPP v26.06 on amd64 that the direct start of
// 2026-12-31 recorded (testdata/vpp-26.06-amd64).
func realAnswers(t *testing.T) map[string]string {
	t.Helper()
	answers := map[string]string{vppShowLogging: "2026/12/31 20:38:01:120 notice     plugin/load    Loaded plugin: acl_plugin.so\n"}
	for _, command := range []string{vppShowPlugins, vppShowCryptoEngines, vppShowDrivers} {
		name := strings.ReplaceAll(command, " ", "-") + ".txt"
		text, err := os.ReadFile(filepath.Join("testdata", "vpp-26.06-amd64", name))
		if err != nil {
			t.Fatal(err)
		}
		answers[command] = string(text)
	}
	return answers
}

func realModules() vppModules {
	return vppModules{
		Plugins:       []string{"acl_plugin.so", "nat_plugin.so", "tap_plugin.so", "wireguard_plugin.so"},
		CryptoEngines: []string{"ipsecmb", "native", "openssl"},
		Drivers:       []string{"atlantic", "iavf", "ige"},
	}
}

func askAnswers(answers map[string]string) askVPP {
	return func(_ context.Context, command string) (string, error) {
		answer, ok := answers[command]
		if !ok {
			return "", errors.New("VPP did not answer")
		}
		return answer, nil
	}
}

// withoutLine answers text without the line that holds word.
func withoutLine(text, word string) string {
	lines := strings.SplitAfter(text, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return strings.Contains(line, word) }), "")
}

// VALIDATES: AC-16, A-8: the real answers of VPP pass, and one name taken out of
// each answer is named, with the text of the spec's example 10 for an engine.
// PREVENTS: a parser that fits an invented layout, and a VPP that has nothing to
// encrypt with and says nothing.
func TestModuleCheckNamesWhatIsMissing(t *testing.T) {
	check, err := checkVPPModules(t.Context(), realModules(), askAnswers(realAnswers(t)))
	if err != nil {
		t.Fatal(err)
	}
	if check.Verdict != startVerdictUsable || check.Refusal != nil {
		t.Fatalf("the real answers give %s and %+v, want a usable VPP", check.Verdict, check.Refusal)
	}

	for _, tc := range []struct {
		command, missing, problem, why string
	}{
		{vppShowPlugins, "nat_plugin.so", "VPP is not used: its plugin nat_plugin.so did not load",
			"Ze gave VPP 4 plugins, and VPP lists only acl_plugin.so, tap_plugin.so and wireguard_plugin.so"},
		{vppShowCryptoEngines, "native", "VPP is not used: its crypto engine native did not load",
			"Ze gave VPP 3 crypto engines, and VPP lists only ipsecmb and openssl"},
		{vppShowDrivers, "iavf", "VPP is not used: its driver iavf did not load",
			"Ze gave VPP 3 drivers, and VPP lists only atlantic and ige"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			answers := realAnswers(t)
			answers[tc.command] = withoutLine(answers[tc.command], tc.missing)
			check, err := checkVPPModules(t.Context(), realModules(), askAnswers(answers))
			if err != nil {
				t.Fatal(err)
			}
			if check.Verdict != startVerdictRefused {
				t.Fatalf("verdict %s, want refused", check.Verdict)
			}
			want := startRefusal{Code: doctorVPPModuleMissingCode, Problem: tc.problem, Why: tc.why, Fix: moduleMissingFix}
			if *check.Refusal != want {
				t.Fatalf("refusal %+v\nwant    %+v", *check.Refusal, want)
			}
			missing := slices.Concat(check.Missing.Plugins, check.Missing.CryptoEngines, check.Missing.Drivers)
			if !slices.Equal(missing, []string{tc.missing}) {
				t.Fatalf("missing %v, want %s alone", missing, tc.missing)
			}
		})
	}
}

// VALIDATES: AC-16, its survivor: an engine whose own start failed gives a warning
// with VPP's reason, and no refusal. An engine without such a line stays missing.
// PREVENTS: a router with an older CPU that can never use VPP.
func TestModuleCheckAcceptsRefusedEngine(t *testing.T) {
	answers := realAnswers(t)
	answers[vppShowCryptoEngines] = withoutLine(answers[vppShowCryptoEngines], "ipsecmb")
	answers[vppShowLogging] = "2026/12/31 20:38:01:120 err        crypto         ipsecmb crypto engine init failed: AES ISA not available on this CPU\n"
	check, err := checkVPPModules(t.Context(), realModules(), askAnswers(answers))
	if err != nil {
		t.Fatal(err)
	}
	if check.Verdict != startVerdictUsable {
		t.Fatalf("verdict %s and %+v, want usable", check.Verdict, check.Refusal)
	}
	want := []refusedEngine{{Engine: "ipsecmb", Reason: "AES ISA not available on this CPU"}}
	if !slices.Equal(check.Warnings, want) {
		t.Fatalf("warnings %+v, want %+v", check.Warnings, want)
	}

	answers[vppShowCryptoEngines] = withoutLine(answers[vppShowCryptoEngines], "native")
	check, err = checkVPPModules(t.Context(), realModules(), askAnswers(answers))
	if err != nil {
		t.Fatal(err)
	}
	if check.Verdict != startVerdictRefused || !slices.Equal(check.Missing.CryptoEngines, []string{"native"}) {
		t.Fatalf("verdict %s and missing %v, want a refusal for native alone", check.Verdict, check.Missing.CryptoEngines)
	}
}

// VALIDATES: an empty answer, a cut one, an unknown layout and no answer at all
// each refuse VPP. A check whose context ended says nothing about VPP.
// PREVENTS: "nothing is missing" read out of an answer that Ze cannot read.
func TestModuleCheckRefusesUnreadableAnswer(t *testing.T) {
	for _, command := range []string{vppShowPlugins, vppShowCryptoEngines, vppShowDrivers} {
		text := realAnswers(t)[command]
		for name, answer := range map[string]string{
			"empty":          "",
			"cut":            text[:len(text)/8],
			"unknown layout": "loaded: everything\n",
		} {
			t.Run(command+"/"+name, func(t *testing.T) {
				answers := realAnswers(t)
				answers[command] = answer
				check, err := checkVPPModules(t.Context(), realModules(), askAnswers(answers))
				if err != nil {
					t.Fatal(err)
				}
				if check.Verdict != startVerdictRefused {
					t.Fatalf("verdict %s, want refused", check.Verdict)
				}
			})
		}
	}

	answers := realAnswers(t)
	delete(answers, vppShowDrivers)
	check, err := checkVPPModules(t.Context(), realModules(), askAnswers(answers))
	if err != nil {
		t.Fatal(err)
	}
	if check.Verdict != startVerdictRefused || !strings.Contains(check.Refusal.Why, "VPP did not answer") {
		t.Fatalf("without an answer: %s and %+v", check.Verdict, check.Refusal)
	}

	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := checkVPPModules(ended, realModules(), askAnswers(answers)); !errors.Is(err, context.Canceled) {
		t.Fatalf("a check that was ended answers %v, want the end of its context", err)
	}
}

// checkRig is a manager of a systemd host that found a VPP running, and the
// commands that it sent to it.
type checkRig struct {
	manager *VPPManager
	files   vppStartFiles
	owned   managedConnection
	asked   *[]string
}

func newCheckRig(t *testing.T, answers map[string]string) checkRig {
	t.Helper()
	files := vppStartFiles{dir: t.TempDir()}
	manager := NewVPPManagerCommand(&VPPSettings{Enabled: true, APISocket: "/unused/api.sock"}, files.dir, nil)
	manager.unitName = "ze-vpp@26.53.41.service"
	manager.startFiles = &files
	var asked []string
	manager.connector.conn = &recordingConnection{open: func(ctx context.Context) (api.Stream, error) {
		stream := &startupCLITestStream{ctx: ctx}
		stream.receive = func() (api.Message, error) {
			request, ok := stream.request.(*startupCLIRequest)
			if !ok {
				return nil, errors.New("no command was sent")
			}
			asked = append(asked, request.Cmd)
			return &startupCLIReply{Reply: answers[request.Cmd]}, nil
		}
		return stream, nil
	}}
	manager.connector.connected, manager.connector.generation = true, 7
	t.Cleanup(func() { forgetVPPStart(files) })
	return checkRig{manager: manager, files: files, asked: &asked, owned: managedConnection{
		connector: manager.connector.Identity(), generation: 7, physical: processIdentity{device: 1, inode: checkTestInode},
	}}
}

func (r checkRig) settle(t *testing.T) error {
	t.Helper()
	return r.manager.settleModuleCheck(t.Context(), r.owned)
}

func (r checkRig) giveModules(t *testing.T, inode uint64, modules vppModules) {
	t.Helper()
	if err := writeStartFile(r.files.path(vppStartModulesFile), startModules{PidfdInode: inode, Modules: modules}); err != nil {
		t.Fatal(err)
	}
}

func (r checkRig) verdict(t *testing.T) startVerdict {
	t.Helper()
	check, err := r.files.readCheck(checkTestInode)
	if err != nil {
		t.Fatalf("read the stored check: %v", err)
	}
	return check.Verdict
}

// VALIDATES: AC-9, AC-22: a VPP with a stored pass is adopted and asked nothing,
// also when an engine was refused, its line left the log, and startup.conf now
// enables another plugin.
// PREVENTS: a restarted daemon that stops a VPP which forwards.
func TestAdoptionKeepsCheckedVPP(t *testing.T) {
	rig := newCheckRig(t, map[string]string{})
	if err := os.WriteFile(rig.files.path("startup.conf"), []byte("plugins {\n  plugin gre_plugin.so { enable }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rig.files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable, Asked: realModules(),
		Warnings: []refusedEngine{{Engine: "ipsecmb", Reason: "AES ISA not available on this CPU"}}}); err != nil {
		t.Fatal(err)
	}
	if err := rig.settle(t); err != nil {
		t.Fatalf("a checked VPP was not adopted: %v", err)
	}
	if len(*rig.asked) != 0 {
		t.Fatalf("a checked VPP was asked %q", *rig.asked)
	}
}

// VALIDATES: AC-22: without a stored result the check runs against the list that
// the start command stored, and the result is stored.
// PREVENTS: a comparison with the startup.conf of now.
func TestAdoptionWithoutResultUsesStoredList(t *testing.T) {
	answers := realAnswers(t)
	rig := newCheckRig(t, answers)
	if err := os.WriteFile(rig.files.path("startup.conf"), []byte("plugins {\n  plugin gre_plugin.so { enable }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rig.giveModules(t, checkTestInode, realModules())
	if err := rig.settle(t); err != nil {
		t.Fatalf("a VPP that loaded all it was given was refused: %v", err)
	}
	if want := []string{vppShowPlugins, vppShowCryptoEngines, vppShowDrivers}; !slices.Equal(*rig.asked, want) {
		t.Fatalf("VPP was asked %q, want %q", *rig.asked, want)
	}
	if got := rig.verdict(t); got != startVerdictUsable {
		t.Fatalf("stored verdict %s, want usable", got)
	}
}

// VALIDATES: AC-22: when nobody can say what the running VPP was given, it stays
// in use, is asked nothing, is reported, and "not checked" is stored. With systemd and
// without, where the VPP of an earlier ze is no child of this one either.
// PREVENTS: an outage because of a file that is gone.
func TestAdoptionWithoutListKeepsVPP(t *testing.T) {
	mode := forcedVPPSystemdModeFn
	t.Cleanup(func() { forcedVPPSystemdModeFn = mode })
	hosts := map[string]struct{ mode, unit, fix string }{
		"with systemd":    {mode: "on", unit: commitTestUnit, fix: "sudo systemctl restart " + commitTestUnit},
		"without systemd": {mode: "off", fix: zeRestartFix},
	}
	for name, prepare := range map[string]func(*testing.T, checkRig){
		"both absent": func(*testing.T, checkRig) {},
		"both of another process": func(t *testing.T, rig checkRig) {
			rig.giveModules(t, checkTestInode+1, realModules())
			if err := rig.files.writeCheck(startCheck{PidfdInode: checkTestInode + 1, Verdict: startVerdictUsable}); err != nil {
				t.Fatal(err)
			}
		},
		"unreadable list": func(t *testing.T, rig checkRig) {
			if err := os.WriteFile(rig.files.path(vppStartModulesFile), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"unreadable result": func(t *testing.T, rig checkRig) {
			rig.giveModules(t, checkTestInode, realModules())
			if err := os.WriteFile(rig.files.path(vppStartCheckFile), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for hostName, host := range hosts {
			t.Run(name+"/"+hostName, func(t *testing.T) {
				forcedVPPSystemdModeFn = func() string { return host.mode }
				rig := newCheckRig(t, map[string]string{})
				rig.manager.unitName = host.unit
				rig.owned.spawned = false // As bindUnitProcess answers for a VPP that ran before.
				prepare(t, rig)
				if err := rig.settle(t); err != nil {
					t.Fatalf("the running VPP was refused: %v", err)
				}
				if len(*rig.asked) != 0 {
					t.Fatalf("VPP was asked %q", *rig.asked)
				}
				if got := rig.verdict(t); got != startVerdictNotChecked {
					t.Fatalf("stored verdict %s, want not-checked", got)
				}
				requireNotCheckedReport(t, host.fix)
			})
		}
	}
}

// requireNotCheckedReport checks that Ze reports a VPP that was not checked, with the
// command that restarts it.
func requireNotCheckedReport(t *testing.T, fix string) {
	t.Helper()
	if !hasWarningWithCode(doctorVPPNotCheckedCode) {
		t.Fatal("the report bus does not carry doctor-vpp-not-checked")
	}
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == doctorVPPNotCheckedCode && warnings[i].Fix != fix {
			t.Errorf("the report has the fix %q, want %q", warnings[i].Fix, fix)
		}
	}
}

// VALIDATES: AC-22: a second daemon keeps an unchecked VPP and warns again, and
// the report ends when a new process was checked.
// PREVENTS: a warning that nothing ends, or that one restart of ze ends.
func TestUncheckedVPPIsReportedUntilItRestarts(t *testing.T) {
	rig := newCheckRig(t, realAnswers(t))
	if err := rig.settle(t); err != nil {
		t.Fatal(err)
	}
	report.ClearWarning(processReportSource, doctorVPPNotCheckedCode, componentVPP) // A new daemon has an empty bus.
	if err := rig.settle(t); err != nil {
		t.Fatal(err)
	}
	if !hasWarningWithCode(doctorVPPNotCheckedCode) {
		t.Fatal("the second daemon does not report the unchecked VPP")
	}
	rig.owned.physical.inode = checkTestInode + 1
	rig.giveModules(t, checkTestInode+1, realModules())
	if err := rig.settle(t); err != nil {
		t.Fatal(err)
	}
	if hasWarningWithCode(doctorVPPNotCheckedCode) {
		t.Fatal("a checked VPP is still reported as not checked")
	}
}

// VALIDATES: a stored refusal stops the VPP of its own inode, and no other.
// PREVENTS: a new VPP that is stopped for a defect of the one before it.
func TestStoredCheckOfAnotherProcessIsAbsent(t *testing.T) {
	refused := startCheck{PidfdInode: checkTestInode, Verdict: startVerdictRefused,
		Refusal: &startRefusal{Code: doctorVPPModuleMissingCode, Problem: "VPP is not used: its crypto engine native did not load", Why: "why", Fix: moduleMissingFix}}
	rig := newCheckRig(t, realAnswers(t))
	if err := rig.files.writeCheck(refused); err != nil {
		t.Fatal(err)
	}
	err := rig.settle(t)
	if _, unusable := errors.AsType[*unusableVPPError](err); !unusable {
		t.Fatalf("a refused VPP was adopted: %v", err)
	}
	stored, err := rig.files.readRefusal()
	if err != nil || stored != *refused.Refusal {
		t.Fatalf("start-refusal holds %+v and %v, want the stored refusal", stored, err)
	}

	rig.owned.physical.inode = checkTestInode + 1
	rig.giveModules(t, checkTestInode+1, realModules())
	if err := rig.settle(t); err != nil {
		t.Fatalf("a new VPP was refused for the one before it: %v", err)
	}
}

// VALIDATES: the refusal of an earlier start is gone from the run folder and from
// the report bus after a check that passed, an adoption with a stored pass, an
// adoption without a check, and when VPP is disabled.
// PREVENTS: a doctor that reports a refusal while VPP runs (R-9).
func TestStartRefusalEndsWithItsCause(t *testing.T) {
	refusal := &bundleRefusalError{Code: doctorVPPMemoryShortCode, Message: "no memory", Why: "why", Fix: "free -m"}
	for name, end := range map[string]func(*testing.T, checkRig) error{
		"check passed": func(t *testing.T, rig checkRig) error {
			rig.giveModules(t, checkTestInode, realModules())
			return rig.settle(t)
		},
		"stored pass": func(t *testing.T, rig checkRig) error {
			return errors.Join(rig.files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable}), rig.settle(t))
		},
		"not checked": func(t *testing.T, rig checkRig) error { return rig.settle(t) },
		"disabled": func(_ *testing.T, rig checkRig) error {
			forgetVPPStart(rig.files)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newCheckRig(t, realAnswers(t))
			if err := rig.files.writeRefusal(refusal); err != nil {
				t.Fatal(err)
			}
			raiseBundleRefusalReport(refusal)
			if !hasWarningWithCode(doctorVPPMemoryShortCode) {
				t.Fatal("the refusal never reached the report bus")
			}
			if err := end(t, rig); err != nil {
				t.Fatal(err)
			}
			if _, err := rig.files.readRefusal(); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("start-refusal is still there: %v", err)
			}
			if hasWarningWithCode(doctorVPPMemoryShortCode) {
				t.Error("the report bus still carries the refusal")
			}
		})
	}
}

// startUnitVPP drives the real start of a systemd host against a VPP that runs in
// its unit. It answers whether that VPP was stopped, the events, and the error.
func startUnitVPP(t *testing.T, rig checkRig) (stopped bool, events []string, failure error) {
	t.Helper()
	peer, descriptor := newPeerTestWitness(t, checkTestInode)
	rig.manager.settings.APISocket = rig.files.path("api.sock")
	if err := os.WriteFile(rig.manager.settings.APISocket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	transport := rig.manager.connector.conn
	rig.manager.connector.conn, rig.manager.connector.connected, rig.manager.connector.generation = nil, false, 0

	connect, classify, terminate := connectVPPOnceFn, classifyPeerIdentityFn, terminateWitnessFn
	t.Cleanup(func() {
		connectVPPOnceFn, classifyPeerIdentityFn, terminateWitnessFn = connect, classify, terminate
	})
	connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
		return &identityWitnessedConnection{connectorConnection: transport, peer: peer}, nil
	}
	classifyPeerIdentityFn = func(*processWitness, string, string, string) (peerIdentityClassification, error) {
		return peerIdentityClassification{verdict: peerIdentityInUnit}, nil
	}
	rig.manager.unitTracker = nil
	terminateWitnessFn = func(witness *processWitness) error {
		stopped = witness == peer
		descriptor.mu.Lock()
		descriptor.dead = true
		descriptor.mu.Unlock()
		return nil
	}
	captured := captureVPPEvents(t)
	_, failure = rig.manager.startVPPInstance(t.Context(), "", vppevents.EventConnected)
	return stopped, eventNames(captured()), failure
}

// VALIDATES: AC-16: a VPP that lacks an engine is stopped through its pidfd, gets
// nothing but the questions of the check, and makes no ready event. The result is
// stored, and start-refusal says why.
// PREVENTS: IPsec and WireGuard with nothing to encrypt with.
func TestMissingEngineStopsVPPBeforeUse(t *testing.T) {
	answers := realAnswers(t)
	answers[vppShowCryptoEngines] = withoutLine(answers[vppShowCryptoEngines], "native")
	rig := newCheckRig(t, answers)
	rig.manager.settings.LCP.Enabled = true // A step that would program VPP.
	rig.giveModules(t, checkTestInode, realModules())
	stopped, events, err := startUnitVPP(t, rig)
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok || refusal.Code != doctorVPPModuleMissingCode {
		t.Fatalf("the start answers %v, want %s", err, doctorVPPModuleMissingCode)
	}
	if !stopped {
		t.Error("the refused VPP was not stopped")
	}
	if len(events) != 0 {
		t.Errorf("a refused VPP made the events %q", events)
	}
	if want := []string{vppShowPlugins, vppShowCryptoEngines, vppShowLogging, vppShowDrivers}; !slices.Equal(*rig.asked, want) {
		t.Errorf("VPP got %q, want %q", *rig.asked, want)
	}
	if got := rig.verdict(t); got != startVerdictRefused {
		t.Errorf("stored verdict %s, want refused", got)
	}
	if stored, err := rig.files.readRefusal(); err != nil || stored.Code != doctorVPPModuleMissingCode {
		t.Errorf("start-refusal holds %+v and %v", stored, err)
	}
}

// VALIDATES: a result that cannot be stored is a failed start: Ze stops that VPP,
// programs nothing, makes no ready event, and reports doctor-vpp-process with the
// error and its own fix.
// PREVENTS: a VPP that Ze programmed and that no later daemon can tell from an
// unchecked one.
func TestFailedCheckWriteIsAFailedStart(t *testing.T) {
	rig := newCheckRig(t, realAnswers(t))
	rig.manager.settings.LCP.Enabled = true
	rig.giveModules(t, checkTestInode, realModules())
	// A staged file cannot be renamed onto a folder that is not empty. The stored
	// check of another process is absent, and so is this one until the write.
	blocked := rig.files.path(vppStartCheckFile)
	writeBlocked := func() {
		if err := os.MkdirAll(filepath.Join(blocked, "held"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	drivers := rig.manager.connector.conn
	rig.manager.connector.conn = &recordingConnection{open: func(ctx context.Context) (api.Stream, error) {
		writeBlocked() // After the daemon looked for a stored result.
		return drivers.NewStream(ctx)
	}}
	stopped, events, err := startUnitVPP(t, rig)
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok || refusal.Code != codeDoctorVPPProcess {
		t.Fatalf("the start answers %v, want %s", err, codeDoctorVPPProcess)
	}
	if !stopped {
		t.Error("the VPP was not stopped")
	}
	if len(events) != 0 {
		t.Errorf("the start made the events %q", events)
	}
	if len(*rig.asked) != 3 {
		t.Errorf("VPP got %q, want the three questions of the check", *rig.asked)
	}

	rig.manager.reportStartFailure(err)
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); !present {
		t.Fatal("the report bus does not carry the failed write")
	}
	found := false
	for _, finding := range checkProcessPeer(diagnostic.DoctorCheckContext{}) {
		found = found || finding.Fix == refusal.Fix
	}
	if !found {
		t.Errorf("ze doctor does not print the fix %q", refusal.Fix)
	}
	rig.manager.endStartRefusal(rig.files)
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); present {
		t.Error("a good start does not end the report")
	}
}

// VALIDATES: a VPP that Ze started itself just now, and whose list cannot be read,
// is not used. Nothing forwards through it yet, so it is not kept.
// PREVENTS: a new VPP that runs unchecked on a host without systemd.
func TestStartedVPPWithoutListIsNotUsed(t *testing.T) {
	rig := newCheckRig(t, realAnswers(t))
	rig.manager.unitName = ""
	rig.owned.spawned = true // As bindManagedProcess answers for the child of this manager.
	err := rig.settle(t)
	if _, unusable := errors.AsType[*unusableVPPError](err); !unusable {
		t.Fatalf("the start answers %v, want a VPP that is not used", err)
	}
	rig.giveModules(t, checkTestInode, realModules())
	if err := rig.settle(t); err != nil {
		t.Fatalf("a VPP that loaded all it was given was refused: %v", err)
	}
}
