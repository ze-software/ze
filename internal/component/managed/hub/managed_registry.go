// Design: docs/architecture/fleet-config.md -- managed device registry on the hub
// Related: managed_serve.go -- the authenticated session produces each fact
// Related: managed_doctor.go -- publication of the running server
// Related: managed_relay_state.go -- ManagedRelayState, what a device states of the command relay

package hub

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"time"
	"unicode/utf8"

	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ManagedInventorySnapshot is an immutable hub-side record of one accepted
// inventory report together with its UTC receipt timestamp.
type ManagedInventorySnapshot struct {
	Report     fleet.InventoryReport `json:"report"`
	ReceivedAt time.Time             `json:"received-at"`
}

// Clone returns a deep copy of s, or nil when s is nil.
func (s *ManagedInventorySnapshot) Clone() *ManagedInventorySnapshot {
	// refuse-by-default: guards snapshotLocked -- absent inventory remains nil for unreported devices
	if s == nil {
		return nil
	}
	return &ManagedInventorySnapshot{
		Report:     s.Report.Clone(),
		ReceivedAt: s.ReceivedAt,
	}
}

// ManagedHealthSnapshot is an immutable hub-side record of one accepted health
// report together with its UTC receipt timestamp.
type ManagedHealthSnapshot struct {
	Report     fleet.HealthReport `json:"report"`
	ReceivedAt time.Time          `json:"received-at"`
}

// Clone returns a deep copy of s, or nil when s is nil.
func (s *ManagedHealthSnapshot) Clone() *ManagedHealthSnapshot {
	// refuse-by-default: guards snapshotLocked -- absent health remains nil for unreported devices
	if s == nil {
		return nil
	}
	return &ManagedHealthSnapshot{
		Report:     s.Report.Clone(),
		ReceivedAt: s.ReceivedAt,
	}
}

// ManagedDeviceRecord contains the facts that survive the end of a connection.
// Result and time fields stay absent until the corresponding event. Inventory
// and Health hold pointers to immutable snapshots so the struct remains
// comparable and each accepted report installs a distinct reference.
type ManagedDeviceRecord struct {
	Name           string     `json:"name"`
	FirstConnected time.Time  `json:"first-connected,omitzero"`
	ConnectedSince time.Time  `json:"connected-since,omitzero"`
	LastSeen       time.Time  `json:"last-seen,omitzero"`
	SourceAddress  netip.Addr `json:"source-address,omitzero"`
	LastFetch      time.Time  `json:"last-fetch,omitzero"`
	// DeviceVersion is the version the device presented on its last fetch, so
	// before it applied what that fetch answered.
	DeviceVersion string `json:"device-version,omitempty"`
	// RunningVersion is the version the device last said it runs: the one it
	// presented on a fetch, or the one it acknowledged as applied, whichever
	// came last. It is stored and not derived from the last fetch and the last
	// acknowledgement, because an acknowledgement that applied nothing replaces
	// the applied one before it and does not change what the device runs.
	RunningVersion  string                    `json:"running-version,omitempty"`
	LastFetchResult ManagedFetchResult        `json:"last-fetch-result,omitzero"`
	LastFetchError  string                    `json:"last-fetch-error,omitempty"`
	LastAck         time.Time                 `json:"last-ack,omitzero"`
	AckResult       ManagedAckResult          `json:"ack-result,omitzero"`
	AckVersion      string                    `json:"ack-version,omitempty"`
	AckError        string                    `json:"ack-error,omitempty"`
	AckRejectKind   string                    `json:"ack-reject-kind,omitempty"`
	RemovedAt       time.Time                 `json:"removed-at,omitzero"`
	Inventory       *ManagedInventorySnapshot `json:"inventory,omitempty"`
	Health          *ManagedHealthSnapshot    `json:"health,omitempty"`
	Relay           ManagedRelayState         `json:"relay,omitzero"`
}

