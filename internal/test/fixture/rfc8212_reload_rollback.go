// Design: docs/functional-tests.md -- real-process RFC 8212 reload rollback and owner-fault preparations.
// Related: rfc8212_reload_fault.go -- faults cross the existing SDK transaction protocol.
package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"reflect"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func rfc8212ReloadRollback(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadSeed(ctx, p, wire, true); err != nil {
		return err
	}
	if err := rfc8212ReloadAppliedOnce(ctx, prefix72First); err != nil {
		return err
	}
	prefixes := []string{prefix72First, "10.72.2.0/24", "10.72.3.0/24"}
	for index, mode := range []string{rfc8212FaultApply, rfc8212FaultCommit, rfc8212FaultOuter} {
		before, err := peerRows03(ctx, p, "*")
		if err != nil {
			return err
		}
		sourceBefore, err := rfc8212ReloadCounter(before, directionReceived, "updates")
		if err != nil {
			return err
		}
		if err := rfc8212CheckSourceUpdates(ctx, p, sourceBefore); err != nil {
			return fmt.Errorf("before %s: %w", mode, err)
		}
		running, err := done03(ctx, p, "show config running")
		if err != nil {
			return err
		}
		active, err := rfc8212ReloadActive()
		if err != nil {
			return err
		}
		candidate := tree.Clone()
		if err := rfc8212ReloadPrepare(candidate, mode); err != nil {
			return err
		}
		var occupied net.Listener
		if mode == rfc8212FaultOuter {
			server := candidate.GetContainerPath("environment/looking-glass").GetList("server")["main"]
			if server == nil {
				return errors.New("outer rejection fixture omitted looking-glass main")
			}
			// 127.0.0.2 is an address every runner host holds (the downstream
			// peer binds it on $PORT); macOS aliases only 127.0.0.1-6 on lo0.
			// The looking glass moves there on $PORT2, which this observer
			// takes first, so the outer reload fails on a real bind collision.
			server.Set("ip", addrLoopbackSecond)
			port, present := server.Get("port")
			if !present {
				return errors.New("outer rejection fixture omitted looking-glass port")
			}
			occupied, err = (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(addrLoopbackSecond, port))
			if err != nil {
				return fmt.Errorf("reserve real listener collision: %w", err)
			}
		}
		reloadErr := policyFinalReload(ctx, p, config.Serialize(candidate, schema), "failed")
		if occupied != nil {
			reloadErr = errors.Join(reloadErr, occupied.Close())
		}
		if reloadErr != nil {
			return fmt.Errorf("%s: %w", mode, reloadErr)
		}
		if !waitForFile(ctx, "fault.injected-"+mode, 80, liveStagesPollDelay) {
			return fmt.Errorf("%s never injected its fault after downstream settlement", mode)
		}
		if mode != rfc8212FaultApply {
			if !waitForFile(ctx, "fault.commit-"+mode, 80, liveStagesPollDelay) {
				return fmt.Errorf("%s never reached operation commit", mode)
			}
		}
		if err := rfc8212ReloadRunning(ctx, p, actionAccept); err != nil {
			return err
		}
		current, err := done03(ctx, p, "show config running")
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(running, current) {
			return fmt.Errorf("%s rollback changed running configuration", mode)
		}
		if err := rfc8212ReloadDurable(active); err != nil {
			return fmt.Errorf("%s: %w", mode, err)
		}
		prefix := []string{"10.73.2.0/24", "10.73.3.0/24", "10.73.4.0/24"}[index]
		prefixes = append(prefixes, prefix)
		if err := wire.wait(ctx, prefixes...); err != nil {
			return fmt.Errorf("%s rollback did not restore routes and resume buffered input: %w", mode, err)
		}
		wire.mu.Lock()
		received := wire.adds[prefix]
		wire.mu.Unlock()
		if received != 1 {
			return fmt.Errorf("%s buffered prefix announced %d times, want exactly once", mode, received)
		}
		if err := rfc8212ReloadAppliedOnce(ctx, prefix); err != nil {
			return err
		}
		if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
			return fmt.Errorf("%s buffered input: %w", mode, err)
		}
		if err := rfc8212CheckSourceUpdates(ctx, p, sourceBefore+1); err != nil {
			return fmt.Errorf("after %s: %w", mode, err)
		}
		if err := rfc8212ReloadSessions(ctx, p, before, 0); err != nil {
			return err
		}
		if err := rfc8212ReloadBest(ctx, p, "10.72.3.0/24", addrLoopback); err != nil {
			return err
		}
		if err := wire.path(ctx, "10.72.3.0/24", false); err != nil {
			return err
		}
	}
	return nil
}

func rfc8212CheckSourceUpdates(ctx context.Context, p *sdk.Plugin, want int64) error {
	got, err := rfc8212SourceUpdates(ctx, p)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("source UPDATE metric=%d, peer detail=%d", got, want)
	}
	return nil
}

func rfc8212ReloadPrepare(tree *config.Tree, mode string) error {
	if err := os.WriteFile("rfc8212.fault", []byte(mode), 0o600); err != nil {
		return err
	}
	if err := rfc8212ReloadPolicy(tree, actionDeny); err != nil {
		return err
	}
	format := tree.GetContainerPath("environment/cli/format")
	if format == nil {
		return errors.New("fault fixture omitted environment cli format")
	}
	format.Set("default", encodingJSON)
	return nil
}

