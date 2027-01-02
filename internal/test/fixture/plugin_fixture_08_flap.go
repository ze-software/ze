// Design: docs/architecture/iface/management.md -- interface link-flap during commit functional fixture

package fixture

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	flapDevice08      = "zeflapv0"
	flapPeer08        = "zeflapv1"
	flapGateway08     = "fe80::f1a9"
	flapBaseMetric08  = 254
	flapDownMetric08  = 1278
	flapTransitions08 = 101
	flapRounds08      = 6
	// flapAttempts08 bounds the retries at the round count, which keeps the
	// NETLINK LOAD exactly what this test was designed for. Raising it to three
	// attempts per round tripled the transitions and the kernel dropped 3895
	// notifications, failing the zero-drops assertion below: the retry itself
	// became the thing under test. Same budget as the original loop, then: six
	// bursts, of which at least flapWanted08 must overlap a commit.
	flapAttempts08 = flapRounds08
	// flapWanted08 is how many rounds must genuinely overlap a commit. It keeps
	// the threshold the racy sample used, rather than raising it to every
	// round: the retries make a wanted overlap reachable, and no run has yet
	// demonstrated that six of six is achievable on a fast host, so demanding
	// it would trade a flaky test for a permanently red one.
	flapWanted08 = flapRounds08 / 2
	// flapCommitLead08 is how long the round waits for the config apply to
	// START before bursting anyway. It is a DEADLINE now, not a lead: the burst
	// fires as soon as the count of started applies moves, which says the
	// reload has reached the reconcile and is about to hold dhcpMu for as long
	// as stopping forty DHCP clients takes.
	//
	// That removes the guess this constant used to be. A fixed lead was a bet on
	// how long the transaction layer takes before iface's apply runs, and on
	// 2026-09-04 it was lost often enough that one pass overlapped a single
	// round of six where three are wanted.
	//
	// One second, the value chosen when forty DHCP clients held the lock for a
	// measured 1.1 to 3.3 s, and it is still the right value: the stop side of
	// reconcileDHCP waits on each client in turn (`DHCPClient.Stop`,
	// `internal/plugins/iface/dhcp/dhcp_linux.go`, closes the stop channel and
	// then blocks on done), and nothing has moved that work out from under the
	// lock since it was measured.
	//
	// 100 ms was tried on 2026-09-03 and produced the same "zero of six
	// overlapped" as one second did. That was not the lead. It was the fixture
	// reading the waits of the worker for zeflapv0 alone, a series that stays
	// flat through a real overlap; see blockedEvents08 for why. Do not reach for
	// this constant first when the overlap count is zero. Read whether the
	// counter can see the block at all.
	flapCommitLead08 = time.Second

	// The counter of link events, and the labels that select one count of it.
	flapEvents08    = "ze_interface_events_total"
	flapAboutLink08 = `about="link"`
	flapCoalesced08 = `result="coalesced"`
	flapQueued08    = `result="queued-while-blocked"`
	flapRepaired08  = `result="route-metric-repaired"`
)

func init() {
	Register("plugin/iface-link-flap-during-commit", func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return fmt.Errorf("usage: plugin/iface-link-flap-during-commit METRICS_PORT")
		}
		return Observe(ctx, "iface-link-flap-during-commit", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
			return ifaceLinkFlap08(ctx, p, args[0])
		})
	}, StopsDaemon)
}

