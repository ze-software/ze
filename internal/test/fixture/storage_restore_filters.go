// Design: docs/architecture/storage-backends.md -- restoring a configuration with its filter inputs.
// Related: netfilter_fixture_address_group.go -- the controlled DNS authority and nftables read-back.
// Related: atomic_aggregate_policy.go -- the real BGP wire session and UPDATE sender.
// Related: misc_fixture_managed_cached_boot.go -- starting the daemon from the stored active configuration.

package fixture

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	dnsmock "github.com/ze-software/ze/internal/test/mock/dns"
)

const (
	restoreFilterTable = "fw_restore_filters"
	restoreFilterGroup = "restore"
	restoreFilterName  = "restore.example.test"
	restoreFilterKey   = "meta/test/restore-sentinel"
	restoreIRREndpoint = "restore-irr"
	restoreReceiptName = "_ze_restore_receipt"
	// restoreFilterTargetSentinel is the sentinel the restore target's seeded
	// configuration carries, which an offline restore must leave in place.
	restoreFilterTargetSentinel = "target"
)

var restoreSourceAnswers = [2]string{"192.0.2.8", "2001:db8::8"}
var restoreTargetAnswers = [2]string{"192.0.2.9", "2001:db8::9"}

type restoreFilterScenario struct {
	bgpPort   string
	sshPort   string
	irrPort   string
	forkedIRR bool
}

func restoreFilterInputs(ctx context.Context, args []string, live bool) error {
	if len(args) != 3 {
		return errors.New("usage: data-restore-config-filter-inputs-{offline,live} <bgp-port> <ssh-port> <irr-port>")
	}
	scenario := restoreFilterScenario{bgpPort: args[0], sshPort: args[1], irrPort: args[2], forkedIRR: live}
	root, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "conflicting")
	fresh := filepath.Join(root, "fresh")
	artifact := filepath.Join(root, "source.zefs")
	config := scenario.config()
	if err := restoreFilterSeed(source, config, "source"); err != nil {
		return err
	}
	if err := restoreFilterSeed(target, config, restoreFilterTargetSentinel); err != nil {
		return err
	}

	dns, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	var targetIRR atomic.Bool
	stopIRR, err := restoreFilterIRR(ctx, scenario.irrPort, &targetIRR)
	if err != nil {
		closeAddressGroupStub(dns)
		return err
	}
	closeAuthorities := sync.OnceValue(func() error {
		stopIRR()
		if err := dns.Close(); err != nil {
			return err
		}
		return dns.Wait()
	})
	defer func() { _ = closeAuthorities() }() //nolint:errcheck // An early failure already explains why the scenario stopped.

	restoreFilterDNS(dns, restoreSourceAnswers)
	if err := scenario.startAndCheck(ctx, source, restoreSourceAnswers, 0, 2, true); err != nil {
		return fmt.Errorf("source control: %w", err)
	}
	output, err := storageCommandEnviron(ctx, daemonEnvironment(os.Environ(), source, daemonStoreDisk), "",
		"data", "--path", filepath.Join(source, storageTreeName), "backup", artifact)
	if err != nil {
		return fmt.Errorf("backing up source: %w\n%s", err, output)
	}

	targetIRR.Store(true)
	restoreFilterDNS(dns, restoreTargetAnswers)
	if live {
		return scenario.liveRestore(ctx, target, artifact, closeAuthorities)
	}
	if err := scenario.startAndCheck(ctx, target, restoreTargetAnswers, 2, 0, true); err != nil {
		return fmt.Errorf("conflicting target control: %w", err)
	}
	if err := closeAuthorities(); err != nil {
		return err
	}
	if err := restoreFilterSeed(fresh, "", ""); err != nil {
		return err
	}

	conflictErr := scenario.offlineRestore(ctx, target, artifact)
	freshErr := scenario.offlineRestore(ctx, fresh, artifact)
	return errors.Join(conflictErr, freshErr)
}

