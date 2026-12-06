// Design: docs/architecture/config/transaction-protocol.md -- real external callback fault boundaries.
// Related: rfc8212_reload_rollback.go -- observations distinguish these preparations from source-owner support.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const rfc8212FaultOperation rpc.ConfigOperationType = "rfc8212-record-candidate"

// rfc8212ReloadFault retains actual delivered source events and an operation's
// candidate. It is a transaction participant and never a working invalidation
// owner: in the `unsupported` mode it declares source-policy ownership with no
// source-policy handler, which the engine's preflight must refuse.
// Safe for concurrent callback/event delivery; its maps are initialized by driver.
type rfc8212ReloadFault struct {
	mu        sync.Mutex
	routes    map[string]string
	received  map[string]int
	candidate string
	previous  string
	mode      string
	died      bool
	fired     map[string]bool
}

func rfc8212ReloadFaultDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("rfc8212 fault participant takes no arguments")
	}
	unsupported, err := rfc8212ReloadUnsupportedOwner()
	if err != nil {
		return err
	}
	registration := &sdk.Registration{
		WantsConfig: []string{rfc8212RootEnvironment}, ApplyBudget: 5,
		// The SDK derives SourcePolicy from a registered handler and this
		// process registers none, so the declaration alone is what the
		// preflight sees: retained source state it cannot invalidate.
		SourcePolicyOwner: unsupported,
		ConfigOperations:  []rpc.ConfigOperationDecl{{Root: rfc8212RootEnvironment, Decompose: true, Operations: []rpc.ConfigOperationType{rfc8212FaultOperation}}},
		Sends:             defaultObserverSends,
		Receives:          bgpReceiveDecls([]string{eventUpdate, eventState}, nil),
	}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	p, err := newObserver("rfc8212-owner")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // The Run result carries transport errors.
	state := &rfc8212ReloadFault{
		fired: make(map[string]bool), routes: make(map[string]string), received: make(map[string]int),
	}
	if err := os.WriteFile("owner.received", []byte("{}"), 0o600); err != nil {
		return err
	}
	p.OnEvent(state.record)
	p.SetEventFormat("full")
	p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		return errors.New("operation participant unexpectedly received coarse apply")
	})
	p.OnConfigOperationDecompose(func(input sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
		mode, err := os.ReadFile("rfc8212.fault")
		if err != nil {
			return nil, err
		}
		state.mu.Lock()
		state.mode = strings.TrimSpace(string(mode))
		state.mu.Unlock()
		return &sdk.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{{
			ID: "rfc8212-after-source", Root: rfc8212RootEnvironment, Owner: "rfc8212-owner",
			Type: rfc8212FaultOperation, Verb: rpc.VerbModify,
			Target:   rpc.ResourceRef{Kind: "rfc8212-fixture-record", Name: "candidate"},
			Consumes: []rpc.ResourceRef{{Kind: rpc.ResourcePeer, Peer: "peer-1"}},
			Params:   rpc.ConfigOperationParams{Value: input.Candidate.Data, OldValue: input.Active.Data},
		}}}, nil
	})
	p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		state.mu.Lock()
		mode := state.mode
		alreadyApplied := state.fired[mode]
		state.fired[mode] = true
		state.mu.Unlock()
		// An outer rejection re-applies the previous configuration through a
		// fresh real transaction. The fixture must not inject the same fault
		// into that compensation; its data still follows the actual candidate.
		if alreadyApplied {
			state.mu.Lock()
			state.previous = input.Operation.Params.OldValue
			state.candidate = input.Operation.Params.Value
			state.mu.Unlock()
			return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		}
		// The graph consumes the actual BGP modify's produced peer. Verify the
		// runtime boundary too: a reordered test must fail, not test preflight.
		if err := rfc8212ReloadRunning(ctx, p, actionDeny); err != nil {
			return nil, fmt.Errorf("fault ran before import apply: %w", err)
		}
		if err := os.WriteFile("fault.reached-"+mode, []byte(input.TransactionID), 0o600); err != nil {
			return nil, err
		}
		// This callback holds the SDK event loop, so this process receives no
		// event until it returns: the downstream is read from the reload
		// observer's snapshot, and the source's admission from its engine
		// UPDATE counter, never from this process's own deliveries.
		if mode != rfc8212FaultUnsupported {
			if err := rfc8212DownstreamSettled(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
				return nil, fmt.Errorf("source apply did not settle downstream before %s fault: %w", mode, err)
			}
		}
		if mode == rfc8212FaultApply || mode == rfc8212FaultCommit || mode == rfc8212FaultOuter {
			epoch := map[string]string{rfc8212FaultApply: "2", rfc8212FaultCommit: "3", rfc8212FaultOuter: "4"}[mode]
			prior, err := rfc8212ReloadInput(ctx, p)
			if err != nil {
				return nil, err
			}
			if err := rfc8212ReloadTrigger(ctx, p, addrLoopback, epoch); err != nil {
				return nil, err
			}
			if !waitForFile(ctx, "source.buffered-"+epoch, 80, liveStagesPollDelay) {
				return nil, errors.New("source never wrote buffered input on its original socket")
			}
			after, err := rfc8212ReloadInput(ctx, p)
			if err != nil {
				return nil, err
			}
			if after != prior {
				return nil, fmt.Errorf("buffered input crossed admission before %s rollback: source UPDATE count %d -> %d", mode, prior, after)
			}
		}
		if err := os.WriteFile("fault.injected-"+mode, []byte(input.TransactionID), 0o600); err != nil {
			return nil, err
		}
		switch mode {
		case rfc8212FaultApply, rfc8212FaultAck:
			return nil, fmt.Errorf("rfc8212 deliberate %s refusal after source apply", mode)
		case rfc8212FaultDeath:
			state.mu.Lock()
			state.died = true
			state.mu.Unlock()
			return nil, p.Close()
		case rfc8212FaultDeadline:
			// The reload must finish before this callback is released. This is
			// a real missing RPC answer, not a fabricated timeout return.
			if !waitForFile(ctx, "fault.release", 175, 200*time.Millisecond) {
				return nil, errors.New("deadline fault was not released after reload completion")
			}
			return nil, errors.New("late callback after deadline")
		case rfc8212FaultCommit, rfc8212FaultOuter, rfc8212FaultFinalize, rfc8212FaultUnsupported:
			state.mu.Lock()
			state.previous = input.Operation.Params.OldValue
			state.candidate = input.Operation.Params.Value
			state.mu.Unlock()
			return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		default:
			return nil, fmt.Errorf("unknown RFC8212 fault mode %q", mode)
		}
	})
	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		state.mu.Lock()
		state.candidate = state.previous
		mode := state.mode
		state.mu.Unlock()
		return os.WriteFile("fault.rollback-"+mode, []byte(input.TransactionID), 0o600)
	})
	p.OnConfigOperationCommit(func(input sdk.ConfigOperationCommitInput) error {
		state.mu.Lock()
		mode := state.mode
		refused := state.fired["commit-receipt"]
		if mode == rfc8212FaultCommit {
			state.fired["commit-receipt"] = true
		}
		state.mu.Unlock()
		if err := os.WriteFile("fault.commit-"+mode, []byte(input.TransactionID), 0o600); err != nil {
			return err
		}
		if mode == rfc8212FaultCommit {
			if !refused {
				return errors.New("rfc8212 deliberate later operation commit refusal")
			}
		}
		return nil
	})
	err = p.Run(ctx, registration)
	state.mu.Lock()
	died := state.died
	state.mu.Unlock()
	if died {
		return nil
	}
	return err
}

