// Design: docs/architecture/l2tp/bng-5-pppoe.md -- OD-2 backend failure lifecycle
// Related: subsystem.go, dataplane/lifecycle.go -- outage drain, Form 1 hold/adoption, and recovery

package pppoe

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

const (
	lifecycleInitialBackoff = 200 * time.Millisecond
	lifecycleMaxBackoff     = 5 * time.Second
	lifecycleDrainTimeout   = 30 * time.Second
	lifecycleRecoverTimeout = 30 * time.Second
)

func (s *Subsystem) admissionPermitFunc() func() (dataplane.LifecyclePermit, bool) {
	if s.lifecycleWatch == nil {
		return nil
	}
	return s.lifecycleWatch.Admission
}

func (s *Subsystem) detachLifecycleLocked() (*dataplane.LifecycleWatch, chan struct{}, chan struct{}) {
	watch := s.lifecycleWatch
	stop := s.lifecycleStop
	done := s.lifecycleDone
	s.lifecycleWatch = nil
	s.lifecycleStop = nil
	s.lifecycleDone = nil
	if watch != nil {
		watch.Close()
	}
	if stop != nil {
		select {
		case <-stop:
		default:
			close(stop)
		}
	}
	return watch, stop, done
}

func joinLifecycleWorker(watch *dataplane.LifecycleWatch, stop, done chan struct{}) {
	if watch != nil {
		watch.Close()
	}
	if stop != nil {
		select {
		case <-stop:
		default:
			close(stop)
		}
	}
	if done != nil {
		<-done
	}
}

// joinLifecycleWorkerLocked MUST be called with lifecycleMu held. It closes
// the watch and stop signal, drops lifecycleMu while joining the worker (so a
// worker waiting for lifecycleMu cannot deadlock), and re-acquires lifecycleMu.
func (s *Subsystem) joinLifecycleWorkerLocked() {
	watch, stop, done := s.detachLifecycleLocked()
	if done == nil {
		return
	}
	s.lifecycleMu.Unlock()
	joinLifecycleWorker(watch, stop, done)
	s.lifecycleMu.Lock()
}

func (s *Subsystem) runLifecycleWorker(watch *dataplane.LifecycleWatch, stop, done chan struct{}) {
	defer close(done)
	var drainedLoss uint64
	needsRecover := false
	backoff := lifecycleInitialBackoff

	for {
		select {
		case <-stop:
			return
		default:
		}
		obs := watch.Snapshot()
		if !obs.Valid() {
			return
		}
		if obs.Closed() {
			if err := obs.Failure(); err != nil {
				reportBackendLost("")
				s.logger.Error("pppoe: backend lifecycle watch failed", "error", err, "code", codeDoctorPPPoEBackendLost)
			}
			return
		}

		if obs.LossSequence() > drainedLoss {
			if s.drainForBackendLoss(stop) {
				drainedLoss = obs.LossSequence()
				needsRecover = true
				backoff = lifecycleInitialBackoff
			}
			continue
		}

		if obs.Unavailable() {
			select {
			case <-watch.Changed():
			case <-stop:
				return
			}
			continue
		}

		if obs.Held() {
			select {
			case <-watch.Changed():
			case <-stop:
				return
			}
			continue
		}

		if obs.ResumeRequested() {
			s.reconcileAdoptedBackend(watch, obs, stop)
			continue
		}

		if needsRecover && obs.RetryRequested() {
			err := s.recoverBackend(watch, obs, stop)
			if err == nil {
				needsRecover = false
				backoff = lifecycleInitialBackoff
				continue
			}
			s.logger.Warn("pppoe: backend recovery deferred", "error", err, "code", codeDoctorPPPoEBackendLost)
			if watch.Snapshot().LossSequence() > drainedLoss {
				continue
			}
			if watch.Snapshot().Unavailable() {
				continue
			}
			timer := time.NewTimer(backoff)
			select {
			case <-watch.Changed():
				timer.Stop()
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
				backoff = min(backoff*2, lifecycleMaxBackoff)
			}
			continue
		}

		select {
		case <-watch.Changed():
		case <-stop:
			return
		}
	}
}

func watchLifecycleStopCancel(stop, ctxDone <-chan struct{}, cancel context.CancelFunc) {
	select {
	case <-stop:
		cancel()
	case <-ctxDone:
	}
}

func (s *Subsystem) stopContext(stop <-chan struct{}, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	go watchLifecycleStopCancel(stop, ctx.Done(), cancel)
	return ctx, cancel
}