// restoreFilterSeed creates a real independent store. A fresh target has no
// configuration, credentials or filter records before the operator restores it.
func restoreFilterSeed(dir, config, sentinel string) (retErr error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	store, err := storage.Create(dir)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, store.Close()) }()
	if config == "" {
		return nil
	}
	if _, err := storage.RestoreConfig(store, resolve.DefaultConfigName, []byte(config)); err != nil {
		return err
	}
	return store.WriteKey(restoreFilterKey, []byte(sentinel))
}

func (s restoreFilterScenario) offlineRestore(ctx context.Context, dir, artifact string) error {
	role := filepath.Base(dir)
	output, err := storageCommandEnviron(ctx, daemonEnvironment(os.Environ(), dir, daemonStoreDisk), "",
		"data", "--path", filepath.Join(dir, storageTreeName), "restore", artifact, "config")
	if err != nil {
		return fmt.Errorf("offline restore of %s target: %w\n%s", role, err, output)
	}
	if err := s.startAndCheck(ctx, dir, restoreSourceAnswers, 0, 2, false); err != nil {
		return fmt.Errorf("%s target after offline restore: %w", role, err)
	}
	wantSentinel := restoreFilterTargetSentinel
	if role == "fresh" {
		wantSentinel = ""
	}
	if err := restoreFilterSentinel(dir, wantSentinel); err != nil {
		return err
	}
	var proof textbuf.Buffer
	return proof.Str(role).Str(" target enforced the source BGP and DNS inputs offline\n").StdOut()
}

func (s restoreFilterScenario) liveRestore(ctx context.Context, dir, artifact string, closeAuthorities func() error) error {
	daemon, peer, err := s.start(ctx, dir)
	if err != nil {
		return err
	}
	stop := sync.OnceFunc(func() { stopManagedProcess(daemon.command, daemon.done) })
	defer stop()
	defer peer.Close() //nolint:errcheck // The fixture owns this connection.

	if err := s.learnOnline(ctx); err != nil {
		return fmt.Errorf("conflicting target control: %w\n%s", err, daemon.output.String())
	}
	if err := errors.Join(s.routes(ctx, peer, 2, 0), restoreFilterSets(ctx, restoreTargetAnswers)); err != nil {
		return fmt.Errorf("conflicting target control: %w\n%s", err, daemon.output.String())
	}
	if err := restoreFilterIRRSets(ctx, "10.0.2.0", "10.0.3.0", "10.0.3.255"); err != nil {
		return fmt.Errorf("conflicting target firewall IRR: %w", err)
	}
	if err := s.checkRestoreTransports(ctx, daemon.command.Process.Pid); err != nil {
		return err
	}
	if err := closeAuthorities(); err != nil {
		return err
	}
	// le-ci-dispatch: dynamic -- only the fixture's absolute backup path varies.
	answer, err := s.command(ctx, "request data restore path \""+artifact+"\" config")
	if err != nil {
		return fmt.Errorf("live restore: %w\n%s", err, answer)
	}
	if !strings.Contains(answer, resolve.DefaultConfigName) {
		return fmt.Errorf("live restore did not name the restored config: %s", answer)
	}
	// These two routes have never been sent on this peer. Its existing
	// connection proves the restore did not tear the session down and restart it.
	if err := errors.Join(s.routes(ctx, peer, 1, 3), restoreFilterSets(ctx, restoreSourceAnswers)); err != nil {
		return fmt.Errorf("live target after restore: %w\n%s", err, daemon.output.String())
	}
	if err := restoreFilterIRRSets(ctx, "10.0.0.0", "10.0.1.0", "10.0.1.255"); err != nil {
		return fmt.Errorf("restored target firewall IRR: %w", err)
	}
	if err := restoreFilterCheckReceipt(ctx); err != nil {
		return err
	}
	stop()
	if err := restoreFilterSentinel(dir, restoreFilterTargetSentinel); err != nil {
		return err
	}
	var proof textbuf.Buffer
	return proof.Str("live target enforced the source BGP and DNS inputs on the original session\n").StdOut()
}

