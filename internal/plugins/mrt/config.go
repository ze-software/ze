// Design: docs/architecture/mrt.md — daemon component configuration

package mrt

import (
	"net/netip"
	"time"

	mrtfmt "github.com/ze-software/ze/internal/mrt"
)

// GeoConfig holds RFC 6397 GEO_PEER_TABLE configuration for TABLE_DUMP_V2 dumps.
type GeoConfig struct {
	Enabled   bool
	Collector mrtfmt.GeoLocation
	Peers     map[string]mrtfmt.GeoLocation // keyed by canonical IP string
}

// Config holds MRT dump configuration for the daemon component.
type Config struct {
	UpdatesPath     string        // strftime pattern for UPDATE-only stream
	UpdatesInterval time.Duration // file rotation interval for updates

	AllPath     string        // strftime pattern for all-messages stream
	AllInterval time.Duration // file rotation interval for all messages

	RoutesPath     string        // strftime pattern for periodic RIB snapshots
	RoutesInterval time.Duration // dump interval for TABLE_DUMP_V2
	Geo            GeoConfig     // optional RFC 6397 GEO_PEER_TABLE companion record

	ExtendedTimestamp bool // use BGP4MP_ET (type 17) instead of BGP4MP (type 16)

	PeerFilter         []string       // raw peer-filter members as configured
	PeerFilterSet      bool           // true when peer-filter is configured, independent of prefix count
	PeerFilterPrefixes []netip.Prefix // resolved canonical prefixes for peer containment
	Direction          string         // "received", "sent", or "" for both
}

// hasUpdates reports whether the update stream is configured.
func (c *Config) hasUpdates() bool { return c.UpdatesPath != "" }

// hasAll reports whether the all-messages stream is configured.
func (c *Config) hasAll() bool { return c.AllPath != "" }

// hasRoutes reports whether periodic RIB dumps are configured.
func (c *Config) hasRoutes() bool { return c.RoutesPath != "" && c.RoutesInterval > 0 }

// IsEmpty reports whether no dump streams are configured.
func (c *Config) IsEmpty() bool { return !c.hasUpdates() && !c.hasAll() && !c.hasRoutes() }
