// Design: docs/architecture/testing/interop.md -- BNG Blaster as a lab peer
// Related: control.go -- the control-socket client
// Related: bngblaster.go -- the configuration of a run
package bngblaster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	pollInterval = 500 * time.Millisecond

	// settleTimeout bounds a wait for the two sides to agree once BNG Blaster
	// says every line is up or down.
	settleTimeout = 60 * time.Second

	// baseTimeout and slowestRate bound a wait for every line: the base covers
	// timers and retries, and the rest assumes ten lines a second, far below
	// any rate this lab is expected to show.
	baseTimeout = 2 * time.Minute
	slowestRate = 10

	// vanishTimeout is the base of the wait for Ze to notice silent homes. Its
	// PPP echo gives up after three unanswered requests ten seconds apart.
	vanishTimeout = 3 * time.Minute

	// descriptorSlack is how many more open files Ze may hold after the last
	// cycle than after the first one. It covers a query still closing. One file
	// kept for each line exceeds it at any useful number of lines.
	descriptorSlack = 8
)

// Run is one control-plane check of Ze against BNG Blaster.
type Run struct {
	Lab     Lab
	Access  Access
	Options Options
	Config  []byte
	// ZePeer is the lab's name for the Ze container.
	ZePeer string
	// ZeSessions answers how many subscriber sessions Ze itself reports.
	ZeSessions func(context.Context) (int, error)
	// Out receives the progress lines.
	Out io.Writer
}

// usage is what the Ze process holds.
type usage struct {
	descriptors int
	threads     int
	memoryKiB   int
}

func (u usage) String() string {
	var tb textbuf.Buffer
	return tb.Str("Ze holds ").Int(int64(u.descriptors)).Str(" files, ").Int(int64(u.threads)).
		Str(" threads, ").Int(int64(u.memoryKiB / 1024)).Str(" MiB").String()
}

// zeState is Ze's side of the comparison: its own session count, and the PPP
// interfaces the kernel holds in its container.
type zeState struct {
	sessions   int
	interfaces int
}

// Check brings every line up and down Cycles times. It then cuts the power of
// every home, waits until Ze notices, and brings the homes back once more.
//
// Ze passes when both sides count the same lines at each step, every line has
// its own address, one line can leave without another, and Ze ends with no
// session, no PPP interface and no more open files than after the first cycle.
func (r *Run) Check(ctx context.Context) error {
	if r.Options.Lines < 2 {
		return errors.New("the check needs at least 2 lines, because it stops one and watches the others")
	}
	r.report("start", r.Access.describe(r.Options.Lines), 0)
	if err := launch(ctx, r.Lab, r.Config); err != nil {
		return err
	}
	var first usage
	for cycle := 1; cycle <= r.Options.Cycles; cycle++ {
		name := "cycle " + strconv.Itoa(cycle)
		if cycle > 1 {
			if err := control(ctx, r.Lab, nil, "session-start"); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		if err := r.up(ctx, name); err != nil {
			return err
		}
		if cycle == 1 {
			if err := r.oneLineLeaves(ctx); err != nil {
				return err
			}
		}
		held, err := r.down(ctx, name)
		if err != nil {
			return err
		}
		if cycle == 1 {
			first = held
		}
	}
	if err := control(ctx, r.Lab, nil, "session-start"); err != nil {
		return fmt.Errorf("before the power cut: %w", err)
	}
	if err := r.up(ctx, "before the power cut"); err != nil {
		return err
	}
	if err := r.powerCut(ctx); err != nil {
		return err
	}
	if err := launch(ctx, r.Lab, r.Config); err != nil {
		return err
	}
	if err := r.up(ctx, "after the power cut"); err != nil {
		return err
	}
	last, err := r.down(ctx, "last")
	if err != nil {
		return err
	}
	if last.descriptors > first.descriptors+descriptorSlack {
		return fmt.Errorf("ze keeps open files after every line is gone: %d after the first cycle, %d after the last",
			first.descriptors, last.descriptors)
	}
	return nil
}

// up waits until every line is up and both sides agree on it.
func (r *Run) up(ctx context.Context, name string) error {
	started := time.Now()
	reached, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: r.allLines(baseTimeout), Interval: pollInterval, Description: name + ": every line up",
	}, r.counters, func(value counters) bool {
		return value.Sessions == r.Options.Lines && value.Established == r.Options.Lines
	})
	if err != nil {
		return fmt.Errorf("%s: not every line came up: %w", name, err)
	}
	took := time.Since(started)
	if err := r.agree(ctx, name, r.Options.Lines, settleTimeout); err != nil {
		return err
	}
	lines, err := readLines(ctx, r.Lab, r.Options.Lines)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err := judgeLines(lines); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	held, err := r.usage(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	var tb textbuf.Buffer
	r.report(name, tb.Str("up, ").Int(int64(reached.Flapped)).Str(" disconnects so far, ").
		Str(held.String()).String(), took)
	return nil
}

// down stops every line and waits until neither side holds one.
func (r *Run) down(ctx context.Context, name string) (usage, error) {
	started := time.Now()
	if err := control(ctx, r.Lab, nil, "session-stop"); err != nil {
		return usage{}, fmt.Errorf("%s: %w", name, err)
	}
	// Terminated, not only "not established": BNG Blaster starts a line again
	// only from that state.
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: r.allLines(baseTimeout), Interval: pollInterval, Description: name + ": every line down",
	}, r.counters, func(value counters) bool {
		return value.Established == 0 && value.Terminated == r.Options.Lines
	}); err != nil {
		return usage{}, fmt.Errorf("%s: not every line went down: %w", name, err)
	}
	if err := r.agree(ctx, name, 0, settleTimeout); err != nil {
		return usage{}, err
	}
	took := time.Since(started)
	held, err := r.usage(ctx)
	if err != nil {
		return usage{}, fmt.Errorf("%s: %w", name, err)
	}
	r.report(name, "down, "+held.String(), took)
	return held, nil
}