func (s restoreFilterScenario) startAndCheck(ctx context.Context, dir string, addresses [2]string, permit, deny byte, learn bool) error {
	daemon, peer, err := s.start(ctx, dir)
	if err != nil {
		return err
	}
	var check error
	if learn {
		check = s.learnOnline(ctx)
	}
	if check == nil {
		check = errors.Join(s.routes(ctx, peer, permit, deny), restoreFilterSets(ctx, addresses))
	}
	if check == nil && s.forkedIRR {
		check = restoreFilterIRRSets(ctx, "10.0.0.0", "10.0.1.0", "10.0.1.255")
	}
	_ = peer.Close() //nolint:errcheck // The fixture owns this connection.
	stopManagedProcess(daemon.command, daemon.done)
	var kernelErr error
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		var absent bool
		absent, kernelErr = addressGroupTableAbsent(ctx, addressGroupTablePrefix+restoreFilterTable)
		// refuse-by-default: guards Poll -- unreadable kernel state cannot prove this daemon removed its table.
		return kernelErr == nil && absent
	}) {
		kernelErr = errors.Join(errors.New("the old daemon's firewall table is still present or unreadable"), kernelErr)
	}
	if err := errors.Join(check, kernelErr); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.output.String())
	}
	return nil
}

func (s restoreFilterScenario) start(ctx context.Context, dir string) (*cachedBootDaemon, net.Conn, error) {
	// Bare ze start binds the stored config authority, including when the
	// restore populated a fresh store that has never had a loose config file.
	ready := filepath.Join(dir, cachedBootReadyName)
	if err := os.Remove(ready); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("remove previous readiness signal for %s: %w", dir, err)
	}
	environ := childEnvironment(daemonEnvironment(os.Environ(), dir, daemonStoreDisk), map[string]string{envReadyFile: ready})
	daemon, err := cachedBootStart(ctx, dir, environ)
	if err != nil {
		return nil, nil, err
	}
	var readyErr error
	attempts := WaitAttempts(25, cachedBootPollDelay, cachedBootReadyAttempts)
	if !cachedBootWait(ctx, daemon, attempts, func() bool {
		_, readyErr = os.Stat(ready)
		// refuse-by-default: guards cachedBootWait -- the daemon must publish readiness before the BGP handshake.
		return readyErr == nil
	}) {
		stopManagedProcess(daemon.command, daemon.done)
		return nil, nil, fmt.Errorf("daemon for %s did not publish readiness: %w\n%s", dir, readyErr, daemon.output.String())
	}
	peer, err := atomicAggregatePolicyConnect(ctx, net.JoinHostPort(addrLoopback, s.bgpPort), netip.MustParseAddr("127.0.0.2"), 65001)
	if err != nil {
		stopManagedProcess(daemon.command, daemon.done)
		return nil, nil, fmt.Errorf("starting BGP for %s: %w\n%s", dir, err, daemon.output.String())
	}
	return daemon, peer, nil
}

func (s restoreFilterScenario) command(ctx context.Context, command string) (string, error) {
	// le-ci-dispatch: dynamic -- the call sites state the operator commands.
	return sshclient.ExecCommandRawContext(ctx, extra1Credentials(s.sshPort, "admin", addressGroupPassword), command)
}

