// Design: docs/architecture/bgp/filter-irr.md -- IRR filter and FIB coexistence functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	observers := map[string]ObserverScenario{
		"plugin/fib-rib-event":                             fibRIBEvent07,
		"plugin/fib-srv6-kernel":                           fibSRv6Kernel07,
		"plugin/fib-sysrib":                                fibSysRIB07,
		"plugin/fib-table":                                 fibTable07,
		"plugin/filter-family-export-flowspec":             filterFamilyExportFlowSpec07,
		"plugin/filter-family-import-remove":               waitForPeerUpdate07(),
		"plugin/filter-family-import-teardown":             waitForPeerUpdate07(),
		"plugin/filter-irr-fail":                           filterIRRFail07,
		"plugin/filter-irr-update":                         filterIRRUpdate07,
		"plugin/firewall-global-options":                   firewallGlobalOptions07,
		"plugin/firewall-irr-cold-cache-recovers":          firewallIRRColdCache07,
		"plugin/firewall-irr-commit":                       firewallIRRCommit07,
		"plugin/firewall-irr-empty-answer-keeps-last-good": firewallIRREmptyAnswer07,
		"plugin/firewall-irr-iface-commit":                 firewallIRRIfaceCommit07,
		"plugin/firewall-irr-iface-no-blackhole":           firewallIRRIfaceNoBlackhole07,
		"plugin/firewall-irr-iface-reject":                 firewallIRRRefusedCommit07("irr_iface", "nothing is stored for as-set AS-MISSING"),
		"plugin/firewall-irr-refresh":                      firewallIRRRefresh07,
		"plugin/firewall-irr-reject":                       firewallIRRRefusedCommit07("wan", "nothing is stored for AS99999"),
		"plugin/firewall-irr-show":                         firewallIRRShow07,
		"plugin/firewall-irr-table-term-commit":            firewallIRRTableTermCommit07,
		"plugin/firewall-irr-table-term-uncached-reject":   firewallIRRRefusedCommit07("wan", "nothing is stored for as-set AS-MISSING"),
		"plugin/firewall-irr-update":                       firewallIRRUpdate07,
		"plugin/flowspec-announce":                         flowSpecAnnounce07,
		"plugin/flowspec-fw-legacy-table-removed":          flowSpecLegacyTable07,
		"plugin/flowspec-fw-withdraw-removes-table":        flowSpecWithdrawTable07,
		"plugin/flowspec-fw-withdraw":                      flowSpecWithdraw07,
	}
	for name, scenario := range observers {
		n, s := name, scenario
		Register(n, func(ctx context.Context, _ []string) error {
			return Observe(ctx, n, &sdk.Registration{}, s)
		}, StopsDaemon)
	}
	Register("plugin/fib-srv6-kernel-setup", staticSetup(srv6Link07, srv6PlainAddress07, srv6Address07))
	Register("plugin/filter-irr", filterIRRDecision07, StopsDaemon)
	Register("plugin/filter-irr-readmit", filterIRRReadmit07, StopsDaemon)
	Register("plugin/filter-wire-irr-unresolved", filterIRRUnresolved07, StopsDaemon)
	Register("plugin/fib-vpp-coexist-with-fib-kernel", fibVPPCoexist07)
	Register("plugin/fib-vpp-plugin-load", fibVPPLoad07)
	Register("plugin/firewall-metrics-registered", firewallMetrics07)
	Register("plugin/flowspec-fw-protocol-sctp", flowSpecSCTP07)
	Register("plugin/flowspec-fw-untranslatable-keeps-others", flowSpecUntranslatable07)
	Register("plugin/firewall-irr-table-term-commit/reload", func(ctx context.Context, _ []string) error {
		return reloadFirewallIRR07(ctx, "observer.fetched")
	})
	// Each refused-commit test swaps in its config once the observer is ready.
	for _, name := range []string{
		"plugin/firewall-irr-iface-reject",
		"plugin/firewall-irr-reject",
		"plugin/firewall-irr-table-term-uncached-reject",
	} {
		Register(name+"/reload", func(ctx context.Context, _ []string) error {
			return reloadFirewallIRR07(ctx, "observer.ready")
		})
	}
	Register("plugin/flowspec-fw-legacy-table-removed/seed", flowSpecLegacySeed07)
}

type commandResult07 struct {
	status string
	data   any
	err    error
}

func command07(ctx context.Context, p *sdk.Plugin, command string) commandResult07 {
	var data any
	status, err := Dispatch(ctx, p, command, &data)
	return commandResult07{status: status, data: data, err: err}
}

// sendCommand07 runs one command and sends its answer to answers, which MUST have
// room for it. It ends with the command, which ctx bounds.
func sendCommand07(ctx context.Context, p *sdk.Plugin, command string, answers chan<- commandResult07) {
	answers <- command07(ctx, p, command)
}

func until07(ctx context.Context, p *sdk.Plugin, command string, attempts int, delay time.Duration, accept func(commandResult07) bool) commandResult07 {
	var result commandResult07
	Poll(ctx, attempts, delay, func() bool {
		result = command07(ctx, p, command)
		return accept(result)
	})
	return result
}

