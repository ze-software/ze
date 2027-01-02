// Design: docs/architecture/vpp-direct-start.md -- a VPP process runs the startup command file once.
package vpp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// newStartupCLIRig is a checked VPP that runs, and a startup command file for it.
func newStartupCLIRig(t *testing.T) (rig checkRig, path string) {
	t.Helper()
	rig = newCheckRig(t, nil)
	if err := rig.files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "commands.cli")
	writeStartupCLI(t, path, "create loopback interface\n")
	rig.manager.settings.StartupCLIFile = path
	return rig, path
}

func writeStartupCLI(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: AC-9: a VPP process runs the startup command file once. An adopted VPP that
// ran it gets no command, also when the file was changed since. Another VPP process runs
// it again.
// PREVENTS: an adopted VPP that stays out of use, because it refuses a command that it
// already ran, and a warning that asks for a restart of VPP when nothing changed.
func TestStartupCLIRunsOnceInAVPP(t *testing.T) {
	rig, path := newStartupCLIRig(t)
	before := logger()
	t.Cleanup(func() { setVPPLogger(before) })
	var log bytes.Buffer
	setVPPLogger(slog.New(slog.NewTextHandler(&log, nil)))
	const changed = "changed after the running VPP ran it"
	command := "exec " + path
	settle := func(want ...string) {
		t.Helper()
		if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(*rig.asked, want) {
			t.Errorf("VPP got %q, want %q", *rig.asked, want)
		}
	}
	settle(command)
	settle(command)
	if strings.Contains(log.String(), changed) {
		t.Errorf("an unchanged file is reported as changed:\n%s", log.String())
	}
	writeStartupCLI(t, path, "create loopback interface\nshow version\n")
	settle(command)
	if !strings.Contains(log.String(), changed) {
		t.Errorf("a changed file is not reported:\n%s", log.String())
	}

	rig.owned.physical.inode++
	if err := rig.files.writeCheck(startCheck{PidfdInode: rig.owned.physical.inode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	settle(command, command)
}

// VALIDATES: AC-22: nobody can say what a VPP without a usable result ran, so Ze does not
// run the file in it, and uses it.
func TestStartupCLIIsNotRunInAnUncheckedVPP(t *testing.T) {
	rig, _ := newStartupCLIRig(t)
	if err := rig.files.remove(vppStartCheckFile); err != nil {
		t.Fatal(err)
	}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}
	if len(*rig.asked) != 0 {
		t.Errorf("VPP got %q", *rig.asked)
	}
}

// VALIDATES: Ze stores that the file starts before VPP gets its first command. When it fails
// half way, the next try on the same process does not run it again: it uses that VPP, and
// warns with the command that restarts VPP. The next VPP process runs it from the top.
// PREVENTS: a second loopback at each try, because the commands before the failed one ran.
func TestStartupCLIThatFailedRunsNoMoreInThatVPP(t *testing.T) {
	rig, path := newStartupCLIRig(t)
	before := logger()
	t.Cleanup(func() { setVPPLogger(before) })
	var log bytes.Buffer
	setVPPLogger(slog.New(slog.NewTextHandler(&log, nil)))
	var atCommand startCheck
	var readErr error
	rig.manager.connector.conn = &recordingConnection{open: func(ctx context.Context) (api.Stream, error) {
		stream := &startupCLITestStream{ctx: ctx}
		stream.receive = func() (api.Message, error) {
			request, ok := stream.request.(*startupCLIRequest)
			if !ok {
				return nil, errors.New("no command was sent")
			}
			*rig.asked = append(*rig.asked, request.Cmd)
			atCommand, readErr = rig.files.readCheck(rig.owned.physical.inode)
			return &startupCLIReply{Retval: -1, Reply: "unknown input"}, nil
		}
		return stream, nil
	}}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err == nil {
		t.Error("a file that failed half way counts as completed")
	}
	if readErr != nil || !atCommand.StartupCLIStarted || atCommand.StartupCLI != "" {
		t.Errorf("while the file runs, start-check holds %+v and %v, want that it started and did not complete", atCommand, readErr)
	}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Errorf("the next try does not use that VPP: %v", err)
	}
	if want := []string{"exec " + path}; !slices.Equal(*rig.asked, want) {
		t.Errorf("VPP got %q, want %q", *rig.asked, want)
	}
	for _, want := range []string{path + " did not run to its end", "sudo systemctl restart ze-vpp@26.53.41.service"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log does not say %q:\n%s", want, log.String())
		}
	}

	rig.owned.physical.inode++
	if err := rig.files.writeCheck(startCheck{PidfdInode: rig.owned.physical.inode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err == nil {
		t.Error("the next VPP process did not run the file")
	}
	if len(*rig.asked) != 2 {
		t.Errorf("VPP got %q, want the file once in each process", *rig.asked)
	}
}

// VALIDATES: a VPP gets no command of the file when Ze cannot store that it starts.
// PREVENTS: a later ze that runs the file again, because nothing says that it ran.
func TestStartupCLINeedsItsMark(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into every folder")
	}
	rig, _ := newStartupCLIRig(t)
	if err := os.Chmod(rig.files.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rig.files.dir, 0o700) })
	refusal := refusalOf(t, rig.manager.runManagedStartupSteps(t.Context(), rig.owned))
	if want := "df -h " + rig.files.dir; refusal.Code != codeDoctorVPPProcess || refusal.Fix != want {
		t.Errorf("got %s with the fix %q, want %s with %q", refusal.Code, refusal.Fix, codeDoctorVPPProcess, want)
	}
	if len(*rig.asked) != 0 {
		t.Errorf("VPP got %q", *rig.asked)
	}
}

