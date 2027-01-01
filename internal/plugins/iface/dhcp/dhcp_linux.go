// Design: docs/features/interfaces.md -- DHCP client lifecycle
// Overview: ifacedhcp.go -- package hub

//go:build linux

package ifacedhcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/clock"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/ze"
)

// dHCPConfig holds optional DHCP client parameters parsed from config.
type dHCPConfig struct {
	Hostname    string            // DHCPv4 option 12
	ClientID    string            // DHCPv4 option 61
	PDRequested bool              // DHCPv6 pd container configured: every message carries an IA_PD
	PDLength    int               // DHCPv6 prefix-length hint of that IA_PD (0 = no hint, server decides)
	DUID        string            // DHCPv6 DUID override
	DUIDDevice  string            // device whose MAC builds the DUID-LL and IAIDs (empty = the client's own device)
	Resolvers   *system.Resolvers // resolv.conf writer the leases' DNS servers go to (nil = the process one)
	RouteMetric int               // metric for DHCP-installed default routes (0 = kernel default)
}

// DHCPClient manages DHCP on a single interface unit.
//
// Start MUST be called to begin DHCP negotiation. Stop MUST be called
// after a successful Start to release resources and remove leased addresses.
// Stop is safe to call multiple times (protected by sync.Once).
type DHCPClient struct {
	ifaceName string
	unit      string
	eventBus  ze.EventBus
	config    dHCPConfig
	stop      chan struct{}
	done      chan struct{}
	// life is canceled by Stop together with closing stop. Each exchange
	// derives its context from it (stoppableContext), so an exchange stops
	// with the client and no goroutine per exchange watches stop.
	life       context.Context
	lifeCancel context.CancelFunc
	v4         bool
	v6         bool
	started    atomic.Bool
	stopOnce   sync.Once
	endOnce    sync.Once // endFamilies, once both workers ended

	// clock is the only time source of the DHCP workers: every wait and every
	// lease deadline reads it, so a test drives lease timing with a fake
	// clock. clock.RealClock{} in production.
	clock clock.Clock
	// v4Exchange sends the DHCPv4 messages and reads the answers. The
	// production exchanger runs over nclient4; a test replaces it before Start.
	v4Exchange v4Exchanger
	// v6Dial opens the DHCPv6 socket of one exchange on a kernel device. The
	// production dialer runs over nclient6; a test replaces it before Start.
	v6Dial v6Dialer
	// v6Random is the DHCPv6 retransmission random source, uniform in [0, 1).
	// A test pins it before Start.
	v6Random func() float64
	// v6Links subscribes to the link events of the logical name, which tell
	// the v6 worker that the client may have moved to a new link. The
	// production source is iface.Subscribe; a test replaces it before Start.
	// The caller MUST call the returned cancel.
	v6Links func(name string) (<-chan iface.LinkEvent, func())

	// held is what the client repeats on DHCPReplayRequest (dhcp_replay_linux.go).
	held heldLeases

	// v4Owner names this client in the leased-address registry
	// (iface.RegisterLeasedAddresses). One client serves one unit.
	v4Owner string
	// v4Address is the CIDR the v4 worker installed and registered as leased,
	// empty when it holds none. Read and written by the v4 worker only.
	v4Address string

	// v4State and v6State watch for a family without a lease (dhcp_address_fault_linux.go).
	v4State familyState
	v6State familyState
}

