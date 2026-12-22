// Design: docs/architecture/fib/fib-depth-4-srv6.md -- FIB RIB event, SRv6, and SysRIB functional fixtures

package fixture

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func fibRIBEvent07(ctx context.Context, p *sdk.Plugin) error {
	if status := done07(ctx, p, "show rib | limit protocol bgp | status").status; status != statusDone {
		return fmt.Errorf("rib plugin did not become ready: status=%s", status)
	}
	if result := command07(ctx, p, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.0.0/24 origin igp"); result.status != statusDone {
		return fmt.Errorf("inject-route: status=%s error=%w", result.status, result.err)
	}
	result := command07(ctx, p, "show rib | limit protocol bgp | best")
	if result.status != statusDone {
		return fmt.Errorf("show-best: status=%s error=%w", result.status, result.err)
	}
	found := false
	for _, row := range array07(object07(result.data)["routes"]) {
		found = found || object07(row)["prefix"] == "10.10.0.0/24"
	}
	if !found {
		return fmt.Errorf("best-path-visible: 10.10.0.0/24 not in output: %s", text07(result.data))
	}
	return waitEOR07(ctx, p, 1)
}

// The addresses of the SRv6 kernel scenario. Its setup puts the network of each
// gateway on one dummy link, so the kernel accepts both routes.
const (
	srv6Link07         = "zesrv6"
	srv6Address07      = "fc00::2/64"
	srv6PlainAddress07 = "192.168.1.2/24"
	srv6Prefix07       = "2001:db8:100::/48"
	srv6PlainPrefix07  = "10.0.0.0/24"
)

// srv6Step07 is one system-RIB change and what the kernel must then hold for
// its prefix.
type srv6Step07 struct {
	command string
	prefix  string
	// wants lists the words of the one kernel entry. With none, the kernel must
	// hold no entry for the prefix.
	wants []string
	// refuses is a word the entry must not hold, "" for none.
	refuses string
}

// fibSRv6Kernel07 proves at the kernel that a system-RIB change with an SRv6
// SID installs one route encapsulated toward the SID, that its withdrawal
// removes the route, and that a change without a SID installs a plain route.
// The kernel is read after each step, because the command answers when the
// change is delivered and says nothing about the route.
func fibSRv6Kernel07(ctx context.Context, p *sdk.Plugin) error {
	steps := []srv6Step07{
		{
			command: "request fakefib emit add ipv6/unicast 2001:db8:100::/48 tableid 254 nexthop fc00::1 srv6-sid 2001:db8::1",
			prefix:  srv6Prefix07,
			wants:   []string{" encap seg6 ", " [ 2001:db8::1 ] ", " via fc00::1 ", " proto 250 "},
		},
		{
			command: "request fakefib emit withdraw ipv6/unicast 2001:db8:100::/48 tableid 254",
			prefix:  srv6Prefix07,
		},
		{
			command: "request fakefib emit add ipv4/unicast 10.0.0.0/24 tableid 254 nexthop 192.168.1.1",
			prefix:  srv6PlainPrefix07,
			wants:   []string{" via 192.168.1.1 ", " proto 250 "},
			refuses: " encap ",
		},
	}
	for _, step := range steps {
		result := command07(ctx, p, step.command)
		if result.status != statusDone {
			return fmt.Errorf("%s: status=%s error=%w", step.command, result.status, result.err)
		}
		var held []string
		var readErr error
		matched := Poll(ctx, kernelPolls, 100*time.Millisecond, func() bool {
			held, readErr = kernelRoutes07(ctx, step.prefix)
			return readErr == nil && step.heldBy(held)
		})
		if readErr != nil {
			return fmt.Errorf("after %q: read the kernel routes for %s: %w", step.command, step.prefix, readErr)
		}
		if !matched {
			return fmt.Errorf("after %q: the kernel holds %q for %s, want one entry with %q and without %q (no entry when no word is listed)",
				step.command, held, step.prefix, step.wants, step.refuses)
		}
		if len(held) == 0 {
			fmt.Fprintln(os.Stderr, "OK: kernel holds no "+step.prefix)
			continue
		}
		fmt.Fprintln(os.Stderr, "OK: kernel holds "+held[0])
	}
	return waitEOR07(ctx, p, 1)
}

