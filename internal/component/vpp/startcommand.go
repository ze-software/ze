// Design: docs/research/vpp-deployment-reference.md -- VPP bundle start command (verify, write start record, exec VPP) and unpack helper.
// Design: docs/architecture/vpp-direct-start.md -- how VPP can start from the bytes in the ze binary, with no unpacking.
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
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppRuntimeSub        = "bundle"
	vppRuntimeExecSub    = "exec"
	vppRuntimeUnpackSub  = "unpack"
	vppRuntimeInfoSub    = "info"
	vppRuntimeExecPath   = "vpp bundle exec"
	vppRuntimeUnpackPath = "vpp bundle unpack"
	vppRuntimeInfoPath   = "vpp bundle info"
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
	execProcessFn       = syscall.Exec
	currentPidfdInodeFn = currentPidfdInode
	unpackArchiveFn     = programbundle.Unpack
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
	case vppRuntimeUnpackSub:
		return runVPPRuntimeUnpack(args[1:], stdout, stderr)
	case vppRuntimeInfoSub:
		return runVPPRuntimeInfo(args[1:], stdout, stderr)
	default:
		writeVPPOperErr(stderr, opererr.New(
			"unknown vpp bundle action "+strconv.Quote(action),
			"only 'exec', 'unpack', and 'info' are supported under 'ze vpp bundle'",
			"ze vpp bundle exec",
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
	defaultConf := filepath.Join(runDir, "startup.conf")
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

	if err := executeVerifiedVPP(*confPath, *startRecordPath, *bundleDir); err != nil {
		writeVPPOperErr(stderr, opererr.New(
			err.Error(),
			"Verify or repair the VPP bundle with 'ze doctor'",
			"ze doctor",
		))
		return 1
	}
	return 0
}

func executeVerifiedVPP(confPath, startRecordPath, bundleDir string) error {
	if strings.TrimSpace(confPath) == "" {
		return errors.New("vpp startup configuration path is empty")
	}
	wantPin, wantEmbedded, err := expectedPinForBundle()
	if err != nil {
		return fmt.Errorf("embedded VPP bundle manifest is invalid: %w", err)
	}

	found, manifestBytes, err := resolveStartCommandBundle(strings.TrimSpace(bundleDir))
	if err != nil {
		return err
	}
	if err := checkBundleIdentity(found.Manifest, wantPin); err != nil {
		return err
	}

	wantManifest := found.Manifest
	if wantEmbedded != nil {
		wantManifest = wantEmbedded
	}
	if err := verifyBundleDirFn(found.Dir, wantManifest); err != nil {
		return fmt.Errorf("VPP bundle verification failed: %w", err)
	}

	manifestDigest, err := computeBundleManifestDigest(manifestBytes, wantManifest)
	if err != nil {
		return err
	}
	inode, err := currentPidfdInodeFn()
	if err != nil {
		return fmt.Errorf("capture pidfd identity for VPP start record: %w", err)
	}
	rec := StartRecord{
		PID:            os.Getpid(),
		PidfdInode:     inode,
		Version:        wantManifest.Version,
		SourceCommit:   wantManifest.SourceCommit,
		PatchDigest:    wantManifest.PatchDigest,
		ManifestSHA256: manifestDigest,
	}
	if err := writeStartRecordAtomic(startRecordPath, rec); err != nil {
		return fmt.Errorf("write VPP start record %s: %w", startRecordPath, err)
	}

	bin, cmdArgs, err := programbundle.Command(found.Dir, wantManifest, "-c", confPath)
	if err != nil {
		return fmt.Errorf("assemble VPP bundle command: %w", err)
	}
	argv := make([]string, 0, 1+len(cmdArgs))
	argv = append(argv, bin)
	argv = append(argv, cmdArgs...)
	if err := execProcessFn(bin, argv, os.Environ()); err != nil {
		return fmt.Errorf("exec VPP process %s: %w", bin, err)
	}
	return nil
}

func resolveStartCommandBundle(bundleDir string) (*programbundle.FoundBundle, []byte, error) {
	if bundleDir != "" {
		cleanDir := filepath.Clean(bundleDir)
		data, err := os.ReadFile(filepath.Join(cleanDir, programbundle.ManifestFileName)) //nolint:gosec // G304: explicit bundle-dir flag path.
		if err != nil {
			return nil, nil, fmt.Errorf("read VPP bundle manifest in %s: %w", cleanDir, err)
		}
		manifest, err := programbundle.ParseManifest(data)
		if err != nil {
			return nil, nil, err
		}
		return &programbundle.FoundBundle{
			Name:     componentVPP,
			Dir:      cleanDir,
			Manifest: manifest,
		}, data, nil
	}

	found, err := findProgramBundleFn(componentVPP)
	if err != nil {
		return nil, nil, fmt.Errorf("locate VPP bundle: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(found.Dir, programbundle.ManifestFileName)) //nolint:gosec // G304: manifest path inside resolved bundle directory.
	if err != nil {
		return nil, nil, fmt.Errorf("read VPP bundle manifest: %w", err)
	}
	return found, data, nil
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
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "." {
		return errors.New("start record path is empty")
	}
	dir := filepath.Dir(clean)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	tmp, err := os.CreateTemp(dir, ".start-record-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(payload); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, clean); err != nil {
		return err
	}
	cleanup = false
	return nil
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

func runVPPRuntimeUnpack(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		if isVPPHelpArg(args[0]) {
			writeVPPRuntimeUnpackUsage(stdout)
			return 0
		}
	}

	fs := flag.NewFlagSet("ze "+vppRuntimeUnpackPath, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { writeVPPRuntimeUnpackUsage(stderr) }
	destDir := fs.String("dest", "", "destination program directory for unpacked VPP runtime")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() > 0 {
		writeVPPOperErr(stderr, opererr.New(
			"unexpected argument "+strconv.Quote(fs.Arg(0)),
			"ze vpp bundle unpack accepts only --dest <dir>",
			"ze vpp bundle unpack --dest /usr/lib/ze/vpp",
		))
		return 1
	}

	runtimeDir, err := unpackEmbeddedVPPTo(*destDir)
	if err != nil {
		writeVPPOperErr(stderr, opererr.New(
			err.Error(),
			"Check permissions and free disk space under the Ze installation directory",
			"ze doctor",
		))
		return 1
	}
	_, _ = fmt.Fprintln(stdout, runtimeDir)
	return 0
}

func unpackEmbeddedVPPTo(destDir string) (string, error) {
	manifestBytes, ok := EmbeddedBundleManifest()
	if !ok {
		return "", errors.New("this ze binary carries no embedded VPP bundle manifest")
	}
	archiveBytes, ok := EmbeddedBundleArchive()
	if !ok {
		return "", errors.New("this ze binary carries no embedded VPP bundle archive")
	}
	manifest, err := programbundle.ParseManifest(manifestBytes)
	if err != nil {
		return "", err
	}

	target := strings.TrimSpace(destDir)
	if target == "" {
		folder, err := zeFolderFn()
		if err != nil {
			return "", fmt.Errorf("determine Ze folder for VPP unpack: %w", err)
		}
		target, err = programbundle.ProgramDir(folder, componentVPP)
		if err != nil {
			return "", err
		}
	}
	return unpackArchiveFn(target, bytes.NewReader(archiveBytes), manifest, programbundle.UnpackOptions{})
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
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle <exec|unpack|info> [flags]")
}

func writeVPPRuntimeUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle <exec|unpack|info> [flags]")
}

func writeVPPRuntimeExecUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle exec [--config <path>] [--start-record <path>] [--bundle-dir <dir>]")
}

func writeVPPRuntimeUnpackUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle unpack [--dest <dir>]")
}

func writeVPPRuntimeInfoUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: ze vpp bundle info [--json]")
}