// ManagedDevice is a caller-owned snapshot. The live fields die with the server.
type ManagedDevice struct {
	ManagedDeviceRecord
	Connected  bool              `json:"connected"`
	Declared   bool              `json:"declared"`
	Labels     map[string]string `json:"labels"`
	HubVersion string            `json:"hub-version"`
	Persisted  bool              `json:"persisted"`
	Unreadable bool              `json:"unreadable"`
	Diverged   bool              `json:"diverged"`
}

// managedDevice keeps connectivity in the session pointer. All fields are
// guarded by ManagedServer.mu. A listener names the devices it may admit.
type managedDevice struct {
	ManagedDeviceRecord
	conn             *rpc.MuxConn
	bound            *managedBound // The block that authenticated this session.
	secret           string        // Used to retire a session whose admission secret was rotated.
	sessionDone      chan struct{}
	labels           map[string]string
	version          managedVersionCache
	lastHeardAt      time.Time
	lastWriteAt      time.Time
	connectedAtWrite bool
	lastNoticeSentAt time.Time
	declared         bool
	persisted        bool
	unreadable       bool
	// Last durable bytes distinguish our observer echo from an operator overwrite.
	durable            []byte
	readFailure        string
	forgetOnDisconnect bool
}

// ManagedRegistrySnapshot returns the device facts from the running managed
// server. Safe for concurrent use.
func ManagedRegistrySnapshot() ([]ManagedDevice, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	return s.registrySnapshot()
}

// ManagedDeviceByName reads one device's current session, configuration and held state.
func ManagedDeviceByName(name string) (ManagedDevice, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return ManagedDevice{}, ErrManagedNotServing
	}
	return s.registryDevice(name)
}

// ManagedDeviceNames returns the names known to the running hub for command
// completion. A daemon without a published registry has no names to complete.
func ManagedDeviceNames() []string {
	s := managedDoctorSource.Load()
	if s == nil {
		return nil
	}
	return s.visibleDeviceNamesSorted()
}

func (s *ManagedServer) visibleDeviceNamesSorted() []string {
	s.mu.Lock()
	names := make([]string, 0, len(s.devices))
	for name := range s.devices {
		if s.visibleDeviceLocked(name) != nil {
			names = append(names, name)
		}
	}
	s.mu.Unlock()
	slices.Sort(names)
	return names
}

// ManagedDeviceNamesSnapshot returns the visible device names and current
// in-memory registry change sequence of the running hub, without reading store.
func ManagedDeviceNamesSnapshot() ([]string, uint64, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, 0, ErrManagedNotServing
	}
	seq := s.registryChangeSeq.Load()
	names := s.visibleDeviceNamesSorted()
	return names, seq, nil
}

// ManagedRegistryChangeSeq returns the running hub's in-memory registry change
// sequence number.
func ManagedRegistryChangeSeq() (uint64, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return 0, ErrManagedNotServing
	}
	return s.registryChangeSeq.Load(), nil
}

// visibleDeviceLocked hides an undeclared device whose history has been
// deleted. Its private session entry survives until the close waiter wakes.
func (s *ManagedServer) visibleDeviceLocked(name string) *managedDevice {
	device := s.devices[name]
	if device != nil && device.forgetOnDisconnect && !device.declared {
		return nil
	}
	return device
}

// snapshotLocked copies the current session facts while the caller holds s.mu.
// Inventory and Health snapshots are deep-cloned so callers cannot mutate live
// or writer-retained state.
func (entry *managedDevice) snapshotLocked() ManagedDevice {
	record := entry.ManagedDeviceRecord
	record.Inventory = entry.Inventory.Clone()
	record.Health = entry.Health.Clone()
	return ManagedDevice{
		ManagedDeviceRecord: record,
		Connected:           entry.conn != nil, Declared: entry.declared,
		Labels:    maps.Clone(entry.labels),
		Persisted: entry.persisted, Unreadable: entry.unreadable,
	}
}

