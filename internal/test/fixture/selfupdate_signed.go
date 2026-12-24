// Design: docs/architecture/appliance/self-update.md -- end-to-end signed self-update and daemon update-serve fixtures.
// Related: ui_fixture_update_serve.go, appliance_signed_statement.go, storage_consumer_restart.go.

package fixture

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

const (
	selfUpdateSignedVersion        = "99.53.41"
	selfUpdateRunningOld           = "26.01.41"
	selfUpdateRunningMid           = "26.18.51"
	selfUpdateResultFailedSig      = "failed-signature"
	selfUpdateResultConfigIncompat = "failed-config-incompatible"
	selfUpdateCmdShow              = "show system update"
	selfUpdateCmdShowHistory       = "show system update history"
	selfUpdateCmdShowDoctor        = "show doctor"
	selfUpdateCmdDownload          = "update system firmware download"
	selfUpdatePathVersionJSON      = "/version.json"
	selfUpdateStatementSuffix      = ".statement"
	selfUpdateSignatureSuffix      = ".statement.sig"
	selfUpdateSignBinaryHint       = "ze appliance sign binary"
	selfUpdateTrustedKeyHint       = "trusted-key"
	selfUpdateDoctorSigInvalid     = "doctor-update-signature-invalid"
	selfUpdateDoctorConfigIncompat = "doctor-update-config-incompatible"
	selfUpdateURLHTTPPrefix        = "http://"
	selfUpdateLoopbackColon        = "127.0.0.1:"
	selfUpdateJSONKeyStatement     = "statement"
	selfUpdateJSONKeySignature     = "signature"
	selfUpdateKeyFingerprintPrefix = "SHA256:"
	selfUpdateEnvXDGDataHome       = "XDG_DATA_HOME"
	selfUpdateEnvRunningVersion    = storageHistoryRunningVersionEnv
	envZeVersion                   = "ZE_VERSION"
)

// writeFixtureFileAtomic publishes data to path by writing to a private temp
// file in the same directory, syncing, closing, and renaming it into place.
func writeFixtureFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod %s: %w", tmpPath, err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpPath, path, err)
	}
	cleanup = false
	return nil
}

// copyExecutableAndHash copies srcPath to dstPath via an atomic rename in
// dstPath's parent directory while computing its SHA-256 hex digest and size.
func copyExecutableAndHash(srcPath, dstPath string) (string, int64, error) {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, fmt.Errorf("create binary dir %s: %w", dir, err)
	}
	src, err := os.Open(srcPath) //nolint:gosec // fixture copies the runner's ze binary
	if err != nil {
		return "", 0, fmt.Errorf("open source binary %s: %w", srcPath, err)
	}
	defer src.Close() //nolint:errcheck // read-only fixture copy

	tmp, err := os.CreateTemp(dir, ".ze-copy-*")
	if err != nil {
		return "", 0, fmt.Errorf("create temp binary in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), src)
	if err != nil {
		_ = tmp.Close()
		return "", 0, fmt.Errorf("copy binary %s: %w", srcPath, err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return "", 0, fmt.Errorf("chmod binary %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", 0, fmt.Errorf("sync binary %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return "", 0, fmt.Errorf("close binary %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", 0, fmt.Errorf("publish binary %s: %w", dstPath, err)
	}
	cleanup = false
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

// prepareSignedZECopy copies zePath into a private temp dir under the current
// working directory, signs a BinaryStatement for releaseVersion with an
// ephemeral ECDSA P-384 key pair, and writes <copy>.statement and <copy>.statement.sig.
func prepareSignedZECopy(zePath, releaseVersion string) (string, updatesig.PublicKey, string, error) {
	relDir, err := os.MkdirTemp(".", "ze-signed-bin-")
	if err != nil {
		return "", updatesig.PublicKey{}, "", fmt.Errorf("create signed binary temp dir: %w", err)
	}
	absDir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir)
		return "", updatesig.PublicKey{}, "", fmt.Errorf("resolve signed binary temp dir: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(absDir)
		}
	}()

	copyPath := filepath.Join(absDir, "bin", "ze")
	digestHex, size, err := copyExecutableAndHash(zePath, copyPath)
	if err != nil {
		return "", updatesig.PublicKey{}, "", err
	}

	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return "", updatesig.PublicKey{}, "", fmt.Errorf("generate ephemeral signing key: %w", err)
	}

	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: releaseVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  digestHex,
		Size:    size,
		Issued:  time.Now().UTC(),
	})
	if err != nil {
		return "", updatesig.PublicKey{}, "", fmt.Errorf("marshal binary statement: %w", err)
	}
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	if err != nil {
		return "", updatesig.PublicKey{}, "", fmt.Errorf("sign binary statement: %w", err)
	}
	if err := writeFixtureFileAtomic(copyPath+selfUpdateStatementSuffix, stmtBytes, 0o644); err != nil {
		return "", updatesig.PublicKey{}, "", err
	}
	if err := writeFixtureFileAtomic(copyPath+selfUpdateSignatureSuffix, sigBytes, 0o644); err != nil {
		return "", updatesig.PublicKey{}, "", err
	}

	ok = true
	return copyPath, pub, absDir, nil
}

// startZEDaemonWithBinary launches a real ze daemon from binaryPath inside
// workDir and waits until both its SSH listener and ready-file are live.
func startZEDaemonWithBinary(
	ctx context.Context,
	binaryPath, workDir, configName, logName, configText string,
	extra map[string]string,
) (*extra1Daemon, string, error) {
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		return nil, "", fmt.Errorf("create daemon dir %s: %w", workDir, err)
	}
	configPath := filepath.Join(workDir, filepath.Base(configName))
	logPath := filepath.Join(workDir, filepath.Base(logName))
	if err := writeFixtureFileAtomic(configPath, []byte(configText), 0o600); err != nil {
		return nil, "", err
	}

	bgpPort, err := uiFreeTCPPort()
	if err != nil {
		return nil, "", fmt.Errorf("reserve daemon bgp port: %w", err)
	}

	readyPath := filepath.Join(workDir, filepath.Base(logName)+".ready")
	overrides := map[string]string{
		envConfigDirDotted: "",
		envConfigDir:       "",
		envReadyFile:       readyPath,
		envTestBGPPort:     strconv.Itoa(bgpPort),
	}
	maps.Copy(overrides, extra)

	logFile, err := os.Create(logPath) //nolint:gosec // fixture-owned scratch log
	if err != nil {
		return nil, "", err
	}
	command := exec.CommandContext(ctx, binaryPath, actionStart, configPath) //nolint:gosec // fixture launches private ze copy
	command.Env = extra1Environment(overrides)
	command.Stdout = io.Discard
	command.Stderr = logFile
	command.Dir = workDir
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return nil, "", fmt.Errorf("start ze daemon %s: %w", binaryPath, err)
	}
	daemon := &extra1Daemon{command: command, log: logFile, logPath: logPath}

	sshPort, err := daemon.waitSSH(ctx)
	if err != nil {
		daemon.stop()
		return nil, "", err
	}
	var readyErr error
	if !Poll(ctx, 160, 100*time.Millisecond, func() bool {
		_, statErr := os.Stat(readyPath)
		if statErr != nil {
			if !errors.Is(statErr, os.ErrNotExist) {
				readyErr = statErr
			}
			return false
		}
		return true
	}) {
		logText := daemon.contents()
		daemon.stop()
		if readyErr != nil {
			return nil, "", fmt.Errorf("stat ready file for %s: %w\n%s", binaryPath, readyErr, logText)
		}
		return nil, "", fmt.Errorf("daemon %s did not finish startup\n%s", binaryPath, logText)
	}
	return daemon, sshPort, nil
}

