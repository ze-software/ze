// Design: docs/guide/cli.md -- local-render ze cli and ze config edit over ze-cli vs ze ssh server PTY.
// Overview: register_cli_local_render.go -- registers ui/ze-cli-local-render.
// Related: ui_fixture_ssh_login_mode.go -- plain ssh login mode fixture.

package fixture

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	localRenderBinary            = "ze"
	localRenderCLISubcmd         = "cli"
	localRenderSSHSubcmd         = "ssh"
	localRenderUser              = "ci"
	localRenderLegacyUser        = "operator"
	localRenderLegacyPass        = "legacy-pass"
	localRenderConfName          = "ze.conf"
	localRenderSSHChannelSession = "session"
	localRenderExitLine          = "exit\r"
	localRenderDashboardPeer     = "192.0.2.1"
	localRenderDashboardRouter   = "10.255.255.254"
	localRenderConfirmWithin     = "Confirm within"
	localRenderCommitAccepted    = "Commit accepted"
	localRenderPTYWaitFallback   = 15 * time.Second
	localRenderExitWaitTimeout   = 10 * time.Second
	localRenderCloseWaitTimeout  = 2 * time.Second
	localRenderPTYWaitPct        = 15
	localRenderDaemonStopGrace   = 5 * time.Second
	localRenderPTYRows           = 40
	localRenderPTYCols           = 160
	localRenderPTYChunkChannels  = 16
	localRenderPTYReadBufSize    = 65536
)

const cliLocalRenderDaemonConfig = `bgp {
    router-id 10.255.255.254
    session { asn { local 65000 } }
    group transit {
        peer peer1 {
            connection {
                remote { ip 192.0.2.1 }
                local { ip 127.0.0.1; accept false }
            }
            session { asn { remote 65001 } }
        }
    }
}
system {
    authentication {
        user ci {
            password "$PASSWORD_HASH"
            profile [ admin ]
        }
    }
    authorization {
        profile admin { run { default-action allow; } edit { default-action allow; } }
    }
}
`

type localRenderDaemonSetup struct {
	workdir   string
	daemon    *fixtureProcess
	clientEnv []string
	sshAddr   string
	cacheDir  string
}

// cliLocalRender proves the local-render ze-cli architecture end to end
// against a live daemon and an in-process legacy SSH server without ze-cli.
func cliLocalRender(ctx context.Context, args []string) error {
	bgpPort, err := parsePort(args, 0)
	if err != nil {
		return err
	}

	setup, err := startLocalRenderDaemon(ctx, bgpPort)
	if err != nil {
		return err
	}
	defer func() {
		stopFixtureProcess(setup.daemon, localRenderDaemonStopGrace)
		_ = os.RemoveAll(setup.workdir) //nolint:errcheck // best-effort cleanup of fixture directory
	}()

	if err := verifyLocalRenderZECLI(ctx, setup.clientEnv, setup.sshAddr, setup.cacheDir); err != nil {
		return err
	}
	if err := verifyLocalRenderStoredConfigEdit(ctx, setup.workdir, setup.clientEnv); err != nil {
		return err
	}
	if err := verifyLocalRenderZESSH(ctx, setup.clientEnv, setup.sshAddr); err != nil {
		return err
	}
	if err := verifyLocalRenderLegacyRouterRefusal(ctx, setup.cacheDir); err != nil {
		return err
	}

	var done textbuf.Buffer
	done.Str("OK: ze cli local-render, stored ze config edit, ze ssh PTY, and legacy fail-closed opererr verified\n")
	return done.StdOut()
}

