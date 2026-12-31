// Design: docs/architecture/fleet-interface.md -- bounded managed hub change collector, 256-entry transition ring, and sealed cursors
// Related: managed_serve.go -- owns collector lifecycle; zero work until first subscriber or notification reader
// Related: managed_alarms.go -- emits alarm open/clear marks and shown-critical transitions
// Related: managed_tasks.go -- emits task lifecycle marks and ended transitions

package hub

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"time"
)

// Collector bounds declared by spec-fleet-ui-9.
const (
	ChangeDevicesPerKindMax    = 4096
	ChangeKeptTransitionsMax   = 256
	ChangeDroppedDevicesMax    = 4096
	ChangeDroppedAccountsMax   = 1024
	ChangeSubscriberBuffer     = 64
	DefaultChangeCoalesceEvery = time.Second

	changeCursorNonceBytes = 12
	changeCursorPlainBytes = 8

	changeActorHub = "the hub"
)

// ManagedChangeKind identifies what changed in the managed hub.
type ManagedChangeKind uint8

const (
	ChangeUnspecified ManagedChangeKind = iota
	ChangeDeviceChanged
	ChangeAlarmOpened
	ChangeAlarmCleared
	ChangeTaskCreated
	ChangeTaskProgressed
	ChangeTaskEnded
	ChangeRegistryChanged
)

// ManagedChangeEvent is one coalesced change batch sent to active subscribers.
type ManagedChangeEvent struct {
	Kind       ManagedChangeKind
	At         time.Time
	Devices    []string
	AllDevices bool
	HubScope   bool
	Subject    string
}

// ManagedTransitionKind identifies a user-visible notification transition.
type ManagedTransitionKind uint8

const (
	TransitionUnspecified ManagedTransitionKind = iota
	TransitionAlarmShown
	TransitionTaskEnded
)

// ManagedTransition records one critical alarm becoming shown or one task ending.
type ManagedTransition struct {
	Seq           uint64
	ToastID       string
	At            time.Time
	Kind          ManagedTransitionKind
	AlarmID       string
	AlarmKind     string
	Device        string
	HubScope      bool
	Summary       string
	Detail        string
	TaskID        string
	TaskKind      string
	TaskState     string
	Actor         string
	TargetWriters map[string]string
	Devices       []string
}

// ManagedAlarmChange describes one alarm store mutation on a device or hub scope.
type ManagedAlarmChange struct {
	Device        string
	HubScope      bool
	Opened        bool
	Cleared       bool
	ShownCritical []AlarmOccurrence
	At            time.Time
}

// ManagedChangeSub is one live subscription to coalesced hub change events.
type ManagedChangeSub struct {
	collector *ManagedChangeCollector
	ch        chan ManagedChangeEvent
	closeOnce sync.Once
}

// Events returns the read-only channel delivering coalesced hub change events.
// Closing of the channel indicates either Close was called or the subscriber
// fell behind its buffer bound and was evicted.
func (s *ManagedChangeSub) Events() <-chan ManagedChangeEvent {
	return s.ch
}

// Close stops delivering events to this subscription and releases its slot.
func (s *ManagedChangeSub) Close() {
	s.closeOnce.Do(func() {
		if s.collector != nil {
			s.collector.removeSub(s)
		}
	})
}

type pendingChangeBucket struct {
	devices    map[string]struct{}
	allDevices bool
	hubScope   bool
	subject    string
}

type droppedWatermarkTable struct {
	limit int
	seqBy map[string]uint64
	order []string
	floor uint64
}

func newDroppedWatermarkTable(limit int) droppedWatermarkTable {
	return droppedWatermarkTable{
		limit: limit,
		seqBy: make(map[string]uint64),
	}
}

func (t *droppedWatermarkTable) record(key string, seq uint64) {
	if key == "" {
		return
	}
	if prev, exists := t.seqBy[key]; exists {
		if seq > prev {
			t.seqBy[key] = seq
		}
		return
	}
	for len(t.seqBy) >= t.limit && len(t.order) > 0 {
		oldest := t.order[0]
		t.order = t.order[1:]
		if evictedSeq, ok := t.seqBy[oldest]; ok {
			delete(t.seqBy, oldest)
			if evictedSeq > t.floor {
				t.floor = evictedSeq
			}
		}
	}
	t.seqBy[key] = seq
	t.order = append(t.order, key)
}

