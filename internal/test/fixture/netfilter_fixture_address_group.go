// Design: docs/architecture/address-group-owner.md -- the sourced policy address-group functional-test fixtures.
// Related: internal/test/mock/dns/server.go -- the DNS stub they serve.
// Related: internal/plugins/addressgroup/command.go -- the commands they dispatch.
// Related: register_address_group.go -- where the fixture names are registered.

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	dnsmock "github.com/ze-software/ze/internal/test/mock/dns"
)

const (
	// addressGroupStubAddress is where the DNS-sourced address-group fixtures
	// serve DNS. The port is 53 because `system name-server` is declared
	// `type zt:ip-address`
	// (internal/component/config/system/yang/ze-system-conf.yang) and carries
	// no port, so a daemon pointed at a stub reaches it there or nowhere. The
	// `.ci` files declare option=needs-linux:caps=net-bind for it.
	//
	// These fixtures may bind it in every suite they run in, the per-test
	// namespace `firewall` suite included. runOrchestrated
	// (internal/test/runner/runner_exec.go) drops only the `ze` binary to an
	// unprivileged uid, so a fixture the runner launches itself with
	// cmd=foreground:exec=le test keeps the credentials the bind needs. That is
	// the difference from dnsStubAddress (plugin_fixture_dns_stub.go), whose
	// fixture is FORKED BY ze as an external plugin and so inherits the dropped
	// uid without cap_net_bind_service.
	addressGroupStubAddress = "127.0.0.1:53"

	// addressGroupName is the sourced policy address group the DNS-based
	// fixtures declare, and addressGroupDNSName the single name it holds.
	// web.example.test is in the stub's default zone (defaultZone,
	// internal/test/mock/dns/zone.go) with an A and an AAAA record at TTL 0,
	// so no fixture has to seed it.
	addressGroupName    = "web"
	addressGroupDNSName = "web.example.test"

	// The two addresses the stub answers with. The first is what its default
	// zone already holds; the second is what the update scenario moves the name
	// to. Both are in the RFC 5737 documentation range.
	addressGroupAddressFirst  = "203.0.113.10"
	addressGroupAddressSecond = "203.0.113.11"

	// One table per scenario. The DNS tests serialize against each other on
	// option=exclusive:group=dns-stub-port-53, and a distinct name per scenario
	// means a table a killed daemon left behind cannot be read as this test's
	// own.
	addressGroupTableUpdate = "fw_agu"
	addressGroupTableClear  = "fw_agc"
	addressGroupTableShow   = "fw_ag"

	// addressGroupTablePrefix is the ownership prefix RegisterTables puts on
	// every table name (internal/component/firewall/registry.go). A `.ci`
	// declaring `table fw_ag` is `ze_fw_ag` in the kernel, while
	// `show firewall ruleset` takes the bare name back
	// (firewall.StripZeTablePrefix).
	addressGroupTablePrefix = "ze_"

	// addressGroupUser is the account each `.ci` file declares and `ze init`
	// provisions client credentials for, with addressGroupPassword as its
	// plaintext form. The bcrypt hash in each file is of this password.
	addressGroupUser     = "operator"
	addressGroupPassword = "testpass"

	// addressGroupJSONPipe is the explicit JSON rendering pipe appended to
	// every `ze cli` command whose output a `.ci` file asserts on.
	addressGroupJSONPipe = " | json"
)

// addressGroupCLIAttempts bounds the retry of one `ze cli` invocation. A port
// that accepts is not yet a daemon that serves, so a refusal early in startup
// is retried rather than reported.
const addressGroupCLIAttempts = 10

// addressGroupCLITimeout bounds one of those attempts.
const addressGroupCLITimeout = 3 * time.Second

// addressGroupPollAttempts bounds a kernel read-back. At netfilterPollDelay it
// is five seconds.
const addressGroupPollAttempts = 100

