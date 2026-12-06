// Design: docs/architecture/config/syntax.md -- loaded conntrack module inspection (non-Linux stub)

//go:build !linux

package system

// LoadedConntrackModules returns nil on non-Linux platforms.
func LoadedConntrackModules() []string {
	return nil
}
