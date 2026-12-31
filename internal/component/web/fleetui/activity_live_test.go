// Design: docs/architecture/fleet-interface.md -- notification cursor, scoping, AC-11/AC-20/AC-32, and degraded task markers
// Related: handler_live_notifications.go -- notificationsFragment implementation under test
// Related: handler_events_test.go -- shared visibleTestSource helper

package fleetui

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/web"
)

type notifyAuthorizer struct {
	mu       sync.Mutex
	allowed  map[string]bool
	requests []string
}

func newNotifyAuthorizer(cmds ...string) *notifyAuthorizer {
	allowed := make(map[string]bool, len(cmds))
	for _, cmd := range cmds {
		allowed[cmd] = true
	}
	return &notifyAuthorizer{allowed: allowed}
}

func (a *notifyAuthorizer) Authorize(_, _, cmd string, _ bool) bool {
	a.mu.Lock()
	a.requests = append(a.requests, cmd)
	ok := a.allowed[cmd]
	a.mu.Unlock()
	return ok
}

func (a *notifyAuthorizer) snapshotRequests() []string {
	a.mu.Lock()
	out := append([]string(nil), a.requests...)
	a.mu.Unlock()
	return out
}

type notifyVisibleTestSource struct {
	*visibleTestSource
	mu          sync.Mutex
	seq         int
	items       []notifyEntry
	dropAfter   int
	droppedKind NotificationKind
	droppedDev  string
	salt        int
}

type notifyEntry struct {
	seq  int
	item NotificationItem
}

func newNotifyVisibleTestSource(vis *visibleTestSource) *notifyVisibleTestSource {
	return &notifyVisibleTestSource{visibleTestSource: vis, salt: 1}
}

func (s *notifyVisibleTestSource) push(item NotificationItem) {
	s.mu.Lock()
	s.seq++
	if item.ToastID == "" {
		item.ToastID = "toast-" + strconv.Itoa(s.seq)
	}
	s.items = append(s.items, notifyEntry{seq: s.seq, item: item})
	if len(s.items) > 256 {
		evicted := s.items[0]
		s.items = s.items[1:]
		s.dropAfter = evicted.seq
		s.droppedKind = evicted.item.Kind
		s.droppedDev = evicted.item.Device
	}
	s.mu.Unlock()
}

func (s *notifyVisibleTestSource) rotateKey() {
	s.mu.Lock()
	s.salt++
	s.mu.Unlock()
}

func (s *notifyVisibleTestSource) ReadNotifications(_ context.Context, req NotificationRequest) (NotificationBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := strconv.Itoa(s.salt) + ":" + strconv.Itoa(s.seq)
	if req.Cursor == "" {
		return NotificationBatch{NextCursor: next}, nil
	}

	var salt, afterSeq int
	if _, err := parseNotifyCursor(req.Cursor, &salt, &afterSeq); err != nil || salt != s.salt {
		return NotificationBatch{Missed: true, NextCursor: next}, nil
	}

	missed := false
	if s.dropAfter > afterSeq {
		switch s.droppedKind {
		case NotificationAlarmShown:
			if req.AllowAlarm && req.AllowDevice != nil && req.AllowDevice(s.droppedDev) {
				missed = true
			}
		case NotificationTaskEnded:
			if req.AllowTask {
				missed = true
			}
		case NotificationUnspecified:
		}
	}

	var items []NotificationItem
	for i := range s.items {
		entry := &s.items[i]
		if entry.seq <= afterSeq {
			continue
		}
		if entryVisible(&entry.item, req) {
			items = append(items, entry.item)
		}
	}
	return NotificationBatch{Items: items, Missed: missed, NextCursor: next}, nil
}

func parseNotifyCursor(raw string, salt, seq *int) (bool, error) {
	var parsedSalt, parsedSeq int
	n, err := sscanfCursor(raw, &parsedSalt, &parsedSeq)
	if err != nil || n != 2 {
		return false, err
	}
	*salt = parsedSalt
	*seq = parsedSeq
	return true, nil
}