func startLocalRenderDaemon(ctx context.Context, bgpPort int) (localRenderDaemonSetup, error) {
	code, hash, passStderr, err := runCaptured(ctx, os.Environ(), valueSecret+"\n", localRenderBinary, "passwd")
	if err != nil {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze passwd did not run: ").Err(err).Byte('\n').Str(passStderr).String())
	}
	if code != 0 {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze passwd exited ").Int(int64(code)).Str(", want 0\n").Str(passStderr).String())
	}

	workdir, err := os.MkdirTemp("", "ze-cli-local-render-")
	if err != nil {
		return localRenderDaemonSetup{}, err
	}
	cleanupWorkdir := true
	defer func() {
		if cleanupWorkdir {
			_ = os.RemoveAll(workdir) //nolint:errcheck // best-effort cleanup on setup error
		}
	}()

	confBody := strings.ReplaceAll(cliLocalRenderDaemonConfig, "$PASSWORD_HASH", strings.TrimSpace(hash))
	confPath := filepath.Join(workdir, localRenderConfName)
	if writeErr := os.WriteFile(confPath, []byte(confBody), 0o600); writeErr != nil {
		return localRenderDaemonSetup{}, writeErr
	}

	diskEnv := daemonEnvironment(os.Environ(), workdir, daemonStoreDisk)
	// The instance is named, so a bare `ze start` runs localRenderConfName. Left empty,
	// the name is the hostname of this machine, and the daemon runs the configuration
	// that `ze init` wrote under it for the interfaces it found.
	initInput := localRenderUser + "\n" + valueSecret + "\n" + addrLoopback + "\n2222\n" +
		strings.TrimSuffix(localRenderConfName, ".conf") + "\n"
	if initCode, out, errOut, initErr := runCaptured(ctx, diskEnv, initInput, localRenderBinary, argInit); initErr != nil {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze init failed: ").Err(initErr).Byte('\n').Str(out).Str(errOut).String())
	} else if initCode != 0 {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze init exited ").Int(int64(initCode)).Str(": ").Str(out).Str(errOut).String())
	}

	if impCode, out, errOut, impErr := runCaptured(ctx, diskEnv, "", localRenderBinary, argConfig, "import", "--yes", "--name", localRenderConfName, confPath); impErr != nil {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze config import failed: ").Err(impErr).Byte('\n').Str(out).Str(errOut).String())
	} else if impCode != 0 {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("ze config import exited ").Int(int64(impCode)).Str(": ").Str(out).Str(errOut).String())
	}

	readyFile := filepath.Join(workdir, "daemon.ready")
	sshAddrFile := filepath.Join(workdir, "ssh.addr")
	daemonEnv := childEnvironment(diskEnv, map[string]string{
		envSSHEphemeral: sshAddrFile,
		envReadyFile:    readyFile,
		envTestBGPPort:  strconv.Itoa(bgpPort),
	})
	daemon, err := startFixtureProcess(ctx, daemonEnv, localRenderBinary, "start")
	if err != nil {
		return localRenderDaemonSetup{}, err
	}
	stopDaemon := true
	defer func() {
		if stopDaemon {
			stopFixtureProcess(daemon, localRenderDaemonStopGrace)
		}
	}()

	attempts := WaitAttempts(75, daemonReadyDelay, daemonReadyFallback)
	if !waitForFile(ctx, readyFile, attempts, daemonReadyDelay) {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("daemon did not write ready file\noutput:\n").Str(daemon.output.String()).String())
	}
	if !waitForFile(ctx, sshAddrFile, attempts, daemonReadyDelay) {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("daemon did not write ssh address file\noutput:\n").Str(daemon.output.String()).String())
	}

	rawAddr, err := os.ReadFile(sshAddrFile) //nolint:gosec // fixture-owned ephemeral SSH address file
	if err != nil {
		return localRenderDaemonSetup{}, err
	}
	sshAddr := strings.TrimSpace(string(rawAddr))
	sshHost, sshPort, err := net.SplitHostPort(sshAddr)
	if err != nil {
		var tb textbuf.Buffer
		return localRenderDaemonSetup{}, errors.New(tb.Str("bad ephemeral SSH address ").Quoted(sshAddr).Str(": ").Err(err).String())
	}

	cacheDir := filepath.Join(workdir, "xdg-cache")
	clientEnv := childEnvironment(diskEnv, map[string]string{
		envSSHHost:        sshHost,
		envSSHPort:        sshPort,
		envSSHUsername:    localRenderUser,
		envSSHPassword:    valueSecret,
		leCacheLinkXDGKey: cacheDir,
		envTerm:           "xterm-256color",
	})
	stopDaemon = false
	cleanupWorkdir = false
	return localRenderDaemonSetup{
		workdir:   workdir,
		daemon:    daemon,
		clientEnv: clientEnv,
		sshAddr:   sshAddr,
		cacheDir:  cacheDir,
	}, nil
}

