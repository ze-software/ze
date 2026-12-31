// Design: docs/architecture/fleet-config.md -- managed listener reload.
// Design: docs/architecture/pki/tls-listeners.md -- certificate preparation and rotation.
package hub

import (
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type managedCertSource struct {
	name  string
	hosts []string
	get   func(*tls.ClientHelloInfo) (*tls.Certificate, error)
}

func cloneManagedListeners(listens []ManagedListener) []ManagedListener {
	cloned := make([]ManagedListener, 0, len(listens))
	for _, listen := range listens {
		listen.Clients = maps.Clone(listen.Clients)
		labels := make(map[string]map[string]string, len(listen.ClientLabels))
		for name, assigned := range listen.ClientLabels {
			labels[name] = maps.Clone(assigned)
		}
		listen.ClientLabels = labels
		cloned = append(cloned, listen)
	}
	return cloned
}

// ManagedListenerPlan carries the certificate resolved against the candidate
// PKI store, optional validated history, alarm, and audit settings, and the
// declarations to install after configuration promotion.
type ManagedListenerPlan struct {
	listens     []ManagedListener
	source      *managedCertSource
	bindErr     error
	certificate string
	history     plugin.HubHistoryConfig
	hasHistory  bool
	alarms      plugin.HubAlarmsConfig
	hasAlarms   bool
	audit       plugin.HubAuditConfig
	hasAudit    bool
	tasks       plugin.HubTasksConfig
	hasTasks    bool
}

// PrepareManagedListeners validates the next configuration without changing any
// active listener, including when only the material behind a name changed.
func (s *ManagedServer) PrepareManagedListeners(listens []ManagedListener, certificate string) (*ManagedListenerPlan, error) {
	return s.prepareManagedListeners(listens, certificate, plugin.HubHistoryConfig{}, false, plugin.HubAlarmsConfig{}, false, plugin.HubAuditConfig{}, false, plugin.HubTasksConfig{}, false)
}

// PrepareManagedListenersWithHistory validates the next listener declarations,
// certificate, and hub metric history settings without changing any active
// listener or running history store.
func (s *ManagedServer) PrepareManagedListenersWithHistory(listens []ManagedListener, certificate string, history plugin.HubHistoryConfig) (*ManagedListenerPlan, error) {
	return s.prepareManagedListeners(listens, certificate, history, true, plugin.HubAlarmsConfig{}, false, plugin.HubAuditConfig{}, false, plugin.HubTasksConfig{}, false)
}

// PrepareManagedListenersWithHistoryAndAlarms validates the next listener
// declarations, certificate, hub metric history settings, and hub alarm
// settings without changing any active listener, history store, or alarm store.
func (s *ManagedServer) PrepareManagedListenersWithHistoryAndAlarms(
	listens []ManagedListener,
	certificate string,
	history plugin.HubHistoryConfig,
	alarms plugin.HubAlarmsConfig,
) (*ManagedListenerPlan, error) {
	return s.prepareManagedListeners(listens, certificate, history, true, alarms, true, plugin.HubAuditConfig{}, false, plugin.HubTasksConfig{}, false)
}

// PrepareManagedListenersWithHistoryAlarmsAndAudit validates the next listener
// declarations, certificate, hub metric history settings, hub alarm settings,
// and hub fleet audit retention settings without changing any active listener
// or running store.
func (s *ManagedServer) PrepareManagedListenersWithHistoryAlarmsAndAudit(
	listens []ManagedListener,
	certificate string,
	history plugin.HubHistoryConfig,
	alarms plugin.HubAlarmsConfig,
	audit plugin.HubAuditConfig,
) (*ManagedListenerPlan, error) {
	return s.prepareManagedListeners(listens, certificate, history, true, alarms, true, audit, true, plugin.HubTasksConfig{}, false)
}

// PrepareManagedListenersWithAll validates the next listener declarations,
// certificate, history, alarms, audit, and tasks retention settings without
// changing any active listener or running store.
func (s *ManagedServer) PrepareManagedListenersWithAll(
	listens []ManagedListener,
	certificate string,
	history plugin.HubHistoryConfig,
	alarms plugin.HubAlarmsConfig,
	audit plugin.HubAuditConfig,
	tasks plugin.HubTasksConfig,
) (*ManagedListenerPlan, error) {
	return s.prepareManagedListeners(listens, certificate, history, true, alarms, true, audit, true, tasks, true)
}

func (s *ManagedServer) prepareManagedListeners(
	listens []ManagedListener,
	certificate string,
	history plugin.HubHistoryConfig,
	hasHistory bool,
	alarms plugin.HubAlarmsConfig,
	hasAlarms bool,
	audit plugin.HubAuditConfig,
	hasAudit bool,
	tasks plugin.HubTasksConfig,
	hasTasks bool,
) (*ManagedListenerPlan, error) {
	if hasHistory {
		history = normalizeHistoryConfig(history)
		distinct := make(map[string]struct{})
		for _, listen := range listens {
			for name := range listen.Clients {
				distinct[name] = struct{}{}
			}
		}
		if err := plugin.ValidateHubHistoryConfig(history, len(distinct)); err != nil {
			return nil, err
		}
	}
	if hasAlarms {
		alarms = normalizeAlarmsConfig(alarms)
		if err := plugin.ValidateHubAlarmsConfig(alarms); err != nil {
			return nil, err
		}
	}
	if hasAudit {
		audit = normalizeAuditConfig(audit)
		if err := plugin.ValidateHubAuditConfig(audit); err != nil {
			return nil, err
		}
	}
	if hasTasks {
		tasks = normalizeTasksConfig(tasks)
		if err := plugin.ValidateHubTasksConfig(tasks); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	current, serving := s.source, len(s.listeners) != 0
	s.mu.Unlock()
	cfg := s.certConfig
	cfg.Listeners, cfg.Certificate = listens, certificate
	var source *managedCertSource
	var err error
	if len(listens) > 0 {
		source, err = managedCertificate(&cfg, current)
	}
	if err != nil && certificate != "" {
		return nil, managedNamedCertificateRefusal(listens, certificate, err)
	}
	if err != nil && serving && current != nil && current.name != "" {
		return nil, managedReplacementRefusal(listens, current.name, err)
	}
	return &ManagedListenerPlan{
		listens:     cloneManagedListeners(listens),
		source:      source,
		bindErr:     err,
		certificate: certificate,
		history:     history,
		hasHistory:  hasHistory,
		alarms:      alarms,
		hasAlarms:   hasAlarms,
		audit:       audit,
		hasAudit:    hasAudit,
		tasks:       tasks,
		hasTasks:    hasTasks,
	}, nil
}

// managedNamedCertificateRefusal names the block that selected the certificate.
// API callers can supply a common name without a configuration block.
func managedNamedCertificateRefusal(listens []ManagedListener, certificate string, err error) *opererr.Error {
	name := configtext.QuoteToken(certificate)
	problem := "managed listener certificate " + name + " cannot be served"
	for _, listen := range listens {
		if listen.Certificate == certificate && listen.Block != "" {
			problem = "bus hub server " + configtext.QuoteToken(listen.Block) + " certificate " + name + " cannot be served"
			break
		}
	}
	return opererr.Wrap(err, problem,
		"define pki certificate "+name+" with the leaf PEM in certificate and its matching PEM key in private-key, supply its chain to a configured pki ca, then commit",
		"edit pki certificate "+configtext.QuoteCommandWord(certificate))
}

// Each candidate serving block needs the same name, including newly added
// blocks. An absolute merge applies just these leaves in one editor operation.
func managedReplacementRefusal(listens []ManagedListener, certificate string, err error) *opererr.Error {
	const problem = "the managed listener cannot replace its serving certificate"
	why := "keep certificate " + configtext.QuoteToken(certificate) + " on every serving block and keep its pki certificate entry until the local authority can issue the replacement leaf"
	var lines []string
	for _, listen := range listens {
		if listen.Block == "" {
			return opererr.Wrap(err, problem, why, "edit bus hub")
		}
		lines = append(lines, "set bus hub server "+configtext.QuoteCommandWord(listen.Block)+" certificate "+configtext.QuoteCommandWord(certificate))
	}
	if len(lines) == 1 {
		return opererr.Wrap(err, problem, why, lines[0])
	}
	return opererr.Wrap(err, problem, why+". At the load prompt paste these lines, then press Ctrl-D:\n"+strings.Join(lines, "\n")+"\nThe merge preserves the rest of the candidate", "load terminal absolute merge")
}

func managedAuthorityFailure(err error) *opererr.Error {
	if errors.Is(err, errManagedAuthorityLoad) {
		return opererr.Wrap(err, "the managed listener cannot load the local certificate authority",
			"first check store integrity. A clean store can still hold an invalid certificate or mismatched key. Restore meta/ca/cert and meta/ca/key from a trusted copy of this authority before retrying. If the original pair is unavailable, contact the CA administrator to coordinate a trust change",
			"ze data check")
	}
	if problem, ok := errors.AsType[*opererr.Error](err); ok {
		return problem // Boot already diagnosed the exact selected source and remedy.
	}
	return opererr.Wrap(err, "the local certificate authority could not issue the managed listener certificate",
		"compare the public root with the issuer trusted by the clients. Correct the reported signing error or give it to the CA administrator, then retry issuance by restarting the hub",
		"ze show pki local-ca pem")
}

// SetSourceAccess atomically swaps the source-access policy on every active
// managed listener without rebinding sockets or closing established sessions,
// and retains it for any listener bound by a subsequent ApplyManagedListeners.
// Safe for concurrent use.
func (s *ManagedServer) SetSourceAccess(policy *sourceaccess.Policy) {
	s.mu.Lock()
	s.sourceAccess.Store(policy)
	for _, bound := range s.listeners {
		pluginipc.SetListenerSourceAccess(bound.listener, policy)
	}
	s.mu.Unlock()
}

// ApplyManagedListeners installs the prepared configuration after promotion.
func (s *ManagedServer) ApplyManagedListeners(plan *ManagedListenerPlan) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if plan == nil {
		return // No managed declarations were prepared by the caller.
	}
	if s.ctx == nil {
		return // Start has not yet taken ownership of the listeners.
	}
	if s.ctx.Err() != nil {
		return // Shutdown owns the listeners.
	}
	// Named configuration blocks keep their own sockets across reordering. For
	// anonymous API declarations at one address, their order distinguishes them.
	order := make([]managedListenerKey, 0, len(plan.listens))
	next := make(map[managedListenerKey]ManagedListener, len(plan.listens))
	anonymous := make(map[string]int)
	labels := make(map[string]map[string]string)
	for _, listen := range plan.listens {
		key := managedListenerKey{addr: listen.Addr, block: listen.Block}
		if listen.Block == "" {
			key.occurrence = anonymous[listen.Addr]
			anonymous[listen.Addr]++
		}
		order = append(order, key)
		next[key] = listen
		for name := range listen.Clients {
			labels[name] = listen.ClientLabels[name]
		}
	}

	var prevInterval int
	var historyNames map[string]struct{}
	if s.history != nil {
		if plan.hasHistory {
			prevInterval = s.history.IntervalSeconds()
		}
		historyNames = s.history.DeviceNames()
	}

	s.mu.Lock()
	if plan.bindErr == nil {
		s.source = plan.source
	}
	var retired []*managedBound
	kept := make(map[managedListenerKey]*managedBound)
	for _, bound := range s.listeners {
		listen, ok := next[bound.key]
		if ok {
			kept[bound.key] = bound
		} else {
			retired = append(retired, bound)
		}
		bound.clients = listen.Clients
	}
	type staleSession struct {
		conn *rpc.MuxConn
		done <-chan struct{}
	}
	var sessions []staleSession
	var staleNames map[string]struct{}
	var registryChanged []string
	for name, d := range s.devices {
		if d.bound != nil && d.bound.clients[name] != d.secret {
			sessions = append(sessions, staleSession{d.conn, d.sessionDone})
			if staleNames == nil {
				staleNames = make(map[string]struct{})
			}
			staleNames[name] = struct{}{}
		}
		if _, declared := labels[name]; !declared && d.declared {
			d.declared, d.labels = false, nil
			registryChanged = append(registryChanged, name)
			s.doctor.clearRejected(name)
			if s.chains != nil {
				s.chains.clearResyncFailure(name)
			}
			_, hasHistory := historyNames[name]
			if d.durable == nil && !d.unreadable && !d.hasSessionHistory() && !hasHistory {
				delete(s.devices, name)
				continue
			}
			s.setRemovedAtLocked(d, s.now().UTC())
		}
	}
	for name, assigned := range labels {
		d := s.devices[name]
		switch {
		case d == nil:
			d = &managedDevice{Name: name}
			s.devices[name] = d
			registryChanged = append(registryChanged, name)
		case !d.declared:
			registryChanged = append(registryChanged, name)
		case !maps.Equal(d.labels, assigned):
			registryChanged = append(registryChanged, name)
		}
		d.declared, d.labels = true, maps.Clone(assigned)
		if !d.RemovedAt.IsZero() {
			s.setRemovedAtLocked(d, time.Time{})
		}
	}
	var notifyInterval []string
	if s.history != nil && plan.hasHistory && plan.history.IntervalSeconds != prevInterval {
		for name, d := range s.devices {
			if d.conn == nil {
				continue
			}
			if _, closing := staleNames[name]; closing {
				continue
			}
			notifyInterval = append(notifyInterval, name)
		}
	}
	s.mDeclared.Set(float64(len(labels)))
	if len(registryChanged) > 0 {
		s.registryChangeSeq.Add(1)
	}
	s.mu.Unlock()

	if len(registryChanged) > 0 && s.changes != nil {
		s.changes.MarkDevices(ChangeRegistryChanged, registryChanged, "")
	}

	if s.history != nil {
		if plan.hasHistory {
			s.history.UpdateConfig(plan.history, len(labels))
		} else {
			s.history.SetDeclaredCount(len(labels))
		}
	}
	if s.alarms != nil {
		declaredSet := make(map[string]bool, len(labels))
		for name := range labels {
			declaredSet[name] = true
		}
		if plan.hasAlarms {
			s.alarms.UpdateConfig(plan.alarms)
		}
		s.alarms.SyncDeclarations(declaredSet)
		if s.history != nil {
			s.alarms.OnHistoryHealth(s.history.HealthSnapshot(s.currentTime()))
		}
	}
	if s.tasks != nil {
		declaredSet := make(map[string]bool, len(labels))
		for name := range labels {
			declaredSet[name] = true
		}
		s.enqueuePushTaskEvent(&pushTaskEvent{
			kind:     pushEventReloadRemoved,
			declared: declaredSet,
			at:       s.currentTime().UTC(),
		})
		if plan.hasTasks {
			if err := s.tasks.SetMaxFinished(plan.tasks.MaxFinished); err != nil {
				managedLogger().Warn("failed to update fleet task retention ceiling", "code", CodeDoctorManagedTaskWriteFailed, "error", err)
			}
		}
	}
	if s.audit != nil {
		if plan.hasAudit {
			if err := s.audit.SetMaxEntries(plan.audit.MaxEntries); err != nil {
				managedLogger().Warn("failed to update fleet audit retention ceiling", "code", CodeDoctorManagedAuditWriteFailed, "error", err)
			}
		}
	}

	for _, bound := range retired {
		_ = bound.listener.Close()
	}
	for _, session := range sessions {
		_ = session.conn.Close()
		<-session.done
	}
	for _, name := range notifyInterval {
		s.NotifyConfigChanged(name)
	}
	s.doctor.mu.Lock()
	s.doctor.unbound = nil
	s.doctor.mu.Unlock()
	bindFailure := plan.bindErr
	var certFix string
	if bindFailure != nil {
		var problem *opererr.Error
		if plan.certificate == "" {
			problem = managedAuthorityFailure(bindFailure)
		} else {
			problem = managedNamedCertificateRefusal(plan.listens, plan.certificate, bindFailure)
		}
		bindFailure = fmt.Errorf("%s: %w", problem.Why(), bindFailure)
		certFix = problem.Fix()
	}
	active := make([]*managedBound, 0, len(plan.listens))
	var added []*managedBound
	for _, key := range order {
		listen := next[key]
		if bound := kept[key]; bound != nil {
			active = append(active, bound)
			continue
		}
		if bindFailure != nil {
			s.doctor.recordUnboundWithFix(listen.Addr, bindFailure, certFix)
			managedLogger().Error("managed listener disabled: its certificate could not be prepared",
				"code", CodeDoctorManagedListenerUnbound, "addr", listen.Addr, "error", bindFailure, "fix", certFix)
			continue
		}
		lns, err := pluginipc.StartListeners([]string{listen.Addr}, s.getCertificate)
		if err != nil {
			s.bindFailed(listen.Addr, err)
			continue
		}
		for _, ln := range lns {
			bound := &managedBound{key: key, listener: ln, clients: listen.Clients}
			active = append(active, bound)
			added = append(added, bound)
		}
	}
	// Publish s.listeners and install the current source-access policy under
	// s.mu BEFORE starting acceptLoop on newly bound listeners so concurrent
	// SetSourceAccess calls serialize cleanly with listener publication and
	// a nil policy consistently fails closed on every listener.
	s.mu.Lock()
	s.listeners = active
	policy := s.sourceAccess.Load()
	for _, bound := range active {
		pluginipc.SetListenerSourceAccess(bound.listener, policy)
	}
	s.mu.Unlock()
	for _, bound := range added {
		s.wg.Go(func() { s.acceptLoop(bound) })
	}
}

func (d *managedDevice) hasSessionHistory() bool {
	withoutSession := ManagedDeviceRecord{Name: d.Name, RemovedAt: d.RemovedAt}
	return d.conn != nil || d.ManagedDeviceRecord != withoutSession
}

func (s *ManagedServer) setRemovedAtLocked(d *managedDevice, at time.Time) {
	d.RemovedAt = at
	if d.unreadable && !d.hasSessionHistory() {
		return // Preserve the original bytes until an authenticated event replaces them.
	}
	s.dirtyDeviceLocked(d.Name)
}

func (s *ManagedServer) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	s.mu.Lock()
	source := s.source
	s.mu.Unlock()
	if source == nil {
		return nil, errors.New("managed listener has no certificate")
	}
	return source.get(hello)
}