func (t *droppedWatermarkTable) droppedSince(afterSeq uint64, allow func(string) bool) bool {
	if t.floor > afterSeq {
		return true
	}
	for key, seq := range t.seqBy {
		if seq <= afterSeq {
			continue
		}
		if allow(key) {
			return true
		}
	}
	return false
}

// ManagedChangeCollector coalesces managed hub state changes once started by a
// subscriber or notification reader, and keeps up to 256 shown-alarm and
// ended-task transitions behind an opaque AES-GCM sealed cursor. Safe for
// concurrent use.
type ManagedChangeCollector struct {
	now           func() time.Time
	coalesceEvery time.Duration
	gcm           cipher.AEAD

	mu      sync.Mutex
	started bool
	stopped bool
	dirty   map[ManagedChangeKind]*pendingChangeBucket
	subs    map[*ManagedChangeSub]struct{}

	seq             uint64
	transitions     []ManagedTransition
	droppedDevices  droppedWatermarkTable
	droppedAccounts droppedWatermarkTable
	droppedHub      uint64
	stopCh          chan struct{}
	wg              sync.WaitGroup
}

// ManagedChangeCollectorConfig configures a ManagedChangeCollector.
type ManagedChangeCollectorConfig struct {
	Now           func() time.Time
	CoalesceEvery time.Duration
}

// NewManagedChangeCollector builds an idle change collector with no running
// goroutines. Nothing is retained until EnsureStarted, Subscribe, or
// ReadNotifications runs.
func NewManagedChangeCollector(cfg ManagedChangeCollectorConfig) *ManagedChangeCollector {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	every := cfg.CoalesceEvery
	if every <= 0 {
		every = DefaultChangeCoalesceEvery
	}

	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic("BUG: managed: crypto/rand failed creating collector key: " + err.Error())
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic("BUG: managed: aes.NewCipher failed: " + err.Error())
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		panic("BUG: managed: cipher.NewGCM failed: " + err.Error())
	}

	return &ManagedChangeCollector{
		now:             nowFn,
		coalesceEvery:   every,
		gcm:             gcm,
		dirty:           make(map[ManagedChangeKind]*pendingChangeBucket),
		subs:            make(map[*ManagedChangeSub]struct{}),
		droppedDevices:  newDroppedWatermarkTable(ChangeDroppedDevicesMax),
		droppedAccounts: newDroppedWatermarkTable(ChangeDroppedAccountsMax),
	}
}

// IsStarted reports whether the collector has started recording and coalescing
// events.
func (c *ManagedChangeCollector) IsStarted() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	active := c.started && !c.stopped
	c.mu.Unlock()
	return active
}

// EnsureStarted starts the one-second coalescing loop on first call.
func (c *ManagedChangeCollector) EnsureStarted() error {
	if c == nil {
		return ErrManagedNotServing
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return ErrFeedClosedErr
	}
	if !c.started {
		c.started = true
		c.stopCh = make(chan struct{})
		stopCh := c.stopCh
		every := c.coalesceEvery
		c.wg.Go(func() {
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					c.FlushNow()
				}
			}
		})
	}
	c.mu.Unlock()
	return nil
}

// ErrFeedClosedErr reports that the collector has been stopped.
var ErrFeedClosedErr = errors.New("managed change collector stopped")

// Stop halts the coalescing goroutine and closes all active subscriptions.
func (c *ManagedChangeCollector) Stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	wasStarted := c.started
	stopCh := c.stopCh
	subs := make([]*ManagedChangeSub, 0, len(c.subs))
	for sub := range c.subs {
		subs = append(subs, sub)
		delete(c.subs, sub)
	}
	c.mu.Unlock()

	if wasStarted && stopCh != nil {
		close(stopCh)
	}
	c.wg.Wait()
	for _, sub := range subs {
		close(sub.ch)
	}
}

// Subscribe opens a buffered change stream, starting the collector if needed.
func (c *ManagedChangeCollector) Subscribe() (*ManagedChangeSub, error) {
	if err := c.EnsureStarted(); err != nil {
		return nil, err
	}
	sub := &ManagedChangeSub{
		collector: c,
		ch:        make(chan ManagedChangeEvent, ChangeSubscriberBuffer),
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return nil, ErrFeedClosedErr
	}
	c.subs[sub] = struct{}{}
	c.mu.Unlock()
	return sub, nil
}