func verifyLocalRenderZECLI(ctx context.Context, clientEnv []string, sshAddr, cacheDir string) error {
	term, err := startLocalRenderPTY(ctx, "", clientEnv, localRenderBinary, localRenderCLISubcmd, "--remote", sshAddr, "--user", localRenderUser)
	if err != nil {
		return err
	}
	defer term.close()

	if err := term.waitFrom(ctx, 0, func(screen string) bool {
		return strings.Contains(screen, sessionCommandPrompt)
	}, "ze cli did not render initial operational prompt"); err != nil {
		return err
	}

	if err := verifySchemaCachePopulated(cacheDir); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "show version\r", func(screen string) bool {
		return strings.Contains(screen, "version") && strings.Contains(screen, "(built ")
	}, "ze cli did not render show version output"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "configure\r", func(screen string) bool {
		return strings.Contains(screen, "configuration") || strings.Contains(screen, sessionEditPrompt)
	}, "ze cli did not enter configuration mode"); err != nil {
		return err
	}

	beforeSet := len(term.transcript)
	if err := term.write("set system log lev"); err != nil {
		return err
	}
	if err := term.waitFrom(ctx, beforeSet, func(screen string) bool {
		return holdsInOrder(screen, "lev")
	}, "ze cli did not echo partial set command"); err != nil {
		return err
	}

	if err := term.write("\t"); err != nil {
		return err
	}
	if err := term.waitFrom(ctx, beforeSet, func(screen string) bool {
		return holdsInOrder(screen, "level")
	}, "ze cli Tab completion did not complete 'lev' to 'level'"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, " debug\r", func(screen string) bool {
		return holdsInOrder(screen, "+") &&
			holdsInOrder(screen, "level") &&
			holdsInOrder(screen, "debug")
	}, "ze cli did not apply completed set command and render diff gutter"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "commit confirmed 10\r", func(screen string) bool {
		return strings.Contains(screen, localRenderConfirmWithin)
	}, "ze cli did not apply commit confirmed 10"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "commit accept\r", func(screen string) bool {
		return strings.Contains(screen, localRenderCommitAccepted)
	}, "ze cli did not accept confirmed commit"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, localRenderExitLine, func(screen string) bool {
		return strings.Contains(screen, "operational") || strings.Contains(screen, sessionCommandPrompt)
	}, "ze cli did not return to operational mode after exit"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "monitor bgp\r", func(screen string) bool {
		return strings.Contains(screen, localRenderDashboardRouter) && strings.Contains(screen, localRenderDashboardPeer)
	}, "ze cli monitor bgp dashboard did not render router and peer"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, "q", func(screen string) bool {
		return strings.Contains(screen, "operational") || strings.Contains(screen, sessionCommandPrompt)
	}, "ze cli monitor bgp did not stop on 'q'"); err != nil {
		return err
	}

	if err := term.write(localRenderExitLine); err != nil {
		return err
	}
	return term.waitExit(ctx, "ze cli")
}

func verifySchemaCachePopulated(cacheDir string) error {
	schemaDir := filepath.Join(cacheDir, "ze", "schemas")
	entries, err := os.ReadDir(schemaDir)
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("read schema cache dir ").Str(schemaDir).Str(": ").Err(err).String())
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json.gz") {
			return nil
		}
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("no .json.gz schema bundle cached under ").Str(schemaDir).String())
}

func verifyLocalRenderStoredConfigEdit(ctx context.Context, workdir string, clientEnv []string) error {
	term, err := startLocalRenderPTY(ctx, workdir, clientEnv, localRenderBinary, argConfig, argEdit, "--user", localRenderUser, localRenderConfName)
	if err != nil {
		return err
	}
	defer term.close()

	if err := term.waitFrom(ctx, 0, func(screen string) bool {
		return strings.Contains(screen, sessionEditPrompt)
	}, "live stored ze config edit did not render edit prompt"); err != nil {
		return err
	}

	if err := term.sendAndWait(ctx, localRenderExitLine, func(screen string) bool {
		return strings.Contains(screen, "operational") || strings.Contains(screen, sessionCommandPrompt)
	}, "ze config edit did not return to operational mode after exit"); err != nil {
		return err
	}

	if err := term.write(localRenderExitLine); err != nil {
		return err
	}
	return term.waitExit(ctx, "ze config edit")
}

func verifyLocalRenderZESSH(ctx context.Context, clientEnv []string, sshAddr string) error {
	term, err := startLocalRenderPTY(ctx, "", clientEnv, localRenderBinary, localRenderSSHSubcmd, "--remote", sshAddr, "--user", localRenderUser)
	if err != nil {
		return err
	}
	defer term.close()

	if err := term.waitFrom(ctx, 0, func(screen string) bool {
		return strings.Contains(screen, sessionCommandPrompt)
	}, "ze ssh did not render server PTY operational prompt"); err != nil {
		return err
	}

	if err := term.write(localRenderExitLine); err != nil {
		return err
	}
	return term.waitExit(ctx, "ze ssh")
}