// runSelfUpdateScenario dispatches the plugin/self-update-scenario modes.
func runSelfUpdateScenario(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("self-update-scenario requires one mode: signed-download, install-version-directory, unsigned-refused, wrong-key-refused, downgrade-refused, or config-incompatible")
	}
	modes := map[string]func(context.Context, string) error{
		"signed-download":           selfUpdateSignedDownload,
		"install-version-directory": selfUpdateInstallVersionDirectory,
		"unsigned-refused":          selfUpdateUnsignedRefused,
		"wrong-key-refused":         selfUpdateWrongKeyRefused,
		"downgrade-refused":         selfUpdateDowngradeRefused,
		"config-incompatible":       selfUpdateConfigIncompatible,
	}
	fn, ok := modes[args[0]]
	if !ok {
		return fmt.Errorf("unknown self-update-scenario mode %q", args[0])
	}
	relDir, err := os.MkdirTemp(".", "self-update-scenario-")
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir)
		return err
	}
	defer os.RemoveAll(absDir) //nolint:errcheck // fixture-owned scratch tree
	return fn(ctx, absDir)
}

func selfUpdateDaemonConfig(url, trustedKey string, autoApply bool) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication { user ").Str(valueTestUser).
		Str(" { password \"").Str(extra1AdminHash).Str("\"; } }\n\tupdate-check {\n\t\turl ").
		Str(strconv.Quote(url)).Str(";\n\t\tsource-address auto;\n")
	if trustedKey != "" {
		tb.Str("\t\ttrusted-key ").Str(strconv.Quote(trustedKey)).Str(";\n")
	}
	if autoApply {
		tb.Str("\t\tauto-apply true;\n\t\tspread 0;\n")
	}
	tb.Str("\t\tinterval 86400;\n\t}\n}\nenvironment {\n\tssh { enabled true; server main { ip ").
		Str(addrLoopback).Str("; port 0; } }\n}\n")
	return tb.String()
}

func selfUpdateServeOnlyConfig(sshPort string) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication { user ").Str(valueTestUser).
		Str(" { password \"").Str(extra1AdminHash).Str("\"; } }\n}\nenvironment {\n\tssh { enabled true; server main { ip ").
		Str(addrLoopback).Str("; port ").Str(sshPort).Str("; } }\n}\n")
	return tb.String()
}

type selfUpdateStatusJSON struct {
	RunningVersion        string `json:"running-version"`
	RemoteVersion         string `json:"remote-version"`
	StagedVersion         string `json:"staged-version"`
	DownloadStatus        string `json:"download-status"`
	DownloadSHA256        string `json:"download-sha256"`
	SigningKeyFingerprint string `json:"signing-key-fingerprint"`
	LastError             string `json:"last-error"`
	UpdateAvailable       bool   `json:"update-available"`
}

type selfUpdateHistoryJSON struct {
	History []struct {
		Timestamp string `json:"timestamp"`
		From      string `json:"from"`
		To        string `json:"to"`
		Result    string `json:"result"`
	} `json:"history"`
}

type selfUpdateDoctorJSON struct {
	Diagnostics []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Fix     string `json:"fix"`
	} `json:"diagnostics"`
}

func selfUpdateQueryJSON(port, command string, dst any) error {
	out, err := extra1Command(port, valueTestUser, valueTestPassword, command+" | json")
	if err != nil {
		return fmt.Errorf("%s: %w: %s", command, err, out)
	}
	if err := json.Unmarshal([]byte(out), dst); err != nil {
		return fmt.Errorf("decode %s JSON: %w (out=%q)", command, err, out)
	}
	return nil
}

func selfUpdateRunCLI(ctx context.Context, zeBin, cliDir, port, commandText string) (string, error) {
	cmd := exec.CommandContext(ctx, zeBin, areaCLI, "--remote", net.JoinHostPort(addrLoopback, port), "--user", valueTestUser, "-c", commandText) //nolint:gosec // fixture runs ze cli
	cmd.Env = extra1Environment(map[string]string{
		envConfigDir:             cliDir,
		selfUpdateEnvXDGDataHome: cliDir,
		envSSHPassword:           valueTestPassword,
	})
	raw, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(raw)), err
}

func selfUpdateFetchURL(ctx context.Context, targetURL string) (int, string, error) {
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		return 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close() //nolint:errcheck // fixture HTTP read
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if readErr != nil {
		return resp.StatusCode, "", readErr
	}
	return resp.StatusCode, string(body), nil
}

func writeOpenSSHPrivateKey(path string, priv *ecdsa.PrivateKey) error {
	block, err := ssh.MarshalPrivateKey(priv, "ze-selfupdate-fixture")
	if err != nil {
		return fmt.Errorf("marshal OpenSSH ECDSA P-384 key: %w", err)
	}
	return writeFixtureFileAtomic(path, pem.EncodeToMemory(block), 0o600)
}

func buildSignedBinaryManifestBytes(releaseVersion string, priv *ecdsa.PrivateKey) ([]byte, error) {
	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: releaseVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  strings.Repeat("a", 64),
		Size:    1024,
		Issued:  time.Now().UTC(),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal binary statement: %w", err)
	}
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	if err != nil {
		return nil, fmt.Errorf("sign binary statement: %w", err)
	}
	return json.Marshal(updatesig.BinaryManifest{
		Statement: base64.StdEncoding.EncodeToString(stmtBytes),
		Signature: string(sigBytes),
	})
}

func makeFixtureZeWrapper(releaseVersion, realZeBin string) []byte {
	var tb textbuf.Buffer
	tb.Str("#!/bin/sh\n")
	tb.Str("if [ \"${1:-}\" = \"version\" ]; then\n")
	tb.Str("  printf 'ze ").Str(releaseVersion).Str(" (built fixture)\\n'\n")
	tb.Str("  exit 0\n")
	tb.Str("fi\n")
	tb.Str("exec ").Str(strconv.Quote(realZeBin)).Str(" \"$@\"\n")
	return []byte(tb.String())
}

