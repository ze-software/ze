// Design: docs/research/vpp-deployment-reference.md -- where Ze's VPP comes from, its identity, and the doctor check of it.
// Design: docs/architecture/vpp-direct-start.md -- VPP starts from the bytes in the ze binary.
// Related: startcommand.go -- starts what resolveVPPSource answers
// Related: memorystart.go -- the refusals of a start from memory
package vpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	systemVPPBinaryPath     = "/usr/bin/vpp"
	bundleArchiveFileName   = "vpp-bundle.tar.zst"
	bundleDoctorFixCommand  = "ze show diagnostic " + doctorVPPBundleDamagedCode
	bundleMismatchFix       = "ze show diagnostic " + doctorVPPBundleMismatchCode
	bundleMissingFixPackage = "Install a Ze build that carries VPP, or on an appliance remove \"vpp\": false from \"image\" in its appliance.json and build the image again, or set ZE_FOLDER to a matching bundle directory"
)

// The folders of a VPP bundle, and the ends of the file names in them. VPP itself
// looks for its crypto engines and its drivers in these folders.
const (
	vppPluginDir          = "lib/vpp_plugins"
	vppCryptoEngineDir    = "lib/vpp_crypto_engines"
	vppDriverDir          = "lib/vpp_drivers"
	vppCryptoEngineSuffix = "_crypto_engine.so"
	vppDriverSuffix       = "_driver.so"
)

// Only a test build answers a folder here, so nobody can give a shipped ze another
// VPP or another run folder through its environment.
var (
	forcedVPPEmbedDirFn = forcedVPPEmbedDir
	forcedVPPRunDirFn   = forcedVPPRunDir
)

func vppRunDir() string {
	if dir := forcedVPPRunDirFn(); dir != "" {
		return filepath.Clean(dir)
	}
	return DefaultRunDir
}

// EmbeddedBundleManifest returns the manifest JSON bytes of the embedded VPP bundle.
func EmbeddedBundleManifest() ([]byte, bool) {
	if dir := forcedVPPEmbedDirFn(); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, programbundle.ManifestFileName)) //nolint:gosec // G304: a folder that only a test build takes.
		if err != nil {
			return nil, false
		}
		return data, true
	}
	return compiledEmbeddedBundleManifest()
}

// EmbeddedBundleArchive returns the tar.zst archive bytes of the embedded VPP bundle.
func EmbeddedBundleArchive() ([]byte, bool) {
	if dir := forcedVPPEmbedDirFn(); dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, bundleArchiveFileName)) //nolint:gosec // G304: a folder that only a test build takes.
		if err != nil {
			return nil, false
		}
		return data, true
	}
	return compiledEmbeddedBundleArchive()
}

func embeddedBundleManifestParsed() (*programbundle.Manifest, bool, error) {
	data, ok := EmbeddedBundleManifest()
	if !ok {
		return nil, false, nil
	}
	m, err := programbundle.ParseManifest(data)
	if err != nil {
		return nil, true, fmt.Errorf("parse embedded VPP bundle manifest: %w", err)
	}
	return m, true, nil
}

// bundleRefusalError says why Ze does not start VPP, or does not use it.
type bundleRefusalError struct {
	Code    string
	Message string
	// Why may be empty: the cause then says why.
	Why   string
	Fix   string
	Cause error
}

func (e *bundleRefusalError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	if e.Why != "" {
		return e.Message + ": " + e.Why
	}
	return e.Message
}

func (e *bundleRefusalError) Unwrap() error {
	return e.Cause
}