// addressGroupSession is one fixture's connection to the daemon under test: the
// daemon's pid, so the fixture can stop it, and the environment `ze cli` needs
// to reach it over SSH.
//
// The scenarios drive the daemon over the real operator path rather than over
// a plugin channel. A `bus { endpoint ... { external { ... } } }` block would
// give a fixture a channel to dispatch on and would change what the daemon
// under test is running.
//
// NOT safe for concurrent use. One scenario drives one daemon from one
// goroutine, and the assertions read an order the `.ci` file states.
type addressGroupSession struct {
	pid int
	env []string
}

// openAddressGroupSession waits for the daemon, provisions client credentials
// for it, and returns a session that can run `ze cli` against it. args carries
// the one argument every `.ci` file passes: the SSH port the runner leased as
// $PORT2.
func openAddressGroupSession(ctx context.Context, args []string) (*addressGroupSession, error) {
	if len(args) != 1 {
		return nil, errors.New("usage: <fixture> <ssh-port>")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return nil, fmt.Errorf("ssh port %q is not a number: %w", args[0], err)
	}
	if port <= 0 {
		return nil, fmt.Errorf("ssh port %d is outside the range 1-65535", port)
	}
	if port > 65535 {
		return nil, fmt.Errorf("ssh port %d is outside the range 1-65535", port)
	}

	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return nil, err
	}

	address := net.JoinHostPort(addrLoopback, args[0])
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		dialer := net.Dialer{Timeout: 200 * time.Millisecond}
		conn, dialErr := dialer.DialContext(ctx, "tcp", address)
		// refuse-by-default: guards Poll -- a refused dial means SSH is not listening yet.
		if dialErr != nil {
			return false
		}
		_ = conn.Close() //nolint:errcheck // the probe asks only whether the port accepts
		return true
	}) {
		return nil, fmt.Errorf("the SSH CLI server never listened on %s", address)
	}

	// The client's own config directory, inside the per-test work directory, so
	// nothing has to clean it up and `ze init` never writes into the daemon's.
	clientDir, err := filepath.Abs("cli-client")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(clientDir, 0o750); err != nil {
		return nil, err
	}

	// envWith REPLACES rather than appends, which is load-bearing here: a
	// scenario setting ze.config.dir for the daemon through option=env is
	// inherited by this process, and Go's os.Getenv answers with the FIRST
	// match in the environment. An appended override would be the second.
	env := envWith(os.Environ(), "ze.config.dir", clientDir)
	env = envWith(env, "ze.ssh.insecure", "true")

	// `ze init` answers its prompts from this script, so it runs BEFORE
	// ze.ssh.password is set: that variable suppresses the password prompt, and
	// the rest of the script would then answer the wrong questions.
	initCmd := exec.CommandContext(ctx, "ze", "init")
	initCmd.Env = env
	initCmd.Stdin = strings.NewReader(addressGroupUser + "\n" + addressGroupPassword + "\n" + addrLoopback + "\n" + args[0] + "\n")
	if out, runErr := initCmd.CombinedOutput(); runErr != nil {
		return nil, fmt.Errorf("ze init failed: %s: %w", out, runErr)
	}

	env = envWith(env, "ze.ssh.password", addressGroupPassword)
	return &addressGroupSession{pid: pid, env: env}, nil
}

// cli runs one command over the real SSH `ze cli` path and returns what the
// client printed.
//
// Every caller appends `| json`, because the assertions in the `.ci` files read
// quoted JSON keys while the daemon's default render format is whatever its
// configuration says. The pipe operator is the call site's to state
// (ai/rules/cli.md).
func (s *addressGroupSession) cli(ctx context.Context, command string) (string, error) {
	var last string
	for attempt := range addressGroupCLIAttempts {
		attemptCtx, cancel := context.WithTimeout(ctx, addressGroupCLITimeout)
		cmd := exec.CommandContext(attemptCtx, "ze", "cli", "--user", addressGroupUser, "-c", command) //nolint:gosec // the fixture chooses the program and its arguments
		cmd.Env = s.env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		cancel()
		if runErr == nil {
			return stdout.String(), nil
		}

		var tb textbuf.Buffer
		tb.Str("attempt ").Int(int64(attempt)).Str(": stdout=").Str(stdout.String()).
			Str(" stderr=").Str(stderr.String()).Str(": ").Err(runErr)
		last = tb.String()

		if !sleepContext(ctx, 100*time.Millisecond) {
			return "", ctx.Err()
		}
	}
	return "", fmt.Errorf("ze cli %q never succeeded: %s", command, last)
}

