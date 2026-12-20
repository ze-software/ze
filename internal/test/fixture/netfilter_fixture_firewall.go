// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- CoPP and firewall table snapshot functional fixtures

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func registerTableSnapshot(name, family, table string) {
	Register(name, func(ctx context.Context, _ []string) error {
		pid, err := waitDaemon(ctx, 200)
		if err != nil {
			return err
		}
		var out string
		if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
			out, err = netfilterCommandOutput(ctx, "nft", "list", "table", family, table)
			return err == nil
		}) {
			return fmt.Errorf("firewall object never programmed")
		}
		fmt.Print(out)
		return signalProcess(pid, syscall.SIGTERM)
	})
}

func coppTrusted(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var out string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		out, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_copp")
		return err == nil
	}) {
		return fmt.Errorf("firewall object never programmed")
	}
	fmt.Print(out)
	// The limiter lives in the regular bgp-neighbor chain, reached only through
	// the input chain's jump, so "trusted before the limiter" is the trusted
	// accept ordered before that jump, with the limiter inside the jump target.
	// Line order across the whole listing says nothing: nftables prints the chains
	// in its own order.
	input, err := nftChainLines(out, "input")
	if err != nil {
		return err
	}
	trusted := nftLineIndex(input, "ip saddr 192.0.2.0/24", "accept")
	if trusted < 0 {
		return fmt.Errorf("ORDER_FAIL: input chain holds no accept for trusted 192.0.2.0/24")
	}
	jump := nftLineIndex(input, "jump bgp-neighbor")
	if jump < 0 {
		return fmt.Errorf("ORDER_FAIL: input chain holds no jump to the bgp-neighbor chain")
	}
	if trusted >= jump {
		return fmt.Errorf("ORDER_FAIL: trusted accept after the jump to the limiter")
	}
	neighbor, err := nftChainLines(out, "bgp-neighbor")
	if err != nil {
		return err
	}
	if nftLineIndex(neighbor, "limit rate") < 0 {
		return fmt.Errorf("ORDER_FAIL: bgp-neighbor chain holds no limiter")
	}
	fmt.Fprintln(os.Stderr, "ORDER_OK: trusted accepted before the jump to the bgp-neighbor limiter")
	return signalProcess(pid, syscall.SIGTERM)
}

// coppUnknownSourceDrop proves the CoPP access list from both sides on
// loopback: the configured neighbor 127.0.0.2 completes a TCP handshake to the
// protected port, and 127.0.0.3, neither a neighbor nor trusted, gets no answer
// while unknown-source-drop counts its SYN. The neighbor dials first, so the
// listener is known to be up: with no drop term the kernel would complete the
// unknown source's handshake too, and only the drop explains its silence.
func coppUnknownSourceDrop(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("firewall/copp-unknown-source-drop takes the protected port, got %d arguments", len(args))
	}
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		out, readErr := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_copp")
		return readErr == nil && strings.Contains(out, "jump bgp-neighbor")
	}) {
		return fmt.Errorf("ze_copp never programmed a jump to the bgp-neighbor chain")
	}

	target := net.JoinHostPort("127.0.0.1", args[0])
	var dialErr error
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		dialErr = coppDial(ctx, "127.0.0.2", target, time.Second)
		// refuse-by-default: guards coppUnknownSourceDrop -- dialErr keeps the last dial error, and NEIGHBOR_FAIL reports it when the poll gives up
		return dialErr == nil
	}) {
		return fmt.Errorf("NEIGHBOR_FAIL: configured neighbor 127.0.0.2 never connected to %s: %w", target, dialErr)
	}
	fmt.Fprintln(os.Stderr, "NEIGHBOR_OK: 127.0.0.2 connected to", target)

	dialErr = coppDial(ctx, "127.0.0.3", target, 2*time.Second)
	if dialErr == nil {
		return fmt.Errorf("UNKNOWN_FAIL: unknown source 127.0.0.3 completed a handshake to %s", target)
	}
	var netErr net.Error
	if !errors.As(dialErr, &netErr) {
		return fmt.Errorf("UNKNOWN_FAIL: unknown source 127.0.0.3 was answered, not dropped: %w", dialErr)
	}
	if !netErr.Timeout() {
		return fmt.Errorf("UNKNOWN_FAIL: unknown source 127.0.0.3 was answered, not dropped: %w", dialErr)
	}
	fmt.Fprintln(os.Stderr, "UNKNOWN_DROPPED: 127.0.0.3 got no answer from", target)

	out, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_copp")
	if err != nil {
		return fmt.Errorf("read ze_copp after the dials: %w", err)
	}
	fmt.Print(out)
	input, err := nftChainLines(out, "input")
	if err != nil {
		return err
	}
	drop := nftLineIndex(input, "counter packets", "drop")
	if drop < 0 {
		return fmt.Errorf("DROP_FAIL: input chain holds no counted drop term")
	}
	packets, err := nftCounterPackets(input[drop])
	if err != nil {
		return err
	}
	if packets == 0 {
		return fmt.Errorf("DROP_FAIL: unknown-source-drop counted no packet: %q", input[drop])
	}
	fmt.Fprintln(os.Stderr, "DROP_COUNTED: unknown-source-drop packets", packets)
	return signalProcess(pid, syscall.SIGTERM)
}

