// Design: docs/architecture/config/apply-ordering.md -- where a section apply runs in a commit that moves an interface
// Related: irr_commit_gate_fixture.go -- the gate of the IRR commit tests, which has operations of its own
// Related: netfilter_fixture_policy.go -- the observers that read policy routing from the kernel

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	policyGateName = "policy-commit-gate"
	// policyGateRoot is the config root the gate takes part for.
	policyGateRoot = "static"

	policyGateModeWait   = "wait"
	policyGateModeRefuse = "refuse"

	// policyGateReceipt holds the kernel state that the gate read. A reader sees it whole.
	policyGateReceipt = "policy-gate.reached"

	// policyGateSeconds bounds a wait that nobody ends. It is the apply budget of the gate too.
	// The deadline of an apply is the sum of all budgets, so the gate answers before it.
	policyGateSeconds = 60
	policyGateDelay   = 100 * time.Millisecond
)

// policyCommitGate stops a commit while a policy is held.
type policyCommitGate struct {
	mode, prefix string
	// kernel reads the state that goes in the receipt.
	kernel func(context.Context) (string, error)
	// daemon answers a function that reports whether the daemon of this moment has ended.
	daemon   func() (func() bool, error)
	attempts int
	delay    time.Duration
}

// policyCommitGateDriver implements `le test fixture reload/policy-commit-gate wait|refuse
// <prefix>`, a participant that takes the `static` root and has no operation. Its section
// apply therefore runs once every address and interface is in place, and before
// install-policy (transaction/solver.go, placeZone3Nodes). The hold of a policy is then in
// the kernel, and the interface is in its new instance.
//
// It acts in the commit that adds the static route <prefix>, and in no other.
func policyCommitGateDriver(ctx context.Context, args []string) error {
	gate, err := newPolicyCommitGate(args)
	if err != nil {
		return err
	}
	registration := &sdk.Registration{
		WantsConfig: []string{policyGateRoot},
		ApplyBudget: policyGateSeconds,
		Sends:       defaultObserverSends,
	}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	p, err := newObserver(policyGateName)
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // the Run result carries transport errors
	p.OnConfigApply(func(sections []sdk.ConfigDiffSection) error { return gate.apply(ctx, sections) })
	return p.Run(ctx, registration)
}

func newPolicyCommitGate(args []string) (*policyCommitGate, error) {
	if len(args) != 2 {
		return nil, errors.New("usage: reload/policy-commit-gate wait|refuse <prefix>")
	}
	if !slices.Contains([]string{policyGateModeWait, policyGateModeRefuse}, args[0]) {
		return nil, fmt.Errorf("unknown mode %q, want wait or refuse", args[0])
	}
	return &policyCommitGate{
		mode: args[0], prefix: args[1],
		kernel: policyGateKernel, daemon: policyGateDaemon,
		attempts: int(policyGateSeconds * time.Second / policyGateDelay), delay: policyGateDelay,
	}, nil
}

// apply writes the receipt and then refuses the commit, or keeps it open until the daemon ends.
func (g *policyCommitGate) apply(ctx context.Context, sections []sdk.ConfigDiffSection) error {
	added, err := addsStaticRoute(sections, g.prefix)
	if err != nil {
		return err
	}
	if !added {
		return nil
	}
	// The daemon is found before the receipt is there: the test kills it on the receipt.
	ended, err := g.daemon()
	if err != nil {
		return fmt.Errorf("find the daemon: %w", err)
	}
	state, err := g.kernel(ctx)
	if err != nil {
		return fmt.Errorf("read the kernel in the middle of the commit: %w", err)
	}
	if err := busWriteAtomicFile(policyGateReceipt, state); err != nil {
		return err
	}
	if g.mode == policyGateModeRefuse {
		return errors.New("policy-commit-gate refuses this commit on purpose, after the interfaces moved")
	}
	if Poll(ctx, g.attempts, g.delay, ended) {
		return errors.New("the daemon ended while policy-commit-gate held its commit")
	}
	return errors.New("policy-commit-gate held the commit and nobody stopped the daemon")
}

// addsStaticRoute reports whether the commit adds the static route prefix. The added part of
// a section is a map from the path of each new entry, joined with slashes, to its value. A
// table that is new itself is one entry, and its routes are not looked for: a config that
// uses the gate has the table before.
func addsStaticRoute(sections []sdk.ConfigDiffSection, prefix string) (bool, error) {
	for _, section := range sections {
		if section.Root != policyGateRoot {
			continue
		}
		if section.Added == "" {
			continue
		}
		var added map[string]json.RawMessage
		if err := json.Unmarshal([]byte(section.Added), &added); err != nil {
			return false, fmt.Errorf("decode what the commit adds to %s: %w", section.Root, err)
		}
		for path := range added {
			if strings.HasSuffix(path, "/"+prefix) {
				return true, nil
			}
		}
	}
	return false, nil
}

// policyGateKernel answers the table of policy routing and every device.
func policyGateKernel(ctx context.Context) (string, error) {
	table, err := netfilterCommandOutput(ctx, "nft", "list", "table", "inet", "ze_pr")
	if err != nil {
		return "", fmt.Errorf("list the table ze_pr: %w", err)
	}
	links, err := netfilterCommandOutput(ctx, "ip", "link", "show")
	if err != nil {
		return "", fmt.Errorf("list the devices: %w", err)
	}
	return textbuf.New().Str(table).Str(links).String(), nil
}

// policyGateDaemon reads the pid now, because the next daemon of the test writes its own to
// the same file.
func policyGateDaemon() (func() bool, error) {
	pid, err := readPID(fileDaemonPID)
	if err != nil {
		return nil, err
	}
	return func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }, nil
}