func (s *ManagedServer) admitOnListener(name string, addr netip.Addr, conn *rpc.MuxConn, bound *managedBound, secret string) error {
	connectedSince, err := s.admitOnListenerLocked(name, addr, conn, bound, secret)
	if err != nil {
		return err
	}
	if s.changes != nil {
		s.changes.MarkDevice(ChangeDeviceChanged, name)
	}
	if s.alarms != nil {
		s.alarms.OnDeviceConnected(name, connectedSince)
	}
	s.enqueuePushTaskEvent(&pushTaskEvent{
		kind:   pushEventConnect,
		device: name,
		at:     connectedSince,
	})
	return nil
}

func (s *ManagedServer) admitOnListenerLocked(name string, addr netip.Addr, conn *rpc.MuxConn, bound *managedBound, secret string) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device := s.devices[name]
	if device == nil {
		return time.Time{}, &pluginipc.AuthRefusal{Claimed: name, Cause: pluginipc.AuthRefusedNoSecret}
	}
	if !device.declared {
		return time.Time{}, &pluginipc.AuthRefusal{Claimed: name, Cause: pluginipc.AuthRefusedNoSecret}
	}
	if bound != nil {
		expected := bound.clients[name]
		if expected == "" {
			return time.Time{}, &pluginipc.AuthRefusal{Claimed: name, Cause: pluginipc.AuthRefusedNoSecret}
		}
		if expected != secret {
			return time.Time{}, &pluginipc.AuthRefusal{Claimed: name, Cause: pluginipc.AuthRefusedToken}
		}
	}
	if device.conn != nil {
		return time.Time{}, ErrDuplicateClient
	}
	device.conn, device.bound, device.secret = conn, bound, secret
	device.sessionDone = make(chan struct{})
	device.lastHeardAt = time.Time{}
	device.ConnectedSince = s.now().UTC()
	if device.FirstConnected.IsZero() {
		device.FirstConnected = device.ConnectedSince
	}
	device.SourceAddress = addr.Unmap()
	s.dirtyDeviceLocked(name)
	var connectMeta map[string]string
	if device.SourceAddress.IsValid() {
		connectMeta = map[string]string{"source-address": device.SourceAddress.String()}
	}
	s.recordAudit(FleetAuditEntry{
		EventTime: device.ConnectedSince,
		Type:      FleetAuditDeviceConnect,
		Device:    name,
		Actor:     fleetAuditActorHub,
		Surface:   fleetAuditSurfaceSession,
		Outcome:   FleetAuditOutcomeSuccess,
		Metadata:  connectMeta,
	})
	return device.ConnectedSince, nil
}

func (s *ManagedServer) disconnectDevice(name string, conn *rpc.MuxConn) {
	disconnectedAt, notifyAlarm := s.disconnectDeviceLocked(name, conn)
	if !notifyAlarm {
		return
	}
	if s.changes != nil {
		s.changes.MarkDevice(ChangeDeviceChanged, name)
	}
	if s.alarms != nil {
		s.alarms.OnDeviceDisconnected(name, disconnectedAt)
	}
	stopping := s.ctx != nil && s.ctx.Err() != nil
	s.enqueuePushTaskEvent(&pushTaskEvent{
		kind:     pushEventDisconnect,
		device:   name,
		at:       disconnectedAt,
		stopping: stopping,
	})
}

func (s *ManagedServer) disconnectDeviceLocked(name string, conn *rpc.MuxConn) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device := s.devices[name]
	if device == nil {
		return time.Time{}, false // The record has already been removed.
	}
	if device.conn != conn {
		return time.Time{}, false // A later admission already replaced this session.
	}
	device.conn, device.bound, device.secret = nil, nil, ""
	close(device.sessionDone)
	device.sessionDone = nil
	device.lastHeardAt = time.Time{}
	s.removePendingLocked(name)
	disconnectedAt := s.now().UTC()
	s.recordAudit(FleetAuditEntry{
		EventTime: disconnectedAt,
		Type:      FleetAuditDeviceDisconnect,
		Device:    name,
		Actor:     fleetAuditActorHub,
		Surface:   fleetAuditSurfaceSession,
		Outcome:   FleetAuditOutcomeSuccess,
	})
	if device.forgetOnDisconnect {
		device.forgetOnDisconnect = false
		if !device.declared {
			delete(s.devices, name)
			s.registryChangeSeq.Add(1)
			return time.Time{}, false
		}
	}
	device.LastSeen = disconnectedAt
	s.dirtyDeviceLocked(name)
	return device.LastSeen, true
}

