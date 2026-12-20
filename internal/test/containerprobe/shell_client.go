// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: register.go -- registers host-side shell modes into extraModes
// Related: shell_modes.go -- container-side mini-shell driven by these host clients
//
// Host-side probe modes for container-5 shell functional tests: SSH PTY and
// piped sessions, host-PTY `ze cli` sessions, held sessions, and bounded REST,
// MCP (2026-07-28), and web terminal requests. Links no ze package.

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

const (
	defaultShellTimeout   = 30 * time.Second
	defaultHoldTimeout    = 60 * time.Second
	defaultSSHCols        = 80
	defaultSSHRows        = 24
	defaultSSHTerm        = "xterm-256color"
	defaultPromptWait     = 5 * time.Second
	defaultCLISettle      = time.Second
	defaultCLIAfterWait   = 5 * time.Second
	shellMCPProtocolVer   = "2026-07-28"
	shellMCPExecuteTool   = "ze_execute"
	shellRESTExecutePath  = "/api/v1/execute"
	shellMCPPath          = "/mcp"
	shellWebTerminalPath  = "/cli/terminal"
	shellExitPrefix       = "exit-status="
	shellHTTPStatusPrefix = "http-status="
)

type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, "\n")
}

func (f *stringListFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

type syncBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func newSyncBuffer() *syncBuffer {
	return &syncBuffer{notify: make(chan struct{}, 1)}
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n, err := b.buf.Write(p)
	b.mu.Unlock()
	select {
	case b.notify <- struct{}{}:
	default:
	}
	return n, err
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

type asyncWaiter struct {
	done chan struct{}
	err  error
}

func newAsyncWaiter() *asyncWaiter {
	return &asyncWaiter{done: make(chan struct{})}
}

func (w *asyncWaiter) run(fn func() error) {
	w.err = fn()
	close(w.done)
}

func (b *syncBuffer) waitFor(substr string, fromOffset int, deadline time.Time, done <-chan struct{}) bool {
	for {
		content := b.String()
		if fromOffset <= len(content) && strings.Contains(content[fromOffset:], substr) {
			return true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		timer := time.NewTimer(remaining)
		select {
		case <-b.notify:
			timer.Stop()
		case <-done:
			timer.Stop()
			content = b.String()
			return fromOffset <= len(content) && strings.Contains(content[fromOffset:], substr)
		case <-timer.C:
			return false
		}
	}
}

func dialSSH(addr, user, pass string, timeout time.Duration) (*ssh.Client, error) {
	password := pass
	if password == "-" {
		password = ""
	}
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // loopback functional test probe
		Timeout:         timeout,
	}
	return ssh.Dial("tcp", addr, cfg)
}

func exitCodeFromSSHError(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	exitErr, ok := errors.AsType[*ssh.ExitError](err)
	if ok {
		return exitErr.ExitStatus(), nil
	}
	missingErr, ok := errors.AsType[*ssh.ExitMissingError](err)
	if ok {
		return -1, missingErr
	}
	return -1, err
}

func parseWindowSize(spec string) (cols, rows int, err error) {
	colText, rowText, found := strings.Cut(spec, "x")
	if !found {
		return 0, 0, errors.New("window size must be COLSxROWS")
	}
	cols, err = strconv.Atoi(colText)
	if err != nil {
		return 0, 0, errors.New("invalid cols: " + colText)
	}
	rows, err = strconv.Atoi(rowText)
	if err != nil {
		return 0, 0, errors.New("invalid rows: " + rowText)
	}
	if cols < 1 {
		return 0, 0, errors.New("cols and rows must be positive")
	}
	if rows < 1 {
		return 0, 0, errors.New("cols and rows must be positive")
	}
	return cols, rows, nil
}

func expandEscapes(s string) string {
	s = strings.ReplaceAll(s, `\r`, "\r")
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, `\t`, "\t")
	return s
}

func runSSHTTY(args []string) int {
	addr, user, pass := args[0], args[1], args[2]
	fs := flag.NewFlagSet("ssh-tty", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cmdText := fs.String("cmd", "", "remote command to execute")
	resizeSpec := fs.String("resize", "", "resize PTY to COLSxROWS before sending lines")
	var sends stringListFlag
	fs.Var(&sends, "send", "line to send (repeatable; \\n splits lines)")
	sendEOF := fs.Bool("send-eof", false, "close stdin after sending lines")
	expectExit := fs.Int("expect-exit", 0, "expected exit status")
	timeout := fs.Duration("timeout", defaultShellTimeout, "overall session timeout")
	termName := fs.String("term", defaultSSHTerm, "PTY terminal type")
	cols := fs.Int("cols", defaultSSHCols, "initial PTY columns")
	rows := fs.Int("rows", defaultSSHRows, "initial PTY rows")
	if err := fs.Parse(args[3:]); err != nil {
		return 2
	}

	deadline := time.Now().Add(*timeout)
	client, err := dialSSH(addr, user, pass, *timeout)
	if err != nil {
		return failProbe("ssh-tty", "connect: "+err.Error())
	}
	defer client.Close() //nolint:errcheck // test probe client cleanup

	session, err := client.NewSession()
	if err != nil {
		return failProbe("ssh-tty", "session: "+err.Error())
	}
	defer session.Close() //nolint:errcheck // test probe session cleanup

	stdout := newSyncBuffer()
	stderr := newSyncBuffer()
	session.Stdout = stdout
	session.Stderr = stderr
	stdin, err := session.StdinPipe()
	if err != nil {
		return failProbe("ssh-tty", "stdin pipe: "+err.Error())
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          0,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty(*termName, *rows, *cols, modes); err != nil {
		return failProbe("ssh-tty", "request pty: "+err.Error())
	}
	if *cmdText == "" {
		if err := session.Shell(); err != nil {
			return failProbe("ssh-tty", "shell: "+err.Error())
		}
	} else {
		if err := session.Start(*cmdText); err != nil {
			return failProbe("ssh-tty", "start: "+err.Error())
		}
	}

	waiter := newAsyncWaiter()
	go waiter.run(session.Wait)

	if len(sends) > 0 || *resizeSpec != "" {
		waitEnd := deadline
		if capTime := time.Now().Add(defaultPromptWait); capTime.Before(waitEnd) {
			waitEnd = capTime
		}
		stdout.waitFor(probeShellPrompt, 0, waitEnd, waiter.done)
	}

	if *resizeSpec != "" {
		newCols, newRows, err := parseWindowSize(*resizeSpec)
		if err != nil {
			return failProbe("ssh-tty", "resize: "+err.Error())
		}
		if err := session.WindowChange(newRows, newCols); err != nil {
			return failProbe("ssh-tty", "window change: "+err.Error())
		}
		time.Sleep(100 * time.Millisecond)
	}

	if err := sendLinesToWriter(stdin, sends, *sendEOF); err != nil && !errors.Is(err, io.EOF) {
		printStreams(stdout.String(), stderr.String())
		return failProbe("ssh-tty", "send: "+err.Error())
	}

	remaining := max(time.Until(deadline), 0)
	timer := time.NewTimer(remaining)
	defer timer.Stop()

	timedOut := false
	select {
	case <-waiter.done:
	case <-timer.C:
		timedOut = true
		_ = session.Close() //nolint:errcheck // closing session on timeout
		_ = client.Close()  //nolint:errcheck // closing client on timeout
		<-waiter.done
	}
	waitErr := waiter.err

	printStreams(stdout.String(), stderr.String())
	if timedOut {
		return failProbe("ssh-tty", "timeout after "+timeout.String())
	}
	code, err := exitCodeFromSSHError(waitErr)
	if err != nil {
		fmt.Println(shellExitPrefix + strconv.Itoa(code))
		return failProbe("ssh-tty", "wait: "+err.Error())
	}
	fmt.Println(shellExitPrefix + strconv.Itoa(code))
	if code != *expectExit {
		return 1
	}
	return 0
}

func waitSSHSession(session *ssh.Session, done chan<- error) {
	done <- session.Wait()
}

func sendLinesToWriter(stdin io.WriteCloser, sends []string, sendEOF bool) error {
	for _, item := range sends {
		expanded := expandEscapes(item)
		for part := range strings.SplitSeq(expanded, "\n") {
			if part == "" && strings.HasSuffix(expanded, "\n") {
				continue
			}
			if _, err := io.WriteString(stdin, part+"\n"); err != nil {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if sendEOF {
		if err := stdin.Close(); err != nil {
			return err
		}
	}
	return nil
}

func printStreams(stdout, stderr string) {
	if stdout != "" {
		writeBestEffort(os.Stdout, stdout)
		if !strings.HasSuffix(stdout, "\n") {
			writeBestEffort(os.Stdout, "\n")
		}
	}
	if stderr != "" {
		writeBestEffort(os.Stderr, stderr)
		if !strings.HasSuffix(stderr, "\n") {
			writeBestEffort(os.Stderr, "\n")
		}
	}
}

func runSSHPipe(args []string) int {
	addr, user, pass := args[0], args[1], args[2]
	fs := flag.NewFlagSet("ssh-pipe", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cmdText := fs.String("cmd", "", "remote command to execute")
	stdinData := fs.String("stdin", "", "data to write to stdin before CloseWrite (\\n unescaped)")
	timeout := fs.Duration("timeout", defaultShellTimeout, "overall session timeout")
	expectExit := fs.Int("expect-exit", 0, "expected exit status")
	if err := fs.Parse(args[3:]); err != nil {
		return 2
	}
	if *cmdText == "" {
		return failProbe("ssh-pipe", "-cmd is required")
	}

	deadline := time.Now().Add(*timeout)
	client, err := dialSSH(addr, user, pass, *timeout)
	if err != nil {
		return failProbe("ssh-pipe", "connect: "+err.Error())
	}
	defer client.Close() //nolint:errcheck // test probe client cleanup

	session, err := client.NewSession()
	if err != nil {
		return failProbe("ssh-pipe", "session: "+err.Error())
	}
	defer session.Close() //nolint:errcheck // test probe session cleanup

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	stdin, err := session.StdinPipe()
	if err != nil {
		return failProbe("ssh-pipe", "stdin pipe: "+err.Error())
	}
	if err := session.Start(*cmdText); err != nil {
		return failProbe("ssh-pipe", "start: "+err.Error())
	}
	if *stdinData != "" {
		if _, err := io.WriteString(stdin, expandEscapes(*stdinData)); err != nil {
			return failProbe("ssh-pipe", "write stdin: "+err.Error())
		}
	}
	if err := stdin.Close(); err != nil {
		return failProbe("ssh-pipe", "close stdin: "+err.Error())
	}

	waitDone := make(chan error, 1)
	go waitSSHSession(session, waitDone)

	remaining := max(time.Until(deadline), 0)
	timer := time.NewTimer(remaining)
	defer timer.Stop()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-waitDone:
	case <-timer.C:
		timedOut = true
		_ = session.Close() //nolint:errcheck // closing session on timeout
		_ = client.Close()  //nolint:errcheck // closing client on timeout
		waitErr = <-waitDone
	}

	fmt.Println("stdout=" + stdout.String())
	fmt.Println("stderr=" + stderr.String())
	if timedOut {
		return failProbe("ssh-pipe", "timeout after "+timeout.String())
	}
	code, err := exitCodeFromSSHError(waitErr)
	if err != nil {
		fmt.Println(shellExitPrefix + strconv.Itoa(code))
		return failProbe("ssh-pipe", "wait: "+err.Error())
	}
	fmt.Println(shellExitPrefix + strconv.Itoa(code))
	if code != *expectExit {
		return 1
	}
	return 0
}

func runCLITTY(args []string) int {
	port, user, pass := args[0], args[1], args[2]
	fs := flag.NewFlagSet("cli-tty", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sendCmd := fs.String("send", "", "command to type at the ze cli prompt")
	inner := fs.String("inner", "", "lines to send once inside the container shell (\\n separated)")
	after := fs.String("after", "", "command to send after returning to the ze cli prompt")
	afterExpect := fs.String("after-expect", "", "output substring to wait for after sending -after")
	prompt := fs.String("prompt", strings.TrimSpace(probeShellPrompt), "container shell prompt substring")
	timeout := fs.Duration("timeout", defaultShellTimeout, "overall session timeout")
	host := fs.String("host", "127.0.0.1", "daemon SSH host")
	if err := fs.Parse(args[3:]); err != nil {
		return 2
	}
	if *sendCmd == "" {
		return failProbe("cli-tty", "-send is required")
	}

	deadline := time.Now().Add(*timeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	remote := net.JoinHostPort(*host, port)
	cliArgs := []string{"cli", "--remote", remote, "--user", user}
	cmd := exec.CommandContext(ctx, "ze", cliArgs...) // #nosec G204 G702 -- invokes ze cli from PATH for functional testing
	password := pass
	if password == "-" {
		password = ""
	}
	cmd.Env = append(os.Environ(), "ze.ssh.password="+password)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: defaultSSHRows, Cols: defaultSSHCols})
	if err != nil {
		return failProbe("cli-tty", "start pty: "+err.Error())
	}
	defer ptmx.Close() //nolint:errcheck // test probe PTY cleanup

	out := newSyncBuffer()
	readDone := make(chan error, 1)
	go copyPTYOutput(ptmx, out, readDone)

	waiter := newAsyncWaiter()
	go waiter.run(cmd.Wait)

	if !out.waitFor("ze>", 0, deadline, waiter.done) {
		writeBestEffort(os.Stdout, out.String())
		return failProbe("cli-tty", "timed out waiting for ze> prompt")
	}
	time.Sleep(150 * time.Millisecond)
	sendOffset := out.Len()
	if _, err := ptmx.WriteString(*sendCmd + "\r"); err != nil {
		return failProbe("cli-tty", "send command: "+err.Error())
	}

	promptSeen := out.waitFor(*prompt, sendOffset, deadline, waiter.done)
	if !promptSeen {
		writeBestEffort(os.Stdout, out.String())
		return failProbe("cli-tty", "timed out waiting for prompt "+strconv.Quote(*prompt))
	}

	afterInnerOffset := out.Len()
	if *inner != "" {
		for line := range strings.SplitSeq(expandEscapes(*inner), "\n") {
			if line == "" {
				continue
			}
			if _, err := ptmx.WriteString(line + "\r"); err != nil {
				writeBestEffort(os.Stdout, out.String())
				return failProbe("cli-tty", "send inner: "+err.Error())
			}
			time.Sleep(250 * time.Millisecond)
		}
	}

	if *after != "" {
		waitReturnEnd := deadline
		if capTime := time.Now().Add(defaultCLIAfterWait); capTime.Before(waitReturnEnd) {
			waitReturnEnd = capTime
		}
		out.waitFor("session exited with status 0", afterInnerOffset, waitReturnEnd, waiter.done)
		time.Sleep(200 * time.Millisecond)
		afterSendOffset := out.Len()
		if _, err := ptmx.WriteString(*after + "\r"); err != nil {
			writeBestEffort(os.Stdout, out.String())
			return failProbe("cli-tty", "send after: "+err.Error())
		}
		if *afterExpect == "" {
			time.Sleep(defaultCLISettle)
		} else {
			afterDeadline := deadline
			if capTime := time.Now().Add(defaultCLIAfterWait); capTime.Before(afterDeadline) {
				afterDeadline = capTime
			}
			if !out.waitFor(*afterExpect, afterSendOffset, afterDeadline, waiter.done) {
				cancel()
				writeBestEffort(os.Stdout, out.String())
				if !strings.HasSuffix(out.String(), "\n") {
					writeBestEffort(os.Stdout, "\n")
				}
				return failProbe("cli-tty", "timed out waiting for after output "+strconv.Quote(*afterExpect))
			}
		}
	}

	cancel()
	select {
	case <-waiter.done:
	case <-time.After(time.Second):
	}
	writeBestEffort(os.Stdout, out.String())
	if !strings.HasSuffix(out.String(), "\n") {
		writeBestEffort(os.Stdout, "\n")
	}
	return 0
}

func copyPTYOutput(ptmx *os.File, dst io.Writer, done chan<- error) {
	_, err := io.Copy(dst, ptmx)
	done <- err
}

func runSSHHold(args []string) int {
	addr, user, pass := args[0], args[1], args[2]
	fs := flag.NewFlagSet("ssh-hold", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cmdText := fs.String("cmd", "", "remote command to execute")
	readyFile := fs.String("ready-file", "", "path to write ready marker once output arrives")
	timeout := fs.Duration("timeout", defaultHoldTimeout, "overall hold timeout")
	waitText := fs.String("wait-text", strings.TrimSpace(probeShellPrompt), "text signaling the session is ready")
	if err := fs.Parse(args[3:]); err != nil {
		return 2
	}
	if *cmdText == "" {
		return failProbe("ssh-hold", "-cmd is required")
	}
	if *readyFile == "" {
		return failProbe("ssh-hold", "-ready-file is required")
	}

	deadline := time.Now().Add(*timeout)
	client, err := dialSSH(addr, user, pass, *timeout)
	if err != nil {
		return failProbe("ssh-hold", "connect: "+err.Error())
	}
	defer client.Close() //nolint:errcheck // test probe client cleanup

	session, err := client.NewSession()
	if err != nil {
		return failProbe("ssh-hold", "session: "+err.Error())
	}
	defer session.Close() //nolint:errcheck // test probe session cleanup

	stdout := newSyncBuffer()
	stderr := newSyncBuffer()
	session.Stdout = stdout
	session.Stderr = stderr
	modes := ssh.TerminalModes{
		ssh.ECHO:          0,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty(defaultSSHTerm, defaultSSHRows, defaultSSHCols, modes); err != nil {
		return failProbe("ssh-hold", "request pty: "+err.Error())
	}
	if err := session.Start(*cmdText); err != nil {
		return failProbe("ssh-hold", "start: "+err.Error())
	}

	waiter := newAsyncWaiter()
	go waiter.run(session.Wait)

	if !stdout.waitFor(*waitText, 0, deadline, waiter.done) {
		printStreams(stdout.String(), stderr.String())
		return failProbe("ssh-hold", "timed out waiting for "+strconv.Quote(*waitText))
	}
	if err := writeFileAtomic(*readyFile, []byte("ready\n"), 0o600); err != nil {
		return failProbe("ssh-hold", "write ready file: "+err.Error())
	}

	remaining := max(time.Until(deadline), 0)
	timer := time.NewTimer(remaining)
	defer timer.Stop()

	timedOut := false
	select {
	case <-waiter.done:
	case <-timer.C:
		timedOut = true
		_ = session.Close() //nolint:errcheck // closing session on timeout
		_ = client.Close()  //nolint:errcheck // closing client on timeout
		<-waiter.done
	}
	waitErr := waiter.err

	printStreams(stdout.String(), stderr.String())
	if timedOut {
		return failProbe("ssh-hold", "timeout after "+timeout.String())
	}
	code, err := exitCodeFromSSHError(waitErr)
	if err != nil {
		fmt.Println(shellExitPrefix + strconv.Itoa(code))
		return failProbe("ssh-hold", "wait: "+err.Error())
	}
	fmt.Println(shellExitPrefix + strconv.Itoa(code))
	return 0
}

func appendEndpointPath(rawURL, defaultPath string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = defaultPath
	}
	return parsed.String(), nil
}

func runRESTBounded(args []string) int {
	rawURL, user, pass, command := args[0], args[1], args[2], args[3]
	fs := flag.NewFlagSet("rest-bounded", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	timeout := fs.Duration("timeout", defaultShellTimeout, "HTTP timeout")
	if err := fs.Parse(args[4:]); err != nil {
		return 2
	}

	endpoint, err := appendEndpointPath(rawURL, shellRESTExecutePath)
	if err != nil {
		return failProbe("rest-bounded", "url: "+err.Error())
	}
	payload, err := json.Marshal(struct {
		Command string `json:"command"`
	}{Command: command})
	if err != nil {
		return failProbe("rest-bounded", "marshal: "+err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return failProbe("rest-bounded", "request: "+err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	if auth := restBearerValue(user, pass); auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	return doAndPrintHTTP("rest-bounded", req, *timeout)
}

func restBearerValue(user, pass string) string {
	cleanUser := user
	if cleanUser == "-" {
		cleanUser = ""
	}
	cleanPass := pass
	if cleanPass == "-" {
		cleanPass = ""
	}
	if cleanUser == "" && cleanPass == "" {
		return ""
	}
	if cleanUser == "" {
		return cleanPass
	}
	return cleanUser + ":" + cleanPass
}

func runMCPBounded(args []string) int {
	rawURL, token, command := args[0], args[1], args[2]
	fs := flag.NewFlagSet("mcp-bounded", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	timeout := fs.Duration("timeout", defaultShellTimeout, "HTTP timeout")
	if err := fs.Parse(args[3:]); err != nil {
		return 2
	}

	endpoint, err := appendEndpointPath(rawURL, shellMCPPath)
	if err != nil {
		return failProbe("mcp-bounded", "url: "+err.Error())
	}
	body := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": shellMCPExecuteTool,
			"arguments": map[string]any{
				"command": command,
			},
			"_meta": map[string]any{
				"io.modelcontextprotocol/protocolVersion":    shellMCPProtocolVer,
				"io.modelcontextprotocol/clientCapabilities": map[string]any{},
			},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return failProbe("mcp-bounded", "marshal: "+err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return failProbe("mcp-bounded", "request: "+err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", shellMCPProtocolVer)
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", shellMCPExecuteTool)
	if token != "" && token != "-" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return doAndPrintHTTP("mcp-bounded", req, *timeout)
}

func runWebBounded(args []string) int {
	rawURL, user, pass, command := args[0], args[1], args[2], args[3]
	fs := flag.NewFlagSet("web-bounded", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	timeout := fs.Duration("timeout", defaultShellTimeout, "HTTP timeout")
	if err := fs.Parse(args[4:]); err != nil {
		return 2
	}

	endpoint, err := appendEndpointPath(rawURL, shellWebTerminalPath)
	if err != nil {
		return failProbe("web-bounded", "url: "+err.Error())
	}
	form := url.Values{
		"command": {command},
		"mode":    {"operational"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return failProbe("web-bounded", "request: "+err.Error())
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if user != "" && user != "-" {
		password := pass
		if password == "-" {
			password = ""
		}
		req.SetBasicAuth(user, password)
	}
	return doAndPrintHTTP("web-bounded", req, *timeout)
}

func doAndPrintHTTP(mode string, req *http.Request, timeout time.Duration) int {
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if req.URL.Scheme == "https" && isLoopbackHost(req.URL.Hostname()) {
		client.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // loopback functional test server uses a self-signed certificate
		}
	}
	resp, err := client.Do(req) //nolint:gosec // loopback functional test probe URL
	if err != nil {
		return failProbe(mode, "http: "+err.Error())
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response body cleanup
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return failProbe(mode, "read body: "+err.Error())
	}
	fmt.Println(shellHTTPStatusPrefix + strconv.Itoa(resp.StatusCode))
	writeBestEffort(os.Stdout, string(data))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		writeBestEffort(os.Stdout, "\n")
	}
	return 0
}

func failProbe(mode, msg string) int {
	writeBestEffort(os.Stderr, "probe "+mode+": "+msg+"\n")
	return 1
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// writeFileAtomic publishes content to path via a private staging file in the
// same directory and atomic rename so readers never observe partial content.
func writeFileAtomic(path string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		return errors.Join(err, tmp.Close(), os.Remove(tmpPath))
	}
	if err := tmp.Chmod(mode); err != nil {
		return errors.Join(err, tmp.Close(), os.Remove(tmpPath))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(err, os.Remove(tmpPath))
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return errors.Join(err, os.Remove(tmpPath))
	}
	return nil
}

// runWaitFile waits until path exists within the given integer second budget.
func runWaitFile(args []string) int {
	path := args[0]
	secs, err := strconv.Atoi(args[1])
	if err != nil {
		fail("wait-file: invalid seconds " + strconv.Quote(args[1]) + ": " + err.Error())
	}
	if secs < 1 {
		fail("wait-file: seconds must be at least 1, got " + args[1])
	}
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			fmt.Println("ready: " + path)
			return 0
		}
		if time.Now().After(deadline) {
			fail("wait-file: timed out waiting for " + path + " after " + args[1] + "s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