// oneLineLeaves stops line 1 and expects every other line to stay up.
func (r *Run) oneLineLeaves(ctx context.Context) error {
	const name = "one line leaves"
	started := time.Now()
	if err := control(ctx, r.Lab, nil, "session-stop", "session-id", "1"); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	others := r.Options.Lines - 1
	if err := r.agree(ctx, name, others, settleTimeout); err != nil {
		return err
	}
	state, err := readCounters(ctx, r.Lab)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if state.Established != others {
		return fmt.Errorf("%s: %d lines are up, want the other %d", name, state.Established, others)
	}
	r.report(name, "the others stay up", time.Since(started))
	return nil
}

// powerCut ends every home with no goodbye and waits until Ze notices.
func (r *Run) powerCut(ctx context.Context) error {
	const name = "power cut"
	started := time.Now()
	if err := kill(ctx, r.Lab); err != nil {
		return err
	}
	if err := r.agree(ctx, name, 0, r.allLines(vanishTimeout)); err != nil {
		return err
	}
	r.report(name, "Ze noticed and removed every line", time.Since(started))
	return nil
}

// agree waits until Ze's session table and the kernel's PPP interfaces both
// hold want lines.
func (r *Run) agree(ctx context.Context, name string, want int, timeout time.Duration) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: timeout, Interval: pollInterval, Description: name + ": Ze holds " + strconv.Itoa(want) + " lines",
	}, r.zeState, func(state zeState) bool {
		return state.sessions == want && state.interfaces == want
	})
	if err == nil {
		return nil
	}
	state, readErr := r.zeState(ctx)
	if readErr != nil {
		return fmt.Errorf("%s: ze never held %d lines: %w", name, want, errors.Join(err, readErr))
	}
	return fmt.Errorf("%s: ze reports %d sessions and its kernel holds %d PPP interfaces, want %d of each: %w",
		name, state.sessions, state.interfaces, want, err)
}

func (r *Run) counters(ctx context.Context) (counters, error) { return readCounters(ctx, r.Lab) }

func (r *Run) zeState(ctx context.Context) (zeState, error) {
	sessions, err := r.ZeSessions(ctx)
	if err != nil {
		return zeState{}, err
	}
	links, err := r.Lab.Exec(ctx, r.ZePeer, []string{"ls", "/sys/class/net"}, nil)
	if err != nil {
		return zeState{}, fmt.Errorf("list Ze's interfaces: %w", err)
	}
	names := strings.Fields(links.Stdout)
	if len(names) == 0 {
		return zeState{}, errors.New("Ze's container listed no interface at all")
	}
	state := zeState{sessions: sessions}
	for _, name := range names {
		if strings.HasPrefix(name, "ppp") {
			state.interfaces++
		}
	}
	return state, nil
}

// usageScript prints the open files, the threads and the resident KiB of the
// one process named ze.
const usageScript = `for d in /proc/[0-9]*; do
  [ "$(cat $d/comm 2>/dev/null)" = ze ] || continue
  echo "$(ls $d/fd | wc -l) $(sed -n 's/^Threads:[[:space:]]*//p' $d/status) $(sed -n 's/^VmRSS:[[:space:]]*\([0-9]*\).*/\1/p' $d/status)"
done`

func (r *Run) usage(ctx context.Context) (usage, error) {
	answer, err := r.Lab.Exec(ctx, r.ZePeer, []string{"sh", "-c", usageScript}, nil)
	if err != nil {
		return usage{}, fmt.Errorf("read what Ze holds: %w", err)
	}
	fields := strings.Fields(answer.Stdout)
	if len(fields) != 3 {
		return usage{}, fmt.Errorf("expected three numbers for one ze process, read %q", answer.Stdout)
	}
	var held usage
	for index, target := range []*int{&held.descriptors, &held.threads, &held.memoryKiB} {
		value, err := strconv.Atoi(fields[index])
		if err != nil {
			return usage{}, fmt.Errorf("%q is not a count of what Ze holds", fields[index])
		}
		if value < 1 {
			return usage{}, fmt.Errorf("a running ze cannot hold %d of anything counted here", value)
		}
		*target = value
	}
	return held, nil
}

// judgeLines refuses a line that is not up, a line with no address, and one
// address on two lines.
func judgeLines(lines []line) error {
	owner := make(map[netip.Addr]int, len(lines))
	for _, home := range lines {
		if home.State != stateEstablished {
			return fmt.Errorf("line %d is %q, want %q", home.ID, home.State, stateEstablished)
		}
		address, err := netip.ParseAddr(home.Address)
		if err != nil {
			return fmt.Errorf("line %d is up with no usable address: %q", home.ID, home.Address)
		}
		if other, taken := owner[address]; taken {
			return fmt.Errorf("lines %d and %d both have the address %s", other, home.ID, address)
		}
		owner[address] = home.ID
	}
	return nil
}

func (r *Run) allLines(base time.Duration) time.Duration {
	return base + time.Duration(r.Options.Lines/slowestRate)*time.Second
}

func (r *Run) report(step, what string, took time.Duration) {
	var tb textbuf.Buffer
	tb.Str("lines: ").Str(step).Str(": ").Str(what)
	if took > 0 {
		tb.Str(" (").Str(took.Round(10 * time.Millisecond).String()).Byte(')')
	}
	tb.Byte('\n')
	//nolint:errcheck // progress narration; Check's error carries the verdict
	r.Out.Write(tb.Bytes())
}