// VALIDATES: a file that did not run to its end is not stored as completed.
func TestFailedStartupCLIIsNotStored(t *testing.T) {
	rig, _ := newStartupCLIRig(t)
	rig.manager.connector.conn = &recordingConnection{open: func(context.Context) (api.Stream, error) { return nil, io.EOF }}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err == nil {
		t.Error("a file that did not run counts as completed")
	}
	check, err := rig.files.readCheck(checkTestInode)
	if err != nil {
		t.Fatal(err)
	}
	if check.StartupCLI != "" {
		t.Errorf("start-check says that the file %s completed", check.StartupCLI)
	}
}

// VALIDATES: 6f: warnStartupCLI raises a report warning under startupCLISubject
// (visible to show warnings and ze doctor), and clears when a fresh VPP finishes
// running the file or when StartupCLIFile is unconfigured.
// PREVENTS: startup CLI mismatch/incomplete warnings invisible to show warnings and ze doctor.
func TestStartupCLIWarningReachesReportAndClears(t *testing.T) {
	t.Cleanup(func() {
		report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
	})
	report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)

	rig, path := newStartupCLIRig(t)
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}

	// Changing the file after the running VPP ran it raises the warning in report & doctor.
	writeStartupCLI(t, path, "create loopback interface\nshow version\n")
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}
	var matched []report.Issue
	for _, w := range report.Warnings() {
		if w.Code == codeDoctorVPPProcess && w.Subject == startupCLISubject {
			matched = append(matched, w)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("startup-cli warnings = %+v, want 1", matched)
	}
	if !strings.Contains(matched[0].Message, "changed after the running VPP ran it") {
		t.Errorf("warning message = %q", matched[0].Message)
	}
	foundDoctor := false
	for _, f := range checkProcessPeer(diagnostic.DoctorCheckContext{}) {
		if f.Code == codeDoctorVPPProcess && strings.Contains(f.Message, "changed after the running VPP ran it") {
			foundDoctor = true
			break
		}
	}
	if !foundDoctor {
		t.Error("startup-cli warning missing from ze doctor findings")
	}

	// A fresh VPP process running the file clears the warning.
	rig.owned.physical.inode++
	if err := rig.files.writeCheck(startCheck{PidfdInode: rig.owned.physical.inode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startupCLISubject); present {
		t.Error("startup-cli warning remained after fresh VPP completed the file")
	}

	// Incomplete startup CLI in an adopted VPP raises the warning, and clearing
	// StartupCLIFile clears the warning on the next runManagedStartupSteps.
	if err := rig.files.writeCheck(startCheck{
		PidfdInode:        rig.owned.physical.inode,
		Verdict:           startVerdictUsable,
		StartupCLIStarted: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startupCLISubject); !present {
		t.Fatal("incomplete startup-cli warning missing from report")
	}
	rig.manager.settings.StartupCLIFile = ""
	if err := rig.manager.runManagedStartupSteps(t.Context(), rig.owned); err != nil {
		t.Fatal(err)
	}
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startupCLISubject); present {
		t.Error("startup-cli warning remained after StartupCLIFile was cleared")
	}
}