func (s *ManagedServer) activeSessionLocked(name string, mc *rpc.MuxConn, op string) (*managedDevice, error) {
	if mc == nil {
		return nil, errors.New(op + " requires an active authenticated session")
	}
	device := s.visibleDeviceLocked(name)
	if device == nil {
		return nil, errors.New(op + " session is no longer active")
	}
	if device.conn != mc {
		return nil, errors.New(op + " session is superseded")
	}
	return device, nil
}

func (s *ManagedServer) checkActiveSession(name string, mc *rpc.MuxConn, op string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.activeSessionLocked(name, mc, op)
	return err
}

func (s *ManagedServer) recordFetch(name string, mc *rpc.MuxConn, version string, resp fleet.ConfigFetchResponse, fetchErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, err := s.activeSessionLocked(name, mc, "config-fetch")
	if err != nil {
		return err
	}
	device.LastFetch = s.now().UTC()
	device.DeviceVersion = version
	device.RunningVersion = version
	device.LastFetchError = ""
	switch {
	case fetchErr != nil:
		device.LastFetchResult = ManagedFetchError
		device.LastFetchError = boundedManagedDetail(fetchErr.Error())
	case resp.Status == managedFetchStatusCurrent:
		device.LastFetchResult = ManagedFetchCurrent
	default:
		device.LastFetchResult = ManagedFetchServed
	}
	s.dirtyDeviceLocked(name)
	return nil
}

func (s *ManagedServer) recordAck(name string, mc *rpc.MuxConn, ack fleet.ConfigAck, result ManagedAckResult) error {
	if err := s.recordAckLocked(name, mc, ack, result); err != nil {
		return err
	}
	if s.changes != nil {
		s.changes.MarkDevice(ChangeDeviceChanged, name)
	}
	return nil
}

func (s *ManagedServer) recordAckLocked(name string, mc *rpc.MuxConn, ack fleet.ConfigAck, result ManagedAckResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, err := s.activeSessionLocked(name, mc, "config-ack")
	if err != nil {
		return err
	}
	device.LastAck = s.now().UTC()
	device.AckVersion = ack.Version
	device.AckResult = result
	device.AckError = ""
	device.AckRejectKind = ""
	if result == ManagedAckApplied {
		device.RunningVersion = ack.Version
	} else {
		device.AckError = boundedManagedDetail(ack.Error)
		device.AckRejectKind = ack.RejectKind
	}
	s.dirtyDeviceLocked(name)
	return nil
}

// managedReport is a report a managed device sends over its session. It
// validates itself and clones into a copy the hub may retain.
type managedReport[R any] interface {
	Validate() error
	Clone() R
}

// recordManagedReport stores a validated copy of report on name's device when
// mc is still that device's current session; op names the report in every
// error. The validation and the clone run before s.mu is taken. store runs
// under s.mu with the copy and its receive time; afterUnlock runs once s.mu is
// released (for alarm notifications). The device is then marked unpersisted
// and queued for its record write, which the writer takes only after s.mu is
// released.
func recordManagedReport[R managedReport[R]](
	s *ManagedServer, name string, mc *rpc.MuxConn, op string, report R,
	store func(device *managedDevice, cloned R, receivedAt time.Time),
	afterUnlock func(cloned R, receivedAt time.Time),
) error {
	if mc == nil {
		return errors.New(op + " requires an active authenticated session")
	}
	if err := report.Validate(); err != nil {
		return err
	}
	cloned := report.Clone()
	receivedAt, err := recordManagedReportLocked(s, name, mc, op, cloned, store)
	if err != nil {
		return err
	}
	if afterUnlock != nil {
		afterUnlock(cloned, receivedAt)
	}
	return nil
}