// coppDial opens one TCP connection from source to target and closes it.
func coppDial(ctx context.Context, source, target string, timeout time.Duration) error {
	dialer := net.Dialer{Timeout: timeout, LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}}
	conn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return err
	}
	return conn.Close()
}

// nftChainLines answers the trimmed rule lines of one chain in an
// `nft list table` rendering, or an error when the listing holds no such
// chain or never closes it.
func nftChainLines(out, chain string) ([]string, error) {
	return nftBlockLines(out, nftChain, chain)
}

// nftBlockLines answers the trimmed lines between the braces of one named
// block, a chain or a set, in an `nft list table` rendering, or an error when
// the listing holds no such block or never closes it.
func nftBlockLines(out, kind, name string) ([]string, error) {
	header := kind + " " + name + " {"
	var lines []string
	inside := false
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inside {
			inside = trimmed == header
			continue
		}
		if trimmed == "}" {
			return lines, nil
		}
		lines = append(lines, trimmed)
	}
	return nil, fmt.Errorf("nftables listing holds no complete %s %q", kind, name)
}

// nftLineIndex answers the index of the first line holding every part, or -1.
func nftLineIndex(lines []string, parts ...string) int {
	for i, line := range lines {
		if nftLineHoldsAll(line, parts) {
			return i
		}
	}
	return -1
}

func nftLineHoldsAll(line string, parts []string) bool {
	for _, part := range parts {
		if !strings.Contains(line, part) {
			return false
		}
	}
	return true
}

// nftCounterPackets reads the packet count of a rendered `counter packets N`.
func nftCounterPackets(line string) (uint64, error) {
	fields := strings.Fields(line)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "packets" {
			return strconv.ParseUint(fields[i+1], 10, 64)
		}
	}
	return 0, fmt.Errorf("no packet counter in nft rule %q", line)
}

func coppWithdraw(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	present := func() bool {
		_, e := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_copp")
		return e == nil
	}
	if !Poll(ctx, 100, 50*time.Millisecond, present) {
		return fmt.Errorf("BEFORE_SHUTDOWN: table missing")
	}
	fmt.Fprintln(os.Stderr, "BEFORE_SHUTDOWN: table present")
	if err := signalProcess(pid, syscall.SIGTERM); err != nil {
		return err
	}
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool { return !present() }) {
		return fmt.Errorf("AFTER_SHUTDOWN: table still present (FAIL)")
	}
	fmt.Fprintln(os.Stderr, "AFTER_SHUTDOWN: table removed (OK)")
	return nil
}