func readTrimmed08(path string) (string, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// flapCarrier08 reads the device's carrier in the observer's network
// namespace. The inherited /sys mount shows the guest's original namespace,
// where this device does not exist, so the answer comes from `ip`.
func flapCarrier08(ctx context.Context) (string, bool) {
	line, _, err := runCommand08(ctx, false, "ip", "-o", "link", "show", "dev", flapDevice08)
	if err != nil {
		return "", false
	}
	return flapCarrierOf08(line)
}

// flapCarrierOf08 answers the carrier in one `ip -o link show` line, as
// /sys/class/net/<device>/carrier spells it: "1" or "0" for a device that is
// up, and no answer for one that is down or a line with no flag list.
// iproute2 prints the kernel's IFF_LOWER_UP, which is the carrier itself, as
// LOWER_UP (ip/ipaddress.c, print_link_flags).
func flapCarrierOf08(line string) (string, bool) {
	_, rest, found := strings.Cut(line, "<")
	if !found {
		return "", false
	}
	list, _, found := strings.Cut(rest, ">")
	if !found {
		return "", false
	}
	flags := strings.Split(list, ",")
	if !slices.Contains(flags, "UP") {
		return "", false
	}
	if slices.Contains(flags, "LOWER_UP") {
		return "1", true
	}
	return "0", true
}

var metricRE08 = regexp.MustCompile(`\bmetric (\d+)`)

func flapDefaultMetric08(ctx context.Context) (int, bool) {
	stdout, _, _ := runCommand08(ctx, false, "ip", "-6", "route", "show", "default", "dev", flapDevice08)
	match := metricRE08.FindStringSubmatch(stdout)
	if len(match) != 2 {
		return 0, false
	}
	value, err := strconv.Atoi(match[1])
	return value, err == nil
}

// netlinkDrops08 sums the Drops column of /proc/net/netlink: every notification
// the kernel discarded because a netlink socket's receive queue was full.
func netlinkDrops08() (int, error) {
	data, err := os.ReadFile("/proc/net/netlink")
	if err != nil {
		return 0, fmt.Errorf("read netlink socket drops: %w", err)
	}
	return sumNetlinkDrops08(string(data))
}

// sumNetlinkDrops08 sums the Drops column of a /proc/net/netlink table.
//
// It returns an error, never a sentinel, for a table it cannot read in full.
// It used to return -1 for a missing column and skip a row it could not parse,
// and every caller subtracts a baseline, so an unreadable table read as
// -1 - -1 = 0 and the zero-drops assertion passed without measuring anything.
func sumNetlinkDrops08(table string) (int, error) {
	lines := strings.Split(strings.TrimSpace(table), "\n")
	header := strings.Fields(lines[0])
	column := -1
	for i, name := range header {
		if name == "Drops" {
			column = i
		}
	}
	if column < 0 {
		return 0, fmt.Errorf("netlink socket drops: no Drops column in header %q", lines[0])
	}
	total := 0
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) <= column {
			return 0, fmt.Errorf("netlink socket drops: row has no Drops field: %q", line)
		}
		value, err := strconv.Atoi(fields[column])
		if err != nil {
			return 0, fmt.Errorf("netlink socket drops: row %q: %w", line, err)
		}
		total += value
	}
	return total, nil
}

func scrape08(ctx context.Context, port string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/metrics", http.NoBody)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close() //nolint:errcheck // the body is read
	data, err := io.ReadAll(response.Body)
	return string(data), err
}

// counterValues08 answers the value of each series of a counter that has every
// one of labels, each written as the scrape has it: result="coalesced". One name
// holds several subjects and several results, so a reader that leaves a label out
// adds up counts that have nothing to do with each other.
func counterValues08(body, metric string, labels []string) []float64 {
	pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(metric) + `(?:\{([^}]*)\})? ([0-9.e+\-]+)$`)
	var values []float64
	for _, match := range pattern.FindAllStringSubmatch(body, -1) {
		held := strings.Split(match[1], ",")
		if slices.ContainsFunc(labels, func(label string) bool { return !slices.Contains(held, label) }) {
			continue
		}
		value, err := strconv.ParseFloat(match[2], 64)
		if err == nil {
			values = append(values, value)
		}
	}
	return values
}

// totalCounter08 sums every series of a counter that has labels, and every
// series of it without them. It answers 0 for a counter that is not there.
func totalCounter08(body, metric string, labels ...string) float64 {
	total := 0.0
	for _, value := range counterValues08(body, metric, labels) {
		total += value
	}
	return total
}

// namedCounter08 is totalCounter08 for the series of one interface.
func namedCounter08(body, metric, name string, labels ...string) float64 {
	return totalCounter08(body, metric, append([]string{`interface="` + name + `"`}, labels...)...)
}

// oneCounter08 answers the one series of a counter that has labels. Ze shows each
// of them from the start, so one that is missing is an error and not a 0: the
// check that the resync repaired nothing would pass on a label nobody has.
func oneCounter08(body, metric string, labels ...string) (float64, error) {
	values := counterValues08(body, metric, labels)
	if len(values) != 1 {
		return 0, fmt.Errorf("the scrape has %d series of %s with %s, want 1", len(values), metric, strings.Join(labels, " and "))
	}
	return values[0], nil
}