func recordManagedReportLocked[R managedReport[R]](
	s *ManagedServer, name string, mc *rpc.MuxConn, op string, cloned R,
	store func(device *managedDevice, cloned R, receivedAt time.Time),
) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, err := s.activeSessionLocked(name, mc, op)
	if err != nil {
		return time.Time{}, err
	}
	receivedAt := s.currentTime().UTC()
	store(device, cloned, receivedAt)
	device.persisted = false
	s.dirtyDeviceLocked(name)
	return receivedAt, nil
}

func (s *ManagedServer) recordInventoryReport(name string, mc *rpc.MuxConn, report fleet.InventoryReport) error {
	return recordManagedReport(s, name, mc, "inventory report", report,
		func(device *managedDevice, cloned fleet.InventoryReport, receivedAt time.Time) {
			device.Inventory = &ManagedInventorySnapshot{Report: cloned, ReceivedAt: receivedAt}
		},
		func(cloned fleet.InventoryReport, receivedAt time.Time) {
			if s.changes != nil {
				s.changes.MarkDevice(ChangeDeviceChanged, name)
			}
			if s.alarms != nil {
				s.alarms.OnInventoryReport(name, ManagedInventorySnapshot{Report: cloned, ReceivedAt: receivedAt})
			}
		})
}

func (s *ManagedServer) recordHealthReport(name string, mc *rpc.MuxConn, report fleet.HealthReport) error {
	return recordManagedReport(s, name, mc, "health report", report,
		func(device *managedDevice, cloned fleet.HealthReport, receivedAt time.Time) {
			device.Health = &ManagedHealthSnapshot{Report: cloned, ReceivedAt: receivedAt}
		},
		func(cloned fleet.HealthReport, receivedAt time.Time) {
			if s.changes != nil {
				s.changes.MarkDevice(ChangeDeviceChanged, name)
			}
			if s.alarms != nil {
				s.alarms.OnHealthReport(name, ManagedHealthSnapshot{Report: cloned, ReceivedAt: receivedAt})
			}
		})
}

func boundedManagedDetail(detail string) string {
	if len(detail) <= managedDetailMax {
		return detail
	}
	end := managedDetailMax
	for end > 0 && !utf8.RuneStart(detail[end]) {
		end--
	}
	return detail[:end]
}

// ManagedFetchResult says what the hub answered the most recent config-fetch.
type ManagedFetchResult uint8

const (
	ManagedFetchUnspecified ManagedFetchResult = iota
	ManagedFetchServed
	ManagedFetchCurrent
	ManagedFetchError
)

var fetchResultWords = [...]string{"", "served", managedFetchStatusCurrent, "error"}

// ManagedAckResult says what the hub recorded for the most recent config-ack.
type ManagedAckResult uint8

const (
	ManagedAckUnspecified ManagedAckResult = iota
	ManagedAckApplied
	ManagedAckRefused
	ManagedAckHolding
)

var ackResultWords = [...]string{"", "applied", "refused", "holding"}

// String returns the operator-facing spelling, empty before the first fetch.
func (r ManagedFetchResult) String() string { return fetchResultWords[r] }

// String returns the operator-facing spelling, empty before the first ack.
func (r ManagedAckResult) String() string { return ackResultWords[r] }

// MarshalText encodes the wire spelling of a recorded fetch result.
func (r ManagedFetchResult) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// MarshalText encodes the wire spelling of a recorded ack result.
func (r ManagedAckResult) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText refuses a fetch result the hub cannot interpret.
func (r *ManagedFetchResult) UnmarshalText(text []byte) error {
	index := slices.Index(fetchResultWords[1:], string(text))
	if index < 0 {
		return fmt.Errorf("unknown managed fetch result %q", text)
	}
	*r = ManagedFetchResult(index + 1)
	return nil
}

// UnmarshalText refuses an ack result the hub cannot interpret.
func (r *ManagedAckResult) UnmarshalText(text []byte) error {
	index := slices.Index(ackResultWords[1:], string(text))
	if index < 0 {
		return fmt.Errorf("unknown managed ack result %q", text)
	}
	*r = ManagedAckResult(index + 1)
	return nil
}
