// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Overview: editor_commit_window.go -- the web commit through the daemon window
// Related: sse.go -- EventBroker, the /events stream the notices travel on
// Related: ../cli/model_commit_window.go -- WindowWatch, the poll the SSH editor shares

package web

import (
	"bytes"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// windowNoticeInterval is how often WindowNotices looks: the countdown a web
// user reads is at most this stale.
const windowNoticeInterval = time.Second

// noticeStays is how long a notice that is told once stays in the banner beside
// a text that is sent again at every tick, so that there is time to read it.
const noticeStays = time.Minute

// WindowNotices pushes to each web user, over the /events stream, what the
// SSH draft poll shows that user on its status line: the daemon window's
// countdown or owner, how a window the user saw ended, what another user's
// forced commit discarded from the user's changes, what a resume replaced, that
// the saved draft cannot be read, and that a commit did not finish. The words
// are the SSH editor's: WindowWatch.Poll, Editor.PendingDiscardNotice,
// cli.UnreadDraftNotice and Editor.UnfinishedCommitNotice. What is due at one
// tick goes in one banner.
//
// Lifecycle: NewWindowNotices, then `go Run()`; Run returns when the broker
// closes. Safe for concurrent use with the manager it reads.
type WindowNotices struct {
	mgr    *EditorManager
	broker *EventBroker
	now    func() time.Time
	// told holds the notices each user was told, each for noticeStays, oldest
	// first. Only push uses it.
	told map[string][]toldNotice
}

type toldNotice struct {
	text  string
	until time.Time
}

// NewWindowNotices builds the notices for mgr's users, sent through broker.
// The caller MUST start Run and MUST close the broker to stop it.
func NewWindowNotices(mgr *EditorManager, broker *EventBroker) *WindowNotices {
	return &WindowNotices{mgr: mgr, broker: broker, now: time.Now, told: map[string][]toldNotice{}}
}

// Run pushes the notices every windowNoticeInterval until the broker closes.
// It MUST be started once, by the owner of the broker.
func (n *WindowNotices) Run() {
	ticker := time.NewTicker(windowNoticeInterval)
	defer ticker.Stop()
	// Bounded by the broker's life: Close ends it.
	for {
		select {
		case <-n.broker.Done():
			return
		case <-ticker.C:
			n.push()
		}
	}
}

// push sends each user with a connected stream what there is to say now, in one
// banner: the page shows only the last banner it got.
func (n *WindowNotices) push() {
	window := n.mgr.daemonWindow()
	for _, user := range n.broker.Users() {
		// Both run before the discard notice is read: each can clean up the
		// user's change file, and that can write a notice.
		draft := n.mgr.draftNotice(user)
		status := n.windowStatus(window, user)
		notice, through := n.mgr.pendingDiscardNotice(user)
		standing := joinTexts(status, draft)
		// No stamp: there is no notice, or the log could not be read, which is
		// said at every tick.
		if through == 0 {
			if again := joinTexts(notice, standing); again != "" {
				n.send(user, joinTexts(n.recentNotice(user), again))
			}
			continue
		}
		n.pushDiscardNotice(user, notice, joinTexts(n.recentNotice(user), standing), through)
	}
}

// recentNotice answers the notices that user was told within noticeStays, empty
// when there is none. With nothing else to say they are on the page already.
func (n *WindowNotices) recentNotice(user string) string {
	now := n.now()
	recent := slices.DeleteFunc(n.told[user], func(told toldNotice) bool { return !now.Before(told.until) })
	if len(recent) == 0 {
		delete(n.told, user)
		return ""
	}
	n.told[user] = recent
	texts := make([]string, 0, len(recent))
	for _, told := range recent {
		texts = append(texts, told.text)
	}
	return joinTexts(texts...)
}

// windowStatus answers the window's news for user, empty when there is none. A
// window that ended also rebuilds the user's view over the configuration it
// left, as the SSH editor does.
func (n *WindowNotices) windowStatus(window *confirm.Window, user string) string {
	// refuse-by-default: guards WindowNotices.push -- a server with no daemon window has no countdown to show
	if window == nil {
		return ""
	}
	news, ok := n.mgr.pollWindow(window, user)
	// refuse-by-default: guards WindowNotices.push -- a window with no news adds nothing to the banner
	if !ok {
		return ""
	}
	if news.Ended {
		if err := n.mgr.refreshCommittedView(user); err != nil {
			var tb textbuf.Buffer
			return tb.Str(news.Line).Str(" (view not refreshed: ").Err(err).Byte(')').String()
		}
	}
	return news.Line
}

// pushDiscardNotice sends user, in one banner, notice, which says what forced
// commits discarded from the user's changes and what a resume replaced, and
// standing, what else there is to say now. It marks the notice shown only once
// every stream of user took it: a notice a full client buffer refused is
// offered again at the next tick. The streams that took it get it again only
// with standing, which changes (EventBroker.SendNotice).
func (n *WindowNotices) pushDiscardNotice(user, notice, standing string, through int64) {
	banner, ok := renderNotice(user, joinTexts(notice, standing))
	if !ok {
		return
	}
	if !n.broker.SendNotice(user, "config-change", banner, standing != "", through) {
		return
	}
	if err := n.mgr.ackDiscardNotice(user, through); err != nil {
		// This banner takes the place of the one just sent, so it holds the
		// notice and standing too.
		var tb textbuf.Buffer
		failure := tb.Str("your editor could not reload, so it may still show the discarded value: ").Err(err).String()
		n.send(user, joinTexts(notice, failure, standing))
		return
	}
	n.told[user] = append(n.told[user], toldNotice{text: notice, until: n.now().Add(noticeStays)})
}

// send renders line in the config-change banner, which the page's SSE client
// already swaps into the notification bar, and sends it to user alone. An empty
// line sends nothing. No caller acts on a stream that did not take it, so the
// broker's answer is not returned.
func (n *WindowNotices) send(user, line string) {
	if line == "" {
		return
	}
	banner, ok := renderNotice(user, line)
	if !ok {
		return
	}
	n.broker.SendTo(user, "config-change", banner)
}

// joinTexts puts texts on the one line of the banner, in their order. An empty
// text is left out.
func joinTexts(texts ...string) string {
	var tb textbuf.Buffer
	separator := ""
	for _, text := range texts {
		if text == "" {
			continue
		}
		tb.Str(separator).Str(cli.StatusLine(text))
		separator = "; "
	}
	return tb.String()
}

// renderNotice renders line, from joinTexts, in the config-change banner; a
// failed render is logged and answers false.
func renderNotice(user, line string) (string, bool) {
	var buf bytes.Buffer
	data := notificationBannerData{Reason: line, RefreshURL: showPathPrefix}
	if err := notificationBanner(data).Render(hubBannerContext(), &buf); err != nil {
		serverLogger.Warn("window notice render failed", "user", user, "error", err)
		return "", false
	}
	return buf.String(), true
}

// pollWindow is user's WindowWatch.Poll: the web keeps one watch per user,
// because the web user has no session of its own to keep it in. It says
// nothing while a commit of user's is in flight (beginWindowCommit).
func (m *EditorManager) pollWindow(window *confirm.Window, user string) (cli.WindowNews, bool) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	// The guard: user's own commit is closing or opening the window, and its
	// answer updates the watch. Reading the window now would report the
	// user's own accept or abort as another session's (the SSH editor skips
	// the same poll while dispatchQueue.busy).
	if m.commitsInFlight[user] > 0 {
		return cli.WindowNews{}, false
	}
	watch := m.windowWatches[user]
	if watch == nil {
		watch = &cli.WindowWatch{}
		m.windowWatches[user] = watch
	}
	return watch.Poll(window, user)
}

