// Design: docs/architecture/api/process-protocol.md -- participant filter delivery
// Related: ../server/participant_filter_delivery.go -- admission and live updates

package process

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ParticipantFilterReceipt belongs to one process and connection. Callers
// access it only inside WithParticipantFilter.
type ParticipantFilterReceipt struct {
	Applied     *rpc.BusParticipantFilter
	Scoped      bool
	Unsupported bool
}

type participantFilterDelivery struct {
	ctx     context.Context
	cancel  context.CancelFunc
	gate    chan struct{}
	receipt ParticipantFilterReceipt
}

var errFilterConnectionChanged = errors.New("participant filter connection changed")

// clearParticipantFilterLocked ends the old connection's callback worker.
// The caller must hold p.mu while installing or clearing the transport.
func (p *Process) clearParticipantFilterLocked() {
	if d := p.participantFilter; d != nil {
		d.cancel()
		p.participantFilter = nil
	}
}

func (p *Process) participantFilterFor(conn *ipc.PluginConn) (*participantFilterDelivery, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if conn == nil {
		return nil, errFilterConnectionChanged
	}
	if p.conn != conn {
		return nil, errFilterConnectionChanged
	}
	d := p.participantFilter
	if d == nil {
		parent := p.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithCancel(parent)
		d = &participantFilterDelivery{ctx: ctx, cancel: cancel, gate: make(chan struct{}, 1)}
		p.participantFilter = d
	}
	return d, nil
}

// ParticipantFilterContext ends when this process stops or replaces conn.
func (p *Process) ParticipantFilterContext(conn *ipc.PluginConn) (context.Context, error) {
	d, err := p.participantFilterFor(conn)
	if err != nil {
		return nil, err
	}
	return d.ctx, nil
}

// WithParticipantFilter serializes configure and filter callbacks for this
// connection and releases the process mutex before waiting or invoking f.
func (p *Process) WithParticipantFilter(ctx context.Context, conn *ipc.PluginConn, f func(*ParticipantFilterReceipt) error) error {
	d, err := p.participantFilterFor(conn)
	if err != nil {
		return err
	}
	select {
	case d.gate <- struct{}{}:
		defer func() { <-d.gate }()
	case <-ctx.Done():
		return ctx.Err()
	case <-d.ctx.Done():
		return errFilterConnectionChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.ctx.Err() != nil {
		return errFilterConnectionChanged
	}
	return f(&d.receipt)
}