// checkRestoreTransports gets each live PID from the plugin's runtime reply.
// The forked IRR publisher and BGP filter and the in-daemon address-group and
// firewall consumers then take part in restore.
func (s restoreFilterScenario) checkRestoreTransports(ctx context.Context, daemonPID int) error {
	// enumeration: exempt (the endpoints this scenario configures, each with the transport it must run on; not a plugin inventory)
	for _, endpoint := range []struct {
		name string
		mode string
	}{
		{restoreIRREndpoint, pluginModeExternal},
		{"bgp-filter-irr", pluginModeExternal},
		{policygroup.OwnerPlugin, pluginModeInternal},
		{"firewall-irr", pluginModeInternal},
	} {
		// le-ci-dispatch: dynamic -- the endpoint name selects the runtime process.
		out, err := s.command(ctx, "show runtime memory | limit plugin "+endpoint.name)
		if err != nil {
			return fmt.Errorf("inspect the %s plugin before restore: %w", endpoint.name, err)
		}
		var observed struct {
			Name     string `json:"plugin"`
			Mode     string `json:"process-mode"`
			PID      int    `json:"pid"`
			Fallback bool   `json:"fallback"`
		}
		if err := json.Unmarshal([]byte(out), &observed); err != nil {
			return fmt.Errorf("decode the %s plugin runtime: %w\n%s", endpoint.name, err, out)
		}
		sameProcess := observed.PID == daemonPID
		if observed.Name != endpoint.name {
			return fmt.Errorf("inspect plugin %s returned another endpoint: %s", endpoint.name, out)
		}
		if observed.Mode != endpoint.mode {
			return fmt.Errorf("plugin %s did not use %s transport: %s", endpoint.name, endpoint.mode, out)
		}
		if observed.Fallback {
			return fmt.Errorf("plugin %s did not answer runtime inspection: %s", endpoint.name, out)
		}
		if observed.PID < 1 {
			return fmt.Errorf("plugin %s did not return a live PID: %s", endpoint.name, out)
		}
		if sameProcess != (endpoint.mode == pluginModeInternal) {
			return fmt.Errorf("plugin %s did not answer from its %s process relative to daemon PID %d: %s", endpoint.name, endpoint.mode, daemonPID, out)
		}
	}
	return nil
}

func (s restoreFilterScenario) learnOnline(ctx context.Context) error {
	if err := s.waitIRR(ctx); err != nil {
		return err
	}
	// The boot worker can ask before the hub registers its DNS RPC handler.
	// The normal operator refresh seeds both answers after startup while the
	// authority is online. Restored starts never issue this command.
	var out string
	var err error
	if !Poll(ctx, addressGroupCLIAttempts, 150*time.Millisecond, func() bool {
		attempt, cancel := context.WithTimeout(ctx, addressGroupCLITimeout)
		defer cancel()
		out, err = s.command(attempt, "update policy address-group "+restoreFilterGroup)
		if err != nil {
			return false // refuse-by-default: guards Poll -- a refusal did not seed the group.
		}
		var answer struct {
			IPv4 int `json:"members-ipv4"`
			IPv6 int `json:"members-ipv6"`
		}
		if err = json.Unmarshal([]byte(out), &answer); err != nil {
			return false // refuse-by-default: guards Poll -- an unreadable answer cannot prove both families resolved.
		}
		return answer.IPv4 == 1 && answer.IPv6 == 1
	}) {
		return fmt.Errorf("refresh of %s never learned both address families: %q (%w)", restoreFilterGroup, out, err)
	}
	return nil
}

// waitIRR keeps online controls from offering their one UPDATE until the
// filter has published the learned list. An Established session can precede it.
func (s restoreFilterScenario) waitIRR(ctx context.Context) error {
	var out string
	var err error
	if !Poll(ctx, 50, 150*time.Millisecond, func() bool {
		attempt, cancel := context.WithTimeout(ctx, addressGroupCLITimeout)
		defer cancel()
		out, err = s.command(attempt, "show bgp irr")
		var answer struct {
			Entries []struct {
				ASSet  string `json:"as-set"`
				Status string `json:"status"`
				IPv4   int    `json:"ipv4-count"`
			} `json:"entries"`
		}
		if err != nil {
			return false // refuse-by-default: guards Poll -- a refusal cannot prove the filter is ready.
		}
		if err = json.Unmarshal([]byte(out), &answer); err != nil {
			return false // refuse-by-default: guards Poll -- malformed data cannot prove readiness.
		}
		for _, entry := range answer.Entries {
			if entry.ASSet == irrTestASSet && entry.Status == "ok" && entry.IPv4 == 2 {
				return true
			}
		}
		return false // refuse-by-default: guards Poll -- the expected enforced list is absent.
	}) {
		return fmt.Errorf("IRR never enforced the learned two-prefix AS-TEST list: %q (%w)", out, err)
	}
	return nil
}