func ddosLocalWithdraw(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	tablePresent := func() bool {
		_, e := netfilterCommandOutput(ctx, "nft", "list", "table", "ip", "ze_ddos-local")
		return e == nil
	}
	if !Poll(ctx, 200, 50*time.Millisecond, tablePresent) {
		return fmt.Errorf("MITIGATION: ze_ddos-local never installed (FAIL)")
	}
	fmt.Fprintln(os.Stderr, "MITIGATION: ze_ddos-local installed")
	file, err := os.Create("ddos-fake.clear")
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	daemonDied := false
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool {
		if !tablePresent() {
			return true
		}
		if !processAlive(pid) {
			daemonDied = true
			return true
		}
		return false
	}) {
		return fmt.Errorf("WITHDRAW: ze_ddos-local still present after clear (FAIL)")
	}
	if daemonDied {
		return fmt.Errorf("WITHDRAW: daemon exited before clearing the table (FAIL)")
	}
	fmt.Fprintln(os.Stderr, "WITHDRAW: ze_ddos-local removed")
	return signalProcess(pid, syscall.SIGTERM)
}

func firewallCLIShow(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		dialer := net.Dialer{Timeout: 200 * time.Millisecond}
		conn, dialErr := dialer.DialContext(ctx, "tcp", "127.0.0.1:2222")
		if dialErr != nil {
			return false
		}
		_ = conn.Close()
		return true
	}) {
		return fmt.Errorf("SSH CLI server never listened on 127.0.0.1:2222")
	}
	clientDir, err := os.MkdirTemp("", "ze-cli-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(clientDir) //nolint:errcheck // fixture cleanup
	env := append(daemonRootEnvironment(os.Environ(), clientDir), "ze.ssh.insecure=true")
	initCmd := exec.CommandContext(ctx, "ze", "init")
	initCmd.Env = env
	initCmd.Stdin = strings.NewReader("operator\ntestpass\n127.0.0.1\n2222\n")
	if out, runErr := initCmd.CombinedOutput(); runErr != nil {
		return fmt.Errorf("ze init failed: %s: %w", out, runErr)
	}
	env = append(env, "ze.ssh.password=testpass")
	var last string
	for attempt := range 10 {
		attemptCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		cmd := exec.CommandContext(attemptCtx, "ze", "cli", "--user", "operator", "-c", "show firewall ruleset | limit name fw10_004 | json")
		cmd.Env = env
		out, runErr := cmd.CombinedOutput()
		cancel()
		if runErr == nil {
			fmt.Print(string(out))
			return signalProcess(pid, syscall.SIGTERM)
		}
		last = fmt.Sprintf("attempt %d: %s: %v", attempt, out, runErr)
		if !sleepContext(ctx, 100*time.Millisecond) {
			return ctx.Err()
		}
	}
	return fmt.Errorf("ze cli never succeeded: %s", last)
}

func firewallCoexistenceSetup(ctx context.Context, _ []string) error {
	commandIgnore(ctx, "nft", "delete", "table", "inet", "surfprotect")
	commands := [][]string{
		{argAdd, nftTable, nftFamilyInet, nftTableSurfprotect},
		{argAdd, nftChain, nftFamilyInet, nftTableSurfprotect, nftChainInput},
		{argAdd, nftRule, nftFamilyInet, nftTableSurfprotect, nftChainInput, "ip", "saddr", addrPeerOne, nftVerdictAccept},
	}
	for _, args := range commands {
		if _, err := netfilterCommandOutput(ctx, "nft", args...); err != nil {
			return fmt.Errorf("nft command %s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

func firewallCoexistence(ctx context.Context, _ []string) error {
	defer commandIgnore(ctx, "nft", "delete", "table", "inet", "surfprotect")
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var zeTable string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		zeTable, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_fw10_003")
		return err == nil
	}) {
		return fmt.Errorf("ze_fw10_003 never programmed")
	}
	surfTable, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "surfprotect")
	if err != nil {
		return err
	}
	fmt.Printf("ZE:\n%s\nSURF:\n%s", zeTable, surfTable)
	return signalProcess(pid, syscall.SIGTERM)
}

func firewallLegacySeed(ctx context.Context, _ []string) error {
	commands := [][]string{
		{argAdd, nftTable, nftFamilyInet, nftTableFlowspec},
		{argAdd, nftChain, nftFamilyInet, nftTableFlowspec, nftChainFlowspecForward, nftForwardHookSpec},
		{argAdd, nftRule, nftFamilyInet, nftTableFlowspec, nftChainFlowspecForward, "ip", nftMatchDestination, prefixTestNet2, nftVerdictDrop},
		{argAdd, nftTable, "ip", nftTableAnomalyShape},
		{argAdd, nftChain, "ip", nftTableAnomalyShape, nftChainForward, nftForwardHookSpec},
		{argAdd, nftRule, "ip", nftTableAnomalyShape, nftChainForward, "ip", nftMatchDestination, prefixTestNet3, nftVerdictDrop},
	}
	for _, args := range commands {
		if _, err := netfilterCommandOutput(ctx, "nft", args...); err != nil {
			return fmt.Errorf("nft command %s: %w", strings.Join(args, " "), err)
		}
	}
	out, err := netfilterCommandOutput(ctx, "nft", "list", "ruleset")
	if err == nil {
		fmt.Print(out)
	}
	return err
}

func firewallLegacySweep(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 400)
	if err != nil {
		return err
	}
	var final string
	ok := Poll(ctx, 300, 100*time.Millisecond, func() bool {
		final, _ = netfilterCommandOutput(ctx, "nft", "list", "ruleset")
		return !strings.Contains(final, "table inet flowspec {")
	})
	fmt.Print(final)
	_ = signalProcess(pid, syscall.SIGTERM)
	if !ok {
		return fmt.Errorf("the table an older ze build wrote survived a daemon with no firewall config")
	}
	if strings.Contains(final, prefixTestNet2) {
		return fmt.Errorf("the rule an older ze build installed is still enforcing")
	}
	if !strings.Contains(final, "table ip anomaly-shape {") {
		return fmt.Errorf("ze deleted a table another tool owns, matching on the name alone")
	}
	if !strings.Contains(final, prefixTestNet3) {
		return fmt.Errorf("ze deleted another tool's rule")
	}
	return nil
}