func (c *ManagedChangeCollector) removeSub(sub *ManagedChangeSub) {
	c.mu.Lock()
	_, present := c.subs[sub]
	if present {
		delete(c.subs, sub)
	}
	c.mu.Unlock()
	if present {
		close(sub.ch)
	}
}

// MarkDevice records a single device change for kind. It never blocks and drops
// immediately if the collector has not been started.
func (c *ManagedChangeCollector) MarkDevice(kind ManagedChangeKind, device string) {
	if device == "" {
		return
	}
	c.MarkDevices(kind, []string{device}, "")
}

// MarkDevices records changes for devices under kind. Past 4,096 distinct
// names in a batch, the bucket promotes to allDevices=true.
func (c *ManagedChangeCollector) MarkDevices(kind ManagedChangeKind, devices []string, subject string) {
	if c == nil {
		return
	}
	if kind == ChangeUnspecified {
		return
	}
	if len(devices) == 0 {
		return
	}
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		c.mu.Unlock()
		return
	}
	b := c.bucketLocked(kind)
	if subject != "" {
		b.subject = subject
	}
	if !b.allDevices {
		for _, dev := range devices {
			if dev == "" {
				continue
			}
			if _, ok := b.devices[dev]; ok {
				continue
			}
			if len(b.devices) >= ChangeDevicesPerKindMax {
				b.allDevices = true
				clear(b.devices)
				break
			}
			b.devices[dev] = struct{}{}
		}
	}
	c.mu.Unlock()
}

// MarkAllDevices records that every readable device may have changed under kind.
func (c *ManagedChangeCollector) MarkAllDevices(kind ManagedChangeKind) {
	if c == nil {
		return
	}
	if kind == ChangeUnspecified {
		return
	}
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		c.mu.Unlock()
		return
	}
	b := c.bucketLocked(kind)
	b.allDevices = true
	clear(b.devices)
	c.mu.Unlock()
}

// MarkHub records a hub-scoped change under kind.
func (c *ManagedChangeCollector) MarkHub(kind ManagedChangeKind, subject string) {
	if c == nil {
		return
	}
	if kind == ChangeUnspecified {
		return
	}
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		c.mu.Unlock()
		return
	}
	b := c.bucketLocked(kind)
	b.hubScope = true
	if subject != "" {
		b.subject = subject
	}
	c.mu.Unlock()
}

func (c *ManagedChangeCollector) bucketLocked(kind ManagedChangeKind) *pendingChangeBucket {
	b := c.dirty[kind]
	if b == nil {
		b = &pendingChangeBucket{devices: make(map[string]struct{})}
		c.dirty[kind] = b
	}
	return b
}

// FlushNow drains queued dirty marks and emits at most one ManagedChangeEvent per
// dirty kind to all current subscribers.
func (c *ManagedChangeCollector) FlushNow() {
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		c.mu.Unlock()
		return
	}
	if len(c.dirty) == 0 {
		c.mu.Unlock()
		return
	}
	at := c.now().UTC()
	events := make([]ManagedChangeEvent, 0, len(c.dirty))
	for kind := ChangeDeviceChanged; kind <= ChangeRegistryChanged; kind++ {
		b := c.dirty[kind]
		if b == nil {
			continue
		}
		ev := ManagedChangeEvent{
			Kind:       kind,
			At:         at,
			AllDevices: b.allDevices,
			HubScope:   b.hubScope,
			Subject:    b.subject,
		}
		if !b.allDevices && len(b.devices) > 0 {
			ev.Devices = make([]string, 0, len(b.devices))
			for dev := range b.devices {
				ev.Devices = append(ev.Devices, dev)
			}
			slices.Sort(ev.Devices)
		}
		events = append(events, ev)
	}
	clear(c.dirty)
	subs := make([]*ManagedChangeSub, 0, len(c.subs))
	for sub := range c.subs {
		subs = append(subs, sub)
	}
	c.mu.Unlock()

	var dropped []*ManagedChangeSub
	for _, sub := range subs {
		for _, ev := range events {
			select {
			case sub.ch <- ev:
			default:
				dropped = append(dropped, sub)
			}
		}
	}
	for _, sub := range dropped {
		sub.Close()
	}
}

