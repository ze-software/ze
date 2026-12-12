// Design: docs/architecture/api/commands.md -- a live view opened from a typed line is admitted as a stream is.

package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// viewAdmissionProbe is a fake live-view admission: it records each line it
// judged, refuses with refusal when set, and counts the closes of the
// accounting intervals it opened.
type viewAdmissionProbe struct {
	refusal error
	judged  []string
	ends    int
}

func (p *viewAdmissionProbe) admit(_ context.Context, line string) (func(), error) {
	p.judged = append(p.judged, line)
	if p.refusal != nil {
		return nil, p.refusal
	}
	return func() { p.ends++ }, nil
}

// viewFactoryProbe installs counting dashboard and ping factories on m and
// answers how many times each one ran: a factory that runs is a view that
// started its poller or its probes.
type viewFactoryProbe struct {
	dashboards int
	pings      int
}

func installViewFactoryProbe(m *Model) *viewFactoryProbe {
	probe := &viewFactoryProbe{}
	m.SetViewFactory(ViewKeyDashboard, DashboardFactory(func() (func() (string, error), error) {
		probe.dashboards++
		return func() (string, error) { return "{}", nil }, nil
	}))
	m.SetViewFactory(ViewKeyPing, PingFactory(func(context.Context, string, time.Duration, time.Duration, int, int) (<-chan map[string]any, context.CancelFunc, error) {
		probe.pings++
		return make(chan map[string]any), func() {}, nil
	}))
	return probe
}

// typeViewLine types line into a copy of m and presses Enter, answering the
// model and the command the key answered with, which it does not run. The
// caller's m is left as it was.
func typeViewLine(t *testing.T, m *Model, line string) (Model, tea.Cmd) {
	t.Helper()
	typed := *m
	typed.textInput.SetValue(line)
	next, cmd := typed.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	return mustModel(t, next), cmd
}

// TestTypedViewLineRefusedByAdmission asks whether a typed line that names a
// registered live view (the bare `monitor bgp` dashboard, the `monitor ping`
// view) is judged by the session's live-view admission before the view
// starts, and whether a refused line opens nothing.
//
// VALIDATES: AC-46, its Security goal row, for the live views: openTypedView
// hands the line as typed to the admission, and a refusal shows the refusal,
// installs no view, runs no view factory and schedules no poll.
// PREVENTS: a profile that denies `monitor bgp` but allows `show bgp`
// opening the dashboard, whose polls run `show bgp`; a denied `monitor ping`
// starting probes from the daemon.
// MUTATION: delete the `if err != nil` refusal in openTypedView; the view
// opens, its factory runs and the assertions on activeView and the factory
// count fail.
func TestTypedViewLineRefusedByAdmission(t *testing.T) {
	refusal := errors.New("Unauthorized")
	for _, line := range []string{"monitor bgp", "monitor ping 192.0.2.1"} {
		t.Run(line, func(t *testing.T) {
			m := NewCommandModel(FilesystemAuthorityOperatorLocal)
			factories := installViewFactoryProbe(&m)
			admission := &viewAdmissionProbe{refusal: refusal}
			m.SetLiveViewAdmission(admission.admit)

			m, cmd := typeViewLine(t, &m, line)

			if len(admission.judged) != 1 || admission.judged[0] != line {
				t.Fatalf("the admission judged %q, want the line as typed %q", admission.judged, line)
			}
			if m.activeView != nil {
				t.Errorf("a refused line opened the live view %T", m.activeView)
			}
			if factories.dashboards != 0 || factories.pings != 0 {
				t.Errorf("a refused line ran a view factory (dashboard %d, ping %d)", factories.dashboards, factories.pings)
			}
			if cmd != nil {
				t.Error("a refused line scheduled a poll")
			}
			if !errors.Is(m.Error(), refusal) {
				t.Errorf("the model shows %v, want the admission's refusal", m.Error())
			}
		})
	}
}

// TestAdmittedViewHoldsItsAccountingUntilItEnds asks whether the accounting
// interval an admitted view line opened stays open while its view runs and
// closes once when the view ends, whichever path ends it: the operator's
// key, the replacement by another view, or a start that opened nothing.
//
// VALIDATES: Model.Update closes the interval a view holds (viewAccounting)
// once the message took the view off the screen, openTypedView closes the
// interval of the view it replaces, and closes at once the interval of a
// line whose view did not open.
// PREVENTS: an accounting START with no STOP (RFC 8907 Section 8.3) for a
// view the operator stopped, or a STOP sent while the view still runs.
// MUTATION: delete the `shown.closeAccounting()` call in Model.Update; the
// Esc case keeps the interval open and its end count fails. Delete
// `prev.closeAccounting()` in openTypedView together with it; the
// replacement case fails too.
func TestAdmittedViewHoldsItsAccountingUntilItEnds(t *testing.T) {
	t.Run("the operator stops the view", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		factories := installViewFactoryProbe(&m)
		admission := &viewAdmissionProbe{}
		m.SetLiveViewAdmission(admission.admit)

		m, cmd := typeViewLine(t, &m, "monitor bgp")
		if m.activeDashboard() == nil || factories.dashboards != 1 {
			t.Fatalf("an admitted `monitor bgp` opened no dashboard (status %q, error %v)", m.statusMessage, m.Error())
		}
		if cmd == nil {
			t.Error("the admitted dashboard scheduled no first poll")
		}
		if admission.ends != 0 {
			t.Fatalf("the interval closed while the dashboard runs (%d closes)", admission.ends)
		}

		next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
		m = mustModel(t, next)
		if m.activeView != nil {
			t.Fatalf("Esc left the view %T open", m.activeView)
		}
		if admission.ends != 1 {
			t.Errorf("the interval closed %d times after the view stopped, want 1", admission.ends)
		}
		next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
		m = mustModel(t, next)
		if admission.ends != 1 {
			t.Errorf("a later message closed the interval again (%d closes)", admission.ends)
		}
	})

	t.Run("another view replaces it", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		installViewFactoryProbe(&m)
		admission := &viewAdmissionProbe{}
		m.SetLiveViewAdmission(admission.admit)

		// A `| log` view writes to the scrollback and lets the prompt
		// through, so the next typed line can replace it; a full-screen view
		// takes every key.
		m, _ = typeViewLine(t, &m, "monitor ping 192.0.2.1 | log")
		if m.activePingPiped() == nil {
			t.Fatalf("an admitted `monitor ping | log` opened no ping view (status %q, error %v)", m.statusMessage, m.Error())
		}
		m, _ = typeViewLine(t, &m, "monitor bgp")
		if m.activeDashboard() == nil {
			t.Fatalf("an admitted `monitor bgp` did not replace the ping view (status %q, error %v)", m.statusMessage, m.Error())
		}
		if admission.ends != 1 {
			t.Errorf("the replaced ping view's interval closed %d times, want 1", admission.ends)
		}
	})

	t.Run("the view does not open", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		admission := &viewAdmissionProbe{}
		m.SetLiveViewAdmission(admission.admit)

		m, _ = typeViewLine(t, &m, "monitor bgp")
		if m.activeView != nil {
			t.Fatalf("a model with no dashboard factory opened %T", m.activeView)
		}
		if admission.ends != 1 {
			t.Errorf("the interval of a view that did not open closed %d times, want 1", admission.ends)
		}
	})
}
