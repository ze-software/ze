// Design: docs/architecture/web-interface.md -- one banner carries the notice of a forced commit and a standing text
// Related: window_notices.go -- WindowNotices.push, pushDiscardNotice
// Related: sse.go -- EventBroker.SendNotice
// Related: window_notices_test.go -- each text alone

package web

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
)

const (
	overriddenNoticeText   = "Your change at bgp router-id was discarded by alice"
	overriddenStandingText = "An earlier commit of yours did not finish."
)

var errOverriddenLockRefused = errors.New("synthetic lock refusal")

// lockRefusingStore refuses the config lock while refuse is set.
type lockRefusingStore struct {
	storage.Storage
	refuse bool
}

func (s *lockRefusingStore) AcquireLock(path string) (storage.WriteGuard, error) {
	if s.refuse {
		return nil, errOverriddenLockRefused
	}
	return s.Storage.AcquireLock(path)
}

// logDiscardNotice writes one line that nobody was shown to the notice log of
// bob, as the forced commit of forcer does, and answers the text of the log.
func logDiscardNotice(t *testing.T, mgr *EditorManager, path, forcer string) string {
	t.Helper()
	line := "1000\t0\t" + path + "\t" + forcer + "\n"
	require.NoError(t, mgr.store.WriteFile(cli.DiscardNoticePath(mgr.configPath, "bob"), []byte(line), 0o600))
	return line
}

func readDiscardNoticeLog(t *testing.T, mgr *EditorManager) string {
	t.Helper()
	data, err := mgr.store.ReadFile(cli.DiscardNoticePath(mgr.configPath, "bob"))
	require.NoError(t, err)
	return string(data)
}

// requireOneBanner asserts client received one event with one banner that holds
// each of wants, and returns it.
func requireOneBanner(t *testing.T, client *sseClient, wants ...string) string {
	t.Helper()
	events := drainEvents(client)
	require.Len(t, events, 1)
	assert.Equal(t, 1, strings.Count(events[0], `class="notification-banner"`))
	for _, want := range wants {
		assert.Contains(t, events[0], want)
	}
	return events[0]
}

// newUnfinishedCommitManager answers a manager in which the daemon stopped
// before it answered a commit of bob, so the bar repeats that text to bob.
func newUnfinishedCommitManager(t *testing.T) *EditorManager {
	t.Helper()
	mgr, _ := newPromotingEditorManagerOver(t, commitTestConfig)
	require.NoError(t, mgr.SetValue("bob", []string{"bgp"}, "router-id", "10.0.0.2"))
	us, err := mgr.GetOrCreate("bob")
	require.NoError(t, err)
	_, _, err = us.editor.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.NoError(t, storage.ClearCandidate(mgr.store, mgr.configPath), "ze starts again")
	return mgr
}

// TestDiscardNoticeSharesTheBannerOfAnUnfinishedCommit logs a discard notice for
// bob, one of whose own commits did not finish, and passes the notices.
//
// VALIDATES: the first pass sends one banner with both texts and marks the
// notice shown. The passes of the next minute repeat both, and later ones send
// the standing text alone.
// PREVENTS: a notice that the next pass, a second later, takes off the page
// before anybody read it, and one that never goes.
func TestDiscardNoticeSharesTheBannerOfAnUnfinishedCommit(t *testing.T) {
	mgr := newUnfinishedCommitManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	logged := logDiscardNotice(t, mgr, "bgp router-id", "alice")

	notices.push()
	requireOneBanner(t, bob, overriddenNoticeText, overriddenStandingText)
	assert.NotEqual(t, logged, readDiscardNoticeLog(t, mgr), "the notice is marked shown")

	start := time.Now()
	notices.now = func() time.Time { return start.Add(noticeStays / 2) }
	notices.push()
	requireOneBanner(t, bob, overriddenNoticeText, overriddenStandingText)

	notices.now = func() time.Time { return start.Add(2 * noticeStays) }
	for range 2 {
		notices.push()
		banner := requireOneBanner(t, bob, overriddenStandingText)
		assert.NotContains(t, banner, "was discarded")
	}
}

// TestDiscardNoticeSharesTheBannerOfAnOpenWindow has alice force a commit over
// the change of bob, and then open a confirm window, before the notices pass.
//
// VALIDATES: bob gets one banner with the notice and with whose window is
// pending, and then the window alone.
// PREVENTS: a countdown that hides the notice in the same pass.
func TestDiscardNoticeSharesTheBannerOfAnOpenWindow(t *testing.T) {
	const pending = "A confirmed commit by alice is pending"
	mgr, schema, _ := newWindowEditorManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	require.NoError(t, mgr.SetValue("bob", []string{"bgp"}, "router-id", "10.0.0.2"))
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))
	require.Equal(t, terminalOutputCommitSuccessful, webCommit(schema, mgr, "alice", "now", "force"))
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.10"))
	require.Contains(t, webCommit(schema, mgr, "alice", "confirmed", "60"), "commit accept")

	notices.push()
	requireOneBanner(t, bob, overriddenNoticeText, pending)
	assert.NotContains(t, mgr.ContentAtPath("bob", []string{"bgp"}), "10.0.0.2")

	start := time.Now()
	notices.now = func() time.Time { return start.Add(2 * noticeStays) }
	notices.push()
	banner := requireOneBanner(t, bob, pending)
	assert.NotContains(t, banner, "was discarded")
}