// reloadRule22 and reloadRule443 match the one rule each firewall-reload.ci
// config programs. ze places an anonymous counter at the term's match/action
// boundary (withCounter, internal/plugins/firewall/nft/lower_linux.go), so nftables
// prints it between the port match and the verdict.
var (
	reloadRule22  = regexp.MustCompile(`dport 22 counter packets \d+ bytes \d+ accept`)
	reloadRule443 = regexp.MustCompile(`dport 443 counter packets \d+ bytes \d+ accept`)
)

func firewallReload(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var before string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		before, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_fw10_002")
		return err == nil && reloadRule22.MatchString(before)
	}) {
		return fmt.Errorf("initial state missing dport 22 rule")
	}
	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var after string
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool {
		after, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_fw10_002")
		// The old rule's absence is read on the port alone, so a counter or
		// verdict rendered differently cannot make a surviving rule look gone.
		return err == nil && !strings.Contains(after, "dport 22 ") && reloadRule443.MatchString(after)
	}) {
		return fmt.Errorf("reload did not converge; got:\n%s", after)
	}
	fmt.Printf("reload converged: before=%d bytes, after=%d bytes\n", len(before), len(after))
	return signalProcess(pid, syscall.SIGTERM)
}

// lineTCPDport answers the port a rule matches, and whether the rule matches a
// TCP destination port at all. A range, a set or a second port match is such a
// rule with no single port: it answers port 0, which stands at no place of a
// ruleset, so the rule counts and breaks the order.
func lineTCPDport(line string, fields []string) (int, bool) {
	port, matches := 0, 0
	for i := 1; i+1 < len(fields); i++ {
		if fields[i] != "dport" {
			continue
		}
		isTCP := fields[i-1] == protocolTCP
		isGenericTCP := fields[i-1] == "th" && strings.Contains(line, "meta l4proto tcp")
		if !isTCP && !isGenericTCP {
			continue
		}
		matches++
		if matches > 1 {
			return 0, true
		}
		number, err := strconv.Atoi(fields[i+1])
		if err != nil {
			return 0, true
		}
		port = number
	}
	return port, matches == 1
}

// orderedTCPDportCount counts the TCP accept rules of the listing, up to the
// first one out of place, and reports whether they are exactly want rules whose
// ports count up from basePort + 1.
func orderedTCPDportCount(listing string, basePort, want int) (int, bool) {
	count := 0
	for line := range strings.SplitSeq(listing, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if fields[len(fields)-1] != "accept" {
			continue
		}
		port, ok := lineTCPDport(line, fields)
		if !ok {
			continue
		}
		count++
		if port != basePort+count {
			return count, false
		}
	}
	return count, count == want
}