// newDHCPClient creates a DHCP client for the named interface.
// eventBus must not be nil. At least one of v4 or v6 must be true.
// cfg carries optional parameters (hostname, client-id) from the config.
// clk must not be nil: it times every wait and every lease.
func newDHCPClient(ifaceName, unit string, eventBus ze.EventBus, v4, v6 bool, cfg dHCPConfig, clk clock.Clock) (*DHCPClient, error) {
	if eventBus == nil {
		return nil, errors.New("iface dhcp: event bus is nil")
	}
	if clk == nil {
		return nil, errors.New("iface dhcp: clock is nil")
	}
	if !v4 && !v6 {
		return nil, errors.New("iface dhcp: at least one of v4 or v6 must be enabled")
	}
	if err := iface.ValidateUnitName(ifaceName); err != nil {
		return nil, fmt.Errorf("iface dhcp: %w", err)
	}
	life, lifeCancel := context.WithCancel(context.Background())
	return &DHCPClient{
		ifaceName:  ifaceName,
		unit:       unit,
		eventBus:   eventBus,
		config:     cfg,
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		life:       life,
		lifeCancel: lifeCancel,
		v4:         v4,
		v6:         v6,
		v4Owner:    "iface-dhcp-v4 " + ifaceName + " unit " + unit,
		clock:      clk,
		v4Exchange: nclient4Exchanger{clock: clk},
		v6Dial:     dialV6Link,
		v6Random:   rand.Float64,
		v6Links:    iface.Subscribe,
	}, nil
}

// Start begins DHCP negotiation in background goroutines.
func (c *DHCPClient) Start() error {
	if !c.started.CompareAndSwap(false, true) {
		return errors.New("iface dhcp: already started")
	}

	workers := 0
	if c.v4 {
		workers++
	}
	if c.v6 {
		workers++
	}

	unsubscribe := ifaceevents.DHCPReplayRequest.Subscribe(c.eventBus, c.replayLeases)

	var wg sync.WaitGroup
	wg.Add(workers)

	if c.v4 {
		go func() {
			defer wg.Done()
			c.safeRunV4()
		}()
	}
	if c.v6 {
		go func() {
			defer wg.Done()
			c.safeRunV6()
		}()
	}

	go func() {
		wg.Wait()
		unsubscribe()
		close(c.done)
	}()

	return nil
}

// Stop signals DHCP goroutines to exit and waits for completion.
func (c *DHCPClient) Stop() {
	c.stopOnce.Do(func() {
		close(c.stop)
		c.lifeCancel()
	})
	if c.started.Load() {
		<-c.done
		c.endOnce.Do(c.endFamilies)
	}
}

func (c *DHCPClient) stopped() bool {
	select {
	case <-c.stop:
		return true
	default: // non-blocking check, not a silent ignore
		return false
	}
}

