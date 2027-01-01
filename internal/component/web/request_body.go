// Design: docs/architecture/web-interface.md -- how long a request with no login may take to arrive
// Related: auth.go -- AuthMiddlewareWithAudit, which ends the limit for a request with a login
// Related: server.go -- NewWebServer, which puts the limit on every request

package web

import (
	"net/http"
	"time"
)

// strangerBodyMax is how long the body of a request with no login may take to
// arrive. The server has no read timeout, because a person can upload a backup
// over a slow line. Without this limit anybody could hold a connection, and one
// of the webRequestsMax requests, with a login form that never ends.
const strangerBodyMax = 10 * time.Second

// limitStrangerBody gives the body of each request limit to arrive. A login
// check that accepts the request calls admitSlowBody, which ends the limit.
func limitStrangerBody(limit time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			// Only a response writer that is no connection refuses the deadline, and
			// it has no sender that can be slow.
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(limit)) //nolint:errcheck // see above
		}
		next.ServeHTTP(w, r)
	})
}

// admitSlowBody ends the limit of limitStrangerBody for a request with a login.
func admitSlowBody(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{}) //nolint:errcheck // as in limitStrangerBody
}