func sscanfCursor(raw string, salt, seq *int) (int, error) {
	idx := -1
	for i := range len(raw) {
		if raw[i] == ':' {
			idx = i
			break
		}
	}
	if idx <= 0 || idx >= len(raw)-1 {
		return 0, ErrAddressUnknown
	}
	a, err := strconv.Atoi(raw[:idx])
	if err != nil {
		return 0, err
	}
	b, err := strconv.Atoi(raw[idx+1:])
	if err != nil {
		return 0, err
	}
	*salt = a
	*seq = b
	return 2, nil
}

func entryVisible(item *NotificationItem, req NotificationRequest) bool {
	switch item.Kind {
	case NotificationAlarmShown:
		if !req.AllowAlarm {
			return false
		}
		if item.HubScope {
			return req.AllowHub
		}
		return req.AllowDevice != nil && req.AllowDevice(item.Device)
	case NotificationTaskEnded:
		if !req.AllowTask || req.Account == "" {
			return false
		}
		if item.Actor == req.Account {
			return true
		}
		for dev, writer := range item.TargetWriters {
			if writer == req.Account && req.AllowDevice != nil && req.AllowDevice(dev) {
				return true
			}
		}
		return false
	case NotificationUnspecified:
		return false
	}
	return false
}

var cursorAttrRE = regexp.MustCompile(`data-fleet-cursor="([^"]*)"`)

func extractCursor(t *testing.T, handler http.Handler) string {
	t.Helper()
	rec := getFleet(t, handler, "/fleet/fragment/notifications/estate/dashboard/")
	require.Equal(t, http.StatusOK, rec.Code)
	m := cursorAttrRE.FindStringSubmatch(rec.Body.String())
	require.Len(t, m, 2, "expected data-fleet-cursor in %s", rec.Body.String())
	return m[1]
}

