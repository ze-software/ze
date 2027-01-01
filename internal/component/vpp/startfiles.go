// Design: docs/architecture/vpp-direct-start.md -- the files in the run folder that the start command, the daemon and ze doctor share.
// Related: startcommand.go -- writes start-modules, start-record and start-refusal
// Related: modulecheck.go -- writes start-check, and reads all of them
package vpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	vppStartModulesFile = "start-modules"
	vppStartCheckFile   = "start-check"
	vppStartRefusalFile = "start-refusal"
	vppStartupConfFile  = "startup.conf"

	// startFileBytesMax bounds what a reader takes from one of the files.
	startFileBytesMax = 1 << 20
)

// vppModules names the files that VPP loads by itself while it starts. A plugin
// has its file name, a crypto engine and a driver the name that VPP registers.
type vppModules struct {
	Plugins       []string `json:"plugins"`
	CryptoEngines []string `json:"crypto-engines"`
	Drivers       []string `json:"drivers"`
}

// startModules is the content of start-modules: what one VPP process was given.
// The start command writes it, because the daemon rewrites startup.conf before it
// looks for a running VPP.
type startModules struct {
	PidfdInode uint64     `json:"pidfd-inode"`
	Modules    vppModules `json:"modules"`
}

// startVerdict says whether Ze may use the VPP that a start-check names.
type startVerdict string

const (
	startVerdictUsable     startVerdict = "usable"
	startVerdictRefused    startVerdict = "refused"
	startVerdictNotChecked startVerdict = "not-checked"
)

// refusedEngine is a crypto engine that VPP loaded and that refused this CPU.
type refusedEngine struct {
	Engine string `json:"engine"`
	Reason string `json:"reason"`
}

// startCheck is the content of start-check: the one check of what a VPP process
// loaded. It holds for the life of that process.
type startCheck struct {
	PidfdInode uint64          `json:"pidfd-inode"`
	Verdict    startVerdict    `json:"verdict"`
	Asked      vppModules      `json:"asked"`
	Warnings   []refusedEngine `json:"warnings"`
	Missing    vppModules      `json:"missing"`
	// Refusal is there for a refused VPP alone, so that a later daemon can say why.
	Refusal *startRefusal `json:"refusal,omitempty"`
	// StartupCLI is the SHA-256 of the startup-cli-file that this process ran to its end.
	// It is empty as long as none did.
	StartupCLI string `json:"startup-cli,omitempty"`
	// StartupCLIStarted says that Ze began to run a startup-cli-file in this process. Ze
	// stores it before the first command. Without StartupCLI, the file did not run to its end.
	StartupCLIStarted bool `json:"startup-cli-started,omitempty"`
}

// startRefusal is the content of start-refusal: why the last start was refused.
type startRefusal struct {
	Code    string `json:"code"`
	Problem string `json:"problem"`
	Why     string `json:"why"`
	Fix     string `json:"fix"`
}

func newStartRefusal(refusal *bundleRefusalError) startRefusal {
	return startRefusal{Code: refusal.Code, Problem: refusal.Message, Why: refusal.reason(), Fix: refusal.Fix}
}

func (r startRefusal) asError() *bundleRefusalError {
	return &bundleRefusalError{Code: r.Code, Message: r.Problem, Why: r.Why, Fix: r.Fix}
}

// vppStartFiles is the folder that holds the files, /run/ze-vpp in the product.
type vppStartFiles struct{ dir string }

func (f vppStartFiles) path(name string) string { return filepath.Join(f.dir, name) }

// readModules answers what the VPP process of inode was given. A file of another
// process counts as absent: the error then matches os.ErrNotExist. Any other
// error says that the file is there and cannot be read.
func (f vppStartFiles) readModules(inode uint64) (vppModules, error) {
	var stored startModules
	if err := readStartFile(f.path(vppStartModulesFile), &stored); err != nil {
		return vppModules{}, err
	}
	if err := checkStartFileOwner(vppStartModulesFile, stored.PidfdInode, inode); err != nil {
		return vppModules{}, err
	}
	return stored.Modules, nil
}