func verifyLocalRenderLegacyRouterRefusal(ctx context.Context, cacheDir string) error {
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := gossh.NewSignerFromKey(privKey)
	if err != nil {
		return err
	}

	var logins, shells atomic.Int32
	serverCfg := &gossh.ServerConfig{
		PasswordCallback: func(conn gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			logins.Add(1)
			if conn.User() == localRenderLegacyUser && string(password) == localRenderLegacyPass {
				return &gossh.Permissions{}, nil
			}
			return nil, errors.New("invalid credentials")
		},
	}
	serverCfg.AddHostKey(signer)

	var listenCfg net.ListenConfig
	listener, err := listenCfg.Listen(ctx, "tcp4", addrLoopback+":0")
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go serveLegacyNoSubsystemSSH(listener, serverCfg, &shells, &wg)
	defer func() {
		_ = listener.Close() //nolint:errcheck // stop mock legacy SSH listener
		wg.Wait()
	}()

	legacyDir, err := os.MkdirTemp("", "ze-cli-legacy-")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(legacyDir) //nolint:errcheck // cleanup legacy client dir
	}()

	env := childEnvironment(os.Environ(), map[string]string{
		envConfigDirDotted: legacyDir,
		envSSHPassword:     localRenderLegacyPass,
		leCacheLinkXDGKey:  cacheDir,
	})
	code, stdout, stderr, runErr := runCaptured(ctx, env, "", localRenderBinary, localRenderCLISubcmd, "--remote", listener.Addr().String(), "--user", localRenderLegacyUser)
	if runErr != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("run ze cli against legacy server: ").Err(runErr).String())
	}
	if code == 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("ze cli against legacy router exited 0, want non-zero\nstdout:\n").Str(stdout).Str("\nstderr:\n").Str(stderr).String())
	}
	if got := shells.Load(); got != 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("legacy router received ").Int(int64(got)).Str(" shell PTY request(s), want 0").String())
	}
	if got := logins.Load(); got != 1 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("legacy router received ").Int(int64(got)).Str(" login(s), want 1").String())
	}

	rendered := strings.TrimPrefix(strings.TrimSpace(stderr), "error: ")
	parsed, parseErr := opererr.FromRendered(rendered)
	if parseErr != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("legacy router stderr is not a 3-part opererr (").Err(parseErr).Str("): ").Quoted(stderr).String())
	}
	if !strings.Contains(parsed.Fix(), "ze ssh") {
		var tb textbuf.Buffer
		return errors.New(tb.Str("legacy router opererr fix = ").Quoted(parsed.Fix()).Str(", want it to name ze ssh").String())
	}
	return nil
}

func serveLegacyNoSubsystemSSH(listener net.Listener, cfg *gossh.ServerConfig, shells *atomic.Int32, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		wg.Add(1)
		go handleLegacySSHConn(conn, cfg, shells, wg)
	}
}

func handleLegacySSHConn(conn net.Conn, cfg *gossh.ServerConfig, shells *atomic.Int32, wg *sync.WaitGroup) {
	defer wg.Done()
	defer func() {
		_ = conn.Close() //nolint:errcheck // cleanup accepted SSH TCP connection
	}()

	srvConn, chans, reqs, err := gossh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer func() {
		_ = srvConn.Close() //nolint:errcheck // cleanup SSH server connection
	}()
	go gossh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != localRenderSSHChannelSession {
			_ = newChan.Reject(gossh.UnknownChannelType, "unknown channel type") //nolint:errcheck // best-effort SSH rejection
			continue
		}
		ch, chReqs, acceptErr := newChan.Accept()
		if acceptErr != nil {
			return
		}
		for req := range chReqs {
			if req.Type == "shell" {
				shells.Add(1)
			}
			if req.WantReply {
				_ = req.Reply(false, nil) //nolint:errcheck // reject subsystem and shell requests
			}
		}
		_ = ch.Close() //nolint:errcheck // close rejected session channel
	}
}

type localRenderPTY struct {
	file       *os.File
	cmd        *exec.Cmd
	chunks     chan []byte
	done       chan struct{}
	waitErr    error
	transcript string
}