func firewallLargeRulesetReload(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var before string
	var beforeCount int
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		before, err = netfilterCommandOutput(ctx, "nft", "list", "chain", "inet", "ze_scale_reload", "input")
		if err != nil {
			return false
		}
		var ok bool
		beforeCount, ok = orderedTCPDportCount(before, 1000, 600)
		return ok
	}) {
		return fmt.Errorf("initial large ruleset did not reach 600 ordered rules (saw %d): %w", beforeCount, err)
	}
	if err := os.Rename("scale-1200.conf", "scale.conf"); err != nil {
		return fmt.Errorf("stage reloaded large ruleset: %w", err)
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var after string
	var afterCount int
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool {
		after, err = netfilterCommandOutput(ctx, "nft", "list", "chain", "inet", "ze_scale_reload", "input")
		if err != nil {
			return false
		}
		var ok bool
		afterCount, ok = orderedTCPDportCount(after, 2000, 1200)
		return ok
	}) {
		return fmt.Errorf("reloaded large ruleset did not reach 1200 ordered rules (saw %d): %w", afterCount, err)
	}
	var msg textbuf.Buffer
	msg.Str("large ruleset reload converged: ").Int(int64(beforeCount)).Str(" -> ").Int(int64(afterCount)).Str(" ordered rules\n")
	fmt.Print(msg.String())
	return signalProcess(pid, syscall.SIGTERM)
}

// firewallSetElementTimeout verifies that the preserved kernel firewall.Set
// model rejects invalid flag/element combinations via Set.Validate() and
// programs a Flags: SetFlagTimeout set directly through
// firewall.LoadBackend("kernel"), reading back 10.0.0.1 with its 3600s timeout
// and expires timer and 10.0.0.2 without a timeout.
func firewallSetElementTimeout(ctx context.Context, _ []string) error {
	if err := verifyFirewallSetModelFlagRefusals(); err != nil {
		return err
	}
	fmt.Println("MODEL_FLAGS_OK")

	const (
		timeoutTableName = "ze_fw10_009"
		timeoutSetName   = "transient"
	)
	tbl := firewall.Table{
		Name:   timeoutTableName,
		Family: firewall.FamilyInet,
		Sets: []firewall.Set{
			{
				Name:  timeoutSetName,
				Type:  firewall.SetTypeIPv4,
				Flags: firewall.SetFlagTimeout,
				Elements: []firewall.SetElement{
					{Value: addrPeerOne, Timeout: 3600},
					{Value: addrPeerTwo},
				},
			},
		},
		Chains: []firewall.Chain{
			{
				Name:     nftChainInput,
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookInput,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{
					{
						Name: "block",
						Matches: []firewall.Match{
							firewall.MatchInSet{
								SetName:    timeoutSetName,
								MatchField: firewall.SetFieldSourceAddr,
							},
						},
						Actions: []firewall.Action{firewall.Drop{}},
					},
				},
			},
		},
	}
	if err := firewall.ValidateTables([]firewall.Table{tbl}); err != nil {
		return fmt.Errorf("valid timeout table failed ValidateTables: %w", err)
	}
	if err := firewall.LoadBackend("kernel"); err != nil {
		return fmt.Errorf("load kernel firewall backend: %w", err)
	}
	defer func() {
		if b := firewall.GetBackend(); b != nil {
			_ = b.Apply(nil) //nolint:errcheck // fixture teardown flush
		}
		_ = firewall.CloseBackend() //nolint:errcheck // fixture teardown close
	}()

	backend := firewall.GetBackend()
	if backend == nil {
		return fmt.Errorf("kernel firewall backend unavailable after LoadBackend")
	}
	if err := backend.Apply([]firewall.Table{tbl}); err != nil {
		return fmt.Errorf("apply transient timeout table: %w", err)
	}

	out, err := netfilterCommandOutput(ctx, "nft", "list", "set", nftFamilyInet, timeoutTableName, timeoutSetName)
	if err != nil {
		return fmt.Errorf("list set %s %s: %w", timeoutTableName, timeoutSetName, err)
	}
	if !strings.Contains(out, addrPeerOne+" timeout 1h") {
		return fmt.Errorf("expected %s with timeout 1h in nft output; got:\n%s", addrPeerOne, out)
	}
	if !strings.Contains(out, "expires") {
		return fmt.Errorf("expected expires timer for %s in nft output; got:\n%s", addrPeerOne, out)
	}
	if !strings.Contains(out, addrPeerTwo) {
		return fmt.Errorf("expected untimed element %s in nft output; got:\n%s", addrPeerTwo, out)
	}
	if strings.Contains(out, addrPeerTwo+" timeout") {
		return fmt.Errorf("expected %s without timeout in nft output; got:\n%s", addrPeerTwo, out)
	}
	fmt.Print(out)
	return nil
}

