// Design: docs/architecture/appliance/self-update.md -- standalone update server with enhanced manifest
// Related: serve_daemon.go -- the same server under the daemon, with start, stop and pause

package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

// updateServeListenDefault is the address both forms listen on when the
// operator names none.
const (
	updateServeListenDefault = ":8080"
	updateServeExampleIP     = "192.0.2.1"
	sshSignaturePEMType      = "SSH SIGNATURE"
)

// resolveUpdateServeBinary locates the binary update serve publishes.
// Overridden only by unit tests so tests can supply a temporary binary with or
// without signed sidecars.
var resolveUpdateServeBinary = os.Executable

// updateServeContent is what an update server answers, loaded and validated
// once when it starts: the release archive (or standalone binary), its signed
// statement and SSHSIG sidecars, its digest, and the paths it serves.
type updateServeContent struct {
	execPath     string
	binaryDir    string
	isArchive    bool
	selfArch     string
	archPath     string
	binaryHash   string
	statementB64 string
	signature    string
	stmtVersion  string
}

// newUpdateServeContent locates the signed release archive (<exec>.tar.gz when
// present, otherwise the running executable) and its required .statement and
// .statement.sig sidecars, refusing to start when either sidecar is missing or
// invalid.
func newUpdateServeContent() (*updateServeContent, error) {
	return newUpdateServeContentForArchive("")
}

// newUpdateServeContentForArchive loads an explicit release archive path when
// archivePath is non-empty, or discovers <exec>.tar.gz (falling back to <exec>)
// when archivePath is empty.
func newUpdateServeContentForArchive(archivePath string) (*updateServeContent, error) {
	if archivePath != "" {
		present, err := sidecarPresent(archivePath)
		if err != nil {
			return nil, opererr.Wrap(
				err,
				"update serve cannot start: unreadable release archive "+archivePath,
				"update serve requires a readable release archive file",
				"ze update serve --archive <path-to-tar.gz> --listen 127.0.0.1:8080",
			)
		}
		if !present {
			return nil, opererr.New(
				"update serve cannot start: release archive "+archivePath+" does not exist",
				"specify the path to an existing signed release .tar.gz archive",
				"ze update serve --archive <path-to-tar.gz> --listen 127.0.0.1:8080",
			)
		}
		return newUpdateServeContentForPath(archivePath)
	}

	execPath, err := resolveUpdateServeBinary()
	if err != nil {
		return nil, fmt.Errorf("cannot determine executable path: %w", err)
	}
	archiveCandidate := execPath + ".tar.gz"
	present, statErr := sidecarPresent(archiveCandidate)
	if statErr == nil {
		if present {
			return newUpdateServeContentForPath(archiveCandidate)
		}
	}
	return newUpdateServeContentForPath(execPath)
}