// The unsupported case declares source-policy ownership with no handler
// (rfc8212ReloadUnsupportedOwner), so the engine's preflight must refuse the
// change before any apply: nothing is published, and an UPDATE the source sends
// afterwards is still processed and forwarded. The other modes reach existing
// callback transport failure boundaries; they become source-lifecycle proof
// only after Phase 3 binds the real owner contract.
func rfc8212ReloadOwner(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadSeed(ctx, p, wire, true); err != nil {
		return err
	}
	if err := rfc8212ReloadAppliedOnce(ctx, prefix72First); err != nil {
		return err
	}
	// A received frame, not the last send action, must end each native
	// connection script. Both peers then linger until this daemon closes them.
	for _, peer := range []string{addrLoopback, addrLoopbackThird} {
		if err := rfc8212ReloadTrigger(ctx, p, peer, "9"); err != nil {
			return err
		}
	}
	modeData, err := os.ReadFile("owner.mode")
	if err != nil {
		return err
	}
	mode := string(modeData)
	before, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	active, err := rfc8212ReloadActive()
	if err != nil {
		return err
	}
	candidate := tree.Clone()
	if err := rfc8212ReloadPrepare(candidate, mode); err != nil {
		return err
	}
	err = policyFinalReload(ctx, p, config.Serialize(candidate, schema), "failed")
	if mode == rfc8212FaultDeadline {
		err = errors.Join(err, os.WriteFile("fault.release", []byte("reload completed"), 0o600))
	}
	if err != nil {
		return fmt.Errorf("owner %s boundary: %w", mode, err)
	}
	switch mode {
	case rfc8212FaultUnsupported:
		if _, err := os.Stat("fault.reached-unsupported"); !errors.Is(err, os.ErrNotExist) {
			if err == nil {
				return errors.New("unsupported state owner reached mutation: fault.reached-unsupported exists")
			}
			return fmt.Errorf("unsupported state owner reached mutation: marker: %w", err)
		}
	case rfc8212FaultFinalize:
		if !waitForFile(ctx, "fault.finalize", 80, liveStagesPollDelay) {
			return errors.New("finalization failure callback never ran")
		}
		if err := rfc8212ReloadRunning(ctx, p, actionDeny); err != nil {
			return err
		}
		if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
			return err
		}
		accepted, err := rfc8212ReloadActive()
		if err != nil {
			return err
		}
		if bytes.Equal(active, accepted) {
			return errors.New("finalization failure pretended the accepted candidate was rolled back")
		}
		return rfc8212ReloadSessions(ctx, p, before, 0)
	default:
		if !waitForFile(ctx, "fault.injected-"+mode, 80, liveStagesPollDelay) {
			return fmt.Errorf("owner %s callback never reached", mode)
		}
	}
	if err := rfc8212ReloadRunning(ctx, p, actionAccept); err != nil {
		return err
	}
	if err := rfc8212ReloadDurable(active); err != nil {
		return err
	}
	if err := wire.wait(ctx, prefix72First, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := rfc8212ReloadSessions(ctx, p, before, 0); err != nil {
		return err
	}
	if mode != rfc8212FaultUnsupported {
		return nil
	}
	// The refused change left admission open: the source's next UPDATE
	// (10.72.5.0/24, its answer to this export) is counted once and forwarded.
	if err := rfc8212ReloadTrigger(ctx, p, addrLoopback, "5"); err != nil {
		return err
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
		return fmt.Errorf("UPDATE after refused change: %w", err)
	}
	return wire.wait(ctx, prefix72First, "10.72.2.0/24", "10.72.3.0/24", "10.72.5.0/24")
}

func rfc8212ReloadActive() ([]byte, error) {
	// The daemon records the boot configuration asynchronously after startup
	// (cmd/ze/hub/main.go bootRecord.Start), so an external observer reading the
	// disk store directly right after peers come up can arrive before file/active
	// lands. Poll up to storage.bootRecordWaitMax (30s) while the boot record
	// finishes under heavy disk or CPU load.
	deadline := time.Now().Add(30 * time.Second)
	for {
		store, err := openDaemonStoreReadOnly(os.Environ(), ".")
		if err != nil {
			return nil, err
		}
		active, readErr := storage.ReadActiveConfig(store, fileBGPConf)
		closeErr := store.Close()
		if readErr == nil {
			return active, closeErr
		}
		if !errors.Is(readErr, fs.ErrNotExist) {
			return active, errors.Join(readErr, closeErr)
		}
		if time.Now().After(deadline) {
			return active, errors.Join(readErr, closeErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func rfc8212ReloadDurable(want []byte) error {
	store, err := openDaemonStoreReadOnly(os.Environ(), ".")
	if err != nil {
		return err
	}
	defer store.Close() //nolint:errcheck // Only reads are performed; read errors are returned.
	active, err := storage.ReadActiveConfig(store, fileBGPConf)
	if err != nil {
		return err
	}
	if !bytes.Equal(active, want) {
		return errors.New("failed reload changed durable active configuration")
	}
	_, _, candidate, err := storage.ReadCandidateConfig(store, fileBGPConf)
	if err != nil {
		return err
	}
	if candidate {
		return errors.New("failed reload retained candidate pointer")
	}
	return nil
}