// TestFailedSendAcknowledgesNoNotice fills the stream of bob before a pass that
// has both texts to send.
//
// VALIDATES: the log is not touched by that pass. The next pass, with room in
// the stream, sends both texts.
// PREVENTS: a notice marked as shown because the standing text is sent often.
func TestFailedSendAcknowledgesNoNotice(t *testing.T) {
	mgr := newUnfinishedCommitManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	logged := logDiscardNotice(t, mgr, "bgp router-id", "alice")

	for broker.SendTo("bob", "filler", "x") {
	}
	notices.push()
	assert.Equal(t, logged, readDiscardNoticeLog(t, mgr), "nobody was shown the notice")
	for _, event := range drainEvents(bob) {
		require.Equal(t, "x", event)
	}

	notices.push()
	requireOneBanner(t, bob, overriddenNoticeText, overriddenStandingText)
	assert.NotEqual(t, logged, readDiscardNoticeLog(t, mgr))
}

// TestStandingTextReachesATabThatHoldsTheNotice gives bob two tabs, of which the
// second is full at the first pass.
//
// VALIDATES: at the second pass each tab gets both texts.
// PREVENTS: a tab whose countdown stops, or whose notice goes, because another
// tab is slow.
func TestStandingTextReachesATabThatHoldsTheNotice(t *testing.T) {
	mgr := newUnfinishedCommitManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	first, second := broker.Subscribe("bob"), broker.Subscribe("bob")
	require.NotNil(t, first)
	require.NotNil(t, second)
	notices := NewWindowNotices(mgr, broker)
	logDiscardNotice(t, mgr, "bgp router-id", "alice")

	for broadcastEvent(second, sseEvent{eventType: "filler", data: "x"}) {
	}
	notices.push()
	requireOneBanner(t, first, overriddenNoticeText, overriddenStandingText)
	drainEvents(second)

	notices.push()
	requireOneBanner(t, first, overriddenNoticeText, overriddenStandingText)
	requireOneBanner(t, second, overriddenNoticeText, overriddenStandingText)
}

// TestFailedAcknowledgementKeepsBothTexts refuses the config lock, which the
// acknowledgement needs, while the saved draft cannot be read.
//
// VALIDATES: the last banner of the pass, which is the one the page keeps, holds
// the notice, the failure and the standing text. The notice is not marked shown.
// PREVENTS: a failure text that takes the notice off the page.
func TestFailedAcknowledgementKeepsBothTexts(t *testing.T) {
	mgr := newTestEditorManager(t)
	require.NoError(t, mgr.store.WriteFile(cli.DraftPath(mgr.configPath), []byte("set bgp router-id 192.0.2.99\n"), 0o600))
	store := &lockRefusingStore{Storage: mgr.store}
	mgr.mu.Lock()
	mgr.store = store
	mgr.mu.Unlock()
	_, err := mgr.GetOrCreate("bob")
	require.NoError(t, err)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	logged := logDiscardNotice(t, mgr, "bgp router-id", "alice")
	store.refuse = true

	notices.push()
	store.refuse = false
	events := drainEvents(bob)
	require.Len(t, events, 2, "the notice, then the failure of its acknowledgement")
	for _, want := range []string{overriddenNoticeText, errOverriddenLockRefused.Error(), unreadWebClear} {
		assert.Contains(t, events[1], want)
	}
	assert.Equal(t, logged, readDiscardNoticeLog(t, mgr))
}

// TestBannerWithBothTextsEscapesHTML logs a notice whose path and forcer hold
// markup, beside the text of an unfinished commit.
//
// VALIDATES: the banner shows the markup as text.
// PREVENTS: an entry name that a colleague typed run as HTML in the browser of
// another user.
func TestBannerWithBothTextsEscapesHTML(t *testing.T) {
	mgr := newUnfinishedCommitManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	logDiscardNotice(t, mgr, "bgp peer <img src=x>", "<b>mallory</b>")

	notices.push()
	banner := requireOneBanner(t, bob, "&lt;img src=x&gt;", "&lt;b&gt;mallory&lt;/b&gt;", overriddenStandingText)
	assert.NotContains(t, banner, "<img")
	assert.NotContains(t, banner, "<b>")
}

// TestSecondDiscardNoticeKeepsTheFirst logs a second notice for bob half a
// minute after the first, beside a text that is sent at every pass.
//
// VALIDATES: each notice stays in the banner for its own minute.
// PREVENTS: a second forced commit that takes the notice of the first off the
// page before anybody read it.
func TestSecondDiscardNoticeKeepsTheFirst(t *testing.T) {
	const second = "Your change at bgp listen was discarded by carol"
	mgr := newUnfinishedCommitManager(t)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	bob := broker.Subscribe("bob")
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	start := time.Now()
	at := func(passed time.Duration) {
		notices.now = func() time.Time { return start.Add(passed) }
		notices.push()
	}

	logDiscardNotice(t, mgr, "bgp router-id", "alice")
	at(0)
	requireOneBanner(t, bob, overriddenNoticeText, overriddenStandingText)

	later := "2000\t0\tbgp listen\tcarol\n"
	require.NoError(t, mgr.store.WriteFile(cli.DiscardNoticePath(mgr.configPath, "bob"), []byte(later), 0o600))
	at(noticeStays / 2)
	requireOneBanner(t, bob, overriddenNoticeText, second, overriddenStandingText)

	at(noticeStays/2 + time.Second)
	requireOneBanner(t, bob, overriddenNoticeText, second, overriddenStandingText)

	at(noticeStays + time.Second)
	banner := requireOneBanner(t, bob, second, overriddenStandingText)
	assert.NotContains(t, banner, overriddenNoticeText)
}
