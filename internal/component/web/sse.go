// Design: docs/architecture/web-interface.md -- Server-Sent Events for live updates
// Related: handler_config_commit.go -- Commit handler triggers SSE broadcast
// Related: render.go -- Template rendering

package web

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var errInvalidSseEventTypeContainsNewline = errors.New("invalid SSE event type: contains newline")

// sseEvent is a server-sent event with a named event type and data payload.
type sseEvent struct {
	eventType string // SSE event field (e.g., "config-change")
	data      string // SSE data field (pre-rendered HTML fragment)
}

// sseClient represents a connected SSE client with a buffered event channel.
type sseClient struct {
	ch   chan sseEvent
	done chan struct{}
	user string // the authenticated user, "" when the stream has none
	// noticeThrough is the stamp of the last discard notice this stream took
	// (SendNotice), so a notice resent for a slower stream is not sent to this
	// one again. Guarded by the broker's mu.
	noticeThrough int64
}

// EventBroker manages SSE client connections for the web interface and
// broadcasts events to all connected clients. It is safe for concurrent use.
//
// Caller MUST call Close when the broker is no longer needed to release
// all connected clients.
type EventBroker struct {
	mu         sync.Mutex
	clients    map[*sseClient]struct{}
	closed     bool
	stopped    chan struct{} // closed by Close; Done answers it
	maxClients int
}

// NewEventBroker creates a broker that limits the number of concurrent SSE
// clients. A maxClients value of 0 or negative defaults to 100.
func NewEventBroker(maxClients int) *EventBroker {
	if maxClients <= 0 {
		maxClients = 100
	}

	return &EventBroker{
		clients:    make(map[*sseClient]struct{}),
		stopped:    make(chan struct{}),
		maxClients: maxClients,
	}
}

// Subscribe registers a new client for user and returns it. The client's
// channel has a buffer of 16 events. Returns nil if the broker is closed or
// the maximum number of clients has been reached.
func (b *EventBroker) Subscribe(user string) *sseClient {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed || len(b.clients) >= b.maxClients {
		return nil
	}

	c := &sseClient{
		ch:   make(chan sseEvent, 16),
		done: make(chan struct{}),
		user: user,
	}
	b.clients[c] = struct{}{}

	return c
}

// Unsubscribe removes a client from the broker and closes its done channel.
// If Close() already removed this client, this is a no-op.
func (b *EventBroker) Unsubscribe(c *sseClient) {
	b.mu.Lock()
	_, exists := b.clients[c]
	delete(b.clients, c)
	b.mu.Unlock()

	if exists {
		close(c.done)
	}
}

// broadcastEvent sends an event to a single client. A client whose buffer is
// full loses the event (dropped by design: SSE clients that fall behind lose
// events rather than blocking the broker), and no caller acts on the drop.
func broadcastEvent(c *sseClient, ev sseEvent) bool {
	select {
	case c.ch <- ev:
		return true
	default: // Non-blocking send: drop event for slow client (by design).
		return false
	}
}

// Broadcast sends an event to all connected clients. Non-blocking: if a
// client's buffer is full, the event is dropped for that client.
func (b *EventBroker) Broadcast(eventType, data string) {
	ev := sseEvent{eventType: eventType, data: data}

	b.mu.Lock()
	defer b.mu.Unlock()

	for c := range b.clients {
		broadcastEvent(c, ev)
	}
}

// SendNotice sends data, which holds a discard notice running through stamp, to
// every client of user that has not taken that notice yet, and records each
// client that takes it. It answers whether every client of user, at least one,
// now holds the notice, so a caller sends again until it does. A client that took
// the notice before gets data only with refresh, which says that data holds more
// than the notice. The answer does not depend on whether it took that.
func (b *EventBroker) SendNotice(user, eventType, data string, refresh bool, through int64) bool {
	ev := sseEvent{eventType: eventType, data: data}

	b.mu.Lock()
	defer b.mu.Unlock()

	held, clients := 0, 0
	for c := range b.clients {
		if c.user != user {
			continue
		}
		clients++
		if c.noticeThrough >= through {
			held++
			if refresh {
				broadcastEvent(c, ev)
			}
			continue
		}
		if broadcastEvent(c, ev) {
			c.noticeThrough = through
			held++
		}
	}
	return clients > 0 && held == clients
}