func (s restoreFilterScenario) routes(ctx context.Context, peer net.Conn, permit, deny byte) error {
	// Both NLRIs in a single UPDATE have one completed filter verdict. Waiting
	// for the positive route makes the other route's absence observable.
	nlri := []byte{24, 10, 0, permit, 24, 10, 0, deny}
	if err := atomicAggregatePolicySend(peer, nlri, false, 0); err != nil {
		return err
	}
	var prefix textbuf.Buffer
	permitPrefix := prefix.Str("10.0.").Uint8(permit).Str(".0/24").String()
	denyPrefix := prefix.Str("10.0.").Uint8(deny).Str(".0/24").String()
	var out string
	var err error
	if !Poll(ctx, 50, 150*time.Millisecond, func() bool {
		attempt, cancel := context.WithTimeout(ctx, addressGroupCLITimeout)
		defer cancel()
		out, err = s.command(attempt, "show rib bgp | received")
		// refuse-by-default: guards Poll -- a failed or empty answer does not demonstrate import.
		return err == nil && strings.Contains(out, permitPrefix)
	}) {
		return fmt.Errorf("source-policy permit %s did not enter the BGP RIB; last answer: %q (%w)", permitPrefix, out, err)
	}
	if strings.Contains(out, denyPrefix) {
		return fmt.Errorf("BGP admitted destination-policy prefix %s with permit %s: %s", denyPrefix, permitPrefix, out)
	}
	return nil
}

func restoreFilterSets(ctx context.Context, addresses [2]string) error {
	v4Set, v6Set := policygroup.SetNames(restoreFilterGroup)
	masks := [2]string{"/32", "/128"}
	for family, set := range [2]string{v4Set, v6Set} {
		element := "elements = { " + addresses[family] + " }"
		elementCIDR := "elements = { " + addresses[family] + masks[family] + " }"
		var out string
		var err error
		if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
			out, err = netfilterCommandOutput(ctx, "nft", "list", "set", "inet", addressGroupTablePrefix+restoreFilterTable, set)
			// refuse-by-default: guards Poll -- a failed nft read cannot satisfy the required complete set.
			if err != nil {
				return false
			}
			normalized := strings.Join(strings.Fields(out), " ")
			return strings.Contains(normalized, element) || strings.Contains(normalized, elementCIDR)
		}) {
			return fmt.Errorf("kernel set %s must contain exactly %s; last read: %q (%w)", set, addresses[family], out, err)
		}
	}
	rules, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", addressGroupTablePrefix+restoreFilterTable)
	if err != nil {
		return err
	}
	for _, match := range []string{"ip saddr @" + v4Set, "ip6 saddr @" + v6Set} {
		if !strings.Contains(rules, match) {
			return fmt.Errorf("kernel rules do not match %q: %s", match, rules)
		}
	}
	return nil
}

func restoreFilterIRRSets(ctx context.Context, first, second, last string) error {
	// nft can show intervals as prefixes or ranges. Require exactly the two
	// original /24s or their equivalent interval, never a set containing both
	// the old and new addresses.
	wantV4 := []string{
		first + "/24, " + second + "/24",
		first + "/23",
		first + "-" + last,
		first + "-" + strings.TrimSuffix(first, ".0") + ".255, " + second + "-" + last,
	}
	var rules string
	var err error
	if !Poll(ctx, addressGroupPollAttempts, netfilterPollDelay, func() bool {
		rules, err = netfilterCommandOutput(ctx, "nft", "-n", "list", "table", "inet", addressGroupTablePrefix+restoreFilterTable)
		// refuse-by-default: guards Poll -- the same table must contain both IRR sets and the rules that use them.
		if err != nil {
			return false
		}
		normalized := strings.ReplaceAll(strings.Join(strings.Fields(rules), " "), `"`, "")
		if !strings.Contains(normalized, "ip saddr @irr_v4_AS-TEST") {
			return false
		}
		if !strings.Contains(normalized, "ip6 saddr @irr_v6_AS-TEST") {
			return false
		}
		if !restoreFilterIRRElements(normalized, "irr_v6_AS-TEST", []string{"2001:db8::/32", "2001:db8::-2001:db8:ffff:ffff:ffff:ffff:ffff:ffff"}) {
			return false
		}
		return restoreFilterIRRElements(normalized, "irr_v4_AS-TEST", wantV4)
	}) {
		return fmt.Errorf("kernel AS-TEST sets or rules differ from %s/24, %s/24 and 2001:db8::/32: %q (%w)", first, second, rules, err)
	}
	return nil
}