// buildFixtureReleaseArchive writes a release .tar.gz archive at archivePath
// matching AC-13 (usr/local/bin/ze, LICENSE, README.md, and ze last) via atomic
// rename and returns its SHA-256 hex digest and byte length.
func buildFixtureReleaseArchive(archivePath, releaseVersion string, launcherBody, zeBody []byte) (string, int64, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	verPrefix := "usr/local/lib/ze/" + releaseVersion + "/"

	entries := []struct {
		name string
		mode int64
		body []byte
	}{
		{name: "usr/local/bin/ze", mode: 0o755, body: launcherBody},
		{name: verPrefix + "LICENSE", mode: 0o644, body: []byte("BSD-3-Clause fixture license\n")},
		{name: verPrefix + "README.md", mode: 0o644, body: []byte("Ze release " + releaseVersion + "\n")},
		{name: verPrefix + "ze", mode: 0o755, body: zeBody},
	}

	for _, entry := range entries {
		hdr := &tar.Header{
			Name:     entry.name,
			Mode:     entry.mode,
			Size:     int64(len(entry.body)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return "", 0, fmt.Errorf("write tar header %s: %w", entry.name, err)
		}
		if _, err := tw.Write(entry.body); err != nil {
			return "", 0, fmt.Errorf("write tar body %s: %w", entry.name, err)
		}
	}
	if err := tw.Close(); err != nil {
		return "", 0, fmt.Errorf("close tar writer: %w", err)
	}
	if err := gz.Close(); err != nil {
		return "", 0, fmt.Errorf("close gzip writer: %w", err)
	}

	archiveBytes := buf.Bytes()
	if err := writeFixtureFileAtomic(archivePath, archiveBytes, 0o644); err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(archiveBytes)
	return hex.EncodeToString(sum[:]), int64(len(archiveBytes)), nil
}

// selfUpdateSignedDownload proves AC-1, AC-2, and Story 1 end-to-end:
// `ze appliance sign binary` -> daemon `update serve start archive <tar.gz>` ->
// second daemon configured with `trusted-key` downloads, verifies, and stages
// the release version directory and reports both the staged version and the
// signing key fingerprint in `show system update`.
func selfUpdateSignedDownload(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	serverBin := filepath.Join(dir, "server", "bin", "ze")
	clientPrefix := filepath.Join(dir, "client")
	clientLauncher := installlayout.LauncherPath(clientPrefix)
	clientBin := filepath.Join(installlayout.VersionDir(clientPrefix, selfUpdateRunningOld), installlayout.BinaryName)
	if _, _, err := copyExecutableAndHash(zeBin, serverBin); err != nil {
		return err
	}
	if err := writeFixtureFileAtomic(clientLauncher, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}
	if _, _, err := copyExecutableAndHash(zeBin, clientBin); err != nil {
		return err
	}

	archivePath := filepath.Join(dir, "server", "ze_"+selfUpdateSignedVersion+"_"+runtime.GOOS+"_"+runtime.GOARCH+".tar.gz")
	if _, _, err := buildFixtureReleaseArchive(
		archivePath,
		selfUpdateSignedVersion,
		installlayout.LauncherScript,
		makeFixtureZeWrapper(selfUpdateSignedVersion, zeBin),
	); err != nil {
		return err
	}

	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate signing key: %w", err)
	}
	keyPath := filepath.Join(dir, "release_ecdsa_p384")
	if err := writeOpenSSHPrivateKey(keyPath, priv); err != nil {
		return err
	}

	signCmd := exec.CommandContext(ctx, zeBin, applianceSubcommand, "sign", "binary", archivePath, //nolint:gosec // fixture runs real ze appliance sign binary
		"version", selfUpdateSignedVersion,
		"os", runtime.GOOS,
		"arch", runtime.GOARCH,
		"flavor", updatesig.FlavorDistro,
		"key", keyPath,
	)
	if out, err := signCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ze appliance sign binary failed: %w\n%s", err, out)
	}

	serverDaemon, serverSSHPort, err := startZEDaemonWithBinary(
		ctx, serverBin, filepath.Join(dir, "server"), "server.conf", "server.log",
		selfUpdateServeOnlyConfig("0"), nil,
	)
	if err != nil {
		return fmt.Errorf("start update-serve daemon: %w", err)
	}
	defer serverDaemon.stop()

	servePort, err := uiFreeTCPPort()
	if err != nil {
		return err
	}
	listenAddr := selfUpdateLoopbackColon + strconv.Itoa(servePort)
	startCmd := "update serve start listen " + listenAddr + " archive " + archivePath
	startOut, err := extra1Command(serverSSHPort, valueTestUser, valueTestPassword, startCmd)
	if err != nil {
		return fmt.Errorf("update serve start failed: %w (%s)", err, startOut)
	}
	if !strings.Contains(startOut, selfUpdateLoopbackColon) {
		return fmt.Errorf("update serve start output missing listen address: %q", startOut)
	}

	manifestURL := selfUpdateURLHTTPPrefix + listenAddr + selfUpdatePathVersionJSON
	var lastManifest string
	if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
		code, body, fetchErr := selfUpdateFetchURL(ctx, manifestURL)
		if fetchErr != nil {
			return false
		}
		if code != http.StatusOK {
			return false
		}
		lastManifest = body
		return strings.Contains(body, selfUpdateJSONKeyStatement) && strings.Contains(body, selfUpdateJSONKeySignature)
	}) {
		return fmt.Errorf("update serve did not publish signed manifest at %s (last=%q)", manifestURL, lastManifest)
	}

	clientConf := selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), true)
	clientDaemon, clientSSHPort, err := startZEDaemonWithBinary(
		ctx, clientBin, clientPrefix, "client.conf", "client.log",
		clientConf, map[string]string{selfUpdateEnvRunningVersion: selfUpdateRunningOld},
	)
	if err != nil {
		return fmt.Errorf("start client daemon: %w", err)
	}
	defer clientDaemon.stop()

	var status selfUpdateStatusJSON
	var pollErr error
	if !Poll(ctx, 120, 100*time.Millisecond, func() bool {
		pollErr = selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShow, &status)
		if pollErr != nil {
			return false
		}
		return status.StagedVersion == selfUpdateSignedVersion
	}) {
		return fmt.Errorf("client daemon never staged signed update %s: status=%+v err=%w\n%s",
			selfUpdateSignedVersion, status, pollErr, clientDaemon.contents())
	}

	wantFP := pub.Fingerprint()
	if status.SigningKeyFingerprint != wantFP {
		return fmt.Errorf("show system update signing-key-fingerprint = %q, want %q", status.SigningKeyFingerprint, wantFP)
	}
	if !strings.HasPrefix(status.SigningKeyFingerprint, selfUpdateKeyFingerprintPrefix) {
		return fmt.Errorf("signing-key-fingerprint %q lacks %s prefix", status.SigningKeyFingerprint, selfUpdateKeyFingerprintPrefix)
	}

	cliDir := filepath.Join(dir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}
	dlOut, err := selfUpdateRunCLI(ctx, zeBin, cliDir, clientSSHPort, selfUpdateCmdDownload+" | json")
	if err != nil {
		return fmt.Errorf("ze cli %q failed: %w\n%s", selfUpdateCmdDownload, err, dlOut)
	}
	var dlResult struct {
		DownloadedVersion string `json:"downloaded-version"`
		Status            string `json:"status"`
	}
	if err := json.Unmarshal([]byte(dlOut), &dlResult); err != nil {
		return fmt.Errorf("decode manual download JSON: %w (out=%q)", err, dlOut)
	}
	if dlResult.DownloadedVersion != selfUpdateSignedVersion {
		return fmt.Errorf("downloaded-version = %q, want %q", dlResult.DownloadedVersion, selfUpdateSignedVersion)
	}

	var afterStatus selfUpdateStatusJSON
	if err := selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShow, &afterStatus); err != nil {
		return err
	}
	if afterStatus.StagedVersion != selfUpdateSignedVersion {
		return fmt.Errorf("staged-version after download = %q, want %q", afterStatus.StagedVersion, selfUpdateSignedVersion)
	}
	if afterStatus.SigningKeyFingerprint != wantFP {
		return fmt.Errorf("signing-key-fingerprint after download = %q, want %q", afterStatus.SigningKeyFingerprint, wantFP)
	}

	var history selfUpdateHistoryJSON
	if err := selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShowHistory, &history); err != nil {
		return err
	}
	foundSuccess := false
	for _, ev := range history.History {
		if ev.To == selfUpdateSignedVersion && ev.Result == outcomeSuccess {
			foundSuccess = true
			break
		}
	}
	if !foundSuccess {
		return fmt.Errorf("update history missing success event for %s: %+v", selfUpdateSignedVersion, history.History)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: self-update signed-download verified staged=").Str(selfUpdateSignedVersion).
		Str(" signer=").Str(wantFP).Byte('\n').StdErr()
}

