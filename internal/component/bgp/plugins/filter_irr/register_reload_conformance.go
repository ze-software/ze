// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_irr

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceIRRVerify    = "ze-plugin-callback:config-verify"
	conformanceIRRApply     = "ze-plugin-callback:config-apply"
	conformanceIRRCommitted = "ze-plugin-callback:config-committed"
	conformanceIRRComplete  = "ze-plugin-callback:config-complete"
	conformanceIRRExecCmd   = "ze-plugin-callback:execute-command"
	conformanceIRRBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      irrConformanceTrees,
		NewHarness: newIRRConformanceHarness,
	}); err != nil {
		panic("BUG: " + pluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type irrObservedEntry struct {
	ASSet  string
	Filter string
	Peers  []string
}

type irrShowPayload struct {
	Entries []struct {
		Filter string   `json:"filter"`
		ASSet  string   `json:"as-set"`
		Peers  []string `json:"peers"`
	} `json:"entries"`
}

type irrConformanceHarness struct {
	roots      []string
	prevTree   map[string]any
	bridge     *rpc.DirectBridge
	engineConn net.Conn
	pluginConn net.Conn
	engineMux  *rpc.MuxConn
	done       chan int
	closeOnce  sync.Once
	txSeq      int64
}

const (
	irrKeyASSet            = "as-set"
	irrKeySession          = "session"
	irrKeyRemote           = "remote"
	conformanceIRRRouterID = "192.0.2.1"
)

func irrConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"router-id": conformanceIRRRouterID,
			irrKeySession: map[string]any{
				columnASN: map[string]any{
					"local": "65000",
				},
			},
			"peer": map[string]any{
				"peer-a": map[string]any{
					"connection": map[string]any{
						irrKeyRemote: map[string]any{
							"ip": conformanceIRRRouterID,
						},
					},
					irrKeySession: map[string]any{
						columnASN: map[string]any{
							irrKeyRemote: "65001",
						},
						"irr": map[string]any{
							irrKeyASSet: "AS-ALPHA",
						},
					},
					"filter": map[string]any{
						"import": map[string]any{
							"filters": []string{pluginName},
							"final":   "accept",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			"router-id": conformanceIRRRouterID,
			irrKeySession: map[string]any{
				columnASN: map[string]any{
					"local": "65000",
				},
			},
			"peer": map[string]any{
				"peer-b": map[string]any{
					"connection": map[string]any{
						irrKeyRemote: map[string]any{
							"ip": "192.0.2.2",
						},
					},
					irrKeySession: map[string]any{
						columnASN: map[string]any{
							irrKeyRemote: "65002",
						},
						"irr": map[string]any{
							irrKeyASSet: "AS-BETA",
						},
					},
					"filter": map[string]any{
						"import": map[string]any{
							"filters": []string{pluginName},
							"final":   "accept",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newIRRConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodStateGet:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		case rpc.MethodStatePut, rpc.MethodStateRemove:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
		case rpc.MethodStateList:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
		case rpc.MethodReportIssue, rpc.MethodEmitEvent, rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
			return json.RawMessage("{}"), nil
		default:
			return nil, fmt.Errorf("filter-irr conformance: unexpected RPC method %q", method)
		}
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &irrConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(pluginName),
		bridge:     bridge,
		engineConn: engineConn,
		pluginConn: pluginConn,
		engineMux:  engineMux,
		done:       make(chan int, 1),
	}

	go h.runEngineLoop(bridgedConn)

	ctx := context.Background()
	if err := h.startupHandshake(ctx); err != nil {
		_ = h.Close() //nolint:errcheck // best-effort cleanup on startup failure
		return nil, err
	}
	return h, nil
}

func (h *irrConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runFilterIRR(conn)
}

func (h *irrConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-irr conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-irr conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-irr conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-irr conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-irr conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *irrConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-irr conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, commits, and completes tree on the running plugin instance.
func (h *irrConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-irr conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-irr conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceIRRVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-irr conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-irr conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-irr conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-irr conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceIRRApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-irr conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-irr conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-irr conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	id := txID.String()
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": id})
	if err != nil {
		return fmt.Errorf("filter-irr conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceIRRCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-irr conformance: committed callback: %w", err)
	}

	completeRaw, err := json.Marshal(rpc.ConfigCompleteInput{
		TransactionID: id,
		Accepted:      true,
		DeadlineMS:    time.Now().Add(10 * time.Second).UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("filter-irr conformance: marshal complete: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceIRRComplete, completeRaw); err != nil {
		return fmt.Errorf("filter-irr conformance: complete callback: %w", err)
	}

	h.prevTree = tree
	return nil
}

// Observe queries the running plugin via show bgp irr and returns sorted entries.
func (h *irrConformanceHarness) Observe(ctx context.Context) (any, error) {
	reqRaw, err := json.Marshal(rpc.ExecuteCommandInput{Command: cmdShowIRR})
	if err != nil {
		return nil, fmt.Errorf("filter-irr conformance: marshal show command: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceIRRExecCmd, reqRaw)
	if err != nil {
		return nil, fmt.Errorf("filter-irr conformance: execute show command: %w", err)
	}
	var cmdOut rpc.ExecuteCommandOutput
	if err := json.Unmarshal(respRaw, &cmdOut); err != nil {
		return nil, fmt.Errorf("filter-irr conformance: decode command output: %w", err)
	}
	if cmdOut.Status == rpc.StatusError {
		return nil, fmt.Errorf("filter-irr conformance: show command error: %s", string(cmdOut.Data))
	}

	dataRaw, err := json.Marshal(cmdOut.Data)
	if err != nil {
		return nil, fmt.Errorf("filter-irr conformance: marshal command data: %w", err)
	}
	var payload irrShowPayload
	if err := json.Unmarshal(dataRaw, &payload); err != nil {
		return nil, fmt.Errorf("filter-irr conformance: decode show payload: %w", err)
	}

	observed := make([]irrObservedEntry, 0, len(payload.Entries))
	for i := range payload.Entries {
		peers := slices.Clone(payload.Entries[i].Peers)
		slices.Sort(peers)
		observed = append(observed, irrObservedEntry{
			ASSet:  payload.Entries[i].ASSet,
			Filter: payload.Entries[i].Filter,
			Peers:  peers,
		})
	}
	slices.SortFunc(observed, func(a, b irrObservedEntry) int {
		if c := cmp.Compare(a.ASSet, b.ASSet); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Filter, b.Filter); c != 0 {
			return c
		}
		return slices.Compare(a.Peers, b.Peers)
	})
	return observed, nil
}

// Close shuts down the running plugin instance cleanly.
func (h *irrConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceIRRBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
	})
	return closeErr
}
