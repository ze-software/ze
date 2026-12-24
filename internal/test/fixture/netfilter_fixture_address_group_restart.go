// Design: docs/architecture/address-group-owner.md -- a start asks only for the DNS answers that expired.
// Related: netfilter_fixture_address_group.go -- the DNS stub and kernel read-back this driver shares.
// Related: plugin_shell_extra_1.go -- extra1StartDaemon, the daemon launcher it starts twice.
// Related: register_address_group.go -- where its name is registered.

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	dnsmock "github.com/ze-software/ze/internal/test/mock/dns"
)

const (
	// The two groups of the restart scenario. alpha's floor is an hour, so
	// both of its families carry a stored expiry an hour out whatever TTL the
	// stub's empty AAAA answer reports. zulu's floor is one second, so its
	// stored answer has expired by the time the daemon starts again. alpha
	// sorts before zulu (lessSchedUnit, internal/plugins/addressgroup/
	// schedule.go), so a start that made every unit due would ask for alpha
	// first, before the zulu answer this driver waits for.
	addressGroupRestartLong      = "alpha"
	addressGroupRestartLongName  = "alpha.example.test"
	addressGroupRestartShort     = "zulu"
	addressGroupRestartShortName = "zulu.example.test"

	// What each name answers before the restart, and after it. An address
	// from the second pair in a set says the name was asked again.
	addressGroupRestartLongFirst   = "203.0.113.20"
	addressGroupRestartLongSecond  = "203.0.113.29"
	addressGroupRestartShortFirst  = "198.51.100.20"
	addressGroupRestartShortSecond = "198.51.100.29"

	// addressGroupRestartLongTTL is the answer TTL alpha carries. The group
	// floor of an hour is what makes the empty AAAA family wait as long.
	addressGroupRestartLongTTL = 3600

	// addressGroupRestartTable is the scenario's table, distinct from the other
	// scenarios in the dns-stub-port-53 group.
	addressGroupRestartTable = "fw_agr"

	// addressGroupRestartPollAttempts bounds each kernel read-back that spans a
	// daemon start. At netfilterPollDelay it is twenty seconds.
	addressGroupRestartPollAttempts = 400

	// addressGroupRestartExpiry is how long zulu's stored answer is valid: its
	// ttl-floor, because the stub answers it with TTL 0.
	addressGroupRestartExpiry = time.Second
)

// addressGroupRestartConfig is the daemon config both starts read: two
// DNS-sourced policy address groups, and one firewall table whose two terms
// reference them.
func addressGroupRestartConfig() string {
	return `system {
	name-server 127.0.0.1 { source-address auto; }
	dns { resolv-conf-path ""; }
}
policy {
	address-group ` + addressGroupRestartLong + ` {
		dns [ ` + addressGroupRestartLongName + ` ];
		ttl-floor 3600;
	}
	address-group ` + addressGroupRestartShort + ` {
		dns [ ` + addressGroupRestartShortName + ` ];
		ttl-floor 1;
	}
}
firewall {
	backend kernel;
	table ` + addressGroupRestartTable + ` {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term allow-long {
				when { source-address @` + addressGroupRestartLong + `; }
				then { accept; }
			}
			term allow-short {
				when { source-address @` + addressGroupRestartShort + `; }
				then { accept; }
			}
		}
	}
}
`
}

// addressGroupQueryLog collects the stub's query log, one line per question.
// Safe for concurrent use: the stub writes from its serving goroutine while
// the driver reads.
type addressGroupQueryLog struct {
	mu    sync.Mutex
	lines bytes.Buffer
}

func (l *addressGroupQueryLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.Write(p)
}

func (l *addressGroupQueryLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.String()
}

// clear forgets every line logged so far, so the next read holds only the
// questions asked after it.
func (l *addressGroupQueryLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines.Reset()
}

// addressGroupRestartSetFor reads one group's IPv4 set out of the kernel.
func addressGroupRestartSetFor(ctx context.Context, group string) (string, error) {
	v4Set, _ := policygroup.SetNames(group)
	return netfilterCommandOutput(ctx, "nft", "list", "set", "inet",
		addressGroupTablePrefix+addressGroupRestartTable, v4Set)
}

// addressGroupRestartSetForHolds reports whether one group's IPv4 set holds address.
func addressGroupRestartSetForHolds(ctx context.Context, group, address string) bool {
	out, err := addressGroupRestartSetFor(ctx, group)
	// refuse-by-default: guards Poll -- an unreadable set cannot satisfy the positive address prerequisite; exhaustion fails the scenario.
	if err != nil {
		return false
	}
	return strings.Contains(out, address)
}