// verifyFirewallSetModelFlagRefusals proves the preserved kernel firewall.Set
// model still refuses mutually incompatible flags and unflagged element forms.
func verifyFirewallSetModelFlagRefusals() error {
	// refusalFixMarker opens the part of a refusal that names its fix.
	const refusalFixMarker = "fix:"
	cases := []struct {
		label string
		set   firewall.Set
		wants []string
	}{
		{
			label: "constant+dynamic",
			set: firewall.Set{
				Name:  "conflicting",
				Type:  firewall.SetTypeIPv4,
				Flags: firewall.SetFlagConstant | firewall.SetFlagDynamic,
			},
			wants: []string{"flags-constant", "flags-dynamic", refusalFixMarker},
		},
		{
			label: "constant+timeout",
			set: firewall.Set{
				Name:  "conflicting",
				Type:  firewall.SetTypeIPv4,
				Flags: firewall.SetFlagConstant | firewall.SetFlagTimeout,
			},
			wants: []string{"flags-constant", "flags-timeout", refusalFixMarker},
		},
		{
			label: "element-timeout-without-flags-timeout",
			set: firewall.Set{
				Name:     setNameBlocked,
				Type:     firewall.SetTypeIPv4,
				Elements: []firewall.SetElement{{Value: addrPeerOne, Timeout: 3600}},
			},
			wants: []string{addrPeerOne, "sets timeout 3600s without flags-timeout", refusalFixMarker},
		},
		{
			label: "cidr-without-flags-interval",
			set: firewall.Set{
				Name:     "hosts",
				Type:     firewall.SetTypeIPv4,
				Elements: []firewall.SetElement{{Value: "192.0.2.0/24"}},
			},
			wants: []string{"192.0.2.0/24", "flags-interval", refusalFixMarker},
		},
	}
	for _, tc := range cases {
		err := tc.set.Validate()
		if err == nil {
			return fmt.Errorf("Set.Validate(%s) succeeded, want refusal", tc.label)
		}
		msg := err.Error()
		for _, want := range tc.wants {
			if !strings.Contains(msg, want) {
				return fmt.Errorf("Set.Validate(%s) error %q missing %q", tc.label, msg, want)
			}
		}
	}
	return nil
}

func firewallPersist(ctx context.Context, table string, sig syscall.Signal, phase string) error {
	defer commandIgnore(context.Background(), "nft", "delete", "table", "inet", table)
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	present := func() bool {
		_, e := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", table)
		return e == nil
	}
	if !Poll(ctx, 100, 50*time.Millisecond, present) {
		return fmt.Errorf("BEFORE_%s: table missing", phase)
	}
	fmt.Fprintf(os.Stderr, "BEFORE_%s: table present\n", phase)
	if err := signalProcess(pid, sig); err != nil {
		return err
	}
	waitDead(ctx, pid)
	if !present() {
		return fmt.Errorf("AFTER_%s: table removed (FAIL)", phase)
	}
	fmt.Fprintf(os.Stderr, "AFTER_%s: table persisted (OK)\n", phase)
	return nil
}