// selfUpdateInstallVersionDirectory proves AC-23, Q-6 (a), AC-47, and Story 8
// end-to-end: a daemon running from <prefix>/lib/ze/26.01.41/ze downloads a
// signed release archive from a fixture server, installs
// <prefix>/lib/ze/99.53.41/{ze,LICENSE,README.md} beside the running version,
// leaves both the running version and <prefix>/bin/ze launcher byte-identical,
// leaves no .prev file, makes `<prefix>/bin/ze version` run 99.53.41, and
// refuses `update system firmware rollback` with the three rollback commands.
func selfUpdateInstallVersionDirectory(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}

	prefix := filepath.Join(dir, "prefix")
	launcherPath := installlayout.LauncherPath(prefix)
	runningBin := filepath.Join(installlayout.VersionDir(prefix, selfUpdateRunningOld), installlayout.BinaryName)

	if err := writeFixtureFileAtomic(launcherPath, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}
	runningDigestBefore, _, err := copyExecutableAndHash(zeBin, runningBin)
	if err != nil {
		return err
	}
	launcherSum := sha256.Sum256(installlayout.LauncherScript)
	launcherDigestBefore := hex.EncodeToString(launcherSum[:])

	archivePath := filepath.Join(dir, "ze_"+selfUpdateSignedVersion+"_"+runtime.GOOS+"_"+runtime.GOARCH+".tar.gz")
	differentLauncher := []byte("#!/bin/sh\n# newer launcher in release archive — must NOT overwrite installed launcher\n")
	archiveDigest, archiveSize, err := buildFixtureReleaseArchive(
		archivePath,
		selfUpdateSignedVersion,
		differentLauncher,
		makeFixtureZeWrapper(selfUpdateSignedVersion, zeBin),
	)
	if err != nil {
		return err
	}
	archiveBytes, err := os.ReadFile(archivePath) //nolint:gosec // fixture-owned release archive
	if err != nil {
		return err
	}

	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate signing key: %w", err)
	}
	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: selfUpdateSignedVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  archiveDigest,
		Size:    archiveSize,
		Issued:  time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("marshal statement: %w", err)
	}
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	if err != nil {
		return fmt.Errorf("sign statement: %w", err)
	}
	manifestBytes, err := json.Marshal(updatesig.BinaryManifest{
		Statement: base64.StdEncoding.EncodeToString(stmtBytes),
		Signature: string(sigBytes),
	})
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}

	archPath := "/" + runtime.GOOS + "/" + runtime.GOARCH
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", selfUpdateLoopbackColon+"0")
	if err != nil {
		return err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == selfUpdatePathVersionJSON {
				w.Header().Set(headerContentType, mediaTypeJSON)
				_, _ = w.Write(manifestBytes)
				return
			}
			if r.URL.Path == archPath {
				w.Header().Set(headerContentType, "application/gzip")
				_, _ = w.Write(archiveBytes)
				return
			}
			http.NotFound(w, r)
		}),
	}
	go serveDelegationFiles(server, listener)
	defer server.Close() //nolint:errcheck // fixture server

	manifestURL := selfUpdateURLHTTPPrefix + listener.Addr().String() + selfUpdatePathVersionJSON
	clientConf := selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), true)
	clientDaemon, clientSSHPort, err := startZEDaemonWithBinary(
		ctx, runningBin, filepath.Join(dir, "daemon"), "daemon.conf", "daemon.log",
		clientConf, map[string]string{
			selfUpdateEnvRunningVersion: selfUpdateRunningOld,
			envZeVersion:                selfUpdateRunningOld,
		},
	)
	if err != nil {
		return fmt.Errorf("start client daemon: %w", err)
	}
	defer clientDaemon.stop()

	var status selfUpdateStatusJSON
	var pollErr error
	if !Poll(ctx, 120, 100*time.Millisecond, func() bool {
		pollErr = selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShow, &status)
		if pollErr != nil {
			return false
		}
		return status.StagedVersion == selfUpdateSignedVersion
	}) {
		return fmt.Errorf("daemon never staged version directory %s: status=%+v err=%w\n%s",
			selfUpdateSignedVersion, status, pollErr, clientDaemon.contents())
	}

	newDir := installlayout.VersionDir(prefix, selfUpdateSignedVersion)
	for _, member := range []string{installlayout.BinaryName, "LICENSE", "README.md"} {
		if _, statErr := os.Stat(filepath.Join(newDir, member)); statErr != nil {
			return fmt.Errorf("installed version directory missing %s: %w", member, statErr)
		}
	}

	// Verify running version binary is untouched (AC-23).
	runningAfterBytes, err := os.ReadFile(runningBin) //nolint:gosec // fixture verification
	if err != nil {
		return err
	}
	runningAfterSum := sha256.Sum256(runningAfterBytes)
	if hex.EncodeToString(runningAfterSum[:]) != runningDigestBefore {
		return fmt.Errorf("running version binary %s was modified during update", runningBin)
	}

	// Verify installed launcher was NOT overwritten by the daemon (Q-6 (a)).
	launcherAfterBytes, err := os.ReadFile(launcherPath) //nolint:gosec // fixture verification
	if err != nil {
		return err
	}
	launcherAfterSum := sha256.Sum256(launcherAfterBytes)
	if hex.EncodeToString(launcherAfterSum[:]) != launcherDigestBefore {
		return fmt.Errorf("installed launcher %s was modified by daemon", launcherPath)
	}

	// Verify no .prev file exists anywhere under prefix (AC-47).
	if walkErr := filepath.WalkDir(prefix, func(path string, _ os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if strings.HasSuffix(filepath.Base(path), ".prev") {
			return fmt.Errorf("unexpected .prev file created at %s", path)
		}
		return nil
	}); walkErr != nil {
		return walkErr
	}

	// Verify invoking the prefix launcher without ZE_VERSION runs the new release (AC-23).
	verCmd := exec.CommandContext(ctx, launcherPath, "version") //nolint:gosec // fixture runs installed launcher
	verCmd.Env = extra1Environment(map[string]string{envZeVersion: ""})
	verOut, err := verCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("launcher version check failed: %w\n%s", err, verOut)
	}
	if !strings.Contains(string(verOut), "ze "+selfUpdateSignedVersion) {
		return fmt.Errorf("launcher version output = %q, want ze %s", strings.TrimSpace(string(verOut)), selfUpdateSignedVersion)
	}

	// Verify `update system firmware rollback` refuses with the three rollback commands (AC-47).
	cliDir := filepath.Join(dir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}
	rbOut, rbErr := selfUpdateRunCLI(ctx, zeBin, cliDir, clientSSHPort, "update system firmware rollback")
	if rbErr == nil {
		return fmt.Errorf("update system firmware rollback unexpectedly succeeded: %s", rbOut)
	}
	combined := rbOut + "\n" + rbErr.Error()
	for _, wantCmd := range []string{
		"sudo systemctl stop ze.service",
		"ze uninstall version " + selfUpdateRunningOld,
		"sudo systemctl start ze.service",
	} {
		if !strings.Contains(combined, wantCmd) {
			return fmt.Errorf("rollback refusal missing %q: %s", wantCmd, combined)
		}
	}

	var tb textbuf.Buffer
	return tb.Str("OK: selfupdate-installs-version-directory installed=").Str(selfUpdateSignedVersion).
		Str(" launcher_version=ze ").Str(selfUpdateSignedVersion).Byte('\n').StdErr()
}

