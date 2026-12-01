// Design: docs/architecture/api/process-protocol.md -- drain captured native publishers before rebasing.

package server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stateWriteAdmission struct {
	sync.Mutex
	owners map[string]*stateWriter
}

type stateWriter struct {
	active  int
	drained chan struct{}
	frozen  bool
}

type stateWriteTicket struct{}

func stateWriteMethod(method string) bool {
	switch method {
	case rpc.MethodStatePut, rpc.MethodStateRemove, rpc.MethodStateIncrement:
		return true
	default:
		return false
	}
}

// admitStateWrite captures socket requests in receive order, before the
// reader starts their handler goroutines. The returned finish covers the
// physical storage write even if the calling plugin times out.
func (s *Server) admitStateWrite(ctx context.Context, proc *process.Process, conn *ipc.PluginConn, method string) (context.Context, func(), error) {
	if !stateWriteMethod(method) {
		return ctx, func() {}, nil
	}
	if conn != nil && proc.Conn() != conn {
		return nil, nil, errors.New("state write requires the current plugin connection")
	}
	if err := context.Cause(ctx); err != nil {
		return nil, nil, err
	}
	owner := proc.RegistrationName()
	writes := &s.stateWrites
	writes.Lock()
	writer := writes.get(owner)
	if writer.frozen {
		writes.Unlock()
		return nil, nil, fmt.Errorf("filter restore is holding state publication for %s", owner)
	}
	if writer.active == 0 {
		writer.drained = make(chan struct{})
	}
	writer.active++
	writes.Unlock()
	finish := sync.OnceFunc(func() {
		writes.Lock()
		writer.active--
		if writer.active == 0 {
			close(writer.drained)
			if !writer.frozen {
				delete(writes.owners, owner)
			}
		}
		writes.Unlock()
	})
	return context.WithValue(ctx, stateWriteTicket{}, finish), finish, nil
}

// beginStateWrite serves transports without a separate request reader. The
// socket reader may already own a ticket for this write.
func (s *Server) beginStateWrite(ctx context.Context, proc *process.Process, method string) (func(), error) {
	conn, _ := ctx.Value(stateReadConnectionKey{}).(*ipc.PluginConn)
	if conn != nil && proc.Conn() != conn {
		return nil, errors.New("state write requires the current plugin connection")
	}
	if finish, _ := ctx.Value(stateWriteTicket{}).(func()); finish != nil {
		return finish, nil
	}
	_, finish, err := s.admitStateWrite(ctx, proc, conn, method)
	return finish, err
}

func (w *stateWriteAdmission) get(owner string) *stateWriter {
	if w.owners == nil {
		w.owners = make(map[string]*stateWriter)
	}
	writer := w.owners[owner]
	if writer == nil {
		writer = &stateWriter{}
		w.owners[owner] = writer
	}
	return writer
}

func (w *stateWriteAdmission) freeze(ctx context.Context, owners []string) (func(), error) {
	var pending []<-chan struct{}
	w.Lock()
	for _, owner := range owners {
		writer := w.get(owner)
		writer.frozen = true
		if writer.active > 0 {
			pending = append(pending, writer.drained)
		}
	}
	w.Unlock()
	release := func() {
		w.Lock()
		defer w.Unlock()
		for _, owner := range owners {
			writer := w.owners[owner]
			if writer == nil {
				continue
			}
			writer.frozen = false
			if writer.active == 0 {
				delete(w.owners, owner)
			}
		}
	}
	for _, drained := range pending {
		select {
		case <-drained:
		case <-ctx.Done():
			release()
			return nil, context.Cause(ctx)
		}
	}
	return release, nil
}
