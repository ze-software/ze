// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: misc_fixture_shellports.go -- reloadSignalDriver, the one-shot reload trigger

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// liveStagesPollAttempts and liveStagesPollDelay bound one `has` or `lacks`
// step: 100 reads 200ms apart, so a step that never holds fails after 20s,
// well inside every reload test's timeout.
const (
	liveStagesPollAttempts = 100
	liveStagesPollDelay    = 200 * time.Millisecond
)

// liveStagesDriver runs a script of reloads and reads against a RUNNING daemon,
// from inside it, as an external plugin. It exists for reload tests that must
// read the daemon's state between two reloads (a BFD session listed after the
// first, gone after the second), which the one-shot reload trigger and a
// peer-driven SIGHUP cannot order.
//
// The script is one step per line; blank lines and lines starting with # are
// skipped:
//
//	await-file <path>            wait for a file in the work directory (the test peer's established-file)
//	cover <addr> [<addr>...]     install terminal static host covers via terminalCovers
//	reload <source>              copy <source> over ze-bgp.conf, then SIGHUP the daemon (daemon.pid)
//	has <command> => <needle>    poll <command> until its JSON answer contains <needle>
//	lacks <command> => <needle>  poll <command> until its JSON answer does not contain <needle>
//	refused <command> => <needle> [=> <needle>...]  send <command> once: it must be refused, with each <needle> in the refusal
//	answers <command> => <needle> [=> <needle>...]  send <command> once: it must be carried out, with each <needle> in the answer
//	remove-file <path>           remove a file of the work directory, which must exist
//	ip <argument>...             run `ip` of the host, such as to make or delete a device
//	say <text>                   print <text> to stderr, where a .ci await or expect reads it
//	route <peer> <command>       send one route command (`update text ...`) to <peer>, once
//
// `route` exists so a test peer can be told that a reload has been processed:
// a test peer acts only on what it receives, so a route sent to it after a
// `reload` is the fence its next `action=send` waits behind.
//
// The plugin block that runs this fixture MUST be byte-identical in every
// config the script reloads, so the reload keeps the process alive. When the
// last step passes, Observe asks the daemon to shut down cleanly.
func liveStagesDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("reload/live-stages takes one argument: the script file")
	}
	// The script is read only by a live start: a declaration query answers
	// before it, with what Observe declares for the same registration.
	registration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	script, err := os.ReadFile(args[0])
	if err != nil {
		return fmt.Errorf("reload/live-stages: read script: %w", err)
	}
	steps := strings.Split(string(script), "\n")
	return Observe(ctx, "live-stages", registration, func(ctx context.Context, plugin *sdk.Plugin) error {
		for number, line := range steps {
			step := strings.TrimSpace(line)
			if step == "" || strings.HasPrefix(step, "#") {
				continue
			}
			if err := runLiveStage(ctx, plugin, step); err != nil {
				return fmt.Errorf("LIVE-STAGES line %d %q: %w", number+1, step, err)
			}
		}
		return nil
	})
}

// runLiveStage runs one script step. The verb is the text before the first space.
func runLiveStage(ctx context.Context, plugin *sdk.Plugin, step string) error {
	verb, rest, _ := strings.Cut(step, " ")
	rest = strings.TrimSpace(rest)
	switch verb {
	case "await-file":
		if !waitForFile(ctx, rest, liveStagesPollAttempts, liveStagesPollDelay) {
			return errors.New("the file never appeared")
		}
		return nil
	case "cover":
		return liveStagesCover(ctx, plugin, rest)
	case scriptStepReload:
		return liveStagesReload(ctx, plugin, rest)
	case "has":
		return liveStagesRead(ctx, plugin, rest, true)
	case "lacks":
		return liveStagesRead(ctx, plugin, rest, false)
	case outcomeRefused:
		return liveStagesRefused(ctx, plugin, rest)
	case "answers":
		return liveStagesAnswers(ctx, plugin, rest)
	case "ip":
		if _, err := commandOutput(ctx, "", nil, "", "ip", strings.Fields(rest)...); err != nil {
			return fmt.Errorf("ip %s: %w", rest, err)
		}
		return nil
	case "remove-file":
		return liveStagesRemoveFile(rest)
	case "route":
		return liveStagesRoute(ctx, plugin, rest)
	case "say":
		fmt.Fprintln(os.Stderr, rest) //nolint:errcheck // the .ci reads this line; a lost write fails its await
		return nil
	}
	return errors.New("unknown step: want await-file, cover, reload, has, lacks, refused, answers, ip, remove-file, route or say")
}

