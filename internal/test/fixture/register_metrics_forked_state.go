// Design: docs/plugin-development/metrics.md -- a plugin run in its own process
// Related: register_metrics_forked.go -- the same route for a metric outside the subjects
// Related: plugin_fixture_restart_generation.go -- countGeneration

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/metrics-forked-state", metricsForkedState)
	Register("plugin/metrics-forked-state-observer", metricsForkedStateObserver, StopsDaemon)
}

// The files by which the observer tells the plugin what to do next. They lie in
// the directory of the test, where the daemon starts both.
const (
	metricsStateGenerations = "metrics-forked-state.generations"
	metricsStateDie         = "metrics-forked-state.die"
	metricsStateSpeak       = "metrics-forked-state.speak"

	metricsStatePoll     = 100 * time.Millisecond
	metricsStateAttempts = 200
)

const (
	probeStateUp sdk.SubjectState = iota
	probeStateNotConfigured
	probeStateUnreadable
)

// The words that the observer reads, and that the plugin declares.
const (
	probeUpWord            = "up"
	probeNotConfiguredWord = "not-configured"
	probeUnreadableWord    = "unreadable"

	probeParis = "paris" // It is there from the first process to the last.
	probeLyon  = "lyon"  // The second process no longer has it.
	probeNice  = "nice"  // It does not use the subject.

	probeStateName  = "ze_fixture_probe_state"
	probeEventsName = "ze_fixture_probe_events_total"
)

var errParisAbsent = errors.New("a reading has no line of paris, which never left")

// metricsForkedState is a plugin of another program with a subject. Its first
// process has paris and lyon, which are on, and nice, which is off. It counts 3
// events of paris and kills itself when the observer says so. Its second process
// says nothing before the observer lets it. Then it has no lyon any more, and
// counts 2 events of paris.
func metricsForkedState(ctx context.Context, _ []string) error {
	registration := failurePolicyRegistration(sdk.FailureRestart)
	if declared, err := answerQuery(registration); declared {
		return err
	}
	plugin, err := newObserver("metrics-forked-state")
	if err != nil {
		return fmt.Errorf("connect metrics-forked-state: %w", err)
	}
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error
	if err := plugin.SetMetricsInterval(forkedMetricInterval); err != nil {
		return fmt.Errorf("set metrics interval: %w", err)
	}
	subject, err := plugin.DeclareSubject(sdk.SubjectDeclaration{
		Target: "fixture_probe", About: "reach", Labels: []string{"fixture_probe"},
		States: []string{
			probeStateUp:            probeUpWord,
			probeStateNotConfigured: probeNotConfiguredWord,
			probeStateUnreadable:    probeUnreadableWord,
		},
		Numbers: []sdk.NumberDeclaration{{Type: "events_total", Kind: sdk.NumberCounter}},
	})
	if err != nil {
		return fmt.Errorf("declare the subject: %w", err)
	}
	ready := make(chan struct{}, 1)
	plugin.OnAllPluginsReady(func() error {
		select {
		case ready <- struct{}{}:
		default: // It was said before.
		}
		return nil
	})
	ended := make(chan error, 1)
	// One goroutine for the life of the plugin, as in crashLoopDriver.
	go crashLoopServe(ctx, plugin, registration, ended)
	select {
	case <-ready:
	case runErr := <-ended:
		return runErr
	}

	generation, err := countGeneration(metricsStateGenerations)
	if err != nil {
		return err
	}
	if generation == 1 {
		if err := probeObjects(subject, 3, probeParis, probeLyon); err != nil {
			return err
		}
		if !waitForFile(ctx, metricsStateDie, metricsStateAttempts, metricsStatePoll) {
			return errors.New("the observer never asked the first process to die")
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			return fmt.Errorf("find this process: %w", err)
		}
		return self.Kill()
	}
	if !waitForFile(ctx, metricsStateSpeak, metricsStateAttempts, metricsStatePoll) {
		return errors.New("the observer never let the second process speak")
	}
	if err := probeObjects(subject, 2, probeParis); err != nil {
		return err
	}
	return <-ended
}

