// Design: docs/architecture/pki/tls-listeners.md -- looking-glass credential modes require TLS off loopback (AC-21)
// Related: register_lg_credential_tls.go -- fixture registration
// Related: lg_pki_fixture.go -- shared PKI chain and daemon lifecycle helpers

package fixture

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// The status endpoint reads the router identity from show bgp. Supply
	// that identity without configuring a peer or opening a BGP listener.
	lgStatusBGP = "bgp {\n\trouter-id 192.0.2.1\n\tsession {\n\t\tasn { local 65000; }\n\t}\n}\n"

	//nolint:gosec // G101: a synthetic secret for this fixture's own looking glass
	ac21Secret = "ac21-lg-s3cret"
	ac21LeafCN = "ac21 lg leaf"
)

// lgCredentialModeRequiresTLS exercises every AC-21 runtime, validation,
// editor, upload, reload, and doctor path against the built `ze` binary.
func lgCredentialModeRequiresTLS(ctx context.Context, _ []string) error {
	root, err := os.MkdirTemp("", "ze-ac21-lg-tls-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root) //nolint:errcheck // fixture cleanup

	if err := ac21RunStorelessStdin(ctx, filepath.Join(root, "nostore")); err != nil {
		return fmt.Errorf("storeless stdin scenario: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: storeless stdin validate and start refused non-loopback credential LG while loopback sibling served") //nolint:errcheck // fixture progress line

	if err := ac21RunMemoryStore(ctx, filepath.Join(root, "memstore")); err != nil {
		return fmt.Errorf("memory store scenario: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: memory-store daemon served inherited HTTPS on non-loopback credential LG") //nolint:errcheck // fixture progress line

	if err := ac21RunDiskExplicitStart(ctx, filepath.Join(root, "diskstart")); err != nil {
		return fmt.Errorf("disk-backed explicit plaintext start scenario: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: disk-backed start refused explicit plaintext off loopback while TLS sibling served") //nolint:errcheck // fixture progress line

	if err := ac21RunWritableDaemonFlows(ctx, filepath.Join(root, "writable")); err != nil {
		return fmt.Errorf("writable daemon commit/upload/doctor/reload scenario: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: commit verify, commit, SSH upload, doctor, and SIGHUP reload refused unsafe non-loopback plaintext and preserved running TLS listener") //nolint:errcheck // fixture progress line
	return nil
}

// ac21RunStorelessStdin starts literal `ze config validate -` and literal
// `ze start -` with mixed addresses in an isolated directory that holds no
// store: the bad non-loopback inherited credential endpoint fails validation
// and stays down at start under config-lg-invalid while the loopback sibling
// serves.
func ac21RunStorelessStdin(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	badPort, err := availablePort09()
	if err != nil {
		return err
	}
	goodPort, err := availablePort09()
	if err != nil {
		return err
	}

	var cfg textbuf.Buffer
	cfg.Str("environment {\n\tlooking-glass {\n\t\tenabled true;\n\t\tauth-mode secret;\n\t\tsecret ").
		Str(ac21Secret).Str(";\n\t\tserver bad {\n\t\t\tip 0.0.0.0;\n\t\t\tport ").Int(int64(badPort)).
		Str(";\n\t\t}\n\t\tserver good {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").Int(int64(goodPort)).
		Str(";\n\t\t\ttls false;\n\t\t}\n\t}\n}\n")

	cfgText := cfg.Str(lgStatusBGP).String()
	env := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	valOut, valErr := ac21RunZe(ctx, env, cfgText, commandOutcomeConfigDirectory, "validate", "-")
	if valErr == nil {
		return fmt.Errorf("literal `ze config validate -` without store unexpectedly succeeded:\n%s", valOut)
	}
	badAddr := net.JoinHostPort("0.0.0.0", strconv.Itoa(badPort))
	for _, want := range []string{"cannot serve TLS in auth-mode secret", badAddr} {
		if !strings.Contains(valOut, want) {
			return fmt.Errorf("validate output missing %q:\n%s", want, valOut)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dir, "database")); !os.IsNotExist(statErr) {
		return fmt.Errorf("`ze config validate -` created database/ in %s", dir)
	}

	goodBanner := "looking glass listening on http://127.0.0.1:" + strconv.Itoa(goodPort) + "/"
	daemon, err := ac21StartDaemon(ctx, []string{actionStart, "-"}, cfgText, env, "", []string{logZeRunning, goodBanner})
	if err != nil {
		return err
	}
	defer daemon.stop()

	out := daemon.output.String()
	for _, want := range []string{"code=config-lg-invalid", badAddr} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("daemon log missing %q:\n%s", want, out)
		}
	}
	if err := ac21RequirePortClosed(ctx, badPort); err != nil {
		return fmt.Errorf("bad non-loopback endpoint %s: %w", badAddr, err)
	}
	if err := ac21RequireHTTPStatus(ctx, "http://127.0.0.1:"+strconv.Itoa(goodPort)+lgPKIStatusPath, nil, ac21Secret); err != nil {
		return fmt.Errorf("good loopback sibling: %w", err)
	}
	return nil
}

// ac21RunMemoryStore boots a memory-store DUT with a non-loopback credential-
// mode looking glass whose tls leaf is inherited and proves it serves HTTPS.
func ac21RunMemoryStore(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	memPort, err := availablePort09()
	if err != nil {
		return err
	}
	var cfg textbuf.Buffer
	cfg.Str("environment {\n\tlooking-glass {\n\t\tenabled true;\n\t\tauth-mode secret;\n\t\tsecret ").
		Str(ac21Secret).Str(";\n\t\tserver remote {\n\t\t\tip 0.0.0.0;\n\t\t\tport ").Int(int64(memPort)).
		Str(";\n\t\t}\n\t}\n}\n")

	cfgPath := filepath.Join(dir, "mem.conf")
	cfg.Str(lgStatusBGP)
	if err := os.WriteFile(cfgPath, []byte(cfg.String()), 0o600); err != nil {
		return err
	}
	env := daemonEnvironment(os.Environ(), dir, daemonStoreMemory)
	daemon, err := ac21StartDaemon(ctx, []string{actionStart, cfgPath}, "", env, cfgPath, []string{logZeRunning, "looking glass listening on https://", ":" + strconv.Itoa(memPort) + "/"})
	if err != nil {
		return err
	}
	defer daemon.stop()

	tlsCfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // self-signed memory-store pair
	if err := ac21RequireHTTPStatus(ctx, "https://127.0.0.1:"+strconv.Itoa(memPort)+lgPKIStatusPath, tlsCfg, ac21Secret); err != nil {
		return fmt.Errorf("memory-store HTTPS listener: %w", err)
	}
	return nil
}

// ac21RunDiskExplicitStart starts a file-backed DUT (with a store) whose
// credential-mode looking glass mixes an explicit non-loopback `tls false`
// entry with a valid TLS sibling and proves the explicit HTTP entry stays down
// under config-lg-invalid while the TLS sibling serves.
func ac21RunDiskExplicitStart(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	chain, err := newLGPKIChain(false, ac21LeafCN)
	if err != nil {
		return err
	}
	badPort, err := availablePort09()
	if err != nil {
		return err
	}
	goodPort, err := availablePort09()
	if err != nil {
		return err
	}

	var cfg textbuf.Buffer
	writeLGPKIStore(&cfg, chain, []string{"lg-cert"})
	cfg.Str("\nenvironment {\n\tlooking-glass {\n\t\tenabled true;\n\t\tauth-mode secret;\n\t\tsecret ").
		Str(ac21Secret).Str(";\n\t\tcertificate lg-cert;\n\t\tserver bad {\n\t\t\tip 0.0.0.0;\n\t\t\tport ").
		Int(int64(badPort)).Str(";\n\t\t\ttls false;\n\t\t}\n\t\tserver good {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").
		Int(int64(goodPort)).Str(";\n\t\t}\n\t}\n}\n")

	cfgPath := filepath.Join(dir, "disk.conf")
	cfg.Str(lgStatusBGP)
	if err := os.WriteFile(cfgPath, []byte(cfg.String()), 0o600); err != nil {
		return err
	}
	env := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	goodBanner := "looking glass listening on https://127.0.0.1:" + strconv.Itoa(goodPort) + "/"
	daemon, err := ac21StartDaemon(ctx, []string{actionStart, cfgPath}, "", env, cfgPath, []string{logZeRunning, goodBanner})
	if err != nil {
		return err
	}
	defer daemon.stop()

	badAddr := net.JoinHostPort("0.0.0.0", strconv.Itoa(badPort))
	out := daemon.output.String()
	for _, want := range []string{"code=config-lg-invalid", badAddr} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("daemon log missing %q:\n%s", want, out)
		}
	}
	if err := ac21RequirePortClosed(ctx, badPort); err != nil {
		return fmt.Errorf("explicit plaintext endpoint %s: %w", badAddr, err)
	}
	return ac21RequireVerifiedHTTPS(ctx, goodPort, chain.Root, ac21LeafCN, ac21Secret)
}

// ac21RunWritableDaemonFlows starts a writable file-backed daemon with SSH and
// a valid PKI-backed LG HTTPS listener, then proves that `commit verify`,
// `commit now`, SSH config upload, `ze doctor`, and SIGHUP reload all refuse
// adding an explicit non-loopback `tls false` entry while keeping the prior
// TLS certificate and port serving intact.
func ac21RunWritableDaemonFlows(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	chain, err := newLGPKIChain(false, ac21LeafCN)
	if err != nil {
		return err
	}
	goodPort, err := availablePort09()
	if err != nil {
		return err
	}
	badPort, err := availablePort09()
	if err != nil {
		return err
	}
	sshPort, err := availablePort09()
	if err != nil {
		return err
	}

	buildConfig := func(includeUnsafe bool) string {
		var cfg textbuf.Buffer
		writeWebAdminSystem(&cfg)
		cfg.Byte('\n')
		writeLGPKIStore(&cfg, chain, []string{"lg-cert"})
		cfg.Str("\nenvironment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").
			Int(int64(sshPort)).Str(";\n\t\t}\n\t}\n\tlooking-glass {\n\t\tenabled true;\n\t\tauth-mode secret;\n\t\tsecret ").
			Str(ac21Secret).Str(";\n\t\tcertificate lg-cert;\n\t\tserver secure {\n\t\t\tip 127.0.0.1;\n\t\t\tport ").
			Int(int64(goodPort)).Str(";\n\t\t}\n")
		if includeUnsafe {
			cfg.Str("\t\tserver unsafe {\n\t\t\tip 0.0.0.0;\n\t\t\tport ").Int(int64(badPort)).Str(";\n\t\t\ttls false;\n\t\t}\n")
		}
		cfg.Str("\t}\n}\n")
		cfg.Str(lgStatusBGP)
		return cfg.String()
	}

	goodCfg := buildConfig(false)
	unsafeCfg := buildConfig(true)
	cfgPath := filepath.Join(dir, fileHubConf)
	if err := os.WriteFile(cfgPath, []byte(goodCfg), 0o600); err != nil {
		return err
	}
	unsafePath := filepath.Join(dir, "unsafe.conf")
	if err := os.WriteFile(unsafePath, []byte(unsafeCfg), 0o600); err != nil {
		return err
	}

	env := childEnvironment(daemonEnvironment(os.Environ(), dir, daemonStoreDisk), map[string]string{
		envSSHHost:     addrLoopback,
		envSSHPort:     strconv.Itoa(sshPort),
		envSSHUsername: "webadmin",
		envSSHPassword: valueTestPassword,
		envNoColor:     "1",
		envTerm:        termXterm,
	})
	goodBanner := "looking glass listening on https://127.0.0.1:" + strconv.Itoa(goodPort) + "/"
	daemon, err := ac21StartDaemon(ctx, []string{actionStart, cfgPath}, "", env, cfgPath, []string{logZeRunning, goodBanner})
	if err != nil {
		return err
	}
	defer daemon.stop()

	if !Poll(ctx, lgPKIStartAttempts(), lgPKIPollDelay, func() bool {
		dialer := net.Dialer{Timeout: 200 * time.Millisecond}
		conn, dialErr := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(sshPort)))
		if dialErr != nil {
			return false
		}
		_ = conn.Close()
		return true
	}) {
		return fmt.Errorf("SSH listener on 127.0.0.1:%d did not open:\n%s", sshPort, daemon.output.String())
	}

	if err := ac21RequireVerifiedHTTPS(ctx, goodPort, chain.Root, ac21LeafCN, ac21Secret); err != nil {
		return fmt.Errorf("initial TLS listener: %w", err)
	}

	badAddr := net.JoinHostPort("0.0.0.0", strconv.Itoa(badPort))

	// 1. Editor commit verify and commit now must refuse the explicit unsafe entry.
	editorSteps := []sessionEditorStep{
		{verb: sessionEditorSend, text: "set environment looking-glass server unsafe ip 0.0.0.0"},
		{verb: sessionEditorSend, text: "set environment looking-glass server unsafe port " + strconv.Itoa(badPort)},
		{verb: sessionEditorSend, text: "set environment looking-glass server unsafe tls false"},
		{verb: sessionEditorSend, text: "commit verify"},
		{verb: sessionEditorWait, text: badAddr},
		{verb: sessionEditorSend, text: drainCommitNowCmd},
		{verb: sessionEditorWait, text: dpDoorCommitBlocked},
		{verb: sessionEditorSend, text: "discard all"},
		{verb: sessionEditorWait, text: "server secure"},
	}
	if _, err := runEphemeralEditorPTY(ctx, env, dir, []string{commandOutcomeConfigDirectory, argEdit, fileHubConf}, editorSteps); err != nil {
		return fmt.Errorf("commit verify / commit refusal: %w", err)
	}

	// 2. Authorized SSH config upload must refuse the unsafe candidate.
	sshClient, err := lsDialSSHPassword(strconv.Itoa(sshPort), "webadmin", "testpass")
	if err != nil {
		return fmt.Errorf("dial SSH for config upload: %w", err)
	}
	defer sshClient.Close() //nolint:errcheck // fixture cleanup
	uploadCode, uploadOut, err := sendSSHConfigUpload(sshClient, unsafeCfg)
	if err != nil {
		return fmt.Errorf("SSH config upload: %w", err)
	}
	if uploadCode == 0 {
		return fmt.Errorf("SSH config upload unexpectedly accepted unsafe LG plaintext:\n%s", uploadOut)
	}
	if !strings.Contains(uploadOut, "configuration upload failed validation") {
		return fmt.Errorf("SSH config upload refusal missing validation failure notice:\n%s", uploadOut)
	}

	// 3. Doctor must report an address-specific config-lg-invalid finding.
	docOut, docErr := ac21RunZe(ctx, env, "", "doctor", commandOutcomeConfigDirectory, unsafePath, "|", renderJSON)
	if docErr == nil {
		return fmt.Errorf("`ze doctor` unexpectedly succeeded on unsafe LG plaintext:\n%s", docOut)
	}
	for _, want := range []string{"config-lg-invalid", badAddr} {
		if !strings.Contains(docOut, want) {
			return fmt.Errorf("doctor output missing %q:\n%s", want, docOut)
		}
	}

	// 4. SIGHUP reload on the writable file-backed daemon must refuse the
	// unsafe candidate and preserve the running TLS certificate and port.
	accepted, err := daemon.reload(ctx, unsafeCfg)
	if err != nil {
		return fmt.Errorf("SIGHUP reload: %w", err)
	}
	if accepted {
		return fmt.Errorf("SIGHUP reload unexpectedly accepted unsafe LG plaintext:\n%s", daemon.output.String())
	}
	if !strings.Contains(daemon.output.String(), badAddr) {
		return fmt.Errorf("refused reload log missing %s:\n%s", badAddr, daemon.output.String())
	}
	if err := ac21RequirePortClosed(ctx, badPort); err != nil {
		return fmt.Errorf("unsafe port %s opened after refused reload: %w", badAddr, err)
	}
	if err := ac21RequireVerifiedHTTPS(ctx, goodPort, chain.Root, ac21LeafCN, ac21Secret); err != nil {
		return fmt.Errorf("running TLS listener after refused reload: %w", err)
	}
	return nil
}