// RecordAlarmChange applies a ManagedAlarmChange: emits open/clear marks and
// appends a TransitionAlarmShown for each newly visible critical alarm.
func (c *ManagedChangeCollector) RecordAlarmChange(ch ManagedAlarmChange) {
	if !c.IsStarted() {
		return
	}
	if ch.Opened {
		if ch.HubScope {
			c.MarkHub(ChangeAlarmOpened, "")
		} else if ch.Device != "" {
			c.MarkDevice(ChangeAlarmOpened, ch.Device)
		}
	}
	if ch.Cleared {
		if ch.HubScope {
			c.MarkHub(ChangeAlarmCleared, "")
		} else if ch.Device != "" {
			c.MarkDevice(ChangeAlarmCleared, ch.Device)
		}
	}
	for i := range ch.ShownCritical {
		occ := &ch.ShownCritical[i]
		if occ.Severity != AlarmSeverityCritical {
			continue
		}
		if occ.HiddenBehind != "" {
			continue
		}
		c.appendTransition(ManagedTransition{
			At:        ch.At,
			Kind:      TransitionAlarmShown,
			AlarmID:   occ.ID,
			AlarmKind: occ.Kind,
			Device:    occ.Device,
			HubScope:  occ.Scope == AlarmScopeHub || ch.HubScope,
			Summary:   occ.Summary,
			Detail:    occ.Detail,
		})
	}
}

// RecordTaskEnded appends a TransitionTaskEnded to the 256-entry notification ring.
func (c *ManagedChangeCollector) RecordTaskEnded(task *FleetTask, at time.Time) {
	if !c.IsStarted() {
		return
	}
	if task == nil {
		return
	}
	devices := make([]string, len(task.Targets))
	var writers map[string]string
	for i, target := range task.Targets {
		devices[i] = target.Device
		if target.Writer != "" {
			if writers == nil {
				writers = make(map[string]string)
			}
			writers[target.Device] = target.Writer
		}
	}
	c.appendTransition(ManagedTransition{
		At:            at.UTC(),
		Kind:          TransitionTaskEnded,
		TaskID:        task.ID,
		TaskKind:      task.Kind,
		TaskState:     string(task.State),
		Actor:         task.Actor,
		TargetWriters: writers,
		Devices:       devices,
		Summary:       task.Summary,
	})
}

func (c *ManagedChangeCollector) appendTransition(tr ManagedTransition) {
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return
	}
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.seq++
	tr.Seq = c.seq
	tr.ToastID = newRandomToastID()
	for len(c.transitions) >= ChangeKeptTransitionsMax {
		evicted := c.transitions[0]
		c.transitions = c.transitions[1:]
		c.recordEvictedLocked(&evicted)
	}
	c.transitions = append(c.transitions, tr)
	c.mu.Unlock()
}

func (c *ManagedChangeCollector) recordEvictedLocked(tr *ManagedTransition) {
	switch tr.Kind {
	case TransitionAlarmShown:
		if tr.HubScope {
			if tr.Seq > c.droppedHub {
				c.droppedHub = tr.Seq
			}
			return
		}
		c.droppedDevices.record(tr.Device, tr.Seq)
	case TransitionTaskEnded:
		if isTrackableActor(tr.Actor) {
			c.droppedAccounts.record(tr.Actor, tr.Seq)
		}
		for _, writer := range tr.TargetWriters {
			if !isTrackableActor(writer) {
				continue
			}
			c.droppedAccounts.record(writer, tr.Seq)
		}
	case TransitionUnspecified:
	}
}

func isTrackableActor(actor string) bool {
	if actor == "" {
		return false
	}
	if actor == changeActorHub {
		return false
	}
	if actor == fleetAuditActorHub {
		return false
	}
	return true
}

func newRandomToastID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("BUG: managed: crypto/rand failed creating toast ID: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

// SealCursor encrypts and authenticates seq under the collector's random key
// with a fresh nonce so two cursors for one sequence always differ and have one length.
func (c *ManagedChangeCollector) SealCursor(seq uint64) string {
	var nonce [changeCursorNonceBytes]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		panic("BUG: managed: crypto/rand failed creating cursor nonce: " + err.Error())
	}
	var plain [changeCursorPlainBytes]byte
	binary.BigEndian.PutUint64(plain[:], seq)
	sealed := c.gcm.Seal(nonce[:], nonce[:], plain[:], nil)
	return base64.RawURLEncoding.EncodeToString(sealed)
}

