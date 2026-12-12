// Design: docs/architecture/api/commands.md -- a live view opened from a typed line is admitted as a stream is
// Overview: model.go -- TUI model struct and update dispatch
// Related: view_registry.go -- the registered live views a typed line opens
// Related: model_keys.go -- the typed-line entry that opens a view

package cli

import (
	"context"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
)

// LiveViewAdmission admits a typed line before the live view it names opens.
// Type alias of contract.LiveViewAdmission so ssh and hub use the same type.
type LiveViewAdmission = contract.LiveViewAdmission

// viewAccounting holds the close of the accounting interval the admission of
// a view's typed line opened. Every live view embeds it, so the interval
// lives with the view it accounts for, never on the Model. A view opened
// without an admission (the attached console, the browser driver) holds
// none. NOT safe for concurrent use: Update owns the active view.
type viewAccounting struct {
	end func()
}

// holdAccounting gives the view the close of its admitted line's interval.
func (a *viewAccounting) holdAccounting(end func()) {
	a.end = end
}

// closeAccounting closes the held interval once; a later call does nothing.
func (a *viewAccounting) closeAccounting() {
	end := a.end
	if end == nil {
		return
	}
	a.end = nil
	end()
}

// SetLiveViewAdmission installs the admission every typed line that opens a
// registered live view passes before the view starts. An authenticated
// session (SSH, the `ze cli` TUI) MUST install one: without it, the line that
// opens the BGP dashboard or the ping and traceroute views reaches its
// factory unauthorized and unaccounted, while the same command on the exec
// stream is refused.
//
// A model with no admission is the attached console's (`ze start --cli`),
// which authenticates nobody and keeps every verb, as its config mode has no
// config authorizer (SetConfigAuthorizer). The nil admission is that
// console's guard, never a default an authenticated surface may rely on.
func (m *Model) SetLiveViewAdmission(admit LiveViewAdmission) {
	m.liveViewAdmission = admit
}

// openTypedView opens the live view spec registers for a line the operator
// typed. The line is admitted first (SetLiveViewAdmission): a refused line
// shows the refusal, opens nothing and calls no view factory. An admitted
// line whose view does not open (no factory, a bad argument) closes its
// accounting interval at once; the view that opens holds the interval until
// it stops (Model.Update closes it) or the session ends.
//
// A view replaced by the new one releases its live poller and closes its own
// interval; a failed start leaves the old view running untouched.
func (m *Model) openTypedView(spec viewSpec, input string) tea.Cmd {
	end, err := m.admitTypedView(input)
	// refuse-by-default: guards Model.Update -- the refusal is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
	if err != nil {
		m.setError(err)
		return nil
	}
	prev := m.activeView
	cmd := spec.start(m, input)
	if m.activeView == prev {
		end()
		return cmd
	}
	if prev != nil {
		prev.release()
		prev.closeAccounting()
	}
	m.activeView.holdAccounting(end)
	return cmd
}

// admitTypedView runs the model's admission over a typed view line and
// answers the close of the accounting interval it opened, safe to call more
// than once. The interval also closes when the session ends (Model.Close
// ends the dispatch context), so a session that ends with the view open
// never leaves it open.
func (m *Model) admitTypedView(input string) (func(), error) {
	// The attached console's guard (SetLiveViewAdmission): it authenticates
	// nobody, so its view line has no interval to close.
	if m.liveViewAdmission == nil {
		return func() {}, nil
	}
	ctx := m.dispatch.ctx
	end, err := m.liveViewAdmission(ctx, input)
	if err != nil {
		return nil, err
	}
	once := sync.OnceFunc(end)
	stop := context.AfterFunc(ctx, once)
	return func() {
		stop()
		once()
	}, nil
}
