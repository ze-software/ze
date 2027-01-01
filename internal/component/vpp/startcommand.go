// Design: docs/research/vpp-deployment-reference.md -- the VPP start command: check VPP, record the start, become VPP.
// Design: docs/architecture/vpp-direct-start.md -- VPP starts from the bytes in the ze binary.
// Related: bundle.go -- where VPP comes from
// Related: memorystart.go -- the load into memory, and what each refusal says
// Related: startupchoice.go -- what the command reads from startup.conf
// Related: startfiles.go -- the files that the daemon and ze doctor read afterwards
// Related: startlock.go -- the lock that this command takes before the load
package vpp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppRuntimeSub      = "bundle"
	vppRuntimeExecSub  = "exec"
	vppRuntimeInfoSub  = "info"
	vppRuntimeExecPath = "vpp bundle exec"
	vppRuntimeInfoPath = "vpp bundle info"

	// zeRestartFix makes the daemon write startup.conf and start VPP again.
	zeRestartFix = "ze request restart"
)

// StartRecord records the identity of the VPP process started through
// `ze vpp bundle exec` so Ze correlates the API socket via SO_PEERPIDFD
// without reading /proc/<pid>/exe.
type StartRecord struct {
	PID            int    `json:"pid"`
	PidfdInode     uint64 `json:"pidfd_inode"`
	Version        string `json:"version"`
	SourceCommit   string `json:"source_commit"`
	PatchDigest    string `json:"patch_digest"`
	ManifestSHA256 string `json:"manifest_sha256"`
}

var (
	execProcessFn       = crashlog.Exec
	currentPidfdInodeFn = currentPidfdInode
)

func runVPPCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeVPPUsage(stderr)
		return 1
	}
	sub := args[0]
	if isVPPHelpArg(sub) {
		writeVPPUsage(stdout)
		return 0
	}
	if sub != vppRuntimeSub {
		writeVPPOperErr(stderr, opererr.New(
			"unknown vpp subcommand "+strconv.Quote(sub),
			"only 'bundle' is supported under 'ze vpp'",
			"ze vpp bundle exec",
		))
		writeVPPUsage(stderr)
		return 1
	}
	return runVPPRuntime(args[1:], stdout, stderr)
}

func runVPPRuntime(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeVPPRuntimeUsage(stderr)
		return 1
	}
	action := args[0]
	if isVPPHelpArg(action) {
		writeVPPRuntimeUsage(stdout)
		return 0
	}
	switch action {
	case vppRuntimeExecSub:
		return runVPPRuntimeExec(args[1:], stdout, stderr)
	case vppRuntimeInfoSub:
		return runVPPRuntimeInfo(args[1:], stdout, stderr)
	default:
		writeVPPOperErr(stderr, opererr.New(
			"unknown vpp bundle action "+strconv.Quote(action),
			"only 'exec' and 'info' are supported under 'ze vpp bundle'",
			"ze vpp bundle info",
		))
		writeVPPRuntimeUsage(stderr)
		return 1
	}
}

func runVPPRuntimeExec(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		if isVPPHelpArg(args[0]) {
			writeVPPRuntimeExecUsage(stdout)
			return 0
		}
	}

	fs := flag.NewFlagSet("ze "+vppRuntimeExecPath, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { writeVPPRuntimeExecUsage(stderr) }
	runDir := vppRunDir()
	defaultConf := filepath.Join(runDir, vppStartupConfFile)
	defaultRecord := filepath.Join(runDir, "start-record")
	confPath := fs.String("config", defaultConf, "path to VPP startup configuration file")
	startRecordPath := fs.String("start-record", defaultRecord, "path to atomic VPP start-record metadata file")
	bundleDir := fs.String("bundle-dir", "", "path to VPP bundle directory override")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() > 0 {
		writeVPPOperErr(stderr, opererr.New(
			"unexpected argument "+strconv.Quote(fs.Arg(0)),
			"ze vpp bundle exec accepts only --config, --start-record, and --bundle-dir flags",
			"ze vpp bundle exec --config /run/ze-vpp/startup.conf",
		))
		return 1
	}

	command := startVPPCommand{confPath: *confPath, startRecordPath: *startRecordPath, bundleDir: *bundleDir, stderr: stderr}
	command.reportRefusal(command.run())
	return 1
}

// startVPPCommand is one run of `ze vpp bundle exec`.
type startVPPCommand struct {
	confPath        string
	startRecordPath string
	bundleDir       string
	stderr          io.Writer
}