// selfUpdateUnsignedRefused proves AC-3, AC-13, and Story 2 end-to-end:
// an unsigned manifest is refused before any binary request, records
// failed-signature in update history, and in check-only mode suppresses
// update-available while raising doctor-update-signature-invalid in show doctor.
func selfUpdateUnsignedRefused(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	pub, _, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate trusted key: %w", err)
	}

	var binaryReqs atomic.Int64
	unsignedBody := []byte(`{"version":"99.53.41","sha256":"` + strings.Repeat("0", 64) + `","size":1024}`)

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", selfUpdateLoopbackColon+"0")
	if err != nil {
		return err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == selfUpdatePathVersionJSON {
				w.Header().Set(headerContentType, mediaTypeJSON)
				_, _ = w.Write(unsignedBody)
				return
			}
			binaryReqs.Add(1)
			http.Error(w, "unexpected binary fetch", http.StatusInternalServerError)
		}),
	}
	go serveDelegationFiles(server, listener)
	defer server.Close() //nolint:errcheck // fixture server

	manifestURL := selfUpdateURLHTTPPrefix + listener.Addr().String() + selfUpdatePathVersionJSON
	updaterBin := filepath.Join(dir, "updater", "bin", "ze")
	if _, _, err := copyExecutableAndHash(zeBin, updaterBin); err != nil {
		return err
	}

	updaterDaemon, updaterPort, err := startZEDaemonWithBinary(
		ctx, updaterBin, filepath.Join(dir, "updater"), "updater.conf", "updater.log",
		selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), true),
		map[string]string{selfUpdateEnvRunningVersion: selfUpdateRunningOld},
	)
	if err != nil {
		return fmt.Errorf("start updater daemon: %w", err)
	}
	defer updaterDaemon.stop()

	cliDir := filepath.Join(dir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}
	dlOut, dlErr := selfUpdateRunCLI(ctx, zeBin, cliDir, updaterPort, selfUpdateCmdDownload)
	if dlErr == nil {
		return fmt.Errorf("unsigned manifest download unexpectedly succeeded: %s", dlOut)
	}
	combined := dlOut + "\n" + dlErr.Error()
	if !strings.Contains(strings.ToLower(combined), selfUpdateJSONKeySignature) {
		return fmt.Errorf("unsigned manifest refusal did not mention signature: %s", combined)
	}
	if !strings.Contains(combined, selfUpdateSignBinaryHint) {
		return fmt.Errorf("unsigned manifest refusal did not name %q: %s", selfUpdateSignBinaryHint, combined)
	}

	var history selfUpdateHistoryJSON
	var histErr error
	if !Poll(ctx, 60, 100*time.Millisecond, func() bool {
		histErr = selfUpdateQueryJSON(updaterPort, selfUpdateCmdShowHistory, &history)
		if histErr != nil {
			return false
		}
		for _, ev := range history.History {
			if ev.Result == selfUpdateResultFailedSig {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("update history never recorded %s: %+v err=%w", selfUpdateResultFailedSig, history.History, histErr)
	}
	if got := binaryReqs.Load(); got != 0 {
		return fmt.Errorf("mock update server received %d binary download requests for unsigned manifest, want 0", got)
	}
	updaterDaemon.stop()

	checkerDaemon, checkerPort, err := startZEDaemonWithBinary(
		ctx, zeBin, filepath.Join(dir, "checker"), "checker.conf", "checker.log",
		selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), false),
		map[string]string{selfUpdateEnvRunningVersion: selfUpdateRunningOld},
	)
	if err != nil {
		return fmt.Errorf("start check-only daemon: %w", err)
	}
	defer checkerDaemon.stop()

	var checkStatus selfUpdateStatusJSON
	if !Poll(ctx, 80, 100*time.Millisecond, func() bool {
		if err := selfUpdateQueryJSON(checkerPort, selfUpdateCmdShow, &checkStatus); err != nil {
			return false
		}
		return checkStatus.LastError != ""
	}) {
		return fmt.Errorf("check-only daemon never recorded unsigned manifest error: %+v\n%s", checkStatus, checkerDaemon.contents())
	}
	if checkStatus.UpdateAvailable {
		return fmt.Errorf("check-only daemon set update-available=true for unsigned manifest: %+v", checkStatus)
	}

	var doc selfUpdateDoctorJSON
	var docErr error
	if !Poll(ctx, 60, 100*time.Millisecond, func() bool {
		docErr = selfUpdateQueryJSON(checkerPort, selfUpdateCmdShowDoctor, &doc)
		if docErr != nil {
			return false
		}
		for _, d := range doc.Diagnostics {
			if d.Code == selfUpdateDoctorSigInvalid {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("show doctor never reported %s: %+v err=%w", selfUpdateDoctorSigInvalid, doc.Diagnostics, docErr)
	}
	for _, d := range doc.Diagnostics {
		if d.Code == "update-available" {
			return fmt.Errorf("show doctor unexpectedly carried update-available for unsigned manifest: %+v", d)
		}
	}
	if got := binaryReqs.Load(); got != 0 {
		return fmt.Errorf("mock update server received %d binary requests after check-only run, want 0", got)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: self-update unsigned-refused rejected unsigned manifest (binary_requests=0, history=").
		Str(selfUpdateResultFailedSig).Str(", doctor=").Str(selfUpdateDoctorSigInvalid).Str(")\n").StdErr()
}

// selfUpdateWrongKeyRefused proves AC-4 end-to-end: a manifest signed by an
// untrusted key B is refused naming key B's fingerprint and trusted-key, sends
// zero binary download requests, and records failed-signature in history.
func selfUpdateWrongKeyRefused(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	pubA, _, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate trusted key A: %w", err)
	}
	pubB, privB, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate untrusted key B: %w", err)
	}

	manifestBytes, err := buildSignedBinaryManifestBytes(selfUpdateSignedVersion, privB)
	if err != nil {
		return err
	}

	var binaryReqs atomic.Int64
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", selfUpdateLoopbackColon+"0")
	if err != nil {
		return err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == selfUpdatePathVersionJSON {
				w.Header().Set(headerContentType, mediaTypeJSON)
				_, _ = w.Write(manifestBytes)
				return
			}
			binaryReqs.Add(1)
			http.Error(w, "unexpected binary fetch", http.StatusInternalServerError)
		}),
	}
	go serveDelegationFiles(server, listener)
	defer server.Close() //nolint:errcheck // fixture server

	manifestURL := selfUpdateURLHTTPPrefix + listener.Addr().String() + selfUpdatePathVersionJSON
	clientBin := filepath.Join(dir, "client", "bin", "ze")
	if _, _, err := copyExecutableAndHash(zeBin, clientBin); err != nil {
		return err
	}

	daemon, port, err := startZEDaemonWithBinary(
		ctx, clientBin, filepath.Join(dir, "client"), "client.conf", "client.log",
		selfUpdateDaemonConfig(manifestURL, pubA.AuthorizedKey(), true),
		map[string]string{selfUpdateEnvRunningVersion: selfUpdateRunningOld},
	)
	if err != nil {
		return fmt.Errorf("start client daemon: %w", err)
	}
	defer daemon.stop()

	cliDir := filepath.Join(dir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}
	dlOut, dlErr := selfUpdateRunCLI(ctx, zeBin, cliDir, port, selfUpdateCmdDownload)
	if dlErr == nil {
		return fmt.Errorf("wrong-key manifest download unexpectedly succeeded: %s", dlOut)
	}
	combined := dlOut + "\n" + dlErr.Error()
	wantFP := pubB.Fingerprint()
	if !strings.Contains(combined, wantFP) {
		return fmt.Errorf("wrong-key refusal did not name untrusted key fingerprint %s: %s", wantFP, combined)
	}
	if !strings.Contains(combined, selfUpdateTrustedKeyHint) {
		return fmt.Errorf("wrong-key refusal did not mention %s: %s", selfUpdateTrustedKeyHint, combined)
	}

	var history selfUpdateHistoryJSON
	var histErr error
	if !Poll(ctx, 60, 100*time.Millisecond, func() bool {
		histErr = selfUpdateQueryJSON(port, selfUpdateCmdShowHistory, &history)
		if histErr != nil {
			return false
		}
		for _, ev := range history.History {
			if ev.Result == selfUpdateResultFailedSig {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("update history never recorded %s: %+v err=%w", selfUpdateResultFailedSig, history.History, histErr)
	}
	if got := binaryReqs.Load(); got != 0 {
		return fmt.Errorf("mock update server received %d binary download requests for untrusted key, want 0", got)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: self-update wrong-key-refused rejected key=").Str(wantFP).
		Str(" (binary_requests=0, history=").Str(selfUpdateResultFailedSig).Str(")\n").StdErr()
}

// selfUpdateDowngradeRefused proves AC-8 end-to-end: a validly signed manifest
// offering an older version (26.01.41) while running 26.18.51 is refused naming
// "not newer" and "update system firmware rollback" with zero binary downloads.
func selfUpdateDowngradeRefused(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate signing key: %w", err)
	}

	manifestBytes, err := buildSignedBinaryManifestBytes(selfUpdateRunningOld, priv)
	if err != nil {
		return err
	}

	var binaryReqs atomic.Int64
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", selfUpdateLoopbackColon+"0")
	if err != nil {
		return err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == selfUpdatePathVersionJSON {
				w.Header().Set(headerContentType, mediaTypeJSON)
				_, _ = w.Write(manifestBytes)
				return
			}
			binaryReqs.Add(1)
			http.Error(w, "unexpected binary fetch", http.StatusInternalServerError)
		}),
	}
	go serveDelegationFiles(server, listener)
	defer server.Close() //nolint:errcheck // fixture server

	manifestURL := selfUpdateURLHTTPPrefix + listener.Addr().String() + selfUpdatePathVersionJSON
	clientBin := filepath.Join(dir, "client", "bin", "ze")
	if _, _, err := copyExecutableAndHash(zeBin, clientBin); err != nil {
		return err
	}

	daemon, port, err := startZEDaemonWithBinary(
		ctx, clientBin, filepath.Join(dir, "client"), "client.conf", "client.log",
		selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), true),
		map[string]string{selfUpdateEnvRunningVersion: selfUpdateRunningMid},
	)
	if err != nil {
		return fmt.Errorf("start client daemon: %w", err)
	}
	defer daemon.stop()

	cliDir := filepath.Join(dir, "cli")
	if err := os.MkdirAll(cliDir, 0o750); err != nil {
		return err
	}
	dlOut, dlErr := selfUpdateRunCLI(ctx, zeBin, cliDir, port, selfUpdateCmdDownload)
	if dlErr == nil {
		return fmt.Errorf("downgrade manifest download unexpectedly succeeded: %s", dlOut)
	}
	combined := dlOut + "\n" + dlErr.Error()
	if !strings.Contains(combined, "not newer") {
		return fmt.Errorf("downgrade refusal did not report \"not newer\": %s", combined)
	}
	if !strings.Contains(combined, "update system firmware rollback") {
		return fmt.Errorf("downgrade refusal did not name \"update system firmware rollback\": %s", combined)
	}
	if got := binaryReqs.Load(); got != 0 {
		return fmt.Errorf("mock update server received %d binary download requests for downgrade, want 0", got)
	}

	var status selfUpdateStatusJSON
	if err := selfUpdateQueryJSON(port, selfUpdateCmdShow, &status); err != nil {
		return err
	}
	if status.StagedVersion != "" {
		return fmt.Errorf("downgrade unexpectedly staged version %q", status.StagedVersion)
	}

	var tb textbuf.Buffer
	return tb.Str("OK: self-update downgrade-refused rejected ").Str(selfUpdateRunningOld).
		Str(" on running ").Str(selfUpdateRunningMid).Str(" (binary_requests=0)\n").StdErr()
}