func done07(ctx context.Context, p *sdk.Plugin, command string) commandResult07 {
	return until07(ctx, p, command, 20, 250*time.Millisecond, func(r commandResult07) bool { return r.status == statusDone })
}

func object07(value any) map[string]any {
	if value == nil {
		return nil
	}
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return nil
}

func array07(value any) []any {
	if rows, ok := value.([]any); ok {
		return rows
	}
	return nil
}

func number07(value any) int {
	switch value := value.(type) {
	case float64:
		return int(value)
	case int:
		return value
	case json.Number:
		n, _ := value.Int64()
		return int(n)
	default:
		return 0
	}
}

func text07(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// metricsText07 returns the Prometheus exposition text an answer to "show
// metrics values" carries in its "metrics" field. The field has to be read
// out: text07 JSON-encodes the whole answer, so every quote inside the
// exposition comes back escaped and a selector written as ze_x{y="z"} matches
// nothing.
func metricsText07(value any) string {
	text, _ := object07(value)["metrics"].(string)
	return text
}

// counter07 returns the value of one series in Prometheus exposition text. The
// selector is the series name with its label set, exactly as the exposition
// prints it. The second result is false when the text carries no such series,
// so an absent series never reads as a count of zero.
func counter07(text, selector string) (float64, bool) {
	for line := range strings.SplitSeq(text, "\n") {
		series, value, split := strings.Cut(strings.TrimSpace(line), " ")
		if !split {
			continue
		}
		if series != selector {
			continue
		}
		count, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0, false
		}
		return count, true
	}
	return 0, false
}

func waitEOR07(ctx context.Context, p *sdk.Plugin, expected int) error {
	result := until07(ctx, p, "show bgp peer", 40, 250*time.Millisecond, func(r commandResult07) bool {
		peers := array07(r.data)
		ready := 0
		for _, value := range peers {
			if number07(object07(value)["eor-sent"]) >= 1 {
				ready++
			}
		}
		return r.status == statusDone && ready >= expected
	})
	if result.status != statusDone {
		if result.err != nil {
			return fmt.Errorf("initial-sync End-of-RIB did not reach %d peer(s): status=%s error=%w", expected, result.status, result.err)
		}
		return fmt.Errorf("initial-sync End-of-RIB did not reach %d peer(s): status=%s error=<nil>", expected, result.status)
	}
	peers := array07(result.data)
	ready := 0
	for _, value := range peers {
		if number07(object07(value)["eor-sent"]) >= 1 {
			ready++
		}
	}
	if ready < expected {
		return fmt.Errorf("initial-sync End-of-RIB reached %d peer(s), want %d", ready, expected)
	}
	return nil
}

func peerRow07(ctx context.Context, p *sdk.Plugin, address string) (map[string]any, error) {
	result := command07(ctx, p, "show bgp peer | limit ip "+address)
	if result.status != statusDone {
		if result.err != nil {
			return nil, fmt.Errorf("show peer %s: status=%s error=%w", address, result.status, result.err)
		}
		return nil, fmt.Errorf("show peer %s: status=%s error=<nil>", address, result.status)
	}
	// The piped form answers its rows in the data/pipe envelope.
	rows, err := bgpPeerRowsOf(result.data)
	if err != nil {
		return nil, fmt.Errorf("show peer %s: %w", address, err)
	}
	for _, row := range rows {
		if row[fieldAddress] == address {
			return row, nil
		}
	}
	return nil, fmt.Errorf("show peer %s returned no peer row", address)
}

func quiesce07(ctx context.Context, p *sdk.Plugin) error {
	result := command07(ctx, p, "request quiesce")
	if result.status != statusDone {
		if result.err != nil {
			return fmt.Errorf("quiesce: status=%s error=%w", result.status, result.err)
		}
		return fmt.Errorf("quiesce: status=%s error=<nil>", result.status)
	}
	return nil
}

func waitForPeerUpdate07() ObserverScenario {
	return func(ctx context.Context, p *sdk.Plugin) error {
		processed := func(value any) bool {
			row := object07(value)
			return number07(row["connections-established"]) >= 1 &&
				(number07(row["updates-received"]) >= 1 || number07(row["connections-dropped"]) >= 1)
		}
		result := until07(ctx, p, "show bgp peer", 40, 125*time.Millisecond, func(result commandResult07) bool {
			return slices.ContainsFunc(array07(result.data), processed) && result.status == statusDone
		})
		if slices.ContainsFunc(array07(result.data), processed) {
			return nil
		}
		return fmt.Errorf("peer UPDATE was not processed: status=%s data=%s error=%w", result.status, text07(result.data), result.err)
	}
}

func waitDaemon07(ctx context.Context) (int, error) {
	var pid int
	if !Poll(ctx, 400, 50*time.Millisecond, func() bool {
		if _, err := os.Stat("daemon.ready"); err != nil {
			return false
		}
		raw, err := os.ReadFile("daemon.pid")
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil
	}) {
		return 0, errors.New("daemon.pid/ready never appeared")
	}
	return pid, nil
}

func terminate07(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return process.Signal(syscall.SIGTERM)
}

func fetch07(ctx context.Context, port string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/metrics", http.NoBody)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close() //nolint:errcheck // the body is read
	body, err := io.ReadAll(response.Body)
	return string(body), err
}
