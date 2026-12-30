// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package bmp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceBMPVerify    = "ze-plugin-callback:config-verify"
	conformanceBMPApply     = "ze-plugin-callback:config-apply"
	conformanceBMPCommitted = "ze-plugin-callback:config-committed"
	conformanceBMPExecute   = "ze-plugin-callback:execute-command"
	conformanceBMPBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(bmpPluginName, registry.ReloadConformanceFixture{
		Trees:      bmpConformanceTrees,
		NewHarness: newBMPConformanceHarness,
	}); err != nil {
		panic("BUG: " + bmpPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type bmpObservedCollector struct {
	Name    string
	Address string
	Port    uint16
}

type bmpConformanceHarness struct {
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
	fieldPort    = "port"
	loopbackIPv4 = "127.0.0.1"
)

func bmpConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				"asn": map[string]any{"local": "65000"},
			},
			protocolBMP: map[string]any{
				"sender": map[string]any{
					"route-monitoring-policy": "pre-policy",
					"collector": map[string]any{
						"col-a": map[string]any{
							fieldAddress:     loopbackIPv4,
							fieldPort:        "1",
							"source-address": loopbackIPv4,
						},
					},
				},
			},
		},
		"environment": map[string]any{
			protocolBMP: map[string]any{
				"enabled":      "true",
				"max-sessions": "10",
				"server": map[string]any{
					"srv-a": map[string]any{
						"ip":      loopbackIPv4,
						fieldPort: "0",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				"asn": map[string]any{"local": "65000"},
			},
			protocolBMP: map[string]any{
				"sender": map[string]any{
					"route-monitoring-policy": "post-policy",
					"collector": map[string]any{
						"col-b": map[string]any{
							fieldAddress:     loopbackIPv4,
							fieldPort:        "2",
							"source-address": loopbackIPv4,
						},
					},
				},
			},
		},
		"environment": map[string]any{
			protocolBMP: map[string]any{
				"enabled":      "true",
				"max-sessions": "20",
				"server": map[string]any{
					"srv-b": map[string]any{
						"ip":      loopbackIPv4,
						fieldPort: "0",
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newBMPConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &bmpConformanceHarness{
		roots:      []string{configRootBGP, configRootEnvironment, configRootSystem, policy.RootName},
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

func (h *bmpConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runBMPPlugin(conn)
}

func (h *bmpConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("bmp conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("bmp conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("bmp conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("bmp conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("bmp conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *bmpConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("bmp conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *bmpConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("bmp conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("bmp conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceBMPVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("bmp conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("bmp conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("bmp conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("bmp conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceBMPApply, applyRaw)
	if err != nil {
		return fmt.Errorf("bmp conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("bmp conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("bmp conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("bmp conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceBMPCommitted, committedRaw); err != nil {
		return fmt.Errorf("bmp conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe queries `show bmp` over the bridge and returns sorted collector entries.
func (h *bmpConformanceHarness) Observe(ctx context.Context) (any, error) {
	cmdRaw, err := json.Marshal(rpc.ExecuteCommandInput{Command: cmdShowBMP})
	if err != nil {
		return nil, fmt.Errorf("bmp conformance: marshal command: %w", err)
	}
	outRaw, err := h.bridge.SendCallback(ctx, conformanceBMPExecute, cmdRaw)
	if err != nil {
		return nil, fmt.Errorf("bmp conformance: execute command: %w", err)
	}
	var cmdOut rpc.ExecuteCommandOutput
	if err := json.Unmarshal(outRaw, &cmdOut); err != nil {
		return nil, fmt.Errorf("bmp conformance: decode command output: %w", err)
	}
	if cmdOut.Status == rpc.StatusError {
		return nil, fmt.Errorf("bmp conformance: command failed: %s", string(cmdOut.Data))
	}
	var payload struct {
		Collectors []collectorStatus `json:"collectors"`
	}
	if err := json.Unmarshal(cmdOut.Data, &payload); err != nil {
		return nil, fmt.Errorf("bmp conformance: decode show bmp payload: %w", err)
	}
	observed := make([]bmpObservedCollector, 0, len(payload.Collectors))
	for _, col := range payload.Collectors {
		observed = append(observed, bmpObservedCollector{
			Name:    col.Name,
			Address: col.Address,
			Port:    col.Port,
		})
	}
	slices.SortFunc(observed, func(a, b bmpObservedCollector) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Address, b.Address), cmp.Compare(a.Port, b.Port))
	})
	return observed, nil
}

// Close shuts down the running BMP plugin and joins all sender/receiver goroutines.
func (h *bmpConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceBMPBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
