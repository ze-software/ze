// Design: docs/architecture/vpp-direct-start.md -- what VPP prints without systemd: its file and the limit.
// Related: lifecycle.go -- startExecVPPInstance gives VPP the file of openVPPOutput
// Related: conn_health.go -- the worker that calls limitVPPOutput while VPP answers
package vpp

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	vppOutputFile = "vpp-output"
	// vppOutputBeforeFile keeps the last words of a VPP that crashed while the next runs.
	vppOutputBeforeFile = "vpp-output.before"

	// vppOutputBytesMax is where Ze cuts the file that VPP prints into. The run folder is
	// memory, which a small router has little of. With the file of the VPP before, the
	// output takes about twice this.
	vppOutputBytesMax = 1 << 20
	// vppOutputBytesKept is what stays of it: some 2000 lines, which hold the last words of
	// a VPP that crashes right after a cut.
	vppOutputBytesKept = 256 << 10
)

// openVPPOutput opens the file that takes what the start command and VPP print, on a host
// without systemd. VPP outlives a ze that is killed, so it MUST NOT print into something
// that ends with ze: os.Stderr is a pipe that goroutines of ze read (crashlog.Init), and a
// write to a pipe without a reader gives EPIPE and SIGPIPE. It MUST be opened with O_APPEND,
// because limitVPPOutput cuts it while VPP writes. The caller closes it once VPP has started.
func (m *VPPManager) openVPPOutput() (*os.File, error) {
	path := filepath.Join(m.confDir, vppOutputFile)
	err := os.Rename(path, filepath.Join(m.confDir, vppOutputBeforeFile))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	var output *os.File
	if err == nil {
		output, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o640) //nolint:gosec // G304: a fixed name in Ze's run folder.
	}
	if err != nil {
		return nil, &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP cannot start: Ze cannot open the file for what VPP prints",
			Fix:     "sudo ls -la " + m.confDir,
			Cause:   err,
		}
	}
	return output, nil
}

// limitVPPOutput keeps the file of openVPPOutput within vppOutputBytesMax. The health
// worker of the connection calls it after each answer of VPP, so an adopted VPP has the
// limit too, and the output of a VPP that ended stays as it is.
func (m *VPPManager) limitVPPOutput() {
	path := filepath.Join(m.confDir, vppOutputFile)
	err := cutVPPOutput(path)
	if err == nil {
		m.outputNotCut.Store(false)
		return
	}
	if m.outputNotCut.Swap(true) {
		return // The log says it already, and this runs each second.
	}
	logger().Warn("vpp: Ze cannot cut "+path+", which takes what VPP prints", "code", codeDoctorVPPProcess,
		"why", "The file grows as long as VPP runs. When its folder is full, Ze cannot start VPP again",
		"fix", "sudo ls -ld "+path, "error", err)
}

// cutVPPOutput leaves the last vppOutputBytesKept of a file that passed vppOutputBytesMax.
// VPP holds the file open, so it has to stay the same file, and no new one can take its
// place by a rename. VPP appends (O_APPEND), so its next line follows what stays. A line
// that VPP prints between the read and the truncation is lost.
func cutVPPOutput(path string) (failure error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0) //nolint:gosec // G304: a fixed name in Ze's run folder.
	if errors.Is(err, os.ErrNotExist) {
		return nil // With systemd, VPP prints into the journal.
	}
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() <= vppOutputBytesMax {
		return nil
	}
	if _, err := file.Seek(-vppOutputBytesKept, io.SeekEnd); err != nil {
		return err
	}
	// VPP can print meanwhile. The limit ends the read.
	last, err := io.ReadAll(io.LimitReader(file, vppOutputBytesMax))
	if err != nil {
		return err
	}
	if err := file.Truncate(0); err != nil {
		return err
	}
	_, err = file.Write(last)
	return err
}
