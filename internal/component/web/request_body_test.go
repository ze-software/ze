// Related: request_body.go -- the limit these tests reach over a real connection

package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sendSlowly sends the headers of a POST and the first octet of its body, then
// the rest after pause, and answers the status line, or the error.
func sendSlowly(t *testing.T, url string, pause time.Duration) (string, error) {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := fmt.Fprint(conn, "POST / HTTP/1.1\r\nHost: ze\r\nContent-Length: 2\r\n\r\na"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(pause) // sleep(load-model): the client that the server must cut off is slow for this long
	_, _ = conn.Write([]byte("b"))
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	return bufio.NewReader(conn).ReadString('\n')
}

// readBody serves a request by reading its body, and answers 400 when it cannot.
func readBody(w http.ResponseWriter, r *http.Request) {
	if _, err := io.ReadAll(r.Body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}

// VALIDATES: a request with no login whose body does not arrive ends at the limit.
// PREVENTS: a login form that never ends holding a connection for ever.
func TestAStrangersSlowBodyEnds(t *testing.T) {
	ended := make(chan struct{})
	server := httptest.NewServer(limitStrangerBody(50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readBody(w, r)
		close(ended)
	})))
	defer server.Close()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := fmt.Fprint(conn, "POST /login HTTP/1.1\r\nHost: ze\r\nContent-Length: 1000\r\n\r\na"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the request still waits for its body")
	}
}

// VALIDATES: a request with a login can take longer than the limit.
// PREVENTS: the limit ending a person's slow upload.
func TestALoginEndsTheBodyLimit(t *testing.T) {
	server := httptest.NewServer(limitStrangerBody(50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		admitSlowBody(w)
		readBody(w, r)
	})))
	defer server.Close()
	status, err := sendSlowly(t, server.URL, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "200") {
		t.Fatalf("the slow upload answered %q", status)
	}
}
