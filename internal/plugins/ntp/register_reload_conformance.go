// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture for ntp plugin

package ntp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	beevikntp "github.com/beevik/ntp"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
)

func init() {
	if err := registry.RegisterReloadConformance("ntp", registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: ntp: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	const (
		keyAddr   = "address"
		valTrue   = "true"
		sourceLoc = "127.0.0.1"
	)
	treeA = map[string]any{
		configRootEnvironment: map[string]any{
			doctorComponentNTP: map[string]any{
				fieldEnabled:     valTrue,
				"interval":       "3600",
				"max-step":       "3600",
				"slew-threshold": "128",
				"server": map[string]any{
					"time-a": map[string]any{
						keyAddr:          "192.0.2.10",
						"source-address": sourceLoc,
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootEnvironment: map[string]any{
			doctorComponentNTP: map[string]any{
				fieldEnabled:     valTrue,
				"interval":       "7200",
				"max-step":       "1800",
				"slew-threshold": "256",
				"server": map[string]any{
					"time-b": map[string]any{
						keyAddr:          "198.51.100.20",
						"source-address": sourceLoc,
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceClock struct {
	clock.RealClock

	mu  sync.Mutex
	now time.Time
}

func (c *conformanceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *conformanceClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func (c *conformanceClock) NewTimer(d time.Duration) clock.Timer {
	if d < time.Second {
		return c.RealClock.NewTimer(0)
	}
	return c.RealClock.NewTimer(d)
}

type conformanceObserved struct {
	Enabled      bool
	Synced       bool
	Source       string
	Stratum      uint8
	PollInterval int
	Servers      []string
}

type conformanceHarness struct {
	session    *clientSession
	worker     *syncWorker
	pending    pendingNTPConfig
	clock      *conformanceClock
	configured bool

	origQueryFn             func(string) (*beevikntp.Response, error)
	origQueryFromFn         func(string, network.SourceAddress) (*beevikntp.Response, error)
	origQueryFromInDeviceFn func(context.Context, string, network.SourceAddress, string) (*beevikntp.Response, error)
	origSetClockFn          func(time.Time) error
	origSlewClockFn         func(time.Duration) error
	origSetRTCFn            func(time.Time) error
	origClientClock         clock.Clock
	origLastEnded           *endedClient
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	clk := &conformanceClock{now: time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC)}
	h := &conformanceHarness{
		session:                 newClientSession(),
		clock:                   clk,
		origQueryFn:             ntpQueryFn,
		origQueryFromFn:         ntpQueryFromFn,
		origQueryFromInDeviceFn: ntpQueryFromInDeviceFn,
		origSetClockFn:          setClockFn,
		origSlewClockFn:         slewClockFn,
		origSetRTCFn:            setRTCFn,
		origClientClock:         clientClock,
		origLastEnded:           lastEnded.Swap(nil),
	}

	reply := func() *beevikntp.Response {
		now := clk.Now()
		return &beevikntp.Response{
			Time:          now,
			ReferenceTime: now.Add(-time.Minute),
			ClockOffset:   0,
			Stratum:       2,
			RTT:           time.Millisecond,
			Precision:     -20,
			ReferenceID:   0x4c4f434c,
			Timestamps: beevikntp.ProtocolTimestamps{
				ClientXmit: now,
				ServerRecv: now,
				ServerXmit: now,
				ClientRecv: now.Add(time.Millisecond),
			},
		}
	}
	ntpQueryFn = func(_ string) (*beevikntp.Response, error) { return reply(), nil }
	ntpQueryFromFn = func(_ string, _ network.SourceAddress) (*beevikntp.Response, error) { return reply(), nil }
	ntpQueryFromInDeviceFn = func(_ context.Context, _ string, _ network.SourceAddress, _ string) (*beevikntp.Response, error) {
		return reply(), nil
	}
	setClockFn = func(_ time.Time) error { return nil }
	slewClockFn = func(_ time.Duration) error { return nil }
	setRTCFn = func(_ time.Time) error { return nil }
	clientClock = clk
	storeState(nil)

	return h, nil
}

func (h *conformanceHarness) startWorker(cfg ntpConfig) {
	h.session.resume()
	if h.worker != nil {
		h.worker.stopAndWait()
		h.worker = nil
	}
	// Advance clock past pollIntervalMin so rollback to an earlier server is never held by serverPace.
	h.clock.advance(2 * time.Hour)
	if !cfg.Enabled {
		storeState(&syncState{Enabled: cfg.Enabled})
		return
	}
	storeState(nil)
	w := newSyncWorker(cfg, nil)
	w.session = h.session
	w.clock = h.clock
	w.start()
	h.worker = w
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootEnvironment})
	if err != nil {
		return err
	}
	var parsed ntpConfig
	var found bool
	for _, s := range sections {
		if s.Root != configRootEnvironment {
			continue
		}
		cfg, pErr := parseNTPConfig(s.Data)
		if pErr != nil {
			return fmt.Errorf("ntp: %w", pErr)
		}
		if err := firstSourceErr(cfg); err != nil {
			return err
		}
		parsed = cfg
		found = true
		break
	}
	if !found {
		return errors.New("ntp: missing environment section")
	}

	if h.configured {
		h.pending.stage(parsed)
		if err := applyStagedConfig(&h.pending, h.startWorker); err != nil {
			return err
		}
	} else {
		h.startWorker(parsed)
		h.configured = true
	}

	for {
		st := loadState()
		if st != nil && (!parsed.Enabled || st.Synced) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}

func (h *conformanceHarness) Observe(_ context.Context) (any, error) {
	st := loadState()
	if st == nil {
		return nil, errors.New("ntp: no published sync state")
	}
	servers := make([]string, 0, len(st.Servers))
	for i := range st.Servers {
		servers = append(servers, st.Servers[i].Address)
	}
	slices.Sort(servers)

	return conformanceObserved{
		Enabled:      st.Enabled,
		Synced:       st.Synced,
		Source:       st.Source,
		Stratum:      st.Stratum,
		PollInterval: st.PollInterval,
		Servers:      servers,
	}, nil
}

func (h *conformanceHarness) Close() error {
	if h.worker != nil {
		h.worker.stopAndWait()
		h.worker = nil
	}
	h.session.end()
	lastEnded.Store(h.origLastEnded)
	storeState(nil)
	ntpQueryFn = h.origQueryFn
	ntpQueryFromFn = h.origQueryFromFn
	ntpQueryFromInDeviceFn = h.origQueryFromInDeviceFn
	setClockFn = h.origSetClockFn
	slewClockFn = h.origSlewClockFn
	setRTCFn = h.origSetRTCFn
	clientClock = h.origClientClock
	return nil
}