// run becomes VPP, so it returns only with the reason why it did not, which holds
// a *bundleRefusalError. Every refusal except one of the start itself comes before the start record is written,
// so no record names a VPP that never ran.
func (c startVPPCommand) run() error {
	conf, choice, err := c.readChoice()
	if err != nil {
		return err
	}
	typedDir := strings.TrimSpace(c.bundleDir)
	if typedDir == "" && choice.pluginDir == "" && c.readsZeConf() {
		return c.confWithoutPath()
	}
	lock, err := takeStartLock(startLockBeside(c.startRecordPath))
	if err != nil {
		return c.lockRefusal(err)
	}
	// Only a refusal gets here. A start that succeeds takes the lock along.
	defer func() { _ = lock.release() }()
	bundle, err := startCommandBundle(typedDir, c.confPath, choice)
	if err != nil {
		return err
	}
	if err := checkVPPFiles(bundle); err != nil {
		return err
	}
	asked, files, err := bundle.modules(choice.plugins)
	if err != nil {
		return memoryStartRefusal(err, bundle, choice)
	}
	if !bundle.fromMemory() {
		if err := c.writeRecords(bundle, asked, conf); err != nil {
			return err
		}
		return c.becomeVPPFromFiles(bundle)
	}

	program, err := c.loadVPP(bundle, files)
	if err != nil {
		return memoryStartRefusal(err, bundle, choice)
	}
	if err := c.writeRecords(bundle, asked, conf); err != nil {
		return errors.Join(err, program.Close())
	}
	err = program.Become(os.Environ(), "-c", c.confPath)
	return errors.Join(memoryStartRefusal(err, bundle, choice), program.Close())
}

// lockRefusal says why this start command starts nothing: another VPP of Ze loads or runs,
// or the lock that would tell cannot be taken.
func (c startVPPCommand) lockRefusal(cause error) *bundleRefusalError {
	if held, ok := errors.AsType[*startLockHeldError](cause); ok {
		return &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP is not started: another VPP of Ze loads or runs already (process " + strconv.Itoa(held.pid) + ")",
			Why:     "Two VPPs cannot share the sockets and the network cards. Ze finds that VPP by itself, and uses it or ends it",
			Fix:     followVPPCommand,
			Cause:   cause,
		}
	}
	target := startLockBeside(c.startRecordPath)
	refusal := &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Ze cannot lock " + target,
		Why:     "The lock keeps Ze from starting a second VPP beside one that loads or runs (" + cause.Error() + ")",
		Fix:     "sudo ls -la " + c.startFiles().dir,
		Cause:   cause,
	}
	// takeStartLock also makes the run folder. A folder above it that refuses that is not to
	// be given away, so only the file itself gets this fix.
	denied, ok := errors.AsType[*os.PathError](cause)
	if ok && denied.Path == target && errors.Is(denied.Err, syscall.EACCES) {
		if _, err := os.Lstat(target); err != nil {
			target = filepath.Dir(target) // This user may not make the file there, or not look.
		}
		refusal.Why += ". This user may not write " + target +
			", as after a start of VPP by hand with sudo. The command gives it to this user. A VPP that runs keeps its lock"
		refusal.Fix = "sudo chown " + processOwner() + " " + target
	}
	return refusal
}

// processOwner answers the user and the group of this process as chown takes them. One
// without a name on this host stays a number, which chown takes too.
func processOwner() string {
	owner, group := strconv.Itoa(os.Geteuid()), strconv.Itoa(os.Getegid())
	if account, err := user.LookupId(owner); err == nil {
		owner = account.Username
	}
	if named, err := user.LookupGroupId(group); err == nil {
		group = named.Name
	}
	return owner + ":" + group
}

// readChoice answers the text of startup.conf and what it says.
func (c startVPPCommand) readChoice() ([]byte, startupChoice, error) {
	if strings.TrimSpace(c.confPath) == "" {
		return nil, startupChoice{}, &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP cannot start: the path of its startup configuration is empty",
			Why:     "VPP reads its plugins and its sockets from that file.",
			Fix:     "ze vpp bundle exec --config " + DefaultRunDir + "/startup.conf",
		}
	}
	text, err := os.ReadFile(c.confPath)
	if err != nil {
		return nil, startupChoice{}, c.unreadableConf(err)
	}
	choice, err := parseStartupChoice(string(text))
	if err != nil {
		return nil, startupChoice{}, c.unreadableConf(err)
	}
	return text, choice, nil
}

// readsZeConf says that the startup configuration is the file that the daemon
// writes, and not one that a person wrote and named with --config. The place tells
// them apart: the daemon writes one file, always there, and always whole.
func (c startVPPCommand) readsZeConf() bool {
	return filepath.Clean(c.confPath) == filepath.Join(vppRunDir(), vppStartupConfFile)
}

func (c startVPPCommand) confWithoutPath() *bundleRefusalError {
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: " + c.confPath + " does not say where VPP comes from",
		Why:     "Ze writes this file with a path line in its plugins section, and the line is not there, so the file was changed or is not from this Ze.",
		Fix:     zeRestartFix,
	}
}