// liveStagesNeedles splits `<command> => <needle> [=> <needle>...]`, the form of
// the steps that send a command once. An empty part is refused: an empty needle
// is in every answer.
func liveStagesNeedles(spec string) (command string, needles []string, err error) {
	parts := strings.Split(spec, " => ")
	if len(parts) < 2 {
		return "", nil, errors.New("want `<command> => <needle> [=> <needle>...]`")
	}
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
		if parts[i] == "" {
			return "", nil, errors.New("a part of `<command> => <needle> [=> <needle>...]` is empty")
		}
	}
	return parts[0], parts[1:], nil
}

// missingNeedle answers the first needle that text does not contain. found is
// false when text contains them all.
func missingNeedle(text string, needles []string) (missing string, found bool) {
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			return needle, true
		}
	}
	return "", false
}

// liveStagesAnswers sends one command the daemon must carry out, and fails unless
// the answer contains each needle. It never polls, unlike `has`: a command that
// acts would act again, and a later answer would hide what the first one said.
func liveStagesAnswers(ctx context.Context, plugin *sdk.Plugin, spec string) error {
	command, needles, err := liveStagesNeedles(spec)
	if err != nil {
		return err
	}
	status, value, err := dispatchJSON(ctx, plugin, command)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("the daemon answered status %s: %v", status, value)
	}
	answer, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if missing, found := missingNeedle(string(answer), needles); found {
		return fmt.Errorf("the answer does not contain %s: %.600s", missing, answer)
	}
	return nil
}

// liveStagesRemoveFile removes one file of the work directory. A file that is not
// there is an error: the state it stood for never held.
func liveStagesRemoveFile(path string) error {
	if !filepath.IsLocal(path) {
		return fmt.Errorf("%q is not a file of the work directory", path)
	}
	return os.Remove(path)
}

// liveStagesRefused sends one command the daemon must refuse, and fails unless
// the refusal contains each needle. It never polls: a command accepted once has
// already acted, and a later refusal would hide that.
func liveStagesRefused(ctx context.Context, plugin *sdk.Plugin, spec string) error {
	command, needles, err := liveStagesNeedles(spec)
	if err != nil {
		return err
	}
	status, value, err := dispatchJSON(ctx, plugin, command)
	if err == nil {
		if status == statusDone {
			return fmt.Errorf("the daemon carried the command out and answered %v", value)
		}
		err = fmt.Errorf("status %s: %v", status, value)
	}
	if missing, found := missingNeedle(err.Error(), needles); found {
		return fmt.Errorf("the refusal does not contain %s: %w", missing, err)
	}
	return nil
}

// liveStagesCover installs real terminal host covers via terminalCovers so BGP
// routes injected by later stages resolve their next hops in the Loc-RIB.
func liveStagesCover(ctx context.Context, plugin *sdk.Plugin, spec string) error {
	addresses := strings.Fields(spec)
	if len(addresses) == 0 {
		return errors.New("want `cover <address> [<address>...]`")
	}
	covers := terminalCovers{
		label:     "live-stages",
		device:    "reload-fixture0",
		instance:  4271,
		addresses: addresses,
	}
	return covers.install(ctx, plugin)
}

