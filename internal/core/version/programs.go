// Design: docs/architecture/module-tiers.md -- a core-leaf registry the owning component fills from init().
// Related: version.go -- BuildIdentity reads the answers and DrawExtended draws them.
package version

import "sync"

// programLabelWidth aligns a program's line with the other build details.
const programLabelWidth = 9

var (
	programsMu sync.RWMutex
	programs   = map[string]func() string{}
)

// RegisterProgram records how the build details describe the separate program
// name, such as VPP: which version ze carries, or that it carries none. The
// component that runs the program calls it from init(), so this package names
// no program and a build without the component says nothing about it.
//
// describe runs for every report of the build details, so it MUST be cheap,
// safe for concurrent use, and answer one line. An empty name, a nil describe
// and a second registration of one name are defects in Ze and panic.
func RegisterProgram(name string, describe func() string) {
	if name == "" {
		panic("BUG: version: a program was registered with no name")
	}
	if describe == nil {
		panic("BUG: version: program " + name + " was registered with no description")
	}
	programsMu.Lock()
	defer programsMu.Unlock()
	if _, taken := programs[name]; taken {
		panic("BUG: version: program " + name + " is registered twice")
	}
	programs[name] = describe
}

// describePrograms answers each registered program's line, or nil when no
// program is registered.
func describePrograms() map[string]string {
	programsMu.RLock()
	defer programsMu.RUnlock()
	if len(programs) == 0 {
		return nil
	}
	lines := make(map[string]string, len(programs))
	for name, describe := range programs {
		lines[name] = describe()
	}
	return lines
}