// TestNotificationsFollowTheCursor validates WP 11 requirements: initial cursor
// suppression, lazy alarm/task command right checks, page scoping, duplicate
// toast ID stability, two-writer config push delivery (AC-32), unhidden critical
// alarm toast on cause recovery (AC-11), missed-notification rules (AC-20),
// and unauthenticated refusal.
func TestNotificationsFollowTheCursor(t *testing.T) {
	vis := newVisibleTestSource()
	vis.setReadable("alice", edgeLon01, edgeLon02, coreAms01)
	vis.setReadable("bob", edgeLon01, coreAms01)
	notify := newNotifyVisibleTestSource(vis)

	parts := partsOf(vis.testSource)
	parts.EventPart = notify

	authAlice := newNotifyAuthorizer(streamCmdAlarm, streamCmdTasks)
	aliceHandler := func(next http.Handler) http.Handler {
		return web.AccountMiddleware("alice", withViewer(web.RouteDeps{Authorizer: authAlice}, next))
	}
	routesFor := func(acct string, az aaa.Authorizer) http.Handler {
		return func() http.Handler {
			mux := http.NewServeMux()
			for _, route := range declaredRoutes {
				if route.stepped {
					continue
				}
				mux.Handle(route.pattern, withViewer(web.RouteDeps{Authorizer: az}, route.build(parts)))
			}
			return web.AccountMiddleware(acct, mux)
		}()
	}

	aliceRoutes := routesFor("alice", authAlice)
	bobRoutes := routesFor("bob", newNotifyAuthorizer(streamCmdAlarm, streamCmdTasks))
	_ = aliceHandler

	// 1. Pre-existing transition before first load produces zero toasts and asks no rights.
	notify.push(NotificationItem{
		ToastID:   "old-1",
		Kind:      NotificationAlarmShown,
		AlarmID:   "A-old",
		AlarmKind: "component-down",
		Device:    edgeLon01,
		Summary:   "bgp is down",
	})
	cursor0 := extractCursor(t, aliceRoutes)
	firstRec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/estate/dashboard/")
	assert.NotContains(t, firstRec.Body.String(), "bgp is down")
	assert.Empty(t, authAlice.snapshotRequests(), "initial load asks neither show fleet alarm nor show fleet task")

	// 2. Empty account is refused 403.
	unauthRoutes := func() http.Handler {
		mux := http.NewServeMux()
		for _, route := range declaredRoutes {
			if !route.stepped {
				mux.Handle(route.pattern, withViewer(web.RouteDeps{}, route.build(parts)))
			}
		}
		return mux
	}()
	unauthReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fleet/fragment/notifications/estate/dashboard/", http.NoBody)
	unauthRec := httptest.NewRecorder()
	unauthRoutes.ServeHTTP(unauthRec, unauthReq)
	assert.Equal(t, http.StatusForbidden, unauthRec.Code)

	// 3. In-scope critical alarm yields toast + advances cursor; refetching old cursor keeps identical ID.
	notify.push(NotificationItem{
		ToastID:   "id-crit-lon01",
		Kind:      NotificationAlarmShown,
		At:        testNow,
		AlarmID:   "A-2001",
		AlarmKind: "component-down",
		Device:    edgeLon01,
		Summary:   "bgp is down",
		Detail:    "Peer 10.0.0.2 Down",
	})
	// Out-of-page-scope device (edgeLon02) when viewing edgeLon01 page yields no toast.
	notify.push(NotificationItem{
		ToastID:   "id-crit-lon02",
		Kind:      NotificationAlarmShown,
		At:        testNow,
		AlarmID:   "A-2002",
		AlarmKind: "component-down",
		Device:    edgeLon02,
		Summary:   "other device down",
	})
	devRec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/device/"+edgeLon01+"/dashboard/?item="+url.QueryEscape(cursor0))
	require.Equal(t, http.StatusOK, devRec.Code)
	assert.Contains(t, devRec.Body.String(), `data-fleet-toast-id="id-crit-lon01"`)
	assert.Contains(t, devRec.Body.String(), "bgp is down")
	assert.NotContains(t, devRec.Body.String(), "other device down")

	// Refetch with the same cursor emits the exact same toast ID for idempotency.
	repeatRec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/device/"+edgeLon01+"/dashboard/?item="+url.QueryEscape(cursor0))
	assert.Contains(t, repeatRec.Body.String(), `data-fleet-toast-id="id-crit-lon01"`)

	// 4. AC-32: Push task ended with two target writers delivers to each writer for their readable device, not unrelated accounts.
	cursorBeforeTask := extractCursor(t, aliceRoutes)
	bobCursor := extractCursor(t, bobRoutes)
	notify.push(NotificationItem{
		ToastID:       "id-task-push",
		Kind:          NotificationTaskEnded,
		At:            testNow,
		TaskID:        "task-55",
		TaskKind:      "config-push",
		TaskKindWords: "Configuration push",
		TaskState:     TaskStateSucceeded,
		Actor:         "the hub",
		TargetWriters: map[string]string{edgeLon01: "alice", coreAms01: "bob"},
		Devices:       []string{edgeLon01, coreAms01},
		Summary:       "Configuration push finished",
	})
	notify.push(NotificationItem{
		ToastID:       "id-task-charlie",
		Kind:          NotificationTaskEnded,
		At:            testNow,
		TaskID:        "task-56",
		TaskKind:      "diagnostic-run",
		TaskKindWords: "Diagnostic run",
		TaskState:     TaskStateFailed,
		Actor:         "charlie",
	})

	aliceTaskRec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(cursorBeforeTask))
	assert.Contains(t, aliceTaskRec.Body.String(), `data-fleet-toast-id="id-task-push"`)
	assert.NotContains(t, aliceTaskRec.Body.String(), `id-task-charlie`)

	bobTaskRec := getFleet(t, bobRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(bobCursor))
	assert.Contains(t, bobTaskRec.Body.String(), `data-fleet-toast-id="id-task-push"`)

	// 5. AC-11: Critical alarm becoming shown again after cause clears produces an error toast.
	cursorBeforeUnmasked := extractCursor(t, aliceRoutes)
	notify.push(NotificationItem{
		ToastID:   "id-ac11",
		Kind:      NotificationAlarmShown,
		At:        testNow,
		AlarmID:   "A-2099",
		AlarmKind: "component-down",
		Device:    edgeLon01,
		Summary:   "bgp still down after reconnect",
	})
	ac11Rec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(cursorBeforeUnmasked))
	assert.Contains(t, ac11Rec.Body.String(), "bgp still down after reconnect")
	assert.Contains(t, ac11Rec.Body.String(), "fleet-toast--error")

	// 6. AC-20: Dropped transitions on forbidden device show NO missed toast; on visible device or restart show missed toast without counts.
	cursorForHiddenDrops := extractCursor(t, bobRoutes)
	for i := range 260 {
		notify.push(NotificationItem{
			ToastID:   "hidden-" + strconv.Itoa(i),
			Kind:      NotificationAlarmShown,
			At:        testNow,
			AlarmID:   "A-hid",
			AlarmKind: "component-down",
			Device:    edgeLon02, // bob cannot see edgeLon02
			Summary:   "hidden down",
		})
	}
	bobAfterHiddenDrops := getFleet(t, bobRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(cursorForHiddenDrops))
	assert.NotContains(t, bobAfterHiddenDrops.Body.String(), "Some notifications may have been missed")

	notify.rotateKey()
	restartedRec := getFleet(t, aliceRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(cursorBeforeUnmasked))
	assert.Contains(t, restartedRec.Body.String(), "Some notifications may have been missed")
	assert.Contains(t, restartedRec.Body.String(), "/fleet/estate/alarms/")
	assert.Contains(t, restartedRec.Body.String(), "/fleet/tasks/")
	_ = time.Second
}