// readCheck answers the stored check of the VPP process of inode, with the errors
// of readModules.
func (f vppStartFiles) readCheck(inode uint64) (startCheck, error) {
	var stored startCheck
	if err := readStartFile(f.path(vppStartCheckFile), &stored); err != nil {
		return startCheck{}, err
	}
	if err := checkStartFileOwner(vppStartCheckFile, stored.PidfdInode, inode); err != nil {
		return startCheck{}, err
	}
	switch stored.Verdict {
	case startVerdictUsable, startVerdictNotChecked:
		return stored, nil
	case startVerdictRefused:
		if stored.Refusal == nil {
			return startCheck{}, fmt.Errorf("%s refuses VPP and does not say why", vppStartCheckFile)
		}
		return stored, nil
	default: // The set is open: the file can come from another release.
		return startCheck{}, fmt.Errorf("%s holds the unknown verdict %q", vppStartCheckFile, stored.Verdict)
	}
}

func (f vppStartFiles) writeCheck(check startCheck) error {
	return writeStartFile(f.path(vppStartCheckFile), check)
}

// readRefusal answers why the last start was refused. An absent file matches
// os.ErrNotExist.
func (f vppStartFiles) readRefusal() (startRefusal, error) {
	var stored startRefusal
	if err := readStartFile(f.path(vppStartRefusalFile), &stored); err != nil {
		return startRefusal{}, err
	}
	for name, value := range map[string]string{"code": stored.Code, "problem": stored.Problem, "fix": stored.Fix} {
		if value == "" {
			return startRefusal{}, fmt.Errorf("%s has no %s", vppStartRefusalFile, name)
		}
	}
	return stored, nil
}

func (f vppStartFiles) writeRefusal(refusal *bundleRefusalError) error {
	return writeStartFile(f.path(vppStartRefusalFile), newStartRefusal(refusal))
}

// refusalMark identifies the refusal that is there now, and is nil for none. Each
// write puts a new file in place, so a start that was refused changes the mark.
func (f vppStartFiles) refusalMark() os.FileInfo {
	info, err := os.Stat(f.path(vppStartRefusalFile))
	// refuse-by-default: guards vppStartFiles.refusalChanged -- without a file to compare, a refusal that appears later is new
	if err != nil {
		return nil
	}
	return info
}

func (f vppStartFiles) refusalChanged(before os.FileInfo) bool {
	now := f.refusalMark()
	if now == nil {
		return false
	}
	if before == nil {
		return true
	}
	return !os.SameFile(before, now) || !before.ModTime().Equal(now.ModTime())
}

// remove deletes the named files. One that is not there is no error.
func (f vppStartFiles) remove(names ...string) error {
	failed := make([]error, 0, len(names))
	for _, name := range names {
		if err := os.Remove(f.path(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

func checkStartFileOwner(name string, stored, inode uint64) error {
	if stored == 0 {
		return fmt.Errorf("%s names no process", name)
	}
	if stored != inode {
		return fmt.Errorf("%s belongs to another VPP process: %w", name, os.ErrNotExist)
	}
	return nil
}

func readStartFile(path string, content any) error {
	file, err := os.Open(path) //nolint:gosec // G304: a fixed name in Ze's run folder.
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // Read-only.
	data, err := io.ReadAll(io.LimitReader(file, startFileBytesMax))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, content); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// writeStartFile puts content at path, as publishRunFile does.
func writeStartFile(path string, content any) error {
	payload, err := json.Marshal(content)
	if err != nil {
		return err
	}
	return publishRunFile(path, append(payload, '\n'))
}

// publishRunFile puts payload at path by an atomic rename, so a reader never sees a
// part of it.
func publishRunFile(path string, payload []byte) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "." {
		return errors.New("the path of the file is empty")
	}
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	staged, err := os.CreateTemp(dir, "."+filepath.Base(clean)+"-*")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if published {
			return
		}
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()
	if _, err := staged.Write(payload); err != nil {
		return err
	}
	if err := staged.Chmod(0o644); err != nil {
		return err
	}
	if err := staged.Sync(); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := os.Rename(staged.Name(), clean); err != nil {
		return err
	}
	published = true
	return nil
}
