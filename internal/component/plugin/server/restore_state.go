// Design: docs/architecture/api/process-protocol.md -- owner-scoped restore input reads.
// Related: reload_tx.go -- the coordinator captures the participant's process and connection.

package server

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// RestoreImportHold owns affected BGP import admission for one restore.
type RestoreImportHold interface {
	Deadline() time.Time
	CompletionDeadline() time.Time
	Release()
	FailClosed()
}

type filterRestoreView struct {
	lifetime     context.Context
	txID         string
	participants map[string]reloadParticipant
	lookup       func(registration, digest string) (original string, data []byte, found bool, err error)
	keys         func(registration string, page int) ([]byte, bool, error)
}

// openFilterRestoreView admits reads of the lookup's immutable records only
// until the transaction ends or the view is released. The participant map
// is a snapshot of the process and connection captured by the coordinator.
func (s *Server) openFilterRestoreView(ctx context.Context, txID string, participants map[string]reloadParticipant, lookup func(string, string) (string, []byte, bool, error), keys ...func(string, int) ([]byte, bool, error)) (func(), error) {
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	if txID == "" {
		return nil, errors.New("restore input view needs a transaction")
	}
	if lookup == nil {
		return nil, errors.New("restore input view needs an input lookup")
	}
	view := &filterRestoreView{lifetime: ctx, txID: txID, participants: maps.Clone(participants), lookup: lookup}
	if len(keys) != 0 {
		view.keys = keys[0]
	}
	if !s.filterRestoreView.CompareAndSwap(nil, view) {
		return nil, errors.New("another configuration transaction holds the restore input view")
	}
	return func() { s.filterRestoreView.CompareAndSwap(view, nil) }, nil
}

type stateReadConnectionKey struct{}

// withStateReadConnection carries the authenticated request connection to the
// shared state handler. Reading proc.Conn at dispatch would let an old socket
// borrow the new socket's identity after a connection replacement.
func withStateReadConnection(ctx context.Context, method string, conn *ipc.PluginConn) context.Context {
	if conn == nil {
		return ctx
	}
	if method != rpc.MethodStateGet && !stateWriteMethod(method) {
		return ctx
	}
	return context.WithValue(ctx, stateReadConnectionKey{}, conn)
}

func (s *Server) readFilterRestoreView(ctx context.Context, proc *process.Process, key string) (rpc.StateOutput, error) {
	view := s.filterRestoreView.Load()
	txID, digest, valid := zefs.ParseFilterRestoreViewKey(key)
	pageTx, page, list := zefs.ParseFilterRestoreKeysPage(key)
	if list {
		txID, valid = pageTx, true
	}
	if !valid {
		return rpc.StateOutput{}, errors.New("invalid restore input reference")
	}
	if view == nil {
		return rpc.StateOutput{}, errors.New("restore input read has no active transaction view")
	}
	if view.txID != txID {
		return rpc.StateOutput{}, errors.New("restore input read belongs to another transaction")
	}
	participant := view.participants[proc.Name()]
	conn, _ := ctx.Value(stateReadConnectionKey{}).(*ipc.PluginConn)
	if participant.proc != proc {
		return rpc.StateOutput{}, errors.New("restore input read requires the captured plugin process")
	}
	if participant.conn != conn {
		return rpc.StateOutput{}, errors.New("restore input read requires the captured plugin connection")
	}
	if !participant.current(s) {
		return rpc.StateOutput{}, errors.New("the captured plugin connection is no longer current")
	}
	if err := context.Cause(view.lifetime); err != nil {
		return rpc.StateOutput{}, err
	}
	registration := proc.RegistrationName()
	var original string
	var data []byte
	var found bool
	var err error
	if list {
		if view.keys != nil {
			data, found, err = view.keys(registration, page)
		}
	} else {
		original, data, found, err = view.lookup(registration, digest)
	}
	if s.filterRestoreView.Load() != view {
		return rpc.StateOutput{}, errors.New("restore input read lost its captured view")
	}
	if !participant.current(s) {
		return rpc.StateOutput{}, errors.New("restore input read lost its captured view or plugin connection")
	}
	if cause := context.Cause(view.lifetime); cause != nil {
		return rpc.StateOutput{}, cause
	}
	if err != nil {
		return stateFailure(err, rpc.StateReadFailed), nil
	}
	// refuse-by-default: guards opStateGet -- a legitimate missing capture uses the existing StateAbsent outcome
	if !found {
		return rpc.StateOutput{Status: rpc.StateAbsent}, nil
	}
	if list {
		if len(data) > rpc.StateDataMaxFor(key) {
			return stateFailure(errors.New("captured key page exceeds the state data limit"), rpc.StateReadFailed), nil
		}
		return rpc.StateOutput{Status: rpc.StateOK, Data: data}, nil
	}
	if zefs.IsFilterRestoreViewKey(original) {
		return rpc.StateOutput{}, errors.New("restore input reference cannot resolve to a second view")
	}
	if zefs.FilterRestoreViewKey(txID, original) != key {
		return rpc.StateOutput{}, errors.New("restore input reference does not match its original key")
	}
	if !statestore.PluginKeyReadable(registration, original) {
		return rpc.StateOutput{}, errors.New("restore input read has no grant to the original state key")
	}
	if len(data) > rpc.StateDataMaxFor(original) {
		return stateFailure(errors.New("captured value exceeds original state data limit"), rpc.StateReadFailed), nil
	}
	return rpc.StateOutput{Status: rpc.StateOK, Data: data}, nil
}