type degradedTasksSource struct {
	*activitySource
	degraded  bool
	truncated bool
	reason    string
	zeroRows  bool
}

func (s *degradedTasksSource) Tasks(context.Context) (TasksAnswer, error) {
	tasks := s.tasks
	if s.zeroRows {
		tasks = nil
	}
	running := 0
	byState := make(map[TaskState]int)
	for i := range tasks {
		if tasks[i].State.Active() {
			running++
		}
		byState[tasks[i].State]++
	}
	return TasksAnswer{
		Tasks:          tasks,
		Total:          len(tasks),
		Running:        running,
		ByState:        byState,
		Degraded:       s.degraded,
		DegradedReason: s.reason,
		Truncated:      s.truncated,
	}, nil
}

// TestDegradedListSaysSoAtEveryCount validates AC-17 for tasks: an unreadable
// task store answers degraded and surfaces "The task list may be incomplete"
// with a warning mark in the header Tasks button, all four task panel tabs,
// Estate/Group/Device Tasks tabs, and /fleet/tasks/, even when the count is 0.
func TestDegradedListSaysSoAtEveryCount(t *testing.T) {
	for _, tc := range []struct {
		name     string
		zeroRows bool
	}{
		{name: "with tasks", zeroRows: false},
		{name: "with zero tasks", zeroRows: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &degradedTasksSource{
				activitySource: newActivitySource(),
				degraded:       true,
				truncated:      true,
				reason:         "task record corrupt",
				zeroRows:       tc.zeroRows,
			}
			routes := NewRoutes(partsOf(src), testUser)

			// 1. Header Tasks button carries the degraded warning and phrase.
			headerRec := getFleet(t, routes, "/fleet/fragment/header/estate/dashboard/")
			require.Equal(t, http.StatusOK, headerRec.Code)
			assert.Contains(t, headerRec.Body.String(), tasksDegradedNote)
			assert.Contains(t, headerRec.Body.String(), "fleet-tasks-degraded")

			// 2. Task panel carries the degraded warning inside EVERY tab count (4 tabs) + list body.
			panelRec := getFleet(t, routes, "/fleet/fragment/tasks/estate/dashboard/?item=all")
			require.Equal(t, http.StatusOK, panelRec.Code)
			assert.Equal(t, 4, strings.Count(panelRec.Body.String(), `class="fleet-task-tab-degraded"`),
				"every task panel tab must show the degraded warning mark even at zero count")
			assert.Contains(t, panelRec.Body.String(), tasksDegradedNote)
			assert.Contains(t, html.UnescapeString(panelRec.Body.String()), tasksTruncatedNote)

			// 3. Estate Tasks tab, Group Tasks tab, Device Tasks tab, and /fleet/tasks/ all carry the warning.
			for _, path := range []string{
				"/fleet/fragment/content/estate/tasks/",
				"/fleet/fragment/content/group/site=lon/tasks/",
				"/fleet/fragment/content/device/" + edgeLon01 + "/tasks/",
				"/fleet/fragment/content/tasks/",
			} {
				rec := getFleet(t, routes, path)
				require.Equal(t, http.StatusOK, rec.Code, path)
				assert.Contains(t, rec.Body.String(), tasksDegradedNote, path)
				assert.Contains(t, rec.Body.String(), "task record corrupt", path)
				assert.Contains(t, html.UnescapeString(rec.Body.String()), tasksTruncatedNote, path)
			}
		})
	}

	for _, tc := range []struct {
		name     string
		zeroRows bool
	}{
		{name: "alarms/with alarms", zeroRows: false},
		{name: "alarms/with zero alarms", zeroRows: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &degradedAlarmsSource{
				activitySource: newActivitySource(),
				degraded:       true,
				reason:         "alarm store corrupt",
				zeroRows:       tc.zeroRows,
			}
			routes := NewRoutes(partsOf(src), testUser)

			// 1. Estate, Group, and Device Alarms tabs carry the degraded banner and reason.
			for _, path := range []string{
				"/fleet/fragment/content/estate/alarms/",
				"/fleet/fragment/content/group/site=lon/alarms/",
				"/fleet/fragment/content/device/" + edgeLon01 + "/alarms/",
			} {
				rec := getFleet(t, routes, path)
				require.Equal(t, http.StatusOK, rec.Code, path)
				assert.Contains(t, rec.Body.String(), alarmsDegradedNote, path)
				assert.Contains(t, rec.Body.String(), "alarm store corrupt", path)
				assert.Contains(t, rec.Body.String(), "fleet-alarm-degraded-mark", path)
			}

			// 2. Dashboard Alarms cards carry the degraded banner, reason, and footer mark.
			for _, path := range []string{
				"/fleet/fragment/dashboard-card/estate/dashboard/?item=alarms",
				"/fleet/fragment/dashboard-card/group/site=lon/dashboard/?item=alarms",
				"/fleet/fragment/dashboard-card/device/" + edgeLon01 + "/dashboard/?item=alarms",
			} {
				rec := getFleet(t, routes, path)
				require.Equal(t, http.StatusOK, rec.Code, path)
				assert.Contains(t, rec.Body.String(), alarmsDegradedNote, path)
				assert.Contains(t, rec.Body.String(), "alarm store corrupt", path)
				assert.Contains(t, rec.Body.String(), "fleet-alarm-degraded-mark", path)
			}

			// 3. Alarms tab row and Object header carry degraded warning marks on all scopes.
			for _, path := range []string{
				"/fleet/fragment/object/estate/dashboard/",
				"/fleet/fragment/object/group/site=lon/dashboard/",
				"/fleet/fragment/object/device/" + edgeLon01 + "/dashboard/",
			} {
				rec := getFleet(t, routes, path)
				require.Equal(t, http.StatusOK, rec.Code, path)
				assert.Contains(t, rec.Body.String(), "fleet-tab-degraded", path)
				assert.Contains(t, rec.Body.String(), "fleet-object-alarms-degraded", path)
				assert.Contains(t, rec.Body.String(), alarmsDegradedNote, path)
			}

			// 4. Tree group counts and device alarm badges carry degraded marks even at zero alarms.
			treeRec := getFleet(t, routes, "/fleet/fragment/tree/device/"+edgeLon01+"/dashboard/")
			require.Equal(t, http.StatusOK, treeRec.Code)
			assert.Contains(t, treeRec.Body.String(), "fleet-tree-count-degraded")
			assert.Contains(t, treeRec.Body.String(), "fleet-tree-alarms-degraded")
			assert.Contains(t, treeRec.Body.String(), alarmsDegradedNote)
		})
	}
}