func restoreFilterIRRElements(table, set string, expected []string) bool {
	_, body, found := strings.Cut(table, "set "+set+" {")
	if !found {
		return false
	}
	body, _, _ = strings.Cut(body, "}")
	_, body, found = strings.Cut(body, "elements = { ")
	if !found {
		return false
	}
	for _, elements := range expected {
		if strings.TrimSpace(body) == elements {
			return true
		}
	}
	return false
}

// restoreFilterCheckReceipt verifies the merged policy and one hookless
// generation in the same kernel ruleset read while the daemon still runs.
func restoreFilterCheckReceipt(ctx context.Context) error {
	// The guest's static nft is built without JSON.
	out, err := netfilterCommandOutput(ctx, "nft", "-n", "list", "ruleset")
	if err != nil {
		return fmt.Errorf("read the installed ruleset and restore receipt: %w", err)
	}
	policyTable := addressGroupTablePrefix + restoreFilterTable
	policy, found := restoreFilterNFTTable(out, policyTable)
	if !found {
		return fmt.Errorf("kernel ruleset lacks the merged policy table %s: %s", policyTable, out)
	}
	receipt, found := restoreFilterNFTTable(out, restoreReceiptName)
	if !found {
		return fmt.Errorf("kernel ruleset lacks the restore receipt table: %s", out)
	}
	generations := 0
	for line := range strings.Lines(receipt) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "type" && fields[2] == "hook" {
			return fmt.Errorf("restore receipt unexpectedly has a base chain: %s", line)
		}
		if len(fields) >= 2 && fields[0] == "chain" && strings.HasPrefix(fields[1], "generation_") {
			generations++
		}
	}
	if generations != 1 {
		return fmt.Errorf("kernel ruleset has %d restore generations, want one: %s", generations, receipt)
	}
	policy = strings.ReplaceAll(strings.Join(strings.Fields(policy), " "), `"`, "")
	v4Set, v6Set := policygroup.SetNames(restoreFilterGroup)
	for _, set := range []string{v4Set, v6Set, "irr_v4_AS-TEST", "irr_v6_AS-TEST"} {
		if !strings.Contains(policy, "set "+set+" {") {
			return fmt.Errorf("restored table %s lacks set %s in the ruleset holding the receipt", policyTable, set)
		}
	}
	return nil
}

func restoreFilterNFTTable(ruleset, name string) (string, bool) {
	// nft prints each top-level table without indentation. Only its closing
	// brace can end the table at column one.
	_, body, found := strings.Cut("\n"+ruleset, "\ntable inet "+name+" {\n")
	if !found {
		return "", false
	}
	body, _, found = strings.Cut(body, "\n}")
	return body, found
}

func restoreFilterSentinel(dir, want string) error {
	store, err := storage.OpenTree(filepath.Join(dir, storageTreeName), false)
	if err != nil {
		return err
	}
	defer store.Close() //nolint:errcheck // Read-only comparison.
	got, err := store.ReadKey(restoreFilterKey)
	if want == "" && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if string(got) != want {
		return fmt.Errorf("the target's unrelated record is %q, want %q", got, want)
	}
	return nil
}

func restoreFilterDNS(server *dnsmock.Server, addresses [2]string) {
	server.Set(restoreFilterName, mdns.TypeA, dnsmock.Answer{TTL: 3600, Addresses: []netip.Addr{netip.MustParseAddr(addresses[0])}})
	server.Set(restoreFilterName, mdns.TypeAAAA, dnsmock.Answer{TTL: 3600, Addresses: []netip.Addr{netip.MustParseAddr(addresses[1])}})
}