// checkConfUnchanged reads startup.conf again. VPP reads the file by itself after
// this process became VPP, so a file that the daemon replaced during the load would
// give VPP other plugins and sockets than Ze loaded and recorded.
func (c startVPPCommand) checkConfUnchanged(loaded []byte) error {
	now, err := os.ReadFile(c.confPath)
	if err != nil {
		return c.unreadableConf(err)
	}
	if bytes.Equal(loaded, now) {
		return nil
	}
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: " + c.confPath + " changed while Ze loaded VPP",
		Why:     "VPP would read other settings than the ones Ze loaded its files for. Ze starts VPP again by itself with the new file.",
		Fix:     zeRestartFix,
	}
}

func (c startVPPCommand) unreadableConf(cause error) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Ze cannot read its startup configuration " + c.confPath,
		Fix:     "ls -l " + c.confPath,
		Cause:   cause,
	}
}

// loadVPP puts VPP into sealed memory files and checks them. A test build can
// hide one module: VPP then lacks it, and the check after the start has to find
// that out.
func (c startVPPCommand) loadVPP(bundle vppBundle, files []string) (memoryProgram, error) {
	archive, ok := EmbeddedBundleArchive()
	if !ok {
		return nil, fmt.Errorf("%w: this ze has the manifest of VPP and not its files", programbundle.ErrBundleAltered)
	}
	program, err := loadMemoryFn(memoryRequest(bundle, withoutHiddenModule(files), archive))
	if err != nil {
		return nil, err
	}
	count, size := program.Size()
	var line textbuf.Buffer
	line.Str("vpp: ").Int(int64(count)).Str(" files in memory, ").Int(megabytesUp(size)).Str(" MB\n")
	if _, err := io.WriteString(c.stderr, line.String()); err != nil {
		return nil, errors.Join(fmt.Errorf("write to the log: %w", err), program.Close())
	}
	return program, nil
}

// withoutHiddenModule leaves out the module that a test build was told to hide.
func withoutHiddenModule(files []string) []string {
	hidden := hiddenVPPModule()
	if hidden == "" {
		return files
	}
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		switch path.Base(file) {
		case hidden, hidden + vppCryptoEngineSuffix, hidden + vppDriverSuffix:
			return true
		}
		return false
	})
}

// writeRecords stores what this process is about to give VPP, and then who it is.
// The start record comes last: a daemon that finds it finds the list too. conf is
// startup.conf as it was read for the load.
func (c startVPPCommand) writeRecords(bundle vppBundle, asked vppModules, conf []byte) error {
	if err := c.checkConfUnchanged(conf); err != nil {
		return err
	}
	files := c.startFiles()
	digest, err := bundle.manifestDigest()
	if err != nil {
		return unstoredStart(files, "the start record", err)
	}
	inode, err := currentPidfdInodeFn()
	if err != nil {
		return &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP cannot start: this kernel gives Ze no identity for the process",
			Fix:     processReportFix,
			Cause:   err,
		}
	}
	if err := writeStartFile(files.path(vppStartModulesFile), startModules{PidfdInode: inode, Modules: asked}); err != nil {
		return unstoredStart(files, "the list of what VPP is given", err)
	}
	record := StartRecord{
		PID:            os.Getpid(),
		PidfdInode:     inode,
		Version:        bundle.manifest.Version,
		SourceCommit:   bundle.manifest.SourceCommit,
		PatchDigest:    bundle.manifest.PatchDigest,
		ManifestSHA256: digest,
	}
	if err := writeStartRecordAtomic(c.startRecordPath, record); err != nil {
		return unstoredStart(files, "the start record", err)
	}
	return nil
}

func unstoredStart(files vppStartFiles, what string, cause error) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Ze cannot store " + what,
		Why:     "Ze uses only a VPP that it can prove to be its own and that it can check (" + cause.Error() + ")",
		Fix:     "df -h " + files.dir,
	}
}

func (c startVPPCommand) startFiles() vppStartFiles {
	return vppStartFiles{dir: filepath.Dir(filepath.Clean(c.startRecordPath))}
}

func (c startVPPCommand) becomeVPPFromFiles(bundle vppBundle) error {
	bin, args, err := programbundle.Command(bundle.dir, bundle.manifest, "-c", c.confPath)
	if err != nil {
		return damagedFolderRefusal(bundle.dir, err)
	}
	err = execProcessFn(bin, append([]string{bin}, args...), os.Environ())
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Linux did not run " + bin,
		Fix:     "ls -l " + bin,
		Cause:   err,
	}
}