// heldBy reports whether the kernel entries are what the step requires.
func (s srv6Step07) heldBy(held []string) bool {
	if len(s.wants) == 0 {
		return len(held) == 0
	}
	if len(held) != 1 {
		return false
	}
	for _, want := range s.wants {
		if !strings.Contains(held[0], want) {
			return false
		}
	}
	return s.refuses == "" || !strings.Contains(held[0], s.refuses)
}

// kernelRoutes07 returns every kernel entry for exactly prefix across all
// tables, as kernelEntries does, and also reads an IPv6 prefix. A read that
// fails is an error and never an empty answer, because the SRv6 scenario reads
// an empty answer as a withdrawn route.
func kernelRoutes07(ctx context.Context, prefix string) ([]string, error) {
	family := "-4"
	if strings.Contains(prefix, ":") {
		family = "-6"
	}
	out, err := netfilterCommandOutput(ctx, "ip", family, "-N", "route", "show", "table", "all", "exact", prefix)
	if err != nil {
		return nil, err
	}
	var entries []string
	for line := range strings.SplitSeq(out, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			entries = append(entries, strings.Join(fields, " ")+" ")
		}
	}
	return entries, nil
}

func fibSysRIB07(ctx context.Context, p *sdk.Plugin) error {
	if status := done07(ctx, p, "show rib | limit protocol bgp | status").status; status != statusDone {
		return fmt.Errorf("rib plugin did not become ready: status=%s", status)
	}
	if result := command07(ctx, p, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.20.0.0/24 origin igp"); result.status != statusDone {
		return fmt.Errorf("inject-route: status=%s error=%w", result.status, result.err)
	}
	var last error
	if Poll(ctx, 20, 250*time.Millisecond, func() bool {
		held, err := ribHolds(ctx, p, prefixTenTwenty)
		last = err
		return held
	}) {
		return waitEOR07(ctx, p, 1)
	}
	if last != nil {
		return fmt.Errorf("10.20.0.0/24 not in system RIB: %w", last)
	}
	return fmt.Errorf("10.20.0.0/24 not in system RIB (%s)", cmdShowRIBBest)
}

func fibTable07(ctx context.Context, p *sdk.Plugin) error {
	result := command07(ctx, p, "request fakefib emit add ipv4/unicast 10.0.0.0/24 nexthop 192.168.1.1 tableid 1001")
	if result.status != statusDone {
		return fmt.Errorf("fakefib table-id emit: status=%s error=%w", result.status, result.err)
	}
	result = until07(ctx, p, "show metrics values", 40, 250*time.Millisecond, func(result commandResult07) bool {
		return result.status == statusDone && fibTableProcessed07(metricsText07(result.data))
	})
	if result.status != statusDone || !fibTableProcessed07(metricsText07(result.data)) {
		return fmt.Errorf("fib-kernel did not report table-id route processing: status=%s error=%w data=%s", result.status, result.err, text07(result.data))
	}
	fmt.Fprintln(os.Stderr, "OK: fib-kernel processed the table-id route")
	return waitEOR07(ctx, p, 1)
}

// fibTableProcessed07 reports whether fib-kernel accounted for the table-id
// route the scenario emitted. A backend that programs rich routes counts an
// install, and a backend that refuses them counts an add error, so the two
// counters are the same fact on two platforms: the sysrib best-change reached
// processEvent. The counters are read as values because a retry can take
// either above one.
func fibTableProcessed07(metrics string) bool {
	if installs, ok := counter07(metrics, "ze_fibkernel_route_installs_total"); ok && installs >= 1 {
		return true
	}
	failures, ok := counter07(metrics, `ze_fibkernel_errors_total{operation="add"}`)
	return ok && failures >= 1
}