// SendTo sends an event to every client of user, as Broadcast does: a client
// whose buffer is full loses it. It answers whether every client of user, at
// least one, took the event, so a caller that must not lose it sends again.
func (b *EventBroker) SendTo(user, eventType, data string) bool {
	ev := sseEvent{eventType: eventType, data: data}

	b.mu.Lock()
	defer b.mu.Unlock()

	delivered, clients := 0, 0
	for c := range b.clients {
		if c.user != user {
			continue
		}
		clients++
		if broadcastEvent(c, ev) {
			delivered++
		}
	}
	return clients > 0 && delivered == clients
}

// Users returns each user that has a connected client, once.
func (b *EventBroker) Users() []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	var users []string
	for c := range b.clients {
		if c.user != "" && !slices.Contains(users, c.user) {
			users = append(users, c.user)
		}
	}
	return users
}

// Done is closed when Close runs, so a worker feeding the broker stops.
func (b *EventBroker) Done() <-chan struct{} {
	return b.stopped
}

// ClientCount returns the number of connected clients.
func (b *EventBroker) ClientCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.clients)
}

// Close marks the broker as closed and drains all clients.
func (b *EventBroker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.closed {
		close(b.stopped)
	}
	b.closed = true

	for c := range b.clients {
		close(c.done)
		delete(b.clients, c)
	}
}

// ServeHTTP handles SSE client connections. It sets the appropriate headers,
// registers the client, and streams events until the client disconnects
// or the broker is closed. A heartbeat comment is sent every 30 seconds
// to detect dead connections and prevent client accumulation.
func (b *EventBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	client := b.Subscribe(GetUsernameFromRequest(r))
	if client == nil {
		http.Error(w, "too many SSE clients", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	defer b.Unsubscribe(client)

	ctx := r.Context()
	heartbeat := time.NewTicker(30 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-client.done:
			return
		case ev := <-client.ch:
			if writeSSEEvent(w, ev) != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			// SSE comment keeps the connection alive and detects dead clients.
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// writeSSEEvent writes a single SSE event to the writer in the standard
// SSE wire format: "event: <type>\ndata: <line1>\ndata: <line2>\n\n".
func writeSSEEvent(w http.ResponseWriter, ev sseEvent) error {
	var err error

	if ev.eventType != "" {
		if strings.ContainsAny(ev.eventType, "\n\r") {
			return errInvalidSseEventTypeContainsNewline
		}
		_, err = fmt.Fprintf(w, "event: %s\n", ev.eventType) //nolint:errcheck // output
	}

	if err == nil {
		// SSE requires each line of multi-line data to be
		// prefixed with "data: ". Newlines in HTML fragments
		// would otherwise terminate the data field prematurely.
		for line := range strings.SplitSeq(ev.data, "\n") {
			if err != nil {
				break
			}

			_, err = fmt.Fprintf(w, "data: %s\n", line) //nolint:errcheck // output
		}

		if err == nil {
			_, err = fmt.Fprintf(w, "\n") // Blank line terminates the event. //nolint:errcheck // output
		}
	}

	return err
}

// notificationBannerData holds the data for rendering the notification banner.
type notificationBannerData struct {
	Reason     string
	RefreshURL string
}

// BroadcastConfigChange renders the notification banner with the given
// username and reason, then broadcasts it as a "config-change" SSE event to
// all connected clients. The reason text is escaped by the component.
func BroadcastConfigChange(broker *EventBroker, username, reason string) {
	if broker == nil {
		return
	}

	var tb textbuf.Buffer
	data := notificationBannerData{
		Reason:     tb.Str("Config changed by ").Str(username).Str(": ").Str(reason).String(),
		RefreshURL: showPathPrefix,
	}

	var buf bytes.Buffer
	if err := notificationBanner(data).Render(hubBannerContext(), &buf); err != nil {
		serverLogger.Warn("notification banner render failed", "error", err)
		return
	}

	broker.Broadcast("config-change", buf.String())
}