// restoreFilterIRR answers the actual !i/!a4/!a6 requests with independent A and
// B datasets under the same AS-SET. The caller MUST call the returned stop
// function to close the listener and join the worker before restore.
func restoreFilterIRR(ctx context.Context, port string, target *atomic.Bool) (func(), error) {
	listen := &net.ListenConfig{}
	listener, err := listen.Listen(ctx, "tcp4", net.JoinHostPort(addrLoopback, port))
	if err != nil {
		return nil, err
	}
	stopped := make(chan struct{})
	go serveRestoreFilterIRR(listener, target, stopped)
	return func() {
		_ = listener.Close() //nolint:errcheck // Stops Accept and releases the port.
		<-stopped
	}, nil
}

// serveRestoreFilterIRR owns the bounded query from accept through close. It
// signals stopped after the last accepted query and the listener have closed.
func serveRestoreFilterIRR(listener net.Listener, target *atomic.Bool, stopped chan<- struct{}) {
	defer close(stopped)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		restoreFilterIRRQuery(conn, target.Load())
	}
}

func restoreFilterIRRQuery(conn net.Conn, target bool) {
	defer conn.Close() //nolint:errcheck // The fixture owns this connection.
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return
	}
	query, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return
	}
	response := "D\n"
	switch strings.TrimSpace(query) {
	case "!iAS-TEST":
		response = "A1\nAS65001\nC\n"
	case "!a4AS-TEST":
		response = "A2\n10.0.0.0/24 10.0.1.0/24\nC\n"
		if target {
			response = "A2\n10.0.2.0/24 10.0.3.0/24\nC\n"
		}
	case "!a6AS-TEST":
		response = "A1\n2001:db8::/32\nC\n"
	}
	_, _ = io.WriteString(conn, response) //nolint:errcheck // A client that abandons the fixture connection needs no reply.
}

func (s restoreFilterScenario) config() string {
	var bgpIRRPlacement, publisher, irrTerm string
	if s.forkedIRR {
		bgpIRRPlacement = " process separate;"
		publisher = "\n\tendpoint " + restoreIRREndpoint + " { internal irr; process separate; }"
		irrTerm = `
			term allow-restored-irr {
				when { source-as-set AS-TEST; }
				then { accept; }
			}`
	}
	var config textbuf.Buffer
	config.Str(`bus {
	endpoint bgp-filter-irr { internal bgp-filter-irr;`).Str(bgpIRRPlacement).Str(` }
	endpoint bgp-rib { internal bgp-rib; }`).Str(publisher).Str(`
}
system {
	authentication { user admin { password "`).Str(extra1AdminHash).Str(`"; } }
	name-server 127.0.0.1 { source-address auto; }
	dns { resolv-conf-path ""; }
	irr { server 127.0.0.1:`).Str(s.irrPort).Str(`; source-address auto; refresh-interval 3600; }
}
environment {
	ssh { enabled true; server main { ip 127.0.0.1; port `).Str(s.sshPort).Str(`; } }
}
bgp {
	router-id 1.2.3.4;
	peer input {
		connection {
			local { ip 127.0.0.1; port `).Str(s.bgpPort).Str(`; }
			remote { ip 127.0.0.2; connect false; }
		}
		session {
			asn { local 65000; remote 65001; }
			family { ipv4/unicast { prefix { maximum 1000; } } }
			irr { as-set AS-TEST; }
		}
		filter {
			import { filters [ bgp-filter-irr ]; final accept; }
			export { final accept; }
		}
	}
}
policy {
	address-group `).Str(restoreFilterGroup).Str(" { dns [ ").Str(restoreFilterName).Str(` ]; ttl-floor 3600; }
}
firewall {
	backend kernel;
	table `).Str(restoreFilterTable).Str(` {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term allow-restored-dns {
				when { source-address @`).Str(restoreFilterGroup).Str(`; }
				then { accept; }
			}`).Str(irrTerm).Str(`
		}
	}
}
`)
	return config.String()
}