// beginWindowCommit marks a window commit of user in flight, from before it
// reaches the window until its answer has updated user's watch. The caller
// MUST call endWindowCommit after.
func (m *EditorManager) beginWindowCommit(user string) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.commitsInFlight[user]++
}

// endWindowCommit ends what beginWindowCommit began. It MUST be called once
// for each beginWindowCommit.
func (m *EditorManager) endWindowCommit(user string) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.commitsInFlight[user]--
	if m.commitsInFlight[user] <= 0 {
		delete(m.commitsInFlight, user)
	}
}

// setWindowWatch records what user's own commit did to the window, so the
// notices never tell user that "another session" closed a window user
// closed. A nil watch forgets the window.
func (m *EditorManager) setWindowWatch(user string, watch *cli.WindowWatch) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	if watch == nil {
		delete(m.windowWatches, user)
		return
	}
	m.windowWatches[user] = watch
}

// draftNotice takes in the saved draft, once it changed and can be read, for a
// user whose editor opened without it (resumeAgain). It answers what to say
// while nobody can read it, and otherwise what to say of a commit of the user
// that did not finish.
func (m *EditorManager) draftNotice(user string) string {
	m.mu.RLock()
	us, ok := m.sessions[user]
	m.mu.RUnlock()
	// refuse-by-default: guards WindowNotices.push -- a user with no editor has none that opened without the draft
	if !ok {
		return ""
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	if notice := m.resumeAgain(us); notice != "" {
		return notice
	}
	return us.editor.UnfinishedCommitNotice()
}

// pendingDiscardNotice is user's discard notice not yet shown, from the
// user's editor; a user with no editor has no changes a forced commit could
// discard.
func (m *EditorManager) pendingDiscardNotice(user string) (string, int64) {
	m.mu.RLock()
	us, ok := m.sessions[user]
	m.mu.RUnlock()
	if !ok {
		return "", 0
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	return us.editor.PendingDiscardNotice()
}

// ackDiscardNotice marks user's notice shown through the stamp
// pendingDiscardNotice returned, and rebuilds the user's view.
func (m *EditorManager) ackDiscardNotice(user string, through int64) error {
	m.mu.RLock()
	us, ok := m.sessions[user]
	m.mu.RUnlock()
	// refuse-by-default: guards WindowNotices.pushDiscardNotice -- a user with no editor has no view to rebuild, and the notice stays for the next one
	if !ok {
		return nil
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	return us.editor.AckDiscardNotice(through)
}
