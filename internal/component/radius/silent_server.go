// Design: docs/architecture/aaa-tacacs.md -- RADIUS server order while a server does not answer
// Related: client.go -- sendToServers, which walks this order

package radius

import (
	"errors"
	"slices"
	"time"
)

// serverSilentFor is how long a server that gave no usable answer to an
// Access-Request is tried after the others.
const serverSilentFor = time.Minute

// errServerSilent reports that a server answered none of the transmissions of a
// request.
var errServerSilent = errors.New("the server did not answer")

// serverOrder answers the servers in the order pkt tries them. An Access-Request
// tries the servers that lately gave no usable answer last, because each one
// costs a login its whole retransmission schedule (21 seconds by default). No
// server is left out: when every server is silent the configured order stands.
// Safe for concurrent use.
func (c *Client) serverOrder(pkt *Packet) []Server {
	if pkt.Code != CodeAccessRequest {
		return c.config.Servers
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.silentUntil) == 0 {
		return c.config.Servers
	}
	order := make([]Server, 0, len(c.config.Servers))
	var silent []Server
	for _, srv := range c.config.Servers {
		until, marked := c.silentUntil[srv.Address]
		if !marked {
			order = append(order, srv)
			continue
		}
		if now.Before(until) {
			silent = append(silent, srv)
			continue
		}
		// A State attribute belongs to the server that sent it, so a request
		// that carries one goes on with a conversation another server started.
		if carriesState(pkt) {
			silent = append(silent, srv)
			continue
		}
		// This request asks the server again. The new mark keeps the others
		// from waiting for it at the same time.
		c.silentUntil[srv.Address] = now.Add(serverSilentFor)
		order = append(order, srv)
	}
	return append(order, silent...)
}

// noteAnswer records whether server gave a usable answer to an Access-Request.
// err is what exchange answered. An error that cost no wait changes nothing.
// silentUntil is bounded by the configured servers. Safe for concurrent use.
func (c *Client) noteAnswer(server string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		delete(c.silentUntil, server)
		return
	}
	if errors.Is(err, errServerSilent) {
		c.silentUntil[server] = time.Now().Add(serverSilentFor)
		return
	}
	// Unsigned answers are discarded, so they cost the whole schedule too.
	if errors.Is(err, ErrUnsignedResponse) {
		c.silentUntil[server] = time.Now().Add(serverSilentFor)
	}
}

func carriesState(pkt *Packet) bool {
	return slices.ContainsFunc(pkt.Attrs, func(attr Attr) bool { return attr.Type == AttrState })
}