// flapCounter08 reads how many link events of the flapping interface have result.
func flapCounter08(ctx context.Context, port, result string) (float64, error) {
	body, err := scrape08(ctx, port)
	if err != nil {
		return 0, err
	}
	return oneCounter08(body, flapEvents08, flapAboutLink08, `interface="`+flapDevice08+`"`, result)
}

// flapApplies08 reads how many config applies reached the DHCP and RA reconcile
// under dhcpMu. It is the counter whose absence made a red run unreadable: a
// round whose overlap count is zero is one of two very different faults, either
// the commit never reached the apply or the burst missed a window that did
// happen, and nothing distinguished them until this existed.
func flapApplies08(ctx context.Context, port string) (float64, error) {
	body, err := scrape08(ctx, port)
	if err != nil {
		return 0, err
	}
	return oneCounter08(body, "ze_daemon_applies_total", `about="interfaces"`, `result="started"`)
}

// flapBlocked08 reads whether events ARRIVED while the link worker was waiting
// for the config commit, which is the question this test actually asks.
//
// It reads the result queued-while-blocked and not worker-waited. The second
// cannot answer it at all: the worker takes dhcpMu once per drained entry, so at
// most one wait exists per contiguous hold, and the 1 Hz carrier resync usually
// takes it while the burst coalesces behind it and finds the lock free. Reading
// the waits over a window wide enough to see that resync was true in every round
// that took the lock, which made the wanted-rounds guard below unfalsifiable and
// produced four green runs that measured nothing; over a window narrow enough
// to exclude it, it read zero through a genuine hold. This counter has no
// window: the queue marks the wait, and an event pushed during it is counted
// whatever else happens, coalesced or not.
func flapBlocked08(ctx context.Context, port string) (float64, error) {
	body, err := scrape08(ctx, port)
	if err != nil {
		return 0, err
	}
	return blockedEvents08(body)
}

// blockedEvents08 adds up what was queued while the worker was blocked: for every
// interface, and for the carrier resync.
//
// The entry that meets a held lock is almost never the burst. The rate tracker
// pushes a resync every second (`pushResync`,
// `internal/component/iface/link_queue.go`). It is about no interface alone, so
// Ze counts it for itself, as about="link-resync". A commit holding dhcpMu for
// the measured 1.1 to 3.3 s is therefore met first by a resync: the worker
// blocks on THAT, the 101 transitions coalesce into one pending carrier entry
// behind it, and by the time the worker reaches that entry the commit has
// released the lock.
//
// So the count of zeflapv0 alone can read zero through a genuine overlap.
// Reading it was the defect: the run reported "0 of 3 wanted rounds overlapped"
// four times on a daemon that was holding the lock exactly as the test intended.
func blockedEvents08(body string) (float64, error) {
	resyncs, err := oneCounter08(body, "ze_daemon_events_total", `about="link-resync"`, flapQueued08)
	if err != nil {
		return 0, err
	}
	return totalCounter08(body, flapEvents08, flapAboutLink08, flapQueued08) + resyncs, nil
}

// flapDeviceQueued08 reads how many events for THIS DEVICE arrived while the
// worker was blocked. It is the count coalescing is asserted against, and it is
// per-label where flapBlocked08 is a total, because those are different facts:
// one event meeting a held lock proves the overlap, and folding needs TWO
// events for the SAME key. A round where the burst began as the hold ended has
// a real overlap and nothing to fold, and demanding coalescing of it fails the
// test for the queue doing nothing wrong. Round 5 of a run on 2026-09-04 did
// exactly that.
func flapDeviceQueued08(ctx context.Context, port string) (float64, error) {
	return flapCounter08(ctx, port, flapQueued08)
}

func flapCommit08(pid int) error {
	data, err := os.ReadFile("ze-bgp.conf")
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(data), "hostname flap-a", "hostname flap-Z")
	text = strings.ReplaceAll(text, "hostname flap-b", "hostname flap-a")
	text = strings.ReplaceAll(text, "hostname flap-Z", "hostname flap-b")
	if err := os.WriteFile("ze-bgp.conf", []byte(text), 0o600); err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGHUP)
}

