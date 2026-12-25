// Design: docs/architecture/resolve.md -- single declaration of known PeeringDB API URL
// Related: internal/component/config/system/register_known_servers.go -- registers this URL for completion

package peeringdb

// KnownURL is the single declaration of the public PeeringDB API base URL
// offered by completion and cited in refusal fix lines. No client uses it as
// a default.
const KnownURL = "https://www.peeringdb.com"