// conntrackHelperRemovedOnReload proves a reload that drops the last
// `system conntrack module` removes the helper table: the ftp ct helper is
// installed first, then the daemon reloads config2.conf, which lists none, and
// the fixture waits until `nft list table inet ze_conntrack_helpers` fails
// because the table is gone (RFC 4787 Section 7 REQ-10: no ALG unless listed).
// Both reload tests use it: one keeps the `system conntrack` block and drops
// the module, the other deletes the block. A daemon that died also loses the
// table, so the daemon MUST still run once the table is gone.
//
// The waits add up to 15 s (5 s for the daemon, 5 s for the first table, as
// registerTableSnapshot gives conntrack-helper-ftp-assigned, and 5 s for the
// withdrawal), under the 20 s timeout both tests give the fixture. The three
// conntrack-helper tests share the one node-wide table, so they declare one
// exclusive group: a sibling's reload or flush-on-shutdown otherwise deletes
// the table this fixture is waiting for.
func conntrackHelperRemovedOnReload(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 100)
	if err != nil {
		return err
	}
	var before string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		before, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_conntrack_helpers")
		return err == nil && strings.Contains(before, `ct helper set "ftp-tcp"`)
	}) {
		return fmt.Errorf("initial state has no ftp helper assignment; got:\n%s (err %w)", before, err)
	}
	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var after string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		after, err = netfilterCommandOutput(ctx, "nft", "list", "tables")
		return err == nil && !strings.Contains(after, "ze_conntrack_helpers")
	}) {
		return fmt.Errorf("reload left the helper table in place; nft list tables:\n%s (err %w)", after, err)
	}
	if !processAlive(pid) {
		return fmt.Errorf("the helper table is gone because the daemon exited during the reload, not because the reload withdrew it")
	}
	fmt.Printf("helper table removed on reload: before=%d bytes\n", len(before))
	return signalProcess(pid, syscall.SIGTERM)
}

// conntrackDeletedFirewallKeptOnReload proves a reload that deletes the
// `system conntrack` block while the `firewall {}` block stays withdraws the
// helper tables and keeps the firewall plugin and its tables. The firewall
// owns both roots, and a plugin stops on a reload only when the new config
// holds none of its roots (rootRemovalStopsOwner); a stop here would run
// flushOnStop, which flushes every firewall table the operator still has.
//
// Method: the boot config holds ze_fwkeep (a dport 22 rule) and the ftp
// helper. config2.conf drops the conntrack block, and the fixture waits until
// the helper table is gone with the daemon alive. A stopped plugin flushes
// after that apply, so the second reload is the fence: config3.conf moves the
// rule to dport 443, and only a running firewall plugin can program it.
// Reloads run one at a time, so the 443 rule lands after the first reload's
// stop decision. The waits add up to 15 s, under the 25 s fixture timeout.
func conntrackDeletedFirewallKeptOnReload(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 100)
	if err != nil {
		return err
	}
	var helpers, table string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		helpers, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_conntrack_helpers")
		if err != nil || !strings.Contains(helpers, `ct helper set "ftp-tcp"`) {
			return false
		}
		table, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_fwkeep")
		return err == nil && reloadRule22.MatchString(table)
	}) {
		return fmt.Errorf("initial state lacks the ftp helper or the dport 22 rule; helpers:\n%s\nfirewall:\n%s (err %w)", helpers, table, err)
	}
	if err := reloadWith(pid, "config2.conf"); err != nil {
		return err
	}
	var tables string
	if !Poll(ctx, 100, 50*time.Millisecond, func() bool {
		tables, err = netfilterCommandOutput(ctx, "nft", "list", "tables")
		return err == nil && !strings.Contains(tables, "ze_conntrack_helpers")
	}) {
		return fmt.Errorf("deleting system conntrack left the helper table in place; nft list tables:\n%s (err %w)", tables, err)
	}
	if !processAlive(pid) {
		return fmt.Errorf("the helper table is gone because the daemon exited during the reload")
	}
	if err := reloadWith(pid, "config3.conf"); err != nil {
		return err
	}
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool {
		table, err = netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_fwkeep")
		return err == nil && !strings.Contains(table, "dport 22 ") && reloadRule443.MatchString(table)
	}) {
		return fmt.Errorf("the firewall did not take the next reload, so deleting system conntrack stopped it; ze_fwkeep:\n%s (err %w)", table, err)
	}
	fmt.Printf("firewall kept after system conntrack deleted: helpers=%d bytes\n", len(helpers))
	return signalProcess(pid, syscall.SIGTERM)
}