func newUpdateServeContentForPath(execPath string) (*updateServeContent, error) {
	stmtPath := execPath + ".statement"
	sigPath := execPath + ".statement.sig"
	signFix := "ze appliance sign binary " + execPath + " version <v>"
	isArchive := strings.HasSuffix(execPath, ".tar.gz")
	payloadKind := "binary"
	if isArchive {
		payloadKind = "release archive"
	}

	stmtPresent, err := sidecarPresent(stmtPath)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: unreadable statement file "+stmtPath,
			"update serve must inspect both .statement and .statement.sig beside the "+payloadKind,
			signFix,
		)
	}
	sigPresent, err := sidecarPresent(sigPath)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: unreadable signature file "+sigPath,
			"update serve must inspect both .statement and .statement.sig beside the "+payloadKind,
			signFix,
		)
	}
	if !stmtPresent && !sigPresent {
		return nil, opererr.New(
			"update serve cannot start: missing signed statement files "+stmtPath+" and "+sigPath,
			"Ze update clients refuse unsigned manifests, so update serve requires both .statement and .statement.sig beside the "+payloadKind,
			signFix,
		)
	}
	if !stmtPresent {
		return nil, opererr.New(
			"update serve cannot start: missing signed statement file "+stmtPath,
			"Ze update clients refuse unsigned manifests, so update serve requires both .statement and .statement.sig beside the "+payloadKind,
			signFix,
		)
	}
	if !sigPresent {
		return nil, opererr.New(
			"update serve cannot start: missing signature file "+sigPath,
			"Ze update clients refuse unsigned manifests, so update serve requires both .statement and .statement.sig beside the "+payloadKind,
			signFix,
		)
	}

	stmtBytes, err := readBoundedSidecar(stmtPath, updatesig.MaxStatementBytes)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: unreadable statement file "+stmtPath,
			"update serve must read the exact signed statement bytes before serving",
			signFix,
		)
	}
	stmt, err := updatesig.ParseBinaryStatement(stmtBytes)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: invalid statement file "+stmtPath,
			"the statement file failed strict binary statement validation",
			signFix,
		)
	}

	sigBytes, err := readBoundedSidecar(sigPath, updatesig.MaxSignatureBytes)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: unreadable signature file "+sigPath,
			"update serve must read the armored SSHSIG signature before serving",
			"ze appliance sign binary "+execPath+" version "+stmt.Version,
		)
	}
	if err := validateSignatureArmor(sigBytes); err != nil {
		return nil, opererr.Wrap(
			err,
			"update serve cannot start: invalid signature file "+sigPath,
			"the signature file must contain an armored OpenSSH SSHSIG block",
			"ze appliance sign binary "+execPath+" version "+stmt.Version,
		)
	}

	binaryHash, err := computeBinaryHash(execPath)
	if err != nil {
		return nil, fmt.Errorf("cannot compute payload hash: %w", err)
	}
	if !strings.EqualFold(binaryHash, stmt.SHA256) {
		return nil, opererr.New(
			"update serve cannot start: "+payloadKind+" "+execPath+" digest does not match "+stmtPath,
			"the "+payloadKind+" on disk changed after it was signed, so clients would reject the download",
			"ze appliance sign binary "+execPath+" version "+stmt.Version,
		)
	}

	var tb textbuf.Buffer
	selfArch := tb.Str(stmt.OS).Byte('/').Str(stmt.Arch).String()
	return &updateServeContent{
		execPath:     execPath,
		binaryDir:    filepath.Dir(execPath),
		isArchive:    isArchive,
		selfArch:     selfArch,
		archPath:     tb.Reset().Byte('/').Str(selfArch).String(),
		binaryHash:   binaryHash,
		statementB64: base64.StdEncoding.EncodeToString(stmtBytes),
		signature:    string(sigBytes),
		stmtVersion:  stmt.Version,
	}, nil
}

func sidecarPresent(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if info.IsDir() {
		return false, errors.New("path is a directory")
	}
	return true, nil
}

func readBoundedSidecar(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // sidecar path is derived from the served binary path
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // best-effort close on read-only sidecar

	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("file is empty")
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("file exceeds maximum size of %d bytes", maxBytes)
	}
	return data, nil
}

func validateSignatureArmor(sigBytes []byte) error {
	block, rest := pem.Decode(sigBytes)
	if block == nil {
		return errors.New("missing SSH SIGNATURE PEM armor")
	}
	if block.Type != sshSignaturePEMType {
		return fmt.Errorf("unexpected PEM block type %q", block.Type)
	}
	if len(bytes.TrimSpace(rest)) != 0 {
		return errors.New("unexpected trailing data after PEM armor")
	}
	return nil
}

// filePaused reports the file pause: `update-paused` beside the binary.
func (c *updateServeContent) filePaused() bool {
	_, statErr := os.Stat(filepath.Join(c.binaryDir, "update-paused"))
	return statErr == nil
}