// OpenCursor authenticates and decrypts a cursor produced by this collector.
func (c *ManagedChangeCollector) OpenCursor(raw string) (uint64, bool) {
	if raw == "" {
		return 0, false
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, false
	}
	minLen := changeCursorNonceBytes + changeCursorPlainBytes + c.gcm.Overhead()
	if len(data) != minLen {
		return 0, false
	}
	nonce := data[:changeCursorNonceBytes]
	ciphertext := data[changeCursorNonceBytes:]
	plain, err := c.gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return 0, false
	}
	if len(plain) != changeCursorPlainBytes {
		return 0, false
	}
	return binary.BigEndian.Uint64(plain), true
}

// NotificationRead describes transitions available after a cursor.
type NotificationRead struct {
	Transitions []ManagedTransition
	Missed      bool
	NextCursor  string
}

// NotificationFilter selects transitions visible to one viewer request.
type NotificationFilter struct {
	Account     string
	AllowAlarm  bool
	AllowTask   bool
	AllowHub    bool
	AllowDevice func(string) bool
}

// ReadNotifications starts the collector if idle and returns every transition
// newer than cursor matching filter, whether any visible transition was dropped
// or the cursor could not be opened, and a fresh sealed cursor.
func (c *ManagedChangeCollector) ReadNotifications(cursor string, filter NotificationFilter) (NotificationRead, error) {
	if err := c.EnsureStarted(); err != nil {
		return NotificationRead{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	latest := c.seq
	nextCursor := c.SealCursor(latest)
	if cursor == "" {
		return NotificationRead{NextCursor: nextCursor}, nil
	}

	afterSeq, valid := c.OpenCursor(cursor)
	// refuse-by-default: guards NotificationRead.Missed -- an unreadable or rotated cursor signals missed transitions with a fresh sealed cursor rather than failing
	if !valid {
		return NotificationRead{Missed: true, NextCursor: nextCursor}, nil
	}
	if afterSeq > latest {
		return NotificationRead{Missed: true, NextCursor: nextCursor}, nil
	}

	missed := c.hasMissedLocked(afterSeq, filter)
	var visible []ManagedTransition
	for i := range c.transitions {
		tr := &c.transitions[i]
		if tr.Seq <= afterSeq {
			continue
		}
		if transitionVisible(tr, filter) {
			visible = append(visible, *tr)
		}
	}

	return NotificationRead{
		Transitions: visible,
		Missed:      missed,
		NextCursor:  nextCursor,
	}, nil
}

func (c *ManagedChangeCollector) hasMissedLocked(afterSeq uint64, filter NotificationFilter) bool {
	if filter.AllowAlarm {
		if filter.AllowHub && c.droppedHub > afterSeq {
			return true
		}
		if c.droppedDevices.droppedSince(afterSeq, func(dev string) bool {
			return filter.AllowDevice != nil && filter.AllowDevice(dev)
		}) {
			return true
		}
	}
	if filter.AllowTask && filter.Account != "" {
		if c.droppedAccounts.droppedSince(afterSeq, func(acct string) bool {
			return acct == filter.Account
		}) {
			return true
		}
	}
	return false
}

func transitionVisible(tr *ManagedTransition, filter NotificationFilter) bool {
	switch tr.Kind {
	case TransitionAlarmShown:
		if !filter.AllowAlarm {
			return false
		}
		if tr.HubScope {
			return filter.AllowHub
		}
		if filter.AllowDevice == nil {
			return false
		}
		return filter.AllowDevice(tr.Device)
	case TransitionTaskEnded:
		if !filter.AllowTask {
			return false
		}
		if filter.Account == "" {
			return false
		}
		if tr.Actor == filter.Account {
			return true
		}
		if filter.AllowDevice == nil {
			return false
		}
		for dev, writer := range tr.TargetWriters {
			if writer == filter.Account && filter.AllowDevice(dev) {
				return true
			}
		}
		return false
	case TransitionUnspecified:
		return false
	default:
		return false
	}
}
