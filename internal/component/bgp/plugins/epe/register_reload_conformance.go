// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package epe

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceEPEVerify    = "ze-plugin-callback:config-verify"
	conformanceEPEApply     = "ze-plugin-callback:config-apply"
	conformanceEPECommitted = "ze-plugin-callback:config-committed"
	conformanceEPEBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      epeConformanceTrees,
		NewHarness: newEPEConformanceHarness,
	}); err != nil {
		panic("BUG: " + Name + ": reload conformance registration failed: " + err.Error())
	}
}

type conformanceEPEBus struct {
	mu        sync.Mutex
	installed map[netip.Addr]uint32
	snapshot  *linkstateevents.Snapshot
}

func newConformanceEPEBus() *conformanceEPEBus {
	return &conformanceEPEBus{
		installed: make(map[netip.Addr]uint32),
	}
}

func (b *conformanceEPEBus) Emit(namespace, eventType string, payload any) (int, error) {
	if namespace == mplsfib.Namespace && eventType == mplsfib.EventEntry {
		batch, ok := payload.(*mplsfib.EntryBatch)
		if !ok {
			return 0, fmt.Errorf("epe conformance: unexpected mplsfib payload type %T", payload)
		}
		if batch == nil {
			return 0, fmt.Errorf("epe conformance: nil mplsfib entry batch")
		}
		b.mu.Lock()
		for i := range batch.Entries {
			entry := batch.Entries[i]
			switch entry.Action {
			case mplsfib.ActionUnspecified:
			case mplsfib.ActionRemoveLabelSource:
				clear(b.installed)
			case mplsfib.ActionAdd:
				b.installed[entry.NextHop] = entry.InLabel
			case mplsfib.ActionRemove:
				if cur, exists := b.installed[entry.NextHop]; exists && cur == entry.InLabel {
					delete(b.installed, entry.NextHop)
				}
			}
		}
		b.mu.Unlock()
		if batch.Acknowledge != nil {
			batch.Acknowledge(nil)
		}
		return 1, nil
	}
	if namespace == Name && eventType == linkstateevents.EventType {
		if snap, ok := payload.(*linkstateevents.Snapshot); ok && snap != nil {
			b.mu.Lock()
			copied := *snap
			copied.Nodes = slices.Clone(snap.Nodes)
			copied.Links = slices.Clone(snap.Links)
			b.snapshot = &copied
			b.mu.Unlock()
		}
		return 1, nil
	}
	return 0, nil
}

func (b *conformanceEPEBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

type epeObservedLabel struct {
	Peer  string
	Label uint32
}

type epeObservedLink struct {
	RemotePeer string
	AttrCount  int
}

type epeObservedState struct {
	Labels []epeObservedLabel
	Links  []epeObservedLink
}

func (b *conformanceEPEBus) observe() epeObservedState {
	b.mu.Lock()
	defer b.mu.Unlock()

	labels := make([]epeObservedLabel, 0, len(b.installed))
	for peer, label := range b.installed {
		labels = append(labels, epeObservedLabel{
			Peer:  peer.String(),
			Label: label,
		})
	}
	slices.SortFunc(labels, func(a, b epeObservedLabel) int {
		return cmp.Or(cmp.Compare(a.Peer, b.Peer), cmp.Compare(a.Label, b.Label))
	})

	var links []epeObservedLink
	if b.snapshot != nil {
		links = make([]epeObservedLink, 0, len(b.snapshot.Links))
		for i := range b.snapshot.Links {
			link := &b.snapshot.Links[i]
			remote := ""
			if len(link.RemoteAddresses) > 0 {
				remote = link.RemoteAddresses[0].String()
			}
			links = append(links, epeObservedLink{
				RemotePeer: remote,
				AttrCount:  len(link.Attributes),
			})
		}
		slices.SortFunc(links, func(a, b epeObservedLink) int {
			return cmp.Or(cmp.Compare(a.RemotePeer, b.RemotePeer), cmp.Compare(a.AttrCount, b.AttrCount))
		})
	}
	return epeObservedState{Labels: labels, Links: links}
}

type epeConformanceHarness struct {
	roots      []string
	prevTree   map[string]any
	prevBus    ze.EventBus
	bus        *conformanceEPEBus
	bridge     *rpc.DirectBridge
	engineConn net.Conn
	pluginConn net.Conn
	engineMux  *rpc.MuxConn
	done       chan int
	closeOnce  sync.Once
	txSeq      int64
}

func epeConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"bgp": map[string]any{
			"epe": map[string]any{
				"srgb": map[string]any{
					"lower-bound": "16000",
					"upper-bound": "16099",
				},
				"peer": map[string]any{
					"192.0.2.1": map[string]any{
						"sid-index": "1",
						"weight":    "10",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"bgp": map[string]any{
			"epe": map[string]any{
				"srgb": map[string]any{
					"lower-bound": "17000",
					"upper-bound": "17099",
				},
				"peer": map[string]any{
					"192.0.2.2": map[string]any{
						"sid-index": "5",
						"weight":    "20",
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newEPEConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	prevBus := registry.GetEventBus()
	bus := newConformanceEPEBus()
	registry.SetEventBus(bus)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &epeConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(Name),
		prevBus:    prevBus,
		bus:        bus,
		bridge:     bridge,
		engineConn: engineConn,
		pluginConn: pluginConn,
		engineMux:  engineMux,
		done:       make(chan int, 1),
	}

	go h.runEngineLoop(bridgedConn)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.startupHandshake(ctx); err != nil {
		_ = h.Close() //nolint:errcheck // best-effort cleanup on startup failure
		return nil, err
	}
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			_ = h.Close() //nolint:errcheck // best-effort cleanup on bridge wait timeout
			return nil, fmt.Errorf("epe conformance: wait bridge ready: %w", ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if err := h.seedSessions(); err != nil {
		_ = h.Close() //nolint:errcheck // best-effort cleanup on session seed failure
		return nil, err
	}
	return h, nil
}

func (h *epeConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runEPEProducer(conn)
}

func (h *epeConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("epe conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("epe conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("epe conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("epe conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("epe conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *epeConformanceHarness) seedSessions() error {
	events := []string{
		`{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"router-id":"192.0.2.254","local":{"address":"192.0.2.10","as":65000},"remote":{"address":"192.0.2.1","as":65001,"router-id":"192.0.2.1"}},"state":"up"}}`,
		`{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"router-id":"192.0.2.254","local":{"address":"192.0.2.10","as":65000},"remote":{"address":"192.0.2.2","as":65002,"router-id":"192.0.2.2"}},"state":"up"}}`,
	}
	return h.bridge.DeliverEvents(events)
}

func (h *epeConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("epe conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running EPE producer.
func (h *epeConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("epe conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("epe conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceEPEVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("epe conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("epe conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("epe conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("epe conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceEPEApply, applyRaw)
	if err != nil {
		return fmt.Errorf("epe conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("epe conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("epe conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("epe conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceEPECommitted, committedRaw); err != nil {
		return fmt.Errorf("epe conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe returns the actual installed MPLS labels and emitted BGP-LS link
// snapshot observed from the in-memory EventBus.
func (h *epeConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.bus.observe(), nil
}

// Close shuts down the running EPE producer and restores the EventBus.
func (h *epeConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceEPEBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
		}
		h.bridge.CloseCallbacks()
		if err := h.engineMux.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		if err := h.engineConn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		if err := h.pluginConn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		<-h.done
		registry.SetEventBus(h.prevBus)
	})
	return closeErr
}
