// Design: docs/architecture/resolve.md -- Resolution component container
//
// Package resolve provides the Resolvers container that holds DNS, Cymru,
// PeeringDB, and IRR resolver instances. Created once at hub startup and
// passed to consumers.
//
// Each resolver keeps its own typed API. Consumers call methods directly
// on the specific resolver they need (e.g., resolvers.Cymru.LookupASNName).
package resolve

import (
	"sync"

	"github.com/ze-software/ze/internal/component/resolve/cymru"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
)

// Resolvers holds all resolution service instances. Created once at hub startup
// with explicit configuration; IRR, PeeringDB, and Cymru clients follow
// configuration commits through SetIRR, SetPeeringDB, and SetCymru without
// restarting the daemon.
//
// Zero-value fields mean the resolver is not available (consumer should handle nil).
// Safe for concurrent use via the accessors.
type Resolvers struct {
	mu              sync.RWMutex
	DNS             *dns.Resolver
	Cymru           *cymru.CymruResolver
	PeeringDB       *peeringdb.PeeringDB
	IRR             *irr.IRR
	cymruZone       string
	irrServer       string
	irrSource       string
	peeringDBURL    string
	peeringDBSource string
}

// SetCymru updates the active Cymru client and the configured AS-lookup zone
// it reflects. Safe for concurrent use.
func (r *Resolvers) SetCymru(client *cymru.CymruResolver, zone string) {
	r.mu.Lock()
	r.Cymru = client
	r.cymruZone = zone
	r.mu.Unlock()
}

// CymruClient returns the active Cymru client together with the configured
// AS-lookup zone. Safe for concurrent use.
func (r *Resolvers) CymruClient() (client *cymru.CymruResolver, zone string) {
	r.mu.RLock()
	client, zone = r.Cymru, r.cymruZone
	r.mu.RUnlock()
	return client, zone
}

// SetIRR updates the active IRR client and the configured server/source it
// reflects. Safe for concurrent use.
func (r *Resolvers) SetIRR(client *irr.IRR, server, source string) {
	r.mu.Lock()
	r.IRR = client
	r.irrServer = server
	r.irrSource = source
	r.mu.Unlock()
}

// IRRClient returns the active IRR client together with the configured server
// and source-address values. Safe for concurrent use.
func (r *Resolvers) IRRClient() (client *irr.IRR, server, source string) {
	r.mu.RLock()
	client, server, source = r.IRR, r.irrServer, r.irrSource
	r.mu.RUnlock()
	return client, server, source
}

// SetPeeringDB updates the active PeeringDB client and the configured
// url/source it reflects. Safe for concurrent use.
func (r *Resolvers) SetPeeringDB(client *peeringdb.PeeringDB, baseURL, source string) {
	r.mu.Lock()
	r.PeeringDB = client
	r.peeringDBURL = baseURL
	r.peeringDBSource = source
	r.mu.Unlock()
}

// PeeringDBClient returns the active PeeringDB client together with the
// configured url and source-address values. Safe for concurrent use.
func (r *Resolvers) PeeringDBClient() (client *peeringdb.PeeringDB, baseURL, source string) {
	r.mu.RLock()
	client, baseURL, source = r.PeeringDB, r.peeringDBURL, r.peeringDBSource
	r.mu.RUnlock()
	return client, baseURL, source
}

// Close releases resources held by all resolvers. Caller MUST call Close
// when the Resolvers struct is no longer needed.
func (r *Resolvers) Close() {
	if r.DNS != nil {
		r.DNS.Close()
	}
}