// reportRefusal prints why VPP did not start, and stores it for the daemon and
// for ze doctor, which are other processes.
//
// A start that Linux refused went through crashlog.Exec. That closed the pipe
// behind the os.Stderr of before and put the real standard error back, so a
// message to the old one is lost without a word. os.Stderr is therefore read again
// here. In the unit it is the journal. A writer that is no file is the buffer of a
// test, and stays.
func (c startVPPCommand) reportRefusal(err error) {
	out := c.stderr
	if _, isFile := out.(*os.File); isFile {
		out = os.Stderr
	}
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok {
		refusal = &bundleRefusalError{Code: codeDoctorVPPProcess, Message: "VPP did not start", Fix: processReportFix, Cause: err}
	}
	writeVPPOperErr(out, opererr.New(refusal.Message, refusal.reason(), refusal.Fix))
	if err := c.startFiles().writeRefusal(refusal); err != nil {
		_, _ = fmt.Fprintln(out, "the daemon and ze doctor cannot see this refusal, because Ze could not store it:", err)
	}
}

func computeBundleManifestDigest(raw []byte, m *programbundle.Manifest) (string, error) {
	data := raw
	if len(data) == 0 {
		encoded, err := json.Marshal(m)
		if err != nil {
			return "", fmt.Errorf("encode VPP manifest for start record digest: %w", err)
		}
		data = encoded
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func writeStartRecordAtomic(path string, rec StartRecord) error {
	return writeStartFile(path, rec)
}

func readStartRecord(path string) (StartRecord, error) {
	data, err := os.ReadFile(filepath.Clean(path)) //nolint:gosec // G304: reads fixed runtime start-record path.
	if err != nil {
		return StartRecord{}, err
	}
	var rec StartRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return StartRecord{}, fmt.Errorf("parse VPP start record: %w", err)
	}
	return rec, nil
}

type bundleInfoOutput struct {
	Carried      bool   `json:"carried"`
	Version      string `json:"version,omitempty"`
	SourceCommit string `json:"source_commit,omitempty"`
	PatchDigest  string `json:"patch_digest,omitempty"`
}

func runVPPRuntimeInfo(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		if isVPPHelpArg(args[0]) {
			writeVPPRuntimeInfoUsage(stdout)
			return 0
		}
	}

	fs := flag.NewFlagSet("ze "+vppRuntimeInfoPath, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { writeVPPRuntimeInfoUsage(stderr) }
	asJSON := fs.Bool("json", false, "emit carried VPP bundle identity as JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() > 0 {
		writeVPPOperErr(stderr, opererr.New(
			"unexpected argument "+strconv.Quote(fs.Arg(0)),
			"ze vpp bundle info accepts only --json",
			"ze vpp bundle info --json",
		))
		return 1
	}

	// Read only the manifest metadata so the embedded archive stays untouched
	// and memlock usage does not grow (AC-40).
	manifest, hasEmbedded, err := embeddedBundleManifestParsed()
	if err != nil {
		writeVPPOperErr(stderr, opererr.New(
			err.Error(),
			"Verify the embedded VPP manifest with 'ze doctor'",
			"ze doctor",
		))
		return 1
	}

	info := bundleInfoOutput{Carried: hasEmbedded}
	if hasEmbedded && manifest != nil {
		info.Version = manifest.Version
		info.SourceCommit = manifest.SourceCommit
		info.PatchDigest = manifest.PatchDigest
	}
	if *asJSON {
		encoded, marshalErr := json.Marshal(info)
		if marshalErr != nil {
			writeVPPOperErr(stderr, opererr.Wrap(marshalErr, "cannot encode VPP bundle info", "JSON encoding failed.", "ze doctor"))
			return 1
		}
		_, _ = fmt.Fprintln(stdout, string(encoded))
		return 0
	}
	if !info.Carried {
		_, _ = fmt.Fprintln(stdout, "none")
		return 0
	}
	var line textbuf.Buffer
	line.Str(info.Version).Str(" commit=").Str(info.SourceCommit).Str(" patches=").Str(info.PatchDigest)
	_, _ = fmt.Fprintln(stdout, line.String())
	return 0
}

func isVPPHelpArg(arg string) bool {
	if arg == "-h" {
		return true
	}
	if arg == "--help" {
		return true
	}
	return arg == "help"
}

func writeVPPOperErr(w io.Writer, err error) {
	if err == nil {
		return
	}
	var tb textbuf.Buffer
	_, _ = io.WriteString(w, tb.Str("error: ").Err(err).Byte('\n').String())
}

func writeVPPUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle <exec|info> [flags]")
}

func writeVPPRuntimeUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle <exec|info> [flags]")
}

func writeVPPRuntimeExecUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle exec [--config <path>] [--start-record <path>] [--bundle-dir <dir>]")
}

func writeVPPRuntimeInfoUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle info [--json]")
}