// startAddressGroupStub serves the stub's default zone on port 53, where the
// `system name-server` leaf in each `.ci` file points the daemon. The caller
// MUST call closeAddressGroupStub, which releases the port the next scenario in
// this exclusive group needs.
func startAddressGroupStub() (*dnsmock.Server, error) {
	server, err := dnsmock.Start(addressGroupStubAddress)
	if err != nil {
		return nil, err
	}

	var tb textbuf.Buffer
	_ = tb.Str("OK: dns stub listening on ").Str(server.Addr().String()).Byte('\n').StdErr()

	return server, nil
}

// closeAddressGroupStub stops the stub and releases port 53. It MUST be called
// after startAddressGroupStub. A close failure is reported rather than returned:
// the scenario's own result is what the test is about, and the port is released
// by the process exiting either way.
func closeAddressGroupStub(server *dnsmock.Server) {
	err := server.Close()
	if err == nil {
		return
	}

	var tb textbuf.Buffer
	_ = tb.Str("dns stub close: ").Err(err).Byte('\n').StdErr()
}

// addressGroupSetRead reads a policy address group's IPv4 set out of the
// kernel using policygroup.SetNames. The error is the answer when the set, or
// the table holding it, is not there.
func addressGroupSetRead(ctx context.Context, table, group string) (string, error) {
	v4Set, _ := policygroup.SetNames(group)
	return netfilterCommandOutput(ctx, "nft", "list", "set", "inet", addressGroupTablePrefix+table, v4Set)
}

// addressGroupSetHolds reports whether a policy address group's IPv4 set holds
// one address, read from the kernel rather than from the daemon's own memory.
func addressGroupSetHolds(ctx context.Context, table, group, address string) bool {
	out, err := addressGroupSetRead(ctx, table, group)
	// refuse-by-default: guards Poll -- an unreadable set cannot prove the address reached nftables.
	if err != nil {
		return false
	}
	return strings.Contains(out, address)
}