// reason answers why the refusal stands, for a message that names it apart from
// the problem.
func (e *bundleRefusalError) reason() string {
	if e.Why != "" {
		return e.Why
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "Ze starts and uses only the VPP it was built with."
}

// vppBundle is the VPP that Ze starts. resolveVPPSource and vppBundleInFolder
// make one, each from a manifest that it read.
type vppBundle struct {
	// dir is the folder of the files. It is empty for the VPP inside ze, which
	// starts from memory.
	dir      string
	manifest *programbundle.Manifest
	// manifestBytes is the manifest as it was read. Its digest names this VPP in
	// the start record, so the daemon and the start command MUST both take it from
	// here: with two digests Ze would take its own VPP for a foreign one.
	manifestBytes []byte
}

func (b vppBundle) fromMemory() bool { return b.dir == "" }

// pluginDir answers the plugin folder that VPP is told to look in. The one of a
// start from memory exists only in the answers of the interception library.
func (b vppBundle) pluginDir() string {
	if b.fromMemory() {
		return path.Join(programbundle.MemoryRoot, vppPluginDir)
	}
	return filepath.Join(b.dir, filepath.FromSlash(vppPluginDir))
}

func (b vppBundle) manifestDigest() (string, error) {
	return computeBundleManifestDigest(b.manifestBytes, b.manifest)
}

// modules answers what VPP is given when startup.conf enables plugins, and the
// file of each in the bundle. Crypto engines and drivers have no setting, so it
// gets all of them. A plugin that the bundle lacks is an error, because VPP would
// go on without it and say nothing.
func (b vppBundle) modules(plugins []string) (vppModules, []string, error) {
	held := make(map[string]struct{}, len(b.manifest.Files))
	for _, file := range b.manifest.Files {
		held[file.Path] = struct{}{}
	}
	asked := vppModules{Plugins: []string{}, CryptoEngines: []string{}, Drivers: []string{}}
	var files []string
	for _, plugin := range plugins {
		file := path.Join(vppPluginDir, plugin)
		if path.Dir(file) != vppPluginDir {
			return vppModules{}, nil, fmt.Errorf("%w: the plugin name %q is no file name", programbundle.ErrBundleLacksFile, plugin)
		}
		if _, ok := held[file]; !ok {
			return vppModules{}, nil, fmt.Errorf("%w: %s", programbundle.ErrBundleLacksFile, file)
		}
		asked.Plugins = append(asked.Plugins, plugin)
		files = append(files, file)
	}
	for _, file := range b.manifest.Files {
		base := path.Base(file.Path)
		switch path.Dir(file.Path) {
		case vppCryptoEngineDir:
			if name, ok := strings.CutSuffix(base, vppCryptoEngineSuffix); ok {
				asked.CryptoEngines = append(asked.CryptoEngines, name)
				files = append(files, file.Path)
			}
		case vppDriverDir:
			if name, ok := strings.CutSuffix(base, vppDriverSuffix); ok {
				asked.Drivers = append(asked.Drivers, name)
				files = append(files, file.Path)
			}
		}
	}
	return asked, files, nil
}

var (
	systemVPPExistsFn   = defaultSystemVPPExists
	verifyBundleDirFn   = programbundle.VerifyDir
	findProgramBundleFn = programbundle.Find
)

func defaultSystemVPPExists() (bool, error) {
	info, err := os.Stat(systemVPPBinaryPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !info.IsDir(), nil
}

func expectedPinForBundle() (BundlePin, *programbundle.Manifest, error) {
	embedded, hasEmbedded, err := embeddedBundleManifestParsed()
	if err != nil {
		return BundlePin{}, nil, err
	}
	if hasEmbedded {
		return BundlePin{
			Version:      embedded.Version,
			SourceCommit: embedded.SourceCommit,
			PatchDigest:  embedded.PatchDigest,
		}, embedded, nil
	}
	return PinnedBundleIdentity(), nil, nil
}

func checkBundleIdentity(found *programbundle.Manifest, want BundlePin) error {
	if found.Version != want.Version {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	if found.SourceCommit != want.SourceCommit {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	if found.PatchDigest != want.PatchDigest {
		return fmt.Errorf("found bundle (%s, commit %s, patches %s), expected (%s, commit %s, patches %s)",
			found.Version, found.SourceCommit, found.PatchDigest,
			want.Version, want.SourceCommit, want.PatchDigest)
	}
	return nil
}

// resolveVPPSource answers where VPP comes from, for the daemon, the start
// command, the doctor and `ze version --extended`: the folder that ZE_FOLDER
// names, else the VPP inside ze, else the folder of ze. A folder that ZE_FOLDER
// names and that holds no VPP is a refusal, and never the VPP inside ze.
//
// Every error is a *bundleRefusalError. The files of a folder are not checked
// here: checkVPPFiles does that.
func resolveVPPSource() (vppBundle, error) {
	folderNamed := strings.TrimSpace(env.Get(programbundle.EnvFolder)) != ""
	if !folderNamed {
		bundle, carried, err := carriedVPPBundle()
		if err != nil {
			return vppBundle{}, err
		}
		if carried {
			return bundle, nil
		}
	}
	found, err := findProgramBundleFn(componentVPP)
	if err == nil {
		return vppBundleInFolder(found.Dir)
	}
	if errors.Is(err, programbundle.ErrNotFound) {
		message := "this Ze binary carries no VPP bundle and none is installed in the Ze folder"
		if folderNamed {
			message = "ZE_FOLDER names a folder that holds no VPP bundle"
		}
		return vppBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleMissingCode,
			Message: appendHostVPPStatus(message),
			Fix:     bundleMissingFixPackage,
			Cause:   err,
		}
	}
	return vppBundle{}, &bundleRefusalError{
		Code:    doctorVPPBundleDamagedCode,
		Message: "VPP bundle manifest could not be read",
		Fix:     bundleDoctorFixCommand,
		Cause:   err,
	}
}

// carriedVPPBundle answers the VPP inside this ze, and false for a ze without one.
func carriedVPPBundle() (vppBundle, bool, error) {
	data, ok := EmbeddedBundleManifest()
	if !ok {
		return vppBundle{}, false, nil
	}
	manifest, err := programbundle.ParseManifest(data)
	if err != nil {
		return vppBundle{}, true, &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "embedded VPP bundle manifest is invalid",
			Fix:     reinstallZeCommand(),
			Cause:   err,
		}
	}
	return vppBundle{manifest: manifest, manifestBytes: data}, true, nil
}

// vppBundleInFolder answers the VPP whose files are in dir. Its files are not
// checked yet. Every error is a *bundleRefusalError that names dir.
func vppBundleInFolder(dir string) (vppBundle, error) {
	clean := filepath.Clean(dir)
	data, err := os.ReadFile(filepath.Join(clean, programbundle.ManifestFileName)) //nolint:gosec // G304: the folder that the operator or the daemon chose for VPP.
	if errors.Is(err, os.ErrNotExist) {
		return vppBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleMissingCode,
			Message: "the folder " + clean + " holds no VPP bundle",
			Fix:     bundleMissingFixPackage,
			Cause:   err,
		}
	}
	if err != nil {
		return vppBundle{}, damagedFolderRefusal(clean, err)
	}
	manifest, err := programbundle.ParseManifest(data)
	if err != nil {
		return vppBundle{}, damagedFolderRefusal(clean, err)
	}
	return vppBundle{dir: clean, manifest: manifest, manifestBytes: data}, nil
}

func damagedFolderRefusal(dir string, cause error) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    doctorVPPBundleDamagedCode,
		Message: "the VPP bundle in " + dir + " failed its integrity check",
		Fix:     bundleDoctorFixCommand,
		Cause:   cause,
	}
}