// selfUpdateConfigIncompatible proves AC-2 and AC-5 end-to-end: a signed
// release archive whose `ze config validate --local` exits non-zero is refused
// before publishing or restarting, removes staging directories, records
// failed-config-incompatible in history, and raises
// doctor-update-config-incompatible in `show doctor`.
func selfUpdateConfigIncompatible(ctx context.Context, dir string) error {
	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}

	prefix := filepath.Join(dir, "prefix")
	launcherPath := installlayout.LauncherPath(prefix)
	runningBin := filepath.Join(installlayout.VersionDir(prefix, selfUpdateRunningOld), installlayout.BinaryName)

	if err := writeFixtureFileAtomic(launcherPath, installlayout.LauncherScript, 0o755); err != nil {
		return err
	}
	if _, _, err := copyExecutableAndHash(zeBin, runningBin); err != nil {
		return err
	}

	refusingZe := []byte("#!/bin/sh\n" +
		"if [ \"${1:-}\" = \"version\" ]; then\n" +
		"  printf 'ze " + selfUpdateSignedVersion + " (built fixture)\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"case \" $* \" in\n" +
		"  *\" config validate --local \"*)\n" +
		"    printf 'line 31: unknown field in md5: ip\\n' >&2\n" +
		"    exit 1\n" +
		"    ;;\n" +
		"esac\n" +
		"printf 'missing --local flag: %s\\n' \"$*\" >&2\n" +
		"exit 2\n")

	archivePath := filepath.Join(dir, "ze_"+selfUpdateSignedVersion+"_"+runtime.GOOS+"_"+runtime.GOARCH+".tar.gz")
	archiveDigest, archiveSize, err := buildFixtureReleaseArchive(
		archivePath,
		selfUpdateSignedVersion,
		installlayout.LauncherScript,
		refusingZe,
	)
	if err != nil {
		return err
	}
	archiveBytes, err := os.ReadFile(archivePath) //nolint:gosec // fixture-owned release archive
	if err != nil {
		return err
	}

	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate signing key: %w", err)
	}
	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: selfUpdateSignedVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  archiveDigest,
		Size:    archiveSize,
		Issued:  time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("marshal statement: %w", err)
	}
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	if err != nil {
		return fmt.Errorf("sign statement: %w", err)
	}
	manifestBytes, err := json.Marshal(updatesig.BinaryManifest{
		Statement: base64.StdEncoding.EncodeToString(stmtBytes),
		Signature: string(sigBytes),
	})
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}

	archPath := "/" + runtime.GOOS + "/" + runtime.GOARCH
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", selfUpdateLoopbackColon+"0")
	if err != nil {
		return err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == selfUpdatePathVersionJSON {
				w.Header().Set(headerContentType, mediaTypeJSON)
				_, _ = w.Write(manifestBytes)
				return
			}
			if r.URL.Path == archPath {
				w.Header().Set(headerContentType, "application/gzip")
				_, _ = w.Write(archiveBytes)
				return
			}
			http.NotFound(w, r)
		}),
	}
	go serveDelegationFiles(server, listener)
	defer server.Close() //nolint:errcheck // fixture server

	manifestURL := selfUpdateURLHTTPPrefix + listener.Addr().String() + selfUpdatePathVersionJSON
	clientConf := selfUpdateDaemonConfig(manifestURL, pub.AuthorizedKey(), true)
	clientDaemon, clientSSHPort, err := startZEDaemonWithBinary(
		ctx, runningBin, filepath.Join(dir, "daemon"), "daemon.conf", "daemon.log",
		clientConf, map[string]string{
			selfUpdateEnvRunningVersion: selfUpdateRunningOld,
			envZeVersion:                selfUpdateRunningOld,
		},
	)
	if err != nil {
		return fmt.Errorf("start client daemon: %w", err)
	}
	defer clientDaemon.stop()

	var history selfUpdateHistoryJSON
	var histErr error
	if !Poll(ctx, 120, 100*time.Millisecond, func() bool {
		histErr = selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShowHistory, &history)
		if histErr != nil {
			return false
		}
		for _, ev := range history.History {
			if ev.To == selfUpdateSignedVersion && ev.Result == selfUpdateResultConfigIncompat {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("update history never recorded %s for %s: %+v err=%w\n%s",
			selfUpdateResultConfigIncompat, selfUpdateSignedVersion, history.History, histErr, clientDaemon.contents())
	}

	var doc selfUpdateDoctorJSON
	var docErr error
	var docMsg string
	if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
		docErr = selfUpdateQueryJSON(clientSSHPort, selfUpdateCmdShowDoctor, &doc)
		if docErr != nil {
			return false
		}
		for _, d := range doc.Diagnostics {
			if d.Code == selfUpdateDoctorConfigIncompat {
				docMsg = d.Message
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("show doctor never reported %s: %+v err=%w",
			selfUpdateDoctorConfigIncompat, doc.Diagnostics, docErr)
	}
	if strings.Contains(docMsg, "missing --local") {
		return fmt.Errorf("staged validator was invoked without --local: %q", docMsg)
	}

	newDir := installlayout.VersionDir(prefix, selfUpdateSignedVersion)
	if _, statErr := os.Lstat(newDir); statErr == nil {
		return fmt.Errorf("incompatible version directory %s was unexpectedly published", newDir)
	}

	entries, err := os.ReadDir(installlayout.ZeHome(prefix))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".staging-") {
			return fmt.Errorf("staging directory %s was not removed after refusal", entry.Name())
		}
	}

	var tb textbuf.Buffer
	return tb.Str("OK: self-update config-incompatible blocked ").Str(selfUpdateSignedVersion).
		Str(" (history=").Str(selfUpdateResultConfigIncompat).
		Str(", doctor=").Str(selfUpdateDoctorConfigIncompat).Str(")\n").StdErr()
}

