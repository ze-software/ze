// Design: docs/architecture/resolve.md -- DNS resolver logging subsystem registration
// Related: resolver.go -- DNS stub resolver using the "dns" subsystem logger

package dns

import "github.com/ze-software/ze/internal/core/slogutil"

func init() {
	slogutil.RegisterSubsystem("dns", "Built-in DNS stub resolver and TTL cache")
}
