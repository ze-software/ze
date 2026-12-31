// Design: docs/architecture/appliance/device-config.md -- the boot inbox and the one try of its file
// Related: pushed_inbox_report.go -- what the operator reads about each outcome.
// Related: pushed_config.go -- judgeConfigBeforeBoot, the verdict given before the boot.
// Related: ze_core_start.go -- cmdStart hands the step that takes the file to the hub.
// Related: hub/pushed_try.go -- PushedTry, the start with the text of a taken file.

//go:build ze_core

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// The names the file of the inbox takes beside its own. The name is the whole
// memory of the try: a taken file that a start finds had its try already.
const (
	pushedTakenSuffix   = ".taken"
	pushedRefusedSuffix = ".refused"
)

// errPushedEmpty refuses a file that sets nothing. The parser accepts one, and
// Ze would run without interfaces, SSH or routing.
var errPushedEmpty = errors.New("the file holds no setting")

// pushedFiles is the file operations of the inbox, which a test replaces to
// make one of them fail.
type pushedFiles struct {
	rename     func(from, to string) error
	remove     func(name string) error
	read       func(name string) ([]byte, error)
	syncFolder func(dir string) error
}

// pushedInbox takes the file of the boot inbox for one try. An operator or a
// provisioning system writes that file, so it stays a raw file and Ze only
// renames or removes it.
//
// One rule holds for every failure: Ze runs only a file that this start renamed
// itself. NOT safe for concurrent use.
type pushedInbox struct {
	path       string // the inbox file
	configName string // the stored configuration
	plugins    []string
	files      pushedFiles
}

// newPushedInbox answers the inbox at path for a start of the stored
// configuration configName. plugins is the plugin list of the command line.
func newPushedInbox(path, configName string, plugins []string) *pushedInbox {
	return &pushedInbox{
		path:       path,
		configName: configName,
		plugins:    plugins,
		files: pushedFiles{
			rename:     os.Rename,
			remove:     os.Remove,
			read:       os.ReadFile,
			syncFolder: syncPushedFolder,
		},
	}
}

func pushedTakenPath(inbox string) string   { return inbox + pushedTakenSuffix }
func pushedRefusedPath(inbox string) string { return inbox + pushedRefusedSuffix }

// take is hub.TakePushedConfig: it settles the file of an earlier try, takes a
// new one, and answers the try of this start, or nil to run stored, the
// configuration this start would run without the inbox.
func (in *pushedInbox) take(stored []byte) *hub.PushedTry {
	if !in.settleEarlierTry(stored) {
		return nil
	}
	if !in.rename() {
		return nil
	}
	text, err := in.readTaken()
	// refuse-by-default: guards cmdStart -- nil runs the stored configuration, and refuse reported the cause
	if err != nil {
		in.refuse(err, in.unusable)
		return nil
	}
	if !holdsSetting(text) {
		in.refuse(errPushedEmpty, in.refusedBeforeBoot)
		return nil
	}
	if bytes.Equal(text, stored) {
		if in.clear() {
			in.reportUsed()
		}
		return nil
	}
	// A verdict left to the boot comes back as a refusal of this start
	// (hub.RescueRequest.Pushed), so nothing is armed for it here.
	// refuse-by-default: guards cmdStart -- nil runs the stored configuration, and refuse reported the cause
	if _, err := judgeConfigBeforeBoot(text, stored, in.plugins, infra.ReadConfigToStore); err != nil {
		in.refuse(err, in.refusedBeforeBoot)
		return nil
	}
	slogutil.Logger("config").Info("Ze starts with the pushed configuration, and keeps it once it serves", "file", in.path)
	return &hub.PushedTry{
		Text:     text,
		KeptPath: pushedRefusedPath(in.path),
		OnActive: func() {
			if in.clear() {
				in.reportUsed()
			}
		},
		OnRecordFailed: func(cause error) {
			reportPushed(in.recordFailed(cause), codePushedRecordFailed)
		},
	}
}