// checkVPPFiles compares the files of a folder with the identity and the hashes
// that this ze expects. It answers nil for the VPP inside ze, whose files are
// checked in memory, when the start command loads them. Every error is a
// *bundleRefusalError.
func checkVPPFiles(bundle vppBundle) error {
	if bundle.fromMemory() {
		return nil
	}
	wantPin, wantManifest, err := expectedPinForBundle()
	if err != nil {
		return &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "embedded VPP bundle manifest is invalid",
			Fix:     reinstallZeCommand(),
			Cause:   err,
		}
	}
	if err := checkBundleIdentity(bundle.manifest, wantPin); err != nil {
		return &bundleRefusalError{
			Code:    doctorVPPBundleMismatchCode,
			Message: err.Error(),
			Why:     "Ze uses only the VPP it was built for, and the folder " + bundle.dir + " holds another one.",
			Fix:     bundleMismatchFix,
		}
	}
	if wantManifest == nil {
		wantManifest = bundle.manifest
	}
	if err := verifyBundleDirFn(bundle.dir, wantManifest); err != nil {
		return damagedFolderRefusal(bundle.dir, err)
	}
	return nil
}

// resolveVPPBundle answers the VPP that the daemon is about to run, checked as
// far as the daemon can.
func resolveVPPBundle() (vppBundle, error) {
	bundle, err := resolveVPPSource()
	if err != nil {
		return vppBundle{}, err
	}
	if err := checkVPPFiles(bundle); err != nil {
		return vppBundle{}, err
	}
	return bundle, nil
}