// runUIUpdateServeDaemonSigned prepares a private signed copy of ze, runs
// `ze init`, starts a daemon from that signed copy, and exercises the full
// daemon `update serve` lifecycle (start, GET /version.json, duplicate start
// refusal, pause -> "paused":true, stop -> connection refused, pause refusal).
func runUIUpdateServeDaemonSigned(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("ui/update-serve-daemon-signed requires <ssh-port> <serve-port>")
	}
	sshPort := args[0]
	servePort := args[1]

	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	copyPath, pub, tmpDir, err := prepareSignedZECopy(zeBin, selfUpdateSignedVersion)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir) //nolint:errcheck // fixture-owned scratch tree

	initCmd := exec.CommandContext(ctx, copyPath, argInit) //nolint:gosec // fixture runs private signed ze copy
	initCmd.Env = extra1Environment(map[string]string{
		envConfigDir:             tmpDir,
		selfUpdateEnvXDGDataHome: tmpDir,
	})
	initCmd.Stdin = strings.NewReader(valueTestUser + "\n" + valueTestPassword + "\n" + addrLoopback + "\n" + sshPort + "\n")
	if out, err := initCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ze init failed: %w\n%s", err, out)
	}

	daemon, boundSSHPort, err := startZEDaemonWithBinary(
		ctx, copyPath, tmpDir, "serve.conf", "daemon.log",
		selfUpdateServeOnlyConfig(sshPort),
		map[string]string{
			envConfigDir:             tmpDir,
			selfUpdateEnvXDGDataHome: tmpDir,
		},
	)
	if err != nil {
		return fmt.Errorf("start signed serve daemon: %w", err)
	}
	defer daemon.stop()

	runCLI := func(commandText string) (string, error) {
		cmd := exec.CommandContext(ctx, copyPath, areaCLI, "-c", commandText) //nolint:gosec // fixture runs private signed ze copy
		cmd.Env = extra1Environment(map[string]string{
			envConfigDir:             tmpDir,
			selfUpdateEnvXDGDataHome: tmpDir,
			envSSHPassword:           valueTestPassword,
		})
		raw, runErr := cmd.CombinedOutput()
		return strings.TrimSpace(string(raw)), runErr
	}

	listenAddr := selfUpdateLoopbackColon + servePort
	startOut, err := runCLI("update serve start listen " + listenAddr)
	if err != nil {
		return fmt.Errorf("update serve start (ssh=%s) failed: %w\n%s", boundSSHPort, err, startOut)
	}
	if !strings.Contains(startOut, selfUpdateLoopbackColon) {
		return fmt.Errorf("update serve start output missing address: %q", startOut)
	}

	manifestURL := selfUpdateURLHTTPPrefix + listenAddr + selfUpdatePathVersionJSON
	var manifestBody string
	if !Poll(ctx, 40, 50*time.Millisecond, func() bool {
		code, body, fetchErr := selfUpdateFetchURL(ctx, manifestURL)
		if fetchErr != nil {
			return false
		}
		if code != http.StatusOK {
			return false
		}
		manifestBody = body
		return true
	}) {
		return fmt.Errorf("update serve did not answer 200 at %s", manifestURL)
	}
	if !strings.Contains(manifestBody, selfUpdateJSONKeyStatement) {
		return fmt.Errorf("manifest missing %q: %s", selfUpdateJSONKeyStatement, manifestBody)
	}
	if !strings.Contains(manifestBody, selfUpdateJSONKeySignature) {
		return fmt.Errorf("manifest missing %q: %s", selfUpdateJSONKeySignature, manifestBody)
	}

	var parsed updatesig.BinaryManifest
	if err := json.Unmarshal([]byte(manifestBody), &parsed); err != nil {
		return fmt.Errorf("decode served manifest: %w", err)
	}
	rawStmt, err := base64.StdEncoding.DecodeString(parsed.Statement)
	if err != nil {
		return fmt.Errorf("decode served statement base64: %w", err)
	}
	if _, err := updatesig.VerifyBinary(rawStmt, []byte(parsed.Signature), []updatesig.PublicKey{pub}); err != nil {
		return fmt.Errorf("verify served signed manifest: %w", err)
	}

	dupOut, dupErr := runCLI("update serve start listen " + listenAddr)
	if dupErr == nil {
		return fmt.Errorf("second update serve start unexpectedly succeeded: %s", dupOut)
	}
	if !strings.Contains(dupOut, "update serve stop") {
		return fmt.Errorf("second update serve start refusal missing \"update serve stop\": %s", dupOut)
	}

	pauseOut, err := runCLI("update serve pause")
	if err != nil {
		return fmt.Errorf("update serve pause failed: %w\n%s", err, pauseOut)
	}
	if !strings.Contains(pauseOut, valueTrue) {
		return fmt.Errorf("update serve pause output missing true: %q", pauseOut)
	}

	pausedCode, pausedBody, err := selfUpdateFetchURL(ctx, manifestURL)
	if err != nil {
		return fmt.Errorf("GET %s after pause: %w", manifestURL, err)
	}
	if pausedCode != http.StatusOK {
		return fmt.Errorf("GET %s after pause returned status %d", manifestURL, pausedCode)
	}
	if !strings.Contains(pausedBody, `"paused":true`) {
		return fmt.Errorf("paused manifest missing \"paused\":true: %s", pausedBody)
	}

	stopOut, err := runCLI("update serve stop")
	if err != nil {
		return fmt.Errorf("update serve stop failed: %w\n%s", err, stopOut)
	}
	if !strings.Contains(stopOut, "stopped") {
		return fmt.Errorf("update serve stop output missing stopped: %q", stopOut)
	}

	var stopFetchErr error
	if !Poll(ctx, 40, 50*time.Millisecond, func() bool {
		_, _, stopFetchErr = selfUpdateFetchURL(ctx, manifestURL)
		if stopFetchErr == nil {
			return false
		}
		return errors.Is(stopFetchErr, syscall.ECONNREFUSED) || strings.Contains(stopFetchErr.Error(), "connection refused")
	}) {
		return fmt.Errorf("listener at %s did not refuse connections after stop (last err=%w)", manifestURL, stopFetchErr)
	}

	afterPauseOut, afterPauseErr := runCLI("update serve pause")
	if afterPauseErr == nil {
		return fmt.Errorf("update serve pause after stop unexpectedly succeeded: %s", afterPauseOut)
	}
	if !strings.Contains(afterPauseOut, "update serve start") {
		return fmt.Errorf("pause-after-stop refusal missing \"update serve start\": %s", afterPauseOut)
	}

	var tb textbuf.Buffer
	return tb.Str(strings.TrimSpace(pausedBody)).
		Str("\nOK: daemon update serve signed lifecycle verified\n").StdOut()
}