// handler answers the update endpoints. heldPaused is the pause the server's
// owner holds (SIGUSR1 locally, `update serve pause` under the daemon); the
// file pause is ORed with it.
func (c *updateServeContent) handler(heldPaused func() bool) http.Handler {
	isPaused := func() bool {
		return c.filePaused() || heldPaused()
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /version.json", func(w http.ResponseWriter, r *http.Request) {
		reqArch := r.Header.Get("X-Ze-Arch")
		if reqArch != "" && reqArch != c.selfArch {
			http.Error(w, "arch mismatch: serving "+c.selfArch+", got "+reqArch, http.StatusNotFound)
			return
		}

		m := updatesig.BinaryManifest{
			Statement: c.statementB64,
			Signature: c.signature,
			Paused:    isPaused(),
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=60")

		data, jsonErr := json.Marshal(m)
		if jsonErr != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		data = append(data, '\n')
		w.Write(data) //nolint:errcheck // best-effort write to HTTP response
	})

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "ze update server\n\n"+ //nolint:errcheck // best-effort write to HTTP response
			"version: "+c.stmtVersion+"\n"+
			"arch:    "+c.selfArch+"\n"+
			"sha256:  "+c.binaryHash+"\n\n"+
			"endpoints:\n"+
			"  GET /version.json\n"+
			"  GET "+c.archPath+"\n"+
			"  GET "+c.archPath+"/sha256\n")
	})

	mux.HandleFunc("GET "+c.archPath, func(w http.ResponseWriter, r *http.Request) {
		if c.isArchive {
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("Content-Disposition", "attachment; filename="+filepath.Base(c.execPath))
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment; filename=ze")
		}
		http.ServeFile(w, r, c.execPath)
	})

	mux.HandleFunc("GET "+c.archPath+"/sha256", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, c.binaryHash+"\n") //nolint:errcheck // best-effort write to HTTP response
	})
	return mux
}

// runUpdateServe is `ze update serve`: a minimal HTTP server in this process,
// in the foreground until SIGINT or SIGTERM. It serves:
//   - GET /version.json           — signed update manifest envelope
//   - GET /<goos>/<goarch>        — the signed release archive (or binary) for download
//   - GET /<goos>/<goarch>/sha256 — hex SHA-256 digest of the payload
//
// Options:
//   - --listen <host:port> — TCP listen address (default :8080)
//   - --archive <path>     — path to a signed release .tar.gz archive
//
// Pause mechanisms (ORed):
//   - File: create `update-paused` in the payload's directory
//   - Signal: SIGUSR1 toggles in-memory pause state
//
// The daemon runs the same server with a lifecycle of its own instead
// (serve_daemon.go), because a signal sent to the daemon reaches the daemon.
// Intended for build/release infrastructure, not for routers in production.
func runUpdateServe(validated command.ValidatedArgs) int {
	args := validated.Tokens()
	listen := updateServeListenDefault
	archivePath := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--listen":
			if i+1 >= len(args) {
				writeUpdateServeError(opererr.New(
					"--listen requires a host:port value",
					"provide a TCP listen address after --listen",
					"ze update serve --listen 127.0.0.1:8080",
				))
				return 1
			}
			listen = args[i+1]
			i++
		case "--archive":
			if i+1 >= len(args) {
				writeUpdateServeError(opererr.New(
					"--archive requires a release archive file path",
					"provide the path to a signed release .tar.gz archive after --archive",
					"ze update serve --archive <path-to-tar.gz> --listen 127.0.0.1:8080",
				))
				return 1
			}
			archivePath = args[i+1]
			i++
		}
	}

	if err := validateUpdateServeListen(listen); err != nil {
		writeUpdateServeError(err)
		return 1
	}

	content, err := newUpdateServeContentForArchive(archivePath)
	if err != nil {
		writeUpdateServeError(err)
		return 1
	}

	// In-memory pause state (toggled by SIGUSR1)
	var signalPaused atomic.Bool

	ln, err := network.Listen(context.Background(), "tcp", listen)
	if err != nil {
		writeUpdateServeError(err)
		return 1
	}

	srv := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           content.handler(signalPaused.Load),
		ReadHeaderTimeout: 5 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGUSR1)

	go watchUpdateServeSignals(sigCh, srv, &signalPaused)

	payloadKind := "binary"
	if content.isArchive {
		payloadKind = "archive"
	}
	var tb textbuf.Buffer
	tb.Str("serving update on ").Str(ln.Addr().String()).Str(" (version ").Str(content.stmtVersion).
		Str(", ").Str(payloadKind).Str(" at ").Str(content.archPath).Str(", sha256 ").Str(content.binaryHash[:12]).Str("...)\n")
	os.Stdout.WriteString(tb.String()) //nolint:errcheck // best-effort startup status banner
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		writeUpdateServeError(err)
		return 1
	}
	return 0
}