// probeObjects gives the subject every object of this process: those that are
// up, and nice.
func probeObjects(subject *sdk.Subject, events float64, up ...string) error {
	objects := make([]sdk.ObjectUse, 0, 1+len(up))
	objects = append(objects, sdk.ObjectUse{Name: sdk.ObjectName{probeNice}, Use: sdk.UseOff})
	for _, name := range up {
		objects = append(objects, sdk.ObjectUse{Name: sdk.ObjectName{name}, Use: sdk.UseOn})
	}
	subject.Reconcile(objects)
	for _, name := range up {
		subject.SetState(sdk.ObjectName{name}, probeStateUp)
	}
	counter, found := subject.CounterOf(sdk.ObjectName{probeParis}, "events_total")
	if !found {
		return errors.New("the subject has no numbers for paris")
	}
	counter.Add(events)
	return nil
}

// metricsForkedStateObserver reads the metrics of the other plugin from the
// daemon: while it runs, once its process was killed, and when it is back.
func metricsForkedStateObserver(ctx context.Context, _ []string) error {
	return observeConfigured(ctx, "metrics-forked-state-observer", &sdk.Registration{}, nil, func(ctx context.Context, p *sdk.Plugin) error {
		running := map[string]string{probeParis: probeUpWord, probeLyon: probeUpWord, probeNice: probeNotConfiguredWord}
		killed := map[string]string{probeParis: probeUnreadableWord, probeLyon: probeUnreadableWord, probeNice: probeNotConfiguredWord}
		back := map[string]string{probeParis: probeUpWord, probeNice: probeNotConfiguredWord}

		if err := waitProbeLines(ctx, p, probeLines(running, 3), false); err != nil {
			return fmt.Errorf("the plugin runs: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: the plugin runs")
		if err := os.WriteFile(metricsStateDie, nil, 0o600); err != nil {
			return fmt.Errorf("ask the process to die: %w", err)
		}
		// Paris has been there, so from here on no reading may lack it.
		if err := waitProbeLines(ctx, p, probeLines(killed, 3), true); err != nil {
			return fmt.Errorf("its process was killed: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: its process was killed")
		if err := os.WriteFile(metricsStateSpeak, nil, 0o600); err != nil {
			return fmt.Errorf("let the second process speak: %w", err)
		}
		if err := waitProbeLines(ctx, p, probeLines(back, 5), true); err != nil {
			return fmt.Errorf("it is back without lyon: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: it is back without lyon")
		// Returning dispatches `request shutdown`; the peer still expects the
		// initial-sync End-of-RIB, which a Cease would overtake (metricsOwned).
		return fixture10WaitEOR(ctx, p, "*", 60)
	})
}

// probeLines answers every line that the daemon owes, sorted: for each object
// the state that holds at 1 and the others at 0, and the events of each object
// that uses the subject. Only paris has any.
func probeLines(states map[string]string, events int) []string {
	var lines []string
	for name, holds := range states {
		object := `{about="reach",fixture_probe="` + name + `"`
		for _, state := range []string{probeUpWord, probeNotConfiguredWord, probeUnreadableWord} {
			value := "0"
			if state == holds {
				value = "1"
			}
			lines = append(lines, probeStateName+object+`,state="`+state+`"} `+value)
		}
		if holds == probeNotConfiguredWord {
			continue
		}
		counted := 0
		if name == probeParis {
			counted = events
		}
		lines = append(lines, probeEventsName+object+"} "+strconv.Itoa(counted))
	}
	slices.Sort(lines)
	return lines
}

// waitProbeLines reads the daemon until it shows exactly want. With parisStays it
// fails at once on a reading that lacks paris.
func waitProbeLines(ctx context.Context, p *sdk.Plugin, want []string, parisStays bool) error {
	var shown []string
	var failure error
	done := Poll(ctx, metricsStateAttempts, metricsStatePoll, func() bool {
		states, err := exposedSeries(ctx, p, probeStateName)
		if err != nil {
			failure = err
			return false
		}
		if parisStays {
			if !slices.ContainsFunc(states, func(line string) bool { return strings.Contains(line, `fixture_probe="paris"`) }) {
				failure = errParisAbsent
				return true
			}
		}
		events, err := exposedSeries(ctx, p, probeEventsName)
		if err != nil {
			failure = err
			return false
		}
		failure = nil
		shown = slices.Concat(states, events)
		slices.Sort(shown)
		return slices.Equal(shown, want)
	})
	if failure != nil {
		return failure
	}
	if !done {
		return fmt.Errorf("the daemon shows %q, want %q", shown, want)
	}
	return nil
}