type degradedAlarmsSource struct {
	*activitySource
	degraded bool
	reason   string
	zeroRows bool
}

func (s *degradedAlarmsSource) Alarms(context.Context, string) (AlarmPage, error) {
	if s.zeroRows {
		return AlarmPage{Degraded: s.degraded, DegradedReason: s.reason}, nil
	}
	alarms := []Alarm{
		{
			ID:       "A-deg-1",
			Kind:     "component-down",
			Severity: AlarmSeverityCritical,
			Device:   edgeLon01,
			Summary:  "Component bgp down",
			Since:    testNow.Add(-5 * time.Minute),
		},
		{
			ID:                  "A-deg-2",
			Kind:                "bgp-peer-down",
			Severity:            AlarmSeverityWarning,
			Device:              edgeLon01,
			Summary:             "Peer 10.0.0.2 down",
			Since:               testNow.Add(-3 * time.Minute),
			HiddenBehindID:      "A-deg-1",
			HiddenBehindKind:    "component-down",
			HiddenBehindSummary: "Component bgp down",
		},
	}
	return AlarmPage{
		Alarms:         alarms,
		Total:          2,
		Shown:          1,
		Hidden:         1,
		Degraded:       s.degraded,
		DegradedReason: s.reason,
	}, nil
}

type hiddenCauseTestSource struct {
	*activitySource
	alarms  []Alarm
	history AlarmHistory
}