// startLocalRenderPTY launches a child command attached to a fresh PTY.
// Caller MUST call close when finished.
func startLocalRenderPTY(ctx context.Context, dir string, env []string, name string, args ...string) (*localRenderPTY, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixture-owned binary and args
	cmd.Dir = dir
	cmd.Env = env
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: localRenderPTYRows, Cols: localRenderPTYCols})
	if err != nil {
		return nil, err
	}
	term := &localRenderPTY{
		file:   file,
		cmd:    cmd,
		chunks: make(chan []byte, localRenderPTYChunkChannels),
		done:   make(chan struct{}),
	}
	go term.drain()
	go term.waitChild()
	return term, nil
}

func (t *localRenderPTY) waitChild() {
	t.waitErr = t.cmd.Wait()
	close(t.done)
}

func (t *localRenderPTY) drain() {
	defer close(t.chunks)
	buf := make([]byte, localRenderPTYReadBufSize)
	for {
		n, err := t.file.Read(buf)
		if n > 0 {
			t.chunks <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			return
		}
	}
}

func (t *localRenderPTY) close() {
	select {
	case <-t.done:
	default:
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill() //nolint:errcheck // terminate child on teardown
		}
	}
	_ = t.file.Close() //nolint:errcheck // stop PTY reader
	doneTimer := time.NewTimer(localRenderCloseWaitTimeout)
	defer doneTimer.Stop()
	select {
	case <-t.done:
	case <-doneTimer.C:
	}
	drainTimer := time.NewTimer(localRenderCloseWaitTimeout)
	defer drainTimer.Stop()
	for {
		select {
		case _, open := <-t.chunks:
			if !open {
				return
			}
		case <-drainTimer.C:
			return
		}
	}
}

func (t *localRenderPTY) write(text string) error {
	_, err := t.file.WriteString(text)
	return err
}

func (t *localRenderPTY) waitFrom(ctx context.Context, from int, match func(screen string) bool, what string) error {
	budget := WaitBudget(localRenderPTYWaitPct, localRenderPTYWaitFallback)
	timer := time.NewTimer(budget)
	defer timer.Stop()

	check := func() bool {
		if from > len(t.transcript) {
			return false
		}
		stripped := displayFillANSI.ReplaceAllString(t.transcript[from:], "")
		return match(stripped)
	}

	for !check() {
		select {
		case chunk, open := <-t.chunks:
			if !open {
				var tb textbuf.Buffer
				return errors.New(tb.Str(what).Str("; PTY closed; transcript:\n").Str(displayFillANSI.ReplaceAllString(t.transcript, "")).String())
			}
			t.transcript += string(chunk)
		case <-timer.C:
			var tb textbuf.Buffer
			return errors.New(tb.Str(what).Str("; timed out after ").Str(budget.String()).Str("; transcript:\n").Str(displayFillANSI.ReplaceAllString(t.transcript, "")).String())
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (t *localRenderPTY) sendAndWait(ctx context.Context, input string, match func(screen string) bool, what string) error {
	from := len(t.transcript)
	if err := t.write(input); err != nil {
		return err
	}
	return t.waitFrom(ctx, from, match, what)
}

func (t *localRenderPTY) waitExit(ctx context.Context, label string) error {
	timer := time.NewTimer(WaitBudget(localRenderPTYWaitPct, localRenderExitWaitTimeout))
	defer timer.Stop()
	for {
		select {
		case chunk, open := <-t.chunks:
			if !open {
				select {
				case <-t.done:
					if t.waitErr != nil {
						var tb textbuf.Buffer
						return errors.New(tb.Str(label).Str(" exited with error: ").Err(t.waitErr).Str("; transcript:\n").Str(displayFillANSI.ReplaceAllString(t.transcript, "")).String())
					}
					return nil
				case <-timer.C:
					var tb textbuf.Buffer
					return errors.New(tb.Str(label).Str(" did not finish after PTY closed").String())
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			t.transcript += string(chunk)
		case <-t.done:
			if t.waitErr != nil {
				var tb textbuf.Buffer
				return errors.New(tb.Str(label).Str(" exited with error: ").Err(t.waitErr).Str("; transcript:\n").Str(displayFillANSI.ReplaceAllString(t.transcript, "")).String())
			}
			return nil
		case <-timer.C:
			var tb textbuf.Buffer
			return errors.New(tb.Str(label).Str(" did not exit cleanly; transcript:\n").Str(displayFillANSI.ReplaceAllString(t.transcript, "")).String())
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