// addressGroupDNSUpdate proves the operator path for a DNS-sourced policy
// address group: `update policy address-group` resolves the group's names now,
// programs what they answer into the kernel's pg4_<name> set, and records the
// move from the old addresses to the new ones in the persisted history.
//
// The stub runs IN this process so the second resolution can be given a
// different answer with no cache-clearing command in between. Its zone answers
// with TTL 0, and cache.put (internal/component/resolve/dns/cache.go) returns
// before storing a zero-TTL answer, so the second lookup reaches the stub
// rather than the daemon's own cache.
func addressGroupDNSUpdate(ctx context.Context, args []string) error {
	session, err := openAddressGroupSession(ctx, args)
	if err != nil {
		return err
	}

	server, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	defer closeAddressGroupStub(server)

	command := "update policy address-group " + addressGroupName + addressGroupJSONPipe

	first, err := session.cli(ctx, command)
	if err != nil {
		return err
	}
	fmt.Print(first)

	// The answer says what the owner persisted. The kernel is what this test is
	// about, so the first addresses are read back from nftables before the stub
	// is changed. Nothing is PRINTED here: the file asserts on the FINAL
	// contents of the set, and an intermediate dump would put the replaced
	// address into the same buffer.
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		return addressGroupSetHolds(ctx, addressGroupTableUpdate, addressGroupName, addressGroupAddressFirst)
	}) {
		return errors.New("the first update never reached the kernel, so the change this test asserts would have nothing to replace")
	}

	server.Set(addressGroupDNSName, mdns.TypeA, dnsmock.Answer{
		Addresses: []netip.Addr{netip.MustParseAddr(addressGroupAddressSecond)},
	})

	second, err := session.cli(ctx, command)
	if err != nil {
		return err
	}
	fmt.Print(second)

	// The set holds what the name resolves to NOW, so the replaced address must
	// be gone from it. A product that added the new address beside the old one
	// keeps filtering on an address the name no longer answers with, and the
	// `.ci` assertion on the printed dump alone would not see it.
	var final string
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		out, readErr := addressGroupSetRead(ctx, addressGroupTableUpdate, addressGroupName)
		// refuse-by-default: guards Poll -- an unreadable set cannot prove the replacement reached nftables.
		if readErr != nil {
			return false
		}
		final = out
		return strings.Contains(out, addressGroupAddressSecond) && !strings.Contains(out, addressGroupAddressFirst)
	}) {
		return fmt.Errorf("the second update did not replace the group's address in the kernel; the set reads:\n%s", final)
	}
	fmt.Print(final)

	// Read and verify the persisted change history from managed statestore
	// (meta/address-group/history/<group>) through `show policy address-group`:
	// both the arrival record (old=[] -> new=[203.0.113.10]) and the transition
	// record (old=[203.0.113.10] -> new=[203.0.113.11]) must be present with
	// group="web" and name="web.example.test".
	shown, err := session.cli(ctx, "show policy address-group "+addressGroupName+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	if err := assertAddressGroupDNSHistory(shown, addressGroupName, addressGroupDNSName, addressGroupAddressFirst, addressGroupAddressSecond); err != nil {
		return err
	}
	fmt.Print(shown)
	fmt.Println("OK: history recorded arrival and transition")

	return signalProcess(session.pid, syscall.SIGTERM)
}

func assertAddressGroupDNSHistory(raw, group, dnsName, firstAddr, secondAddr string) error {
	type historyEntry struct {
		Group string   `json:"group"`
		Name  string   `json:"name"`
		Old   []string `json:"old"`
		New   []string `json:"new"`
	}
	type showGroupWithHistory struct {
		Name    string         `json:"name"`
		History []historyEntry `json:"history"`
	}
	trimmed := strings.TrimSpace(raw)
	var rows []showGroupWithHistory
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			return fmt.Errorf("decode show policy address-group array: %w\n%s", err, raw)
		}
	} else {
		var env struct {
			Groups []showGroupWithHistory `json:"groups"`
		}
		if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
			return fmt.Errorf("decode show policy address-group envelope: %w\n%s", err, raw)
		}
		rows = env.Groups
	}
	if len(rows) != 1 {
		return fmt.Errorf("expected 1 show row for %q, got %d:\n%s", group, len(rows), raw)
	}
	if rows[0].Name != group {
		return fmt.Errorf("expected show row for %q, got %q:\n%s", group, rows[0].Name, raw)
	}
	var sawArrival, sawTransition bool
	for _, rec := range rows[0].History {
		if rec.Group != group {
			continue
		}
		if rec.Name != dnsName {
			continue
		}
		if rec.Old != nil && len(rec.Old) == 0 && slices.Equal(rec.New, []string{firstAddr}) {
			sawArrival = true
		}
		if slices.Equal(rec.Old, []string{firstAddr}) && slices.Equal(rec.New, []string{secondAddr}) {
			sawTransition = true
		}
	}
	if !sawArrival {
		return fmt.Errorf("history missing arrival record (group=%q name=%q old=[] new=[%q]):\n%s", group, dnsName, firstAddr, raw)
	}
	if !sawTransition {
		return fmt.Errorf("history missing transition record (group=%q name=%q old=[%q] new=[%q]):\n%s", group, dnsName, firstAddr, secondAddr, raw)
	}
	return nil
}