// liveStagesReload copies source over the daemon's config file, sends it
// SIGHUP, and returns once the daemon reports that reload processed: the
// generation `show system reload | status` answers advanced past the one read before
// the signal. Returning at the signal let the next `reload` overwrite the file
// while this one still ran, so two reloads overlapped and the script asserted
// a state neither of them was meant to leave (bgp-bfd-removed-live failed one
// run in four that way). A step that reads a reload's effect still polls,
// because a plugin may act on the reload after the generation advanced.
func liveStagesReload(ctx context.Context, plugin *sdk.Plugin, source string) error {
	if !waitForFile(ctx, "daemon.pid", liveStagesPollAttempts, liveStagesPollDelay) {
		return errors.New("daemon.pid not found")
	}
	pid, err := readPID("daemon.pid")
	if err != nil {
		return err
	}
	data, err := os.ReadFile(source) //nolint:gosec // the source is a tmpfs file the .ci declares
	if err != nil {
		return err
	}
	// The baseline is polled, as the save and REST observers poll theirs: a
	// script whose first step is a reload reads it as soon as every plugin is
	// ready, with no peer session or earlier poll to have waited behind, and
	// one refused read must not fail the run. The reason of the last read is
	// kept, so a read that never answers names what it got.
	baseline := int64(-1)
	reason := "no read"
	if !Poll(ctx, liveStagesPollAttempts, liveStagesPollDelay, func() bool {
		baseline, reason = reloadGenerationAnswer(ctx, plugin)
		return baseline >= 0
	}) {
		return fmt.Errorf("before the reload: show system reload | status returned no generation; last read: %s", reason)
	}
	if err := os.WriteFile(fileBGPConf, data, 0o600); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGHUP); err != nil {
		return err
	}
	generation := baseline
	if !Poll(ctx, liveStagesPollAttempts, liveStagesPollDelay, func() bool {
		generation = reloadGeneration(ctx, plugin)
		return generation > baseline
	}) {
		return fmt.Errorf("the reload never finished: show system reload | status generation stayed at %d", generation)
	}
	return nil
}

// liveStagesRoute sends one route command to one peer. It never polls: a
// repeated send would be a second UPDATE the receiving peer did not expect.
func liveStagesRoute(ctx context.Context, plugin *sdk.Plugin, spec string) error {
	peer, command, found := strings.Cut(spec, " ")
	if !found {
		return errors.New("want `route <peer> <command>`")
	}
	trimmed := strings.TrimSpace(command)
	if strings.HasPrefix(trimmed, "raw ") {
		if _, err := done03(ctx, plugin, "send bgp "+peer+" "+trimmed); err != nil {
			return fmt.Errorf("route to %s: %w", peer, err)
		}
		return nil
	}
	if _, _, err := plugin.UpdateRoute(ctx, peer, trimmed); err != nil {
		return fmt.Errorf("route to %s: %w", peer, err)
	}
	return nil
}

// liveStagesRead polls a command until its answer contains the needle (want
// true) or no longer does (want false). The answer may be any JSON value
// (`show bfd` answers an object whose `sessions` key holds the rows), and it
// is re-encoded as compact JSON, so a needle names a key and a value the way
// the JSON spells them:
// "peer":"127.0.0.1".
func liveStagesRead(ctx context.Context, plugin *sdk.Plugin, spec string, want bool) error {
	command, needle, found := strings.Cut(spec, " => ")
	if !found {
		return errors.New("want `<command> => <needle>`")
	}
	command = strings.TrimSpace(command)
	needle = strings.TrimSpace(needle)
	last := "no answer"
	held := Poll(ctx, liveStagesPollAttempts, liveStagesPollDelay, func() bool {
		status, value, err := dispatchJSON(ctx, plugin, command)
		if err != nil {
			last = err.Error()
			return false
		}
		if status != statusDone {
			last = "status " + status
			return false
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			last = err.Error()
			return false
		}
		last = string(encoded)
		return strings.Contains(last, needle) == want
	})
	if held {
		return nil
	}
	if want {
		return fmt.Errorf("the answer never contained %s; last answer: %.600s", needle, last)
	}
	return fmt.Errorf("the answer still contains %s; last answer: %.600s", needle, last)
}