func ac21RunZe(ctx context.Context, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "ze", args...) //nolint:gosec // fixture runs built ze binary
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func ac21StartDaemon(ctx context.Context, args []string, stdin string, env []string, path string, readyNeedles []string) (*lgPKIDaemon, error) {
	daemon := &lgPKIDaemon{output: &lockedBuffer{}, path: path}
	cmd := exec.CommandContext(ctx, "ze", args...) //nolint:gosec // fixture runs built ze binary
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Stdout = daemon.output
	cmd.Stderr = daemon.output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	daemon.command = cmd
	daemon.done = make(chan error, 1)
	// Lifecycle goroutine (one-time Process.Wait bridge): Wait must be called
	// exactly once, and stop() reads the channel it sends to.
	go daemon.reap()

	ready := Poll(ctx, lgPKIStartAttempts(), lgPKIPollDelay, func() bool {
		out := daemon.output.String()
		for _, needle := range readyNeedles {
			if !strings.Contains(out, needle) {
				return false
			}
		}
		return true
	})
	if !ready {
		daemon.stop()
		return nil, fmt.Errorf("daemon did not reach ready banners %v:\n%s", readyNeedles, daemon.output.String())
	}
	return daemon, nil
}

func ac21RequirePortClosed(ctx context.Context, port int) error {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err == nil {
		_ = conn.Close()
		return errors.New("port unexpectedly accepted a connection")
	}
	return nil
}