func (c *DHCPClient) safeRunV4() {
	// Whatever way the worker ends, it no longer holds a lease. runV4 removes
	// the address before it returns; after a panic the address stays without
	// an owner, and the next reconcile treats it as any unnamed address.
	defer iface.UnregisterLeasedAddresses(c.v4Owner)
	defer c.endFamily(familyV4)
	defer func() {
		if r := recover(); r != nil {
			loggerPtr.Load().Error("iface dhcp: panic in v4 worker",
				"iface", c.ifaceName, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	c.startFamily(familyV4)
	c.runV4()
}

func (c *DHCPClient) safeRunV6() {
	defer c.endFamily(familyV6)
	defer func() {
		if r := recover(); r != nil {
			loggerPtr.Load().Error("iface dhcp: panic in v6 worker",
				"iface", c.ifaceName, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	c.startFamily(familyV6)
	c.runV6()
}

// stoppableContext is the context of one exchange: canceled by Stop, or by
// the returned cancel, which the caller MUST call when the exchange returns.
//
// It is a child of the client's life context, so the cancellation propagates
// without a goroutine. A goroutine per exchange that watched stop outlived its
// exchange until the scheduler ran it after cancel, so renewals grew the
// goroutine count (ai/rules/goroutine-lifecycle.md).
func (c *DHCPClient) stoppableContext() (context.Context, context.CancelFunc) {
	return context.WithCancel(c.life)
}

// sleepOrStop waits d on the client's clock. It answers true when the wait
// ran out and false when Stop was called first.
//
// The wait is an AfterFunc closing a channel, never a clock timer channel: a
// fake clock fires only AfterFunc callbacks, so this is what lets a test step
// the worker through its deadlines.
func (c *DHCPClient) sleepOrStop(d time.Duration) bool {
	if d <= 0 {
		return !c.stopped()
	}

	woken := make(chan struct{})
	timer := c.clock.AfterFunc(d, func() { close(woken) })
	defer timer.Stop()

	select {
	case <-woken:
		return true
	case <-c.stop:
		return false
	}
}

// sleepUntilOrStop waits until deadline on the client's clock, with the
// answers of sleepOrStop.
func (c *DHCPClient) sleepUntilOrStop(deadline time.Time) bool {
	return c.sleepOrStop(deadline.Sub(c.clock.Now()))
}

// publishDHCP emits a DHCP lease event on the EventBus under the
// interface namespace. topic is one of the legacy iface.TopicDHCPLease*
// constants, which are mapped to the corresponding stream event type.
func (c *DHCPClient) publishDHCP(topic string, payload iface.DHCPPayload) {
	eventType, ok := dhcpTopicToEventType(topic)
	if !ok {
		loggerPtr.Load().Debug("iface dhcp: unknown topic", "topic", topic)
		return
	}
	// Ensure name and unit are set in the payload before publishing.
	if payload.Name == "" {
		payload.Name = c.ifaceName
	}
	if payload.Unit == "" {
		payload.Unit = c.unit
	}
	c.held.note(eventType, payload)
	c.emitLease(eventType, payload)
}

// emitLease puts one lease event on the EventBus and reports a failure.
func (c *DHCPClient) emitLease(eventType string, payload iface.DHCPPayload) { //nolint:gocritic // publishDHCP takes the same value
	data, err := json.Marshal(payload)
	if err != nil {
		c.reportEventEmitFailed("marshal", eventType, err)
		return
	}
	if _, err := c.eventBus.Emit(ifaceevents.Namespace, eventType, string(data)); err != nil {
		c.reportEventEmitFailed("emit", eventType, err)
	}
}

const (
	reportSourceIface      = "iface"
	dhcpEventReportWindow  = time.Minute
	fixDHCPEventEmitFailed = "ze show interface; ze show doctor"
)

// reportEventEmitFailed logs a rate-bounded WARN and raises an error event on
// the report bus when a DHCP lease EventBus notification cannot be marshaled
// or emitted.
func (c *DHCPClient) reportEventEmitFailed(stage, eventType string, err error) {
	subject := eventType
	if c.ifaceName != "" {
		subject = c.ifaceName + " " + eventType
	}
	msg := report.FitMessage("DHCP " + eventType + " event on " + c.ifaceName + " failed to " + stage + ", so lease consumers missed the update: " + err.Error())
	if report.RaiseErrorFixOnce(reportSourceIface, codeDoctorIfaceDHCPEventEmit, subject, msg, fixDHCPEventEmitFailed, dhcpEventReportWindow) {
		loggerPtr.Load().Warn("iface dhcp: lease event could not be published on the EventBus; lease consumers missed the update",
			"iface", c.ifaceName, "event", eventType, "stage", stage, "err", err,
			"fix", fixDHCPEventEmitFailed, "code", codeDoctorIfaceDHCPEventEmit)
	}
}

// isKernelObjectAbsent reports whether a kernel removal error means the
// address or route is already gone, which completes removal cleanly. A device
// that no longer exists took both with it. A reload stops a dropped client while
// its device is still there, so this is a device deleted by something else.
func isKernelObjectAbsent(err error) bool {
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		return true
	}
	if errors.Is(err, syscall.ENOENT) {
		return true
	}
	if errors.Is(err, syscall.ESRCH) {
		return true
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		return true
	}
	return errors.Is(err, os.ErrNotExist)
}

// dhcpTopicToEventType maps the legacy bus topic strings for DHCP lease
// events to the corresponding stream event types in the interface namespace.
func dhcpTopicToEventType(topic string) (string, bool) {
	switch topic {
	case iface.TopicDHCPLeaseAcquired:
		return ifaceevents.EventDHCPAcquired, true
	case iface.TopicDHCPLeaseRenewed:
		return ifaceevents.EventDHCPRenewed, true
	case iface.TopicDHCPLeaseExpired:
		return ifaceevents.EventDHCPExpired, true
	}
	return "", false
}