func ifaceLinkFlap08(ctx context.Context, _ *sdk.Plugin, port string) error {
	defer runCommand08(context.Background(), false, "ip", "-6", "neigh", "del", flapGateway08, "dev", flapDevice08) //nolint:errcheck // best-effort cleanup
	defer runCommand08(context.Background(), false, "ip", "link", "set", flapPeer08, "up")                          //nolint:errcheck // best-effort cleanup
	if !Poll(ctx, 1000, 20*time.Millisecond, func() bool {
		_, a := net.InterfaceByName(flapDevice08)
		_, b := net.InterfaceByName(flapPeer08)
		return a == nil && b == nil
	}) {
		return fmt.Errorf("timed out waiting for %s and %s to exist", flapDevice08, flapPeer08)
	}
	for _, args := range [][]string{{ipObjectLink, ipWordSet, flapDevice08, "up"}, {ipObjectLink, ipWordSet, flapPeer08, "up"}} {
		if _, _, err := runCommand08(ctx, true, "ip", args...); err != nil {
			return err
		}
	}
	if !Poll(ctx, 1000, 20*time.Millisecond, func() bool { carrier, ok := flapCarrier08(ctx); return ok && carrier == "1" }) {
		return fmt.Errorf("timed out waiting for %s carrier to come up", flapDevice08)
	}
	if _, _, err := runCommand08(ctx, true, "ip", "-6", "neigh", "replace", flapGateway08, "lladdr", "02:00:00:00:f1:a9", "dev", flapDevice08, "router", "nud", "permanent"); err != nil {
		return err
	}
	// The route that the kernel writes for a Router Advertisement, at the metric that Ze has it
	// use. Ze takes it for a default router. It has no lifetime, and a carrier loss keeps it.
	var kernelMetric textbuf.Buffer
	kernelMetric.Uint(uint64(rtproto.DemotedRAMetric))
	if _, _, err := runCommand08(ctx, true, "ip", "-6", "route", "replace", "default", "via", flapGateway08, "dev", flapDevice08, "proto", "ra", "metric", kernelMetric.String()); err != nil {
		return err
	}
	if !Poll(ctx, 1000, 20*time.Millisecond, func() bool { metric, ok := flapDefaultMetric08(ctx); return ok && metric == flapBaseMetric08 }) {
		return fmt.Errorf("timed out waiting for default route at metric %d", flapBaseMetric08)
	}
	var batch textbuf.Buffer
	for i := range flapTransitions08 {
		state := "up"
		if i%2 == 0 {
			state = linkStateDown
		}
		fmt.Fprintf(&batch, "link set %s %s\n", flapPeer08, state)
	}
	if err := os.WriteFile("flap.batch", []byte(batch.String()), 0o600); err != nil {
		return err
	}
	// Poll, do not read once. This fixture is a PLUGIN the daemon spawns, so it
	// starts while the runner is still waiting for daemon.ready before it
	// publishes daemon.pid (runOrchestrated, internal/test/runner/runner_exec.go).
	// A single read therefore loses that race every time and reported
	// "daemon.pid unavailable" about a daemon that was starting normally. Every
	// other fixture that needs the pid polls for it (waitDaemon,
	// netfilter_fixture.go).
	var pidText string
	if !Poll(ctx, 200, 50*time.Millisecond, func() bool {
		pidText, _ = readTrimmed08("daemon.pid")
		return pidText != ""
	}) {
		return fmt.Errorf("daemon.pid unavailable")
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil {
		return err
	}
	// Say which process the commits are aimed at. This fixture is a plugin the
	// daemon spawned, so its PARENT is the daemon: a daemon.pid that disagrees
	// with the parent means every SIGHUP below went somewhere else, and the
	// commits this test is named for never happened. Cheap to print, and the
	// alternative is inferring it from a truncated log.
	fmt.Fprintf(os.Stderr, "FLAP: signaling daemon.pid=%d, parent=%d\n", pid, os.Getppid())
	dropsBefore, err := netlinkDrops08()
	if err != nil {
		return err
	}
	resyncsBefore, err := flapCounter08(ctx, port, flapRepaired08)
	if err != nil {
		return err
	}
	// A round only counts when the burst really landed while the worker was
	// blocked by the commit. That overlap is arranged by timing, so it can be
	// MISSED on a fast host where the reload finishes before the burst starts,
	// and a missed overlap means the scenario was never exercised -- not that
	// the product regressed. So a miss retries instead of failing, bounded by
	// flapAttempts08, and the daemon's own counter says whether it happened
	// rather than a route metric sampled at exactly the right instant.
	stalled := 0
	applyMisses := 0
	pressures := make([]float64, 0, flapRounds08)
	for round := range flapAttempts08 {
		pressureBefore, err := flapCounter08(ctx, port, flapCoalesced08)
		if err != nil {
			return err
		}
		appliesBefore, err := flapApplies08(ctx, port)
		if err != nil {
			return err
		}
		if err := flapCommit08(pid); err != nil {
			return err
		}
		// Wait for the apply to START rather than for a fixed lead. The counter
		// is incremented before dhcpMu is taken, so a rise says the reload has
		// reached the reconcile and is about to hold the lock for as long as
		// stopping forty DHCP clients takes. Bursting on that signal removes the
		// guess: a lead was a bet on how long the transaction layer takes before
		// iface's apply runs, and it was lost often enough that only one round
		// in six overlapped on a slower pass.
		//
		// A miss is not fatal. The poll gives up after flapCommitLead08 and the
		// burst goes anyway, so a round where the signal never arrives behaves
		// as it did before rather than failing here; the end-of-run guard is
		// what turns repeated misses red.
		if !Poll(ctx, int(flapCommitLead08/(20*time.Millisecond)), 20*time.Millisecond, func() bool {
			now, pollErr := flapApplies08(ctx, port)
			return pollErr == nil && now > appliesBefore
		}) {
			fmt.Fprintf(os.Stderr, "FLAP: round %d saw no apply within %s of the SIGHUP; bursting anyway\n", round, flapCommitLead08)
		}
		// Read the block counter HERE, immediately before the burst, not before
		// the SIGHUP. A window that opened at the commit spanned the whole lead,
		// and the reload's hold is long enough to contain a resync tick with
		// certainty, so a block recorded before the burst even existed made
		// `overlapped` true in every round that took the lock at all. That made
		// the wanted-rounds guard below unfalsifiable for the condition it
		// names. Narrowed to the burst window it can fail again.
		blockedBefore, err := flapBlocked08(ctx, port)
		if err != nil {
			return err
		}
		if _, _, err := runCommand08(ctx, true, "ip", "-force", "-batch", "flap.batch"); err != nil {
			return err
		}
		// Read the drops HERE, every round, before any assertion about what the
		// daemon did with the burst. The kernel queues or discards each
		// notification while it applies the change, so once the batch returns
		// this round's loss is final. A notification that never reached ze
		// fails every later check of the round for a reason none of them names:
		// on 2026-10-09 a 4 KiB monitor buffer failed with "the queue did not
		// fold events it held", blaming the queue for events it never received,
		// because the drops were only read after the last round.
		dropsNow, err := netlinkDrops08()
		if err != nil {
			return err
		}
		if dropped := dropsNow - dropsBefore; dropped != 0 {
			return fmt.Errorf("round %d: kernel dropped %d netlink notifications by the end of the burst", round, dropped)
		}
		blockedNow, err := flapBlocked08(ctx, port)
		if err != nil {
			return err
		}
		deviceQueued, err := flapDeviceQueued08(ctx, port)
		if err != nil {
			return err
		}
		// Whether the commit reached the interface apply. Without it the round
		// can only report that the worker was never blocked, which reads as
		// "the burst mistimed" and sent one session down a two-hour dead end on
		// 2026-09-03; a flat apply counter is a different fault with a
		// different fix.
		//
		// A flat sample here RETRIES, it does not fail the run. Reloads are
		// serialized on one channel and a round is only about 4.2 s wide, so a
		// reload slower than that lands its count in the NEXT round, and
		// failing here would abort a run for a late SIGHUP. That is the exact
		// class of defect the overlap assertion above had, fixed one commit
		// earlier, and it should not be reintroduced in a new place. The
		// end-of-run wanted-rounds guard is what turns repeated misses red.
		//
		// The counter is global with no round identity, so a rise cannot be
		// attributed to THIS round's SIGHUP: a previous round's late apply
		// satisfies it too. It is a floor, not a proof.
		appliesNow, err := flapApplies08(ctx, port)
		if err != nil {
			return err
		}
		if appliesNow <= appliesBefore {
			fmt.Fprintf(os.Stderr, "FLAP: round %d saw no config apply yet (%g); the SIGHUP has not reached the reconcile, retrying\n", round, appliesNow)
			applyMisses++
		}
		overlapped := blockedNow > blockedBefore
		if !Poll(ctx, 750, 20*time.Millisecond, func() bool { metric, ok := flapDefaultMetric08(ctx); return ok && metric == flapDownMetric08 }) {
			return fmt.Errorf("round %d: default route did not reach metric %d", round, flapDownMetric08)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1600 * time.Millisecond):
		}
		pressureNow, err := flapCounter08(ctx, port, flapCoalesced08)
		if err != nil {
			return err
		}
		pressure := pressureNow - pressureBefore
		pressures = append(pressures, pressure)
		// The coalescing assertion belongs to a round where at least two events
		// for this device met the hold, and to no other. `overlapped` reads the daemon's own
		// count of the events queued while the worker was blocked, so it says whether it was
		// ever held; a round where it was not is a round where the burst had
		// nothing to outrun, and demanding coalescing of it fails the test for
		// the scenario not happening rather than for the product regressing.
		// That is what a faster daemon met: rounds 0 to 3 overlapped and round
		// 4 did not, and the run died there instead of retrying, which is the
		// bounded-retry design the comment below already describes.
		//
		// An overlapped round with no coalescing IS a product signal and still
		// fails here: the worker was held, events arrived, and the queue did
		// not fold them. The scenario-never-built case is caught once, at the
		// end, by `stalled < flapWanted08`, which names the cause.
		// Two events for the same key had to meet the hold for the queue to have
		// anything to fold. `overlapped` alone is one event, which proves the
		// scenario and proves nothing about coalescing.
		if deviceQueued >= 2 && pressure <= 0 {
			return fmt.Errorf("round %d: worker was blocked and the coalesced counter did not move; the queue did not fold events it held", round)
		}
		// Counting is the ONLY thing the overlap gates. The rest of the round,
		// above all the recovery below, runs either way: an early `continue`
		// here skipped `ip link set <peer> up` and its polls, so a missed
		// overlap left the peer DOWN and the next burst flapped a down link.
		// Six of those made the kernel drop 1229 notifications and failed the
		// zero-drops assertion, which is the retry breaking the test rather
		// than measuring it.
		if overlapped {
			stalled++
		}
		carrier, _ := flapCarrier08(ctx)
		metric, _ := flapDefaultMetric08(ctx)
		if carrier != "0" || metric != flapDownMetric08 {
			return fmt.Errorf("round %d: carrier=%q metric=%d, want carrier 0 metric %d", round, carrier, metric, flapDownMetric08)
		}
		if _, _, err := runCommand08(ctx, true, "ip", "link", "set", flapPeer08, "up"); err != nil {
			return err
		}
		if !Poll(ctx, 1000, 20*time.Millisecond, func() bool { value, ok := flapCarrier08(ctx); return ok && value == "1" }) {
			return fmt.Errorf("round %d: carrier did not return up", round)
		}
		if !Poll(ctx, 1000, 20*time.Millisecond, func() bool { value, ok := flapDefaultMetric08(ctx); return ok && value == flapBaseMetric08 }) {
			return fmt.Errorf("round %d: route did not return to metric %d", round, flapBaseMetric08)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1600 * time.Millisecond):
		}
	}
	// The per-round read covers each burst; this one also covers the recovery
	// after the last burst, which no round read sees.
	dropsAfter, err := netlinkDrops08()
	if err != nil {
		return err
	}
	if dropped := dropsAfter - dropsBefore; dropped != 0 {
		return fmt.Errorf("kernel dropped %d netlink notifications during this run", dropped)
	}
	resyncsNow, err := flapCounter08(ctx, port, flapRepaired08)
	if err != nil {
		return err
	}
	if resyncs := resyncsNow - resyncsBefore; resyncs != 0 {
		return fmt.Errorf("carrier resync counter rose by %g, want 0: event path lost a transition", resyncs)
	}
	if applyMisses == flapAttempts08 {
		return fmt.Errorf("no round of %d saw ze_daemon_applies_total of the interfaces move: the SIGHUP never reached the interface apply, so no commit ever held the lock and the scenario could not be built", flapAttempts08)
	}
	if stalled < flapWanted08 {
		return fmt.Errorf("only %d of %d wanted rounds overlapped a commit in %d attempts: the burst kept arriving after the reload finished, so the scenario was never built (no event was queued-while-blocked)", stalled, flapWanted08, flapAttempts08)
	}
	fmt.Fprintf(os.Stderr, "OK: %d rounds of %d transitions during commits, stalled=%d, pressure=%v, resyncs=0\n", flapRounds08, flapTransitions08, stalled, pressures)
	return nil
}