func rfc8212ReloadFinalizer(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("rfc8212 finalizer takes no arguments")
	}
	declaration := &sdk.Registration{WantsConfig: []string{rfc8212RootBGP}}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	p, err := newObserver("rfc8212-finalizer")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // The Run result carries transport errors.
	p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
	p.OnConfigRollback(func(tx string) error { return os.WriteFile("finalizer.rollback", []byte(tx), 0o600) })
	p.OnConfigCommitted(func(tx string) error {
		mode, err := os.ReadFile("rfc8212.fault")
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(mode)) != rfc8212FaultFinalize {
			return nil
		}
		if err := os.WriteFile("fault.finalize", []byte(tx), 0o600); err != nil {
			return err
		}
		return errors.New("rfc8212 deliberate finalization receipt failure")
	})
	return p.Run(ctx, declaration)
}

func rfc8212ReloadRefusalGuard(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("rfc8212 refusal guard takes no arguments")
	}
	declaration := &sdk.Registration{WantsConfig: []string{rfc8212RootBGP}}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	p, err := newObserver("rfc8212-refusal-guard")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // The Run result carries transport errors.
	p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		return os.WriteFile("refusal.applied", []byte("apply reached"), 0o600)
	})
	return p.Run(ctx, declaration)
}

// rfc8212ReloadUnsupportedOwner reports whether `reload/rfc8212-select-owner
// unsupported` ran before the daemon started. The mode file is optional: a test
// that never selects an owner fault runs the plain participant.
func rfc8212ReloadUnsupportedOwner() (bool, error) {
	mode, err := os.ReadFile("owner.mode")
	// refuse-by-default: guards rfc8212ReloadFaultDriver -- no mode file means no owner fault was selected
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(mode)) == rfc8212FaultUnsupported, nil
}