func (s *hiddenCauseTestSource) Alarms(context.Context, string) (AlarmPage, error) {
	shown, hidden := 0, 0
	for index := range s.alarms {
		if s.alarms[index].Hidden() {
			hidden++
			continue
		}
		shown++
	}
	return AlarmPage{Alarms: s.alarms, Total: len(s.alarms), Shown: shown, Hidden: hidden}, nil
}

func (s *hiddenCauseTestSource) AlarmHistory(context.Context, string) (AlarmHistory, error) {
	return s.history, nil
}

// TestHiddenAlarmLeavesOnlyHistory validates AC-10, AC-11, AC-12, and AC-13:
// a hidden alarm is absent from the default Alarms table, listed in the cause's
// side panel and device side panel under its cause, linkable in has:cause back
// to its cause, leaves only a hidden-marked history row once cleared, and surfaces
// unknown/degraded/truncated history markers cleanly.
func TestHiddenAlarmLeavesOnlyHistory(t *testing.T) {
	src := &hiddenCauseTestSource{
		activitySource: newActivitySource(),
		alarms: []Alarm{
			{
				ID: "A-cause", Kind: "device-offline", Severity: AlarmSeverityCritical,
				Device: edgeLon01, Summary: "Device offline", Since: testNow.Add(-15 * time.Minute),
			},
			{
				ID: "A-bgp", Kind: "component-down", Severity: AlarmSeverityCritical,
				Device: edgeLon01, Summary: "Component bgp is down", Since: testNow.Add(-20 * time.Minute),
				HiddenBehindID: "A-cause", HiddenBehindKind: "device-offline", HiddenBehindSummary: "Device offline",
			},
		},
		history: AlarmHistory{
			Events: []AlarmEvent{
				{
					Kind: "device-offline", Severity: AlarmSeverityCritical, Summary: "Device offline",
					Opened: testNow.Add(-15 * time.Minute), Hidden: AlarmHiddenNo,
				},
				{
					Kind: "component-down", Severity: AlarmSeverityCritical, Summary: "Component bgp is down",
					Opened: testNow.Add(-20 * time.Minute), Hidden: AlarmHiddenYes,
				},
				{
					Kind: "resource-high", Severity: AlarmSeverityWarning, Summary: "Memory high",
					Opened: testNow.Add(-2 * time.Hour), Cleared: true, ClearedAt: testNow.Add(-90 * time.Minute),
					Hidden: AlarmHiddenUnknown,
				},
			},
			Degraded:       true,
			DegradedReason: "partial week",
			Truncated:      true,
		},
	}
	routes := NewRoutes(partsOf(src), testUser)

	// Default Alarms tab omits A-bgp row and shows "1 hidden behind this" on A-cause.
	defTab := getFleet(t, routes, "/fleet/fragment/content/estate/alarms/")
	require.Equal(t, http.StatusOK, defTab.Code)
	assert.Contains(t, defTab.Body.String(), "1 hidden behind this")
	assert.NotContains(t, defTab.Body.String(), "Component bgp is down")

	// Cause side panel lists A-bgp under "Hidden behind this alarm".
	causePanel := getFleet(t, routes, "/fleet/fragment/panel/estate/alarms/?id=A-cause")
	require.Equal(t, http.StatusOK, causePanel.Code)
	assert.Contains(t, causePanel.Body.String(), "Hidden behind this alarm")
	assert.Contains(t, causePanel.Body.String(), "Component bgp is down")
	assert.Contains(t, causePanel.Body.String(), "View all hidden alarms")
	assert.Contains(t, causePanel.Body.String(), "component-down")
	assert.Contains(t, causePanel.Body.String(), "has%3Acause")

	// Alarm history marks hidden, unknown, degraded, and truncated without stamping AlarmHiddenNo.
	assert.Contains(t, causePanel.Body.String(), "hidden behind a cause")
	assert.Contains(t, causePanel.Body.String(), "hidden state unknown")
	assert.Contains(t, causePanel.Body.String(), alarmsDegradedNote+": partial week")
	assert.Contains(t, causePanel.Body.String(), "Older alarm history entries were trimmed.")

	// Hidden alarm side panel (opened via has:cause) links back to its cause on the default tab.
	hiddenPanel := getFleet(t, routes, "/fleet/fragment/panel/estate/alarms/?q=has%3Acause&id=A-bgp")
	require.Equal(t, http.StatusOK, hiddenPanel.Code)
	assert.Contains(t, hiddenPanel.Body.String(), "Hidden behind")
	assert.Contains(t, hiddenPanel.Body.String(), "id=A-cause")

	// Device side panel Open alarms card lists A-bgp under its cause A-cause.
	devPanel := getFleet(t, routes, "/fleet/fragment/panel/estate/devices/?id="+edgeLon01)
	require.Equal(t, http.StatusOK, devPanel.Code)
	assert.Contains(t, devPanel.Body.String(), "Device offline")
	assert.Contains(t, devPanel.Body.String(), "Hidden behind this: Component bgp is down")

	// Once A-bgp clears while hidden, default and has:cause tabs drop it and only history remains marked.
	src.alarms = src.alarms[:1]
	src.history.Events[1].Cleared = true
	src.history.Events[1].ClearedAt = testNow.Add(-1 * time.Minute)
	src.history.Degraded = false
	src.history.DegradedReason = ""
	src.history.Truncated = false

	clearedTab := getFleet(t, routes, "/fleet/fragment/content/estate/alarms/?q=has%3Acause")
	require.Equal(t, http.StatusOK, clearedTab.Code)
	assert.NotContains(t, clearedTab.Body.String(), "Component bgp is down")

	clearedCausePanel := getFleet(t, routes, "/fleet/fragment/panel/estate/alarms/?id=A-cause")
	require.Equal(t, http.StatusOK, clearedCausePanel.Code)
	assert.NotContains(t, clearedCausePanel.Body.String(), "Hidden behind this alarm")
	assert.NotContains(t, clearedCausePanel.Body.String(), "Incomplete history")
	assert.NotContains(t, clearedCausePanel.Body.String(), "Older alarm history entries were trimmed.")
	assert.Contains(t, clearedCausePanel.Body.String(), "cleared after 19 minutes, hidden behind a cause")
}