func ac21RequireHTTPStatus(ctx context.Context, rawURL string, tlsCfg *tls.Config, secret string) error {
	transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: tlsCfg}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // fixture response cleanup
	// The body of a refusal names the command that failed and why, so it is
	// part of the failure: a bare status cannot say which engine answer broke.
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if readErr != nil {
		return fmt.Errorf("GET %s: read the answer: %w", rawURL, readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s returned %d, want 200: %s", rawURL, resp.StatusCode, body)
	}
	return nil
}

func ac21RequireVerifiedHTTPS(ctx context.Context, port int, root *x509.Certificate, wantCN, secret string) error {
	pool := x509.NewCertPool()
	pool.AddCert(root)
	tlsCfg := &tls.Config{RootCAs: pool, ServerName: addrLoopback, MinVersion: tls.VersionTLS12}
	dialer := &tls.Dialer{Config: tlsCfg}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("TLS handshake with 127.0.0.1:%d: %w", port, err)
	}
	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		_ = conn.Close()
		return fmt.Errorf("unexpected conn type %T", conn)
	}
	certs := tlsConn.ConnectionState().PeerCertificates
	_ = conn.Close()
	if len(certs) == 0 {
		return fmt.Errorf("presented CN = %q, want %q", "", wantCN)
	}
	if certs[0].Subject.CommonName != wantCN {
		return fmt.Errorf("presented CN = %q, want %q", certs[0].Subject.CommonName, wantCN)
	}
	return ac21RequireHTTPStatus(ctx, "https://127.0.0.1:"+strconv.Itoa(port)+lgPKIStatusPath, tlsCfg, secret)
}
