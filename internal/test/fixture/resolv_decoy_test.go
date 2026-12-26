// Related: resolv_decoy.go -- the UDP decoy server and silence assertions tested here

package fixture

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

// VALIDATES: R-4 -- StartResolvDecoy starts the UDP decoy, runs its live
// self-check, resets the query log to empty, AssertDecoySilent accepts zero
// queries, refuses with query details after a query arrives, and Reset clears
// the log again.
// PREVENTS: a dead or silent decoy recorder falsely passing "nothing received"
// tests.
func TestResolvDecoySelfCheckAndSilence(t *testing.T) {
	decoy, err := StartResolvDecoy(ResolvDecoyOptions{
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatalf("StartResolvDecoy: %v", err)
	}
	defer func() {
		if closeErr := decoy.Close(); closeErr != nil {
			t.Errorf("decoy.Close: %v", closeErr)
		}
	}()

	if err := decoy.AssertDecoySilent(); err != nil {
		t.Fatalf("decoy should be silent immediately after self-check reset: %v", err)
	}

	req := new(mdns.Msg)
	req.SetQuestion("leak.example.test.", mdns.TypeA)
	client := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	resp, _, err := client.Exchange(req, decoy.Addr().String())
	if err != nil {
		t.Fatalf("query decoy: %v", err)
	}
	if !replyContainsAddr(resp, DefaultResolvDecoyIP) {
		t.Fatalf("decoy reply did not contain %s: %v", DefaultResolvDecoyIP, resp.Answer)
	}

	silenceErr := decoy.AssertDecoySilent()
	if !errors.Is(silenceErr, ErrResolvDecoyReceivedQueries) {
		t.Fatalf("AssertDecoySilent = %v, want ErrResolvDecoyReceivedQueries", silenceErr)
	}
	if !strings.Contains(silenceErr.Error(), "leak.example.test.") {
		t.Errorf("AssertDecoySilent error = %q, want queried host name", silenceErr.Error())
	}

	decoy.Reset()
	if err := decoy.AssertDecoySilent(); err != nil {
		t.Errorf("AssertDecoySilent after Reset = %v, want nil", err)
	}
}

// VALIDATES: buildDecoyResolvConf formats nameserver and optional marker lines
// cleanly for /etc/resolv.conf bind-mounts.
// PREVENTS: malformed resolv.conf lines that Go's resolver would skip.
func TestBuildDecoyResolvConf(t *testing.T) {
	got := buildDecoyResolvConf(netip.MustParseAddr("127.0.0.53"), "# marker-token")
	want := "# ze test decoy resolv.conf\n# marker-token\nnameserver 127.0.0.53\n"
	if got != want {
		t.Errorf("buildDecoyResolvConf = %q, want %q", got, want)
	}
}

// VALIDATES: RunWithResolvDecoy executes a command with a live decoy and
// succeeds when the command sends no query to the decoy.
// PREVENTS: RunWithResolvDecoy failing on a clean subprocess.
func TestRunWithResolvDecoyCleanCommand(t *testing.T) {
	const shell = "/bin/sh"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := RunWithResolvDecoy(ctx, ResolvDecoyOptions{
		ListenAddr: "127.0.0.1:0",
	}, shell, "-c", "printf hello")
	if err != nil {
		t.Fatalf("RunWithResolvDecoy: %v (stderr=%q)", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", res.ExitCode)
	}
	if res.Stdout != "hello" {
		t.Errorf("Stdout = %q, want %q", res.Stdout, "hello")
	}
	if len(res.Queries) != 0 {
		t.Errorf("Queries = %v, want empty", res.Queries)
	}
}

// VALIDATES: dns/resolv-decoy is registered in the fixture registry, forwards
// child stdout/stderr, checks expected exit codes (--expect-exit), and refuses
// missing command arguments.
// PREVENTS: .ci functional tests failing to find or drive dns/resolv-decoy.
func TestResolvDecoyFixtureDriver(t *testing.T) {
	const shell = "/bin/sh"
	if !slices.Contains(Names(), resolvDecoyFixtureName) {
		t.Fatalf("fixture registry omits %q", resolvDecoyFixtureName)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	if err := runResolvDecoyDriver(ctx, []string{"--", shell, "-c", "printf out; printf err >&2"}, &stdout, &stderr); err != nil {
		t.Fatalf("runResolvDecoyDriver(exit 0): %v", err)
	}
	if stdout.String() != "out" {
		t.Errorf("stdout = %q, want %q", stdout.String(), "out")
	}
	if stderr.String() != "err" {
		t.Errorf("stderr = %q, want %q", stderr.String(), "err")
	}

	stdout.Reset()
	stderr.Reset()
	if err := runResolvDecoyDriver(ctx, []string{"--expect-exit", "7", "--", shell, "-c", "exit 7"}, &stdout, &stderr); err != nil {
		t.Fatalf("runResolvDecoyDriver(--expect-exit 7): %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	err := runResolvDecoyDriver(ctx, []string{"--", shell, "-c", "exit 2"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "exited with 2, want 0") {
		t.Errorf("unexpected exit code error = %v, want 'exited with 2, want 0'", err)
	}

	stdout.Reset()
	stderr.Reset()
	if usageErr := runResolvDecoyDriver(ctx, nil, &stdout, &stderr); usageErr == nil || !strings.Contains(usageErr.Error(), "usage:") {
		t.Errorf("missing command error = %v, want usage error", usageErr)
	}
}
