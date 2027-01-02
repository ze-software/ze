// Design: docs/architecture/vpp-direct-start.md -- a VPP process runs the startup command file once.
// Related: startup_cli.go -- runs the file, and calls this at each start and adoption
// Related: startfiles.go -- start-check, which holds the receipt
package vpp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	"github.com/ze-software/ze/internal/core/report"
)

const startupCLISubject = "startup-cli"

// runStartupCLIOnce runs the startup command file in a VPP that did not run one yet, and
// stores that it started and that it completed. Its commands are for the start of VPP, and
// VPP refuses some of them a second time. So a VPP that ran the file, or a part of it, runs
// it no more, also when the file was changed since: like every setting that VPP takes at its
// start, the change waits for the next restart, and a warning says so.
func (m *VPPManager) runStartupCLIOnce(ctx context.Context, owned managedConnection) error {
	path := m.settings.StartupCLIFile
	if m.startFiles == nil {
		if err := ExecuteStartupCLI(ctx, m.connector, owned.generation, path); err != nil {
			return err
		}
		report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
		return nil
	}
	digest, err := startupCLIDigest(path)
	if err != nil {
		return err
	}
	check, err := m.startFiles.readCheck(owned.physical.inode)
	// A VPP that Ze spawned just now ran nothing. Of any other one without a usable result
	// nobody can say what it ran.
	if !owned.spawned {
		switch {
		case err == nil && check.StartupCLI == digest:
			report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
			return nil
		case check.StartupCLI != "":
			m.warnStartupCLI(path + " changed after the running VPP ran it, so the change is not in VPP")
			return nil
		case check.StartupCLIStarted:
			m.warnStartupCLI(path + " did not run to its end in the running VPP, so VPP may lack some of its commands. Correct the file, then restart VPP")
			return nil
		case err != nil || check.Verdict == startVerdictNotChecked:
			m.warnStartupCLI("Ze cannot tell whether the running VPP ran " + path + ", so it does not run it")
			return nil //nolint:nilerr // the warning reports it, and a VPP that forwards stays in use
		}
	}
	if err := ctx.Err(); err != nil {
		return err // Nothing ran, so nothing is stored.
	}
	if err == nil {
		check.StartupCLIStarted = true
		err = m.startFiles.writeCheck(check)
	}
	if err != nil {
		return &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP is not used: Ze cannot store that it runs the startup command file " + path,
			Why:     "VPP refuses some commands a second time, so Ze runs the file only when a later ze can see that it did (" + err.Error() + "). Ze goes on trying",
			Fix:     "df -h " + m.startFiles.dir,
			Cause:   err,
		}
	}
	if err := ExecuteStartupCLI(ctx, m.connector, owned.generation, path); err != nil {
		return err
	}
	report.ClearWarning(processReportSource, codeDoctorVPPProcess, startupCLISubject)
	check.StartupCLI = digest
	if err := m.startFiles.writeCheck(check); err != nil {
		logger().Warn("vpp: Ze cannot store that VPP ran its startup command file to its end, so the next ze says that it did not",
			"code", codeDoctorVPPProcess, "file", path, "fix", "df -h "+m.startFiles.dir, "error", err)
	}
	return nil
}

func (m *VPPManager) warnStartupCLI(problem string) {
	fix := vppRestartCommand(m.unitName)
	report.RaiseWarningFix(processReportSource, codeDoctorVPPProcess, startupCLISubject,
		report.FitMessage(problem), fix, map[string]any{"file": m.settings.StartupCLIFile})
	logger().Warn("vpp: "+problem, "code", codeDoctorVPPProcess,
		"why", "VPP runs this file once, when it starts. A restart of VPP runs it, and stops its traffic until VPP is back",
		"fix", fix)
}

func startupCLIDigest(path string) (digest string, failure error) {
	file, err := openStartupCLIFile(path)
	if err != nil {
		return "", startupCLIFileError(path, err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			failure = errors.Join(failure, startupCLIFileError(path, err))
		}
	}()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", startupCLIFileError(path, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