// addressGroupRestartKeepsAnswers proves a daemon start over stored DNS answers
// asks upstream only for the names whose stored answer expired, and programs
// the others from the store.
//
// The question a unit test cannot decide: does the daemon's own start (the
// handshake, OnStarted, the store read, the schedule, the worker) honor the
// expiry the previous run wrote. It starts the daemon twice over one store:
//  1. Serves DNS, starts the daemon, and waits until both sets hold the first
//     answers, which is when both are stored.
//  2. Stops the daemon and waits until its table leaves the kernel, so the
//     second start's set cannot be the first run's left behind.
//  3. Waits until zulu's stored answer has expired, then changes both
//     answers and forgets the query log.
//  4. Starts the daemon again and waits until zulu's set holds its new
//     address: zulu was asked at start.
//  5. Checks alpha's set holds its stored address and not the new one, and
//     that the stub was not asked for alpha.
func addressGroupRestartKeepsAnswers(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("address-group-restart-keeps-answers takes no arguments: %q", args)
	}
	workDir, err := filepath.Abs("restart-daemon")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		return err
	}
	configPath := filepath.Join(workDir, "restart.conf")
	if err := extra1Write(configPath, addressGroupRestartConfig()); err != nil {
		return err
	}
	// The store lives in the config directory, so both starts name the same one
	// and the second reads what the first wrote. The store selector is emptied
	// too: the runner hands a .ci without option=storage ze.test.storage=memory,
	// and a store kept in the first daemon's memory dies with it, so the second
	// start would find nothing stored.
	environment := daemonOverrides(workDir)

	server, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	defer closeAddressGroupStub(server)
	queries := &addressGroupQueryLog{}
	server.LogQueries(queries)
	addressGroupRestartAnswer(server, addressGroupRestartLongName, addressGroupRestartLongFirst, addressGroupRestartLongTTL)
	addressGroupRestartAnswer(server, addressGroupRestartShortName, addressGroupRestartShortFirst, 0)

	first, err := extra1StartDaemon(ctx, configPath, filepath.Join(workDir, "daemon1.log"), environment)
	if err != nil {
		return err
	}
	if !Poll(ctx, addressGroupRestartPollAttempts, netfilterPollDelay, func() bool {
		return addressGroupRestartSetForHolds(ctx, addressGroupRestartLong, addressGroupRestartLongFirst) &&
			addressGroupRestartSetForHolds(ctx, addressGroupRestartShort, addressGroupRestartShortFirst)
	}) {
		first.stop()
		return fmt.Errorf("the first start never programmed both groups; daemon log:\n%s", first.contents())
	}
	first.stop()
	stoppedAt := time.Now()

	var removalErr error
	if !Poll(ctx, addressGroupRestartPollAttempts, netfilterPollDelay, func() bool {
		var absent bool
		absent, removalErr = addressGroupTableAbsent(ctx, addressGroupTablePrefix+addressGroupRestartTable)
		// refuse-by-default: guards Poll -- an unreadable inventory cannot confirm table removal.
		if removalErr != nil {
			return false
		}
		return absent
	}) {
		if removalErr != nil {
			return fmt.Errorf("could not confirm the stopped daemon removed its table: %w", removalErr)
		}
		return errors.New("the stopped daemon left its table in the kernel, so the second start's set could not be told from the first's")
	}

	// zulu answered for the last time before the stop, so its stored expiry is
	// at most addressGroupRestartExpiry after stoppedAt. Waiting that out is
	// the behavior under test: the expiry is the zulu group's ttl-floor in the
	// config above.
	if remaining := time.Until(stoppedAt.Add(2 * addressGroupRestartExpiry)); remaining > 0 {
		if err := extra1Wait(ctx, remaining); err != nil {
			return err
		}
	}
	addressGroupRestartAnswer(server, addressGroupRestartLongName, addressGroupRestartLongSecond, addressGroupRestartLongTTL)
	addressGroupRestartAnswer(server, addressGroupRestartShortName, addressGroupRestartShortSecond, 0)
	queries.clear()

	second, err := extra1StartDaemon(ctx, configPath, filepath.Join(workDir, "daemon2.log"), environment)
	if err != nil {
		return err
	}
	defer second.stop()
	if !Poll(ctx, addressGroupRestartPollAttempts, netfilterPollDelay, func() bool {
		return addressGroupRestartSetForHolds(ctx, addressGroupRestartShort, addressGroupRestartShortSecond)
	}) {
		return fmt.Errorf("the second start never asked for %s, whose stored answer had expired; daemon log:\n%s",
			addressGroupRestartShortName, second.contents())
	}

	longSet, err := addressGroupRestartSetFor(ctx, addressGroupRestartLong)
	if err != nil {
		return fmt.Errorf("the second start did not program %s from its stored answer: %w", addressGroupRestartLong, err)
	}
	if !strings.Contains(longSet, addressGroupRestartLongFirst) {
		return fmt.Errorf("the second start did not program %s's stored address; the set reads:\n%s", addressGroupRestartLong, longSet)
	}
	if strings.Contains(longSet, addressGroupRestartLongSecond) {
		return fmt.Errorf("the second start asked again for %s, whose stored answer had not expired; the set reads:\n%s",
			addressGroupRestartLongName, longSet)
	}
	asked := queries.String()
	if strings.Contains(asked, addressGroupRestartLongName) {
		return fmt.Errorf("the second start queried %s, whose stored answer had not expired; queries:\n%s",
			addressGroupRestartLongName, asked)
	}
	if !strings.Contains(asked, addressGroupRestartShortName) {
		return fmt.Errorf("the query log does not show the %s query the set proves; queries:\n%s",
			addressGroupRestartShortName, asked)
	}

	// Printed only after every check above held, so the `.ci` markers cannot
	// appear on a failed run.
	var tb textbuf.Buffer
	tb.Str(longSet).Str("\nrestart-asked-for ").Str(addressGroupRestartShortName).
		Str(" not ").Str(addressGroupRestartLongName).Byte('\n')
	return tb.StdOut()
}

// addressGroupRestartAnswer makes the stub answer name with one IPv4 address
// and no IPv6 one, at ttl.
func addressGroupRestartAnswer(server *dnsmock.Server, name, address string, ttl uint32) {
	server.Set(name, mdns.TypeA, dnsmock.Answer{TTL: ttl, Addresses: []netip.Addr{netip.MustParseAddr(address)}})
	server.Set(name, mdns.TypeAAAA, dnsmock.Answer{TTL: ttl})
}