func vppBundleDoctorSettings(ctx diagnostic.DoctorCheckContext) (bool, error) {
	_, enabled, err := vppDoctorSettings(ctx)
	return enabled, err
}

func vppDoctorSettings(ctx diagnostic.DoctorCheckContext) (*VPPSettings, bool, error) {
	if ctx.Tree == nil {
		return nil, false, nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return nil, false, fmt.Errorf("unexpected doctor config tree type %T", ctx.Tree)
	}
	if tree == nil {
		return nil, false, nil
	}
	vppNode := tree.GetContainer(componentVPP)
	if vppNode == nil {
		return nil, false, nil
	}
	data, err := json.Marshal(vppNode.ToPluginMap())
	if err != nil {
		return nil, false, fmt.Errorf("encode vpp config: %w", err)
	}
	settings, err := ParseSettings(data)
	if err != nil {
		return nil, false, err
	}
	if !settings.Enabled {
		return settings, false, nil
	}
	return settings, true, nil
}

func vppBundleDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-bundle",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        805,
		Component:    componentVPP,
		Dependencies: []string{doctorDepConfigTree, "filesystem"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			doctorVPPBundleMissingCode,
			doctorVPPBundleMismatchCode,
			doctorVPPBundleDamagedCode,
			doctorVPPMemoryRefusedCode,
			doctorVPPMemoryShortCode,
			doctorVPPModuleMissingCode,
			doctorVPPNotCheckedCode,
			codeDoctorVPPProcess,
		},
		Check: checkVPPBundle,
	}
}

// checkVPPBundle reports why the last start was refused, whether the running VPP
// was checked, and what would refuse the next start. The first two come from the
// run folder, because another process met them.
func checkVPPBundle(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	settings, enabled, err := vppDoctorSettings(ctx)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPBundleDamagedCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP bundle check could not read VPP configuration: " + err.Error(),
			Fix:      validateCmd,
		}}
	}
	// refuse-by-default: guards vppBundleDoctorCheck -- absent or disabled VPP needs no bundle check
	if !enabled {
		return nil
	}

	files := vppStartFiles{dir: vppRunDir()}
	findings := append(storedStartFindings(files), absentPluginFindings(files)...)
	next := nextStartRefusal(settings)
	if next == nil {
		return findings
	}
	for i := range findings {
		if findings[i].Code == next.Code {
			return findings // The start that was refused says the same.
		}
	}
	return append(findings, refusalDiagnostic(next))
}

// nextStartRefusal answers what would refuse a start now, as far as a process
// that starts nothing can tell.
func nextStartRefusal(settings *VPPSettings) *bundleRefusalError {
	bundle, err := nextVPPBundle()
	if err == nil {
		err = checkMemoryStart(bundle, settings)
	}
	if err == nil {
		return nil
	}
	if refusal, ok := errors.AsType[*bundleRefusalError](err); ok {
		return refusal
	}
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "Ze cannot tell whether VPP can start",
		Fix:     processReportFix,
		Cause:   err,
	}
}