const fibVPPConfig07 = `environment {
}

bgp {
	router-id 10.0.0.1;
	session { asn { local 65533; } }
}

vpp {
	enabled false;
}

interface {
	backend vpp;
}

fib {
%s	vpp {
		enabled true;
	}
}
`

func runZePatterns07(ctx context.Context, config string, env, required []string) error {
	cmd := exec.CommandContext(ctx, "ze", "-")
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader(config)
	stderr, stderrWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stderr = stderrWriter
	if err := cmd.Start(); err != nil {
		stderr.Close()       //nolint:errcheck // the start failure below is the error worth reporting
		stderrWriter.Close() //nolint:errcheck // the start failure below is the error worth reporting
		return err
	}
	stderrWriter.Close() //nolint:errcheck // child owns its duplicate
	defer stderr.Close() //nolint:errcheck // the fixture is exiting, so a close failure changes no assertion

	observed := make(chan string, len(required))
	scanErr := make(chan error, 1)
	go func() {
		// Each pattern is reported ONCE. A pattern can match many lines --
		// subsystem=fib.kernel matches most of them -- and the send used to
		// drop on a full channel, so duplicates of one pattern filled the
		// buffer and a DIFFERENT pattern's only line was discarded in silence.
		// The reader then hit its deadline and reported that pattern missing,
		// which is how a log line that did arrive was read as one that never
		// came. Reporting once bounds the sends by len(required), which is the
		// buffer, so the send never blocks and nothing is dropped.
		sent := make(map[string]bool, len(required))
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			fmt.Fprintln(os.Stderr, line)
			for _, pattern := range required {
				if sent[pattern] || !strings.Contains(line, pattern) {
					continue
				}
				sent[pattern] = true
				observed <- pattern
			}
		}
		scanErr <- scanner.Err()
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	seen := make(map[string]bool, len(required))
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for len(seen) < len(required) {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-exited //nolint:errcheck // The canceled context is the error returned.
			return ctx.Err()
		case <-deadline.C:
			_ = cmd.Process.Signal(syscall.SIGTERM)
			<-exited //nolint:errcheck // The missing patterns are the error returned.
			return fmt.Errorf("missing required lifecycle patterns: %v", missing07(required, seen))
		case err := <-exited:
			return fmt.Errorf("ze exited before required lifecycle patterns %v: %w", missing07(required, seen), err)
		case pattern := <-observed:
			seen[pattern] = true
		}
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited: //nolint:errcheck // This stops the daemon; only its exit matters.
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-exited //nolint:errcheck // This stops the daemon; only its exit matters.
	}
	return <-scanErr
}

func missing07(required []string, seen map[string]bool) []string {
	var missing []string
	for _, pattern := range required {
		if !seen[pattern] {
			missing = append(missing, pattern)
		}
	}
	return missing
}

// fibVPPRefused07 is the line fib-vpp logs from OnStarted when no VPP
// connector exists: it subscribed to best-change, then refused to build a
// writer, because a writer with no VPP behind it would report every route as
// installed while VPP holds none. Seeing it proves the plugin auto-loaded and
// reached its start path.
const fibVPPRefused07 = "fib-vpp: no route is programmed into VPP"

func fibVPPLoad07(ctx context.Context, _ []string) error {
	return runZePatterns07(ctx, fmt.Sprintf(fibVPPConfig07, ""), []string{"ze.log.fib.vpp=debug", "ze.log.vpp=info"}, []string{fibVPPRefused07})
}

func fibVPPCoexist07(ctx context.Context, _ []string) error {
	return runZePatterns07(ctx, fmt.Sprintf(fibVPPConfig07, "\tkernel {\n\t}\n"), []string{"ze.log.fib.vpp=debug", "ze.log.fib.kernel=debug", "ze.log.vpp=info"}, []string{fibVPPRefused07, "subsystem=fib.kernel"})
}