// settleEarlierTry ends the try of an earlier start, whose file is still there
// under its taken name. A file that holds the stored configuration had a
// successful try, and only its removal is missing. Any other one did not. It
// answers false when the file could not be settled: no new file is taken then.
func (in *pushedInbox) settleEarlierTry(stored []byte) bool {
	text, err := in.files.read(pushedTakenPath(in.path))
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err == nil {
		if bytes.Equal(text, stored) {
			return in.clear()
		}
	}
	renamed, unsynced := in.setAside(err)
	if !renamed {
		return false
	}
	if unsynced != nil {
		reportPushed(in.unusable(unsynced), hub.CodeDoctorConfigPushNotApplied)
		return false
	}
	reportPushed(in.earlierTryFailed(err), hub.CodeDoctorConfigPushNotApplied)
	return true
}

// rename gives the inbox file its taken name. It answers false when there is no
// file, or when it could not be renamed, which it reports.
func (in *pushedInbox) rename() bool {
	err := in.files.rename(in.path, pushedTakenPath(in.path))
	if err == nil {
		return true
	}
	// A read-only file system refuses the rename of an absent file too, so the
	// name is what tells an empty inbox.
	if _, statErr := os.Lstat(in.path); errors.Is(statErr, fs.ErrNotExist) {
		return false
	}
	reportPushed(in.notTaken(err), hub.CodeDoctorConfigPushNotApplied)
	return false
}

// readTaken answers the text of the file this start renamed. The folder is
// synced first: a power failure that brought the inbox name back would give the
// file a second try.
func (in *pushedInbox) readTaken() ([]byte, error) {
	if err := in.files.syncFolder(filepath.Dir(in.path)); err != nil {
		return nil, err
	}
	return in.files.read(pushedTakenPath(in.path))
}

// refuse keeps the taken file under its refused name and reports message.
func (in *pushedInbox) refuse(cause error, message pushedMessage) {
	renamed, unsynced := in.setAside(cause)
	if !renamed {
		return
	}
	reportPushed(message(errors.Join(cause, unsynced)), hub.CodeDoctorConfigPushNotApplied)
}

// setAside gives the taken file its refused name, with its bytes unchanged.
// renamed is false when that failed, which it reports with why, the reason the
// file is not used (nil when there is none to add). unsynced is the failure to
// make the new name durable, which the caller reports: the taken name can come
// back after a power failure, and it never runs.
func (in *pushedInbox) setAside(why error) (renamed bool, unsynced error) {
	if err := in.files.rename(pushedTakenPath(in.path), pushedRefusedPath(in.path)); err != nil {
		reportPushed(in.notCleared(err, why), hub.CodeDoctorConfigPushNotCleared)
		return false, nil
	}
	return true, in.files.syncFolder(filepath.Dir(in.path))
}

// clear removes the taken file, whose text is the stored configuration. It
// answers false when that failed, which it reports.
func (in *pushedInbox) clear() bool {
	err := in.files.remove(pushedTakenPath(in.path))
	if err == nil {
		err = in.files.syncFolder(filepath.Dir(in.path))
	}
	// refuse-by-default: guards settleEarlierTry -- false takes no new file while the taken one is there, and the cause is reported
	if err != nil {
		reportPushed(in.notCleared(err, nil), hub.CodeDoctorConfigPushNotCleared)
		return false
	}
	return true
}

// holdsSetting reports whether text sets anything: it holds a line that is
// neither blank nor a comment. A line that starts with "#" and a name is no
// comment but the metadata of a set line, which the format says.
func holdsSetting(text []byte) bool {
	if config.DetectFormat(string(text)) == config.FormatSetMeta {
		return true
	}
	for line := range strings.SplitSeq(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			return true
		}
	}
	return false
}

// syncPushedFolder waits until the names in dir are on the disk.
func syncPushedFolder(dir string) error {
	folder, err := os.Open(dir) //nolint:gosec // the folder of the fixed appliance inbox path
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}