// nextVPPBundle answers the VPP that the next start runs, checked as far as a process
// that starts nothing can. ze doctor in a process of its own has not the environment
// of ze.service, so it can miss a ZE_FOLDER that the daemon has. Without one it
// follows the path line that the daemon wrote, as the start command does.
func nextVPPBundle() (vppBundle, error) {
	if strings.TrimSpace(env.Get(programbundle.EnvFolder)) != "" {
		return resolveVPPBundle()
	}
	confPath := filepath.Join(vppRunDir(), vppStartupConfFile)
	text, err := os.ReadFile(confPath) //nolint:gosec // G304: the file that Ze writes in its run folder
	if errors.Is(err, os.ErrNotExist) {
		return resolveVPPBundle() // No daemon chose yet.
	}
	if err != nil {
		return vppBundle{}, err
	}
	choice, err := parseStartupChoice(string(text))
	if err != nil {
		return vppBundle{}, fmt.Errorf("read %s: %w", confPath, err)
	}
	if choice.pluginDir == "" {
		return resolveVPPBundle()
	}
	bundle, err := startCommandBundle("", confPath, choice)
	if err != nil {
		return vppBundle{}, err
	}
	if err := checkVPPFiles(bundle); err != nil {
		return vppBundle{}, err
	}
	return bundle, nil
}

var pidfdInodeFn = pidfdInode

// storedStartFindings reads the refusal of the last start, and the check of the
// VPP that the start record names. Files that cannot be read give one finding
// together, because a user who may not enter the run folder can read none of them.
func storedStartFindings(files vppStartFiles) []diagnostic.Diagnostic {
	refusal, refusalErr := files.readRefusal()
	record, checkErr := readStartRecord(files.path(vppStartRecordFile))
	var check startCheck
	if checkErr == nil {
		// Absent: the daemon has not reached its check, or a new process waits for it.
		check, checkErr = files.readCheck(record.PidfdInode)
	}
	inUse := checkErr == nil && acceptedVPPRuns(record, check)

	var findings []diagnostic.Diagnostic
	if refusalErr == nil && !inUse {
		findings = append(findings, refusalDiagnostic(refusal.asError()))
	}
	for _, err := range []error{refusalErr, checkErr} {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			findings = append(findings, unreadableStartFinding(files, err))
			break
		}
	}
	if checkErr == nil && check.Verdict == startVerdictNotChecked {
		finding := refusalDiagnostic(notCheckedNotice("", nil))
		finding.Severity = diagnostic.SeverityWarning
		findings = append(findings, finding)
	}
	return findings
}

// acceptedVPPRuns says that the VPP of record is in use. A refusal beside it is of a
// start that somebody tried by hand, and says nothing about that VPP.
func acceptedVPPRuns(record StartRecord, check startCheck) bool {
	if check.Verdict == startVerdictRefused {
		return false
	}
	inode, err := pidfdInodeFn(record.PID)
	// refuse-by-default: guards storedStartFindings -- a process that cannot be found keeps the refusal in the report
	if err != nil {
		return false
	}
	return inode == record.PidfdInode
}

func unreadableStartFinding(files vppStartFiles, cause error) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPProcess,
		Severity: diagnostic.SeverityWarning,
		Message:  "Ze cannot tell whether the last start of VPP was refused, or whether it was checked: " + cause.Error(),
		Fix:      "sudo ls -l " + files.dir,
	}
}

func refusalDiagnostic(refusal *bundleRefusalError) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     refusal.Code,
		Severity: diagnostic.SeverityError,
		Message:  refusal.Message + ": " + refusal.reason(),
		Fix:      refusal.Fix,
	}
}

func appendHostVPPStatus(msg string) string {
	exists, err := systemVPPExistsFn()
	if err != nil {
		return msg + " (could not inspect " + systemVPPBinaryPath + ": " + err.Error() + ")"
	}
	if exists {
		return msg + " (" + systemVPPBinaryPath + " is present on host and left unused)"
	}
	return msg
}

