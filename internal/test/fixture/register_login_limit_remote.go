// Design: docs/guide/authentication.md -- refused-login rate limiting
// Related: login_service_helpers.go -- the web client, credentials and readiness probe

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/authlimit"
)

func init() {
	Register("plugin/login-limit-remote-client", loginLimitRemoteFixture)
}

// loginLimitRemoteFixture spends the refused-login budget of a client that is
// not loopback, on SSH and then on the web login, and offers the right password
// next. The client dials an address of its own namespace, so the daemon sees
// that address as the source.
func loginLimitRemoteFixture(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/login-limit-remote-client <address> <ssh-port> <web-port>")
	}
	address := args[0]
	ip := net.ParseIP(address)
	if ip == nil {
		return fmt.Errorf("invalid address %q", address)
	}
	if ip.IsLoopback() {
		return fmt.Errorf("address %s is loopback, which Ze never limits", address)
	}
	sshPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	webPort, err := lsRequirePort(args[2])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, sshPort, "SSH"); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, webPort, "web"); err != nil {
		return err
	}
	if err := loginLimitSSH(net.JoinHostPort(address, sshPort), sshPort); err != nil {
		return err
	}
	return loginLimitWeb(ctx, net.JoinHostPort(address, webPort))
}

func loginLimitSSH(remote, port string) error {
	const refused = "unable to authenticate"
	if err := loginLimitDialSSH(remote, lsTestPassword); err != nil {
		return fmt.Errorf("SSH login from %s before any refusal: %w", remote, err)
	}
	for i := range authlimit.DefaultMaxFailures {
		err := loginLimitDialSSH(remote, lsWrongPassword)
		if err == nil {
			return fmt.Errorf("SSH accepted wrong password %d", i+1)
		}
		if !strings.Contains(err.Error(), refused) {
			return fmt.Errorf("SSH login %d ended without a refusal: %w", i+1, err)
		}
	}
	err := loginLimitDialSSH(remote, lsTestPassword)
	if err == nil {
		return errors.New("SSH accepted the right password after 10 refused logins, want it refused")
	}
	if !strings.Contains(err.Error(), refused) {
		return fmt.Errorf("SSH login past the limit ended without a refusal: %w", err)
	}

	// The refusal above proves nothing unless the password still works from an
	// address with no refused login. The same login reads the event back.
	events, err := lsExecSSHPassword(port, lsUserAdmin, lsTestPassword, "show errors")
	if err != nil {
		return fmt.Errorf("SSH login over loopback while the remote client is limited: %w", err)
	}
	if !strings.Contains(events, authlimit.CodeLoginLimited) {
		return fmt.Errorf("show errors holds no %s after a limited login: %s", authlimit.CodeLoginLimited, events)
	}
	fmt.Fprintln(os.Stderr, "OK: SSH refused the right password from the remote client after 10 refused logins")
	return nil
}

func loginLimitDialSSH(target, password string) error {
	client, err := ssh.Dial("tcp", target, &ssh.ClientConfig{
		User:            lsUserAdmin,
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // daemon of this test's own namespace
		Timeout:         10 * time.Second,
	})
	if err != nil {
		return err
	}
	return client.Close()
}

func loginLimitWeb(ctx context.Context, target string) error {
	client, closeIdle := lsNewHTTPSClient()
	defer closeIdle()
	for i := range authlimit.DefaultMaxFailures {
		status, _, err := loginLimitWebForm(ctx, client, target, lsWrongPassword)
		if err != nil {
			return fmt.Errorf("web login %d: %w", i+1, err)
		}
		if status != http.StatusSeeOther {
			return fmt.Errorf("web login %d with a wrong password answered HTTP %d, want 303 to the login page", i+1, status)
		}
	}
	status, header, err := loginLimitWebForm(ctx, client, target, lsTestPassword)
	if err != nil {
		return fmt.Errorf("web login past the limit: %w", err)
	}
	if status != http.StatusTooManyRequests {
		return fmt.Errorf("web login with the right password after 10 refused logins answered HTTP %d, want 429", status)
	}
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil {
		return fmt.Errorf("web login past the limit has Retry-After %q, want seconds: %w", header.Get("Retry-After"), err)
	}
	if seconds < 1 {
		return fmt.Errorf("web login past the limit asks for %d seconds, want at least one", seconds)
	}
	if seconds > int(authlimit.DefaultWindow/time.Second) {
		return fmt.Errorf("web login past the limit asks for %d seconds, want no more than a minute", seconds)
	}
	if cookies := header.Values("Set-Cookie"); len(cookies) != 0 {
		return errors.New("web login past the limit set a cookie")
	}
	fmt.Fprintln(os.Stderr, "OK: web login answered 429 with Retry-After to the right password after 10 refused logins")
	return nil
}

func loginLimitWebForm(ctx context.Context, client *http.Client, target, password string) (int, http.Header, error) {
	form := url.Values{"username": {lsUserAdmin}, "password": {password}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+target+lsWebLoginPath, strings.NewReader(form))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(lsHeaderCT, "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // body fully read below
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, resp.Header, nil
}
