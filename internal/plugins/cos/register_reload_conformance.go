// Design: docs/architecture/traffic/cos-plugin.md -- reload conformance fixture
// Related: register.go -- plugin registration and runPlugin lifecycle

package cos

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
	coreCos "github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceMethodDeclareCapabilities = "ze-plugin-engine:declare-capabilities"
	conformanceMethodReady               = "ze-plugin-engine:ready"
	conformanceCallbackConfigure         = "ze-plugin-callback:configure"
	conformanceCallbackShareRegistry     = "ze-plugin-callback:share-registry"
	conformanceCallbackConfigVerify      = "ze-plugin-callback:config-verify"
	conformanceCallbackConfigApply       = "ze-plugin-callback:config-apply"
	conformanceCallbackConfigCommitted   = "ze-plugin-callback:config-committed"
	conformanceExitTimeout               = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: cos: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootClassOfService: map[string]any{
			"ieee-802.1p": map[string]any{
				"gold": map[string]any{
					cosKeyIngress: map[string]any{
						cosKeyPCP: map[string]any{
							"0": map[string]any{cosKeyPriority: "0"},
							"5": map[string]any{cosKeyPriority: "5"},
						},
					},
					cosKeyEgress: map[string]any{
						cosKeyPriority: map[string]any{
							"5": map[string]any{cosKeyPCP: "5"},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootClassOfService: map[string]any{
			"ieee-802.1p": map[string]any{
				"silver": map[string]any{
					cosKeyIngress: map[string]any{
						cosKeyPCP: map[string]any{
							"3": map[string]any{cosKeyPriority: "2"},
						},
					},
					cosKeyEgress: map[string]any{
						cosKeyPriority: map[string]any{
							"2": map[string]any{cosKeyPCP: "3"},
						},
					},
				},
				"bronze": map[string]any{
					cosKeyIngress: map[string]any{
						cosKeyPCP: map[string]any{
							"1": map[string]any{cosKeyPriority: "1"},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceMapEntry struct {
	From uint32
	To   uint32
}

type conformanceProfileView struct {
	Name    string
	Ingress []conformanceMapEntry
	Egress  []conformanceMapEntry
}

type conformanceHarness struct {
	prevProfiles map[string]coreCos.Profile

	started   bool
	prevTree  map[string]any
	txSeq     int
	mux       *rpc.MuxConn
	pluginEnd net.Conn
	engineEnd net.Conn
	serveStop context.CancelFunc
	exited    chan int
	serveDone chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	prevProfiles := coreCos.All()
	coreCos.Replace(nil)
	return &conformanceHarness{
		prevProfiles: prevProfiles,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRootClassOfService})
	if err != nil {
		return fmt.Errorf("cos build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("cos config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("cos config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootClassOfService}},
	})
	if err != nil {
		return fmt.Errorf("cos config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("cos config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("cos config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootClassOfService})
	if err != nil {
		return fmt.Errorf("cos build initial sections: %w", err)
	}

	pluginEnd, engineEnd := net.Pipe()
	h.pluginEnd = pluginEnd
	h.engineEnd = engineEnd
	h.mux = rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	h.exited = make(chan int, 1)
	h.serveDone = make(chan struct{})
	serveCtx, serveStop := context.WithCancel(context.Background())
	h.serveStop = serveStop

	go h.runPlugin(pluginEnd)

	if err := h.expectAndAnswer(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      Name,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("cos configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("cos share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("cos runtime-ready: %w", err)
	}
	h.prevTree = tree
	h.started = true
	return nil
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.exited <- runPlugin(conn)
}

func (h *conformanceHarness) expectAndAnswer(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("cos: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("cos: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("cos: waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) serveRPCs(ctx context.Context) {
	defer close(h.serveDone)
	for {
		select {
		case req, ok := <-h.mux.Requests():
			if !ok {
				return
			}
			_ = h.mux.SendOK(ctx, req.ID) //nolint:errcheck // best-effort conformance reply during teardown
		case <-ctx.Done():
			return
		}
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	all := coreCos.All()
	if len(all) == 0 {
		return nil, errors.New("cos: no profiles installed in coreCos registry")
	}
	names := make([]string, 0, len(all))
	for name := range all {
		names = append(names, name)
	}
	slices.Sort(names)

	out := make([]conformanceProfileView, 0, len(names))
	for _, name := range names {
		p := all[name]
		pv := conformanceProfileView{Name: name}
		for from, to := range p.IngressMap {
			pv.Ingress = append(pv.Ingress, conformanceMapEntry{From: from, To: to})
		}
		for from, to := range p.EgressMap {
			pv.Egress = append(pv.Egress, conformanceMapEntry{From: from, To: to})
		}
		slices.SortFunc(pv.Ingress, func(a, b conformanceMapEntry) int {
			return cmp.Compare(a.From, b.From)
		})
		slices.SortFunc(pv.Egress, func(a, b conformanceMapEntry) int {
			return cmp.Compare(a.From, b.From)
		})
		out = append(out, pv)
	}
	return out, nil
}

func (h *conformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		if h.serveStop != nil {
			h.serveStop()
		}
		if h.mux != nil {
			_ = h.mux.Close() //nolint:errcheck // teardown
		}
		if h.engineEnd != nil {
			_ = h.engineEnd.Close() //nolint:errcheck // teardown
		}
		if h.pluginEnd != nil {
			_ = h.pluginEnd.Close() //nolint:errcheck // teardown
		}
		if h.serveDone != nil {
			<-h.serveDone
		}
		if h.exited != nil {
			select {
			case <-h.exited:
			case <-time.After(conformanceExitTimeout):
				h.closeErr = errors.New("cos: plugin did not exit within timeout")
			}
		}
		coreCos.Replace(h.prevProfiles)
	})
	return h.closeErr
}

func checkConformanceStatus(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var resp struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if resp.Status != "" && resp.Status != rpc.StatusOK {
		return errors.New(resp.Error)
	}
	return nil
}