// raiseBundleRefusalReport puts refusal on the report bus and in the log.
func raiseBundleRefusalReport(refusal *bundleRefusalError) {
	raiseBundleRefusal(refusal, true)
}

// raiseBundleRefusal is raiseBundleRefusalReport with the log line as a choice: a
// start that is tried again and again MUST NOT fill the log with one entry.
func raiseBundleRefusal(refusal *bundleRefusalError, withLog bool) {
	if refusal == nil {
		return
	}
	code := refusal.Code
	switch code {
	case doctorVPPBundleMissingCode, doctorVPPBundleMismatchCode, doctorVPPMemoryRefusedCode, doctorVPPMemoryShortCode,
		doctorVPPModuleMissingCode, codeDoctorVPPProcess, doctorVPPUnitMissingCode, doctorVPPUnitControlCode, doctorVPPNotOursCode:
	default:
		code = doctorVPPBundleDamagedCode
	}
	report.RaiseWarningFix(processReportSource, code, refusalSubject(code),
		report.FitMessage(refusal.Message+": "+refusal.reason()), refusal.Fix,
		map[string]any{reportDetailErrorKey: refusal.Error()})
	if !withLog {
		return
	}
	// Each line names its code as a constant, so the doctor coverage check can
	// match it with the check that declares it.
	switch code {
	case doctorVPPBundleMissingCode:
		logger().Error("vpp: bundle missing, leaving VPP stopped", "code", doctorVPPBundleMissingCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPBundleMismatchCode:
		logger().Error("vpp: bundle mismatch, leaving VPP stopped", "code", doctorVPPBundleMismatchCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPMemoryRefusedCode:
		logger().Error("vpp: this host refuses a start from memory, leaving VPP stopped", "code", doctorVPPMemoryRefusedCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPMemoryShortCode:
		logger().Error("vpp: no memory left for the files of VPP, leaving VPP stopped", "code", doctorVPPMemoryShortCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPModuleMissingCode:
		logger().Error("vpp: VPP lacks a file it was given, leaving VPP stopped", "code", doctorVPPModuleMissingCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case codeDoctorVPPProcess:
		logger().Error("vpp: start failed, leaving VPP stopped", "code", codeDoctorVPPProcess, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPUnitMissingCode:
		logger().Error("vpp: systemd template unit missing, leaving VPP stopped", "code", doctorVPPUnitMissingCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPUnitControlCode:
		logger().Error("vpp: systemd unit control via polkit unavailable, leaving VPP stopped", "code", doctorVPPUnitControlCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	case doctorVPPNotOursCode:
		logger().Error("vpp: a foreign VPP owns the API socket, leaving VPP stopped", "code", doctorVPPNotOursCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	default:
		logger().Error("vpp: bundle damaged, leaving VPP stopped", "code", doctorVPPBundleDamagedCode, "problem", refusal.Message, "why", refusal.reason(), "fix", refusal.Fix)
	}
}

// refusalSubject answers the subject of a refusal on the report bus. The one of a
// failed start has its own, because doctor-vpp-process has other warnings that a
// good start does not end.
func refusalSubject(code string) string {
	if code == codeDoctorVPPProcess {
		return startCheckSubject
	}
	return componentVPP
}

// startRefusalCodes are the codes whose warnings end once a VPP is in use.
var startRefusalCodes = []string{
	doctorVPPBundleMissingCode,
	doctorVPPBundleMismatchCode,
	doctorVPPBundleDamagedCode,
	doctorVPPMemoryRefusedCode,
	doctorVPPMemoryShortCode,
	doctorVPPModuleMissingCode,
	codeDoctorVPPProcess,
}

func clearStartRefusalReports() {
	for _, code := range startRefusalCodes {
		report.ClearWarning(processReportSource, code, refusalSubject(code))
	}
}