// validateUpdateServeListen rejects a malformed host:port, out-of-range TCP
// port, or non-localhost hostname before inspecting sidecars or opening a
// socket.
func validateUpdateServeListen(listen string) error {
	return validateUpdateServeListenFor(listen, false)
}

// validateUpdateServeListenFor validates listen for either the standalone CLI
// (daemon == false) or the daemon RPC surface (daemon == true), emitting the
// Section 3 refusal with the matching fix command for any hostname other than
// localhost.
func validateUpdateServeListenFor(listen string, daemon bool) error {
	fixFor := func(addr string) string {
		var tb textbuf.Buffer
		if daemon {
			return tb.Str("update serve start listen ").Str(addr).String()
		}
		return tb.Str("ze update serve --listen ").Str(addr).String()
	}

	host, portStr, err := net.SplitHostPort(listen)
	if err != nil {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid update serve listen address ").Str(listen).String(),
			"the listen value must be a valid address:port TCP address",
			fixFor("127.0.0.1:8080"),
		)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid TCP port ").Str(portStr).Str(" in listen address ").Str(listen).String(),
			"the port must be a decimal TCP port between 0 and 65535",
			fixFor("127.0.0.1:8080"),
		)
	}
	if port < 0 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid TCP port ").Str(portStr).Str(" in listen address ").Str(listen).String(),
			"the port must be between 0 and 65535",
			fixFor("127.0.0.1:8080"),
		)
	}
	if port > 65535 {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("invalid TCP port ").Str(portStr).Str(" in listen address ").Str(listen).String(),
			"the port must be between 0 and 65535",
			fixFor("127.0.0.1:8080"),
		)
	}
	if host == "" {
		return nil
	}
	if _, parseErr := netip.ParseAddr(host); parseErr == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return nil
	}

	var problem textbuf.Buffer
	problem.Str(`update serve cannot listen on the name "`).Str(host).Byte('"')
	return opererr.New(
		problem.String(),
		"a listener opens an address of this machine, and Ze looks up no name for it",
		fixFor(net.JoinHostPort(updateServeExampleIP, portStr)),
	)
}

// writeUpdateServeError prints err as the foreground command always did.
func writeUpdateServeError(err error) {
	var tb textbuf.Buffer
	os.Stderr.WriteString(tb.Str("error: ").Str(err.Error()).Byte('\n').String()) //nolint:errcheck // best-effort operator notice
}

// watchUpdateServeSignals is the signal worker of the foreground server: one
// per process, it reads sigCh until SIGINT or SIGTERM shuts the server down,
// which also ends runUpdateServe and the process with it.
func watchUpdateServeSignals(sigCh <-chan os.Signal, srv *http.Server, signalPaused *atomic.Bool) {
	for sig := range sigCh {
		if sig == syscall.SIGUSR1 {
			state := !signalPaused.Load()
			signalPaused.Store(state)
			if state {
				os.Stderr.WriteString("update serving paused\n") //nolint:errcheck // best-effort operator notice
			} else {
				os.Stderr.WriteString("update serving resumed\n") //nolint:errcheck // best-effort operator notice
			}
			continue
		}
		// SIGINT/SIGTERM: shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		return
	}
}

func computeBinaryHash(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // path is from os.Executable, not user input
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // best-effort close on read-only hash path

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