func (s *Subsystem) drainForBackendLoss(stop chan struct{}) bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.lifecycleStop != stop {
		return false
	}

	backendName := ""
	if s.backend != nil {
		backendName = s.backend.Name()
	}
	reportBackendLost(backendName)
	s.logger.Warn("pppoe: session data-plane backend lost", "backend", backendName, "code", codeDoctorPPPoEBackendLost)

	s.dispatchMu.Lock()
	s.discoveryPaused = true
	s.dispatchMu.Unlock()

	s.mu.Lock()
	servers := make([]*InterfaceServer, 0, len(s.servers))
	for _, srv := range s.servers {
		servers = append(servers, srv)
	}
	accesses := s.accesses
	readStop := s.stop
	readDone := s.readDone
	s.mu.Unlock()

	if readStop != nil {
		select {
		case <-readStop:
		default:
			close(readStop)
		}
	}
	if readDone != nil {
		<-readDone
	}

	s.mu.Lock()
	fd := s.discFD
	s.discFD = -1
	s.stop = nil
	s.readDone = nil
	s.mu.Unlock()
	if fd >= 0 {
		closeDiscoverySocketFn(fd)
	}

	drainCtx, cancel := s.stopContext(stop, lifecycleDrainTimeout)
	defer cancel()
	for _, srv := range servers {
		if err := s.closeInterfaceNoPADT(drainCtx, srv); err != nil {
			s.logger.Warn("pppoe: backend loss drain incomplete", "interface", srv.ifName, "error", err, "code", codeDoctorPPPoEBackendLost)
		}
	}
	s.mu.Lock()
	s.servers = nil
	s.accesses = nil
	s.mu.Unlock()
	if accesses != nil {
		if err := accessReleaseError(closeAccessConfiguration(accesses.accesses, nil)); err != nil {
			s.logger.Warn("pppoe: backend loss access cleanup failed", "error", err, "code", codeDoctorPPPoEBackendLost)
		}
	}
	return true
}

func (s *Subsystem) reconcileAdoptedBackend(watch *dataplane.LifecycleWatch, obs dataplane.LifecycleObservation, stop chan struct{}) {
	s.lifecycleMu.Lock()
	if s.lifecycleStop != stop {
		s.lifecycleMu.Unlock()
		return
	}
	backend := s.backend
	s.lifecycleMu.Unlock()

	if backend != nil {
		ctx, cancel := s.stopContext(stop, lifecycleRecoverTimeout)
		if err := backend.Reconcile(ctx); err != nil {
			s.logger.Warn("pppoe: background VPP reconciliation after adoption reported errors", "backend", backend.Name(), "error", err, "code", codeDoctorPPPoEBackendLost)
		}
		cancel()
	}
	watch.Admit(obs)
}

func (s *Subsystem) recoverBackend(watch *dataplane.LifecycleWatch, obs dataplane.LifecycleObservation, stop chan struct{}) error {
	s.lifecycleMu.Lock()
	if s.lifecycleStop != stop {
		s.lifecycleMu.Unlock()
		return errors.New("pppoe: backend recovery superseded")
	}
	backend := s.backend
	s.lifecycleMu.Unlock()

	if backend == nil {
		return errors.New("pppoe: no session backend registered for recovery")
	}
	ctx, cancel := s.stopContext(stop, lifecycleRecoverTimeout)
	defer cancel()

	if err := backend.Reconcile(ctx); err != nil {
		s.logger.Warn("pppoe: pre-recovery VPP reconciliation reported errors", "backend", backend.Name(), "error", err, "code", codeDoctorPPPoEBackendLost)
	}
	select {
	case <-stop:
		return errors.New("pppoe: backend recovery stopped")
	default:
	}

	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.lifecycleStop != stop {
		return errors.New("pppoe: backend recovery superseded")
	}
	if !s.params.Enabled {
		clearBackendLost()
		return nil
	}
	if len(s.params.Interfaces) == 0 {
		clearBackendLost()
		return nil
	}

	accesses, err := prepareAccessConfiguration(ctx, backend, s.params.Interfaces, nil)
	if err != nil {
		return fmt.Errorf("prepare recovery accesses for backend %s: %w", backend.Name(), err)
	}
	fd, err := openDiscoverySocketFn(accesses.namespace)
	if err != nil {
		_ = closeAccessConfiguration(accesses.accesses, nil)
		return fmt.Errorf("open recovery discovery socket: %w", err)
	}
	if err := setDiscoveryRecvTimeoutFn(fd, 100*time.Millisecond); err != nil {
		closeDiscoverySocketFn(fd)
		_ = closeAccessConfiguration(accesses.accesses, nil)
		return fmt.Errorf("set recovery discovery socket timeout: %w", err)
	}
	servers := make(map[int]*InterfaceServer, len(s.params.Interfaces))
	for i := range s.params.Interfaces {
		ic := &s.params.Interfaces[i]
		srv, srvErr := s.newInterfaceServer(ic, &s.params, backend, accesses.accesses[ic.Name])
		if srvErr != nil {
			closeDiscoverySocketFn(fd)
			_ = closeAccessConfiguration(accesses.accesses, nil)
			return fmt.Errorf("build recovery server for %s: %w", ic.Name, srvErr)
		}
		srv.discFD = fd
		srv.admissionPermit = watch.Admission
		servers[srv.ifIndex] = srv
	}
	if !watch.Admit(obs) {
		closeDiscoverySocketFn(fd)
		_ = closeAccessConfiguration(accesses.accesses, nil)
		return errors.New("pppoe: backend admission changed before recovery completed")
	}

	s.dispatchMu.Lock()
	s.mu.Lock()
	s.servers = servers
	s.accesses = accesses
	s.discFD = fd
	s.stop = make(chan struct{})
	s.readDone = make(chan struct{})
	s.discoveryPaused = false
	s.mu.Unlock()
	s.dispatchMu.Unlock()

	clearBackendLost()
	go s.discoveryReader()
	s.logger.Info("pppoe: session data-plane backend recovered", "backend", backend.Name(), "interfaces", len(servers))
	return nil
}