// addressGroupClear proves the deliberate exit from last-known-good: the stored
// members and DNS answers go, a durable clear tombstone is written, and the
// table referencing the group leaves the kernel with them.
//
// It prints no address of its own. The `.ci` file asserts that one is ABSENT
// from the whole accumulated output, so an address printed anywhere for any
// reason would fail it.
func addressGroupClear(ctx context.Context, args []string) error {
	session, err := openAddressGroupSession(ctx, args)
	if err != nil {
		return err
	}

	server, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	defer closeAddressGroupStub(server)

	// The update answer reports counts and no address, which is what makes it
	// safe to print in a file that asserts an absence.
	updated, err := session.cli(ctx, "update policy address-group "+addressGroupName+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	fmt.Print(updated)

	// Silent, and from the kernel: without it the absence asserted at the end
	// would also pass against a daemon that programmed nothing, which is the
	// vacuity this read closes. The failure names neither the address nor the
	// set, so a fixture that fails here does not also trip the absence
	// assertions and send the reader to the wrong diagnosis.
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		return addressGroupSetHolds(ctx, addressGroupTableClear, addressGroupName, addressGroupAddressFirst)
	}) {
		return errors.New("the group's IPv4 set never held its resolved address before the clear, so this test would have proved nothing")
	}

	cleared, err := session.cli(ctx, "clear policy address-group "+addressGroupName+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	fmt.Print(cleared)

	// The whole table goes. After the clear tombstone and barrier, the firewall
	// holds back the operator's table whose term names the cleared group.
	var absenceErr error
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		var absent bool
		absent, absenceErr = addressGroupTableAbsent(ctx, addressGroupTablePrefix+addressGroupTableClear)
		// refuse-by-default: guards Poll -- an unreadable kernel inventory cannot prove removal.
		if absenceErr != nil {
			return false
		}
		return absent
	}) {
		if absenceErr != nil {
			return fmt.Errorf("could not confirm the address group's table was removed: %w", absenceErr)
		}
		remaining, readErr := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", addressGroupTablePrefix+addressGroupTableClear)
		if readErr != nil {
			return fmt.Errorf("the table remained after the clear, but its contents could not be read: %w", readErr)
		}
		// Printed on purpose: a table still carrying the addresses is exactly
		// what the `.ci` file's absence assertions are written to catch, and
		// this is the evidence they read.
		fmt.Print(remaining)
		return errors.New("the table the group's addresses were programmed into is still in the kernel after the clear")
	}
	fmt.Println("after the clear: the kernel holds no table for this test")

	return signalProcess(session.pid, syscall.SIGTERM)
}

// addressGroupShow proves the enrichment reaches an operator: `show firewall
// ruleset` over the real SSH `ze cli` path names the DNS name that supplied
// each address in the sourced policy address group's set.
//
// This is the only assertion made from outside the daemon. enrichShow
// (internal/plugins/addressgroup/enrich.go) returning the right map says
// nothing about whether the registration key matches the command string the
// show handler passes, whether the merge survives the plugin boundary, or
// whether the name reaches the client at all.
func addressGroupShow(ctx context.Context, args []string) error {
	session, err := openAddressGroupSession(ctx, args)
	if err != nil {
		return err
	}

	server, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	defer closeAddressGroupStub(server)

	if _, err := session.cli(ctx, "update policy address-group "+addressGroupName+addressGroupJSONPipe); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: the group resolved")

	// Silent, and from the kernel. handleShowFirewallRuleset
	// (internal/plugins/firewall/nft/cmd_show.go) renders
	// firewall.LastApplied(), which is the daemon's own merged snapshot, so a
	// set that never reached nftables would render all the same. This read is
	// what makes the answer below evidence about a live filter.
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		return addressGroupSetHolds(ctx, addressGroupTableShow, addressGroupName, addressGroupAddressFirst)
	}) {
		return errors.New("the group's addresses never reached the kernel, so the rendered answer would not describe a live filter")
	}

	answer, err := session.cli(ctx, "show firewall ruleset | limit name "+addressGroupTableShow+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	fmt.Print(answer)

	return signalProcess(session.pid, syscall.SIGTERM)
}
