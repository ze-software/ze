// Design: docs/contributing/running-commands.md -- "When another session cleans the cache under you", the age floor
// Overview: cachetrim.go -- the removal that reads the floor
// Related: cacheuse.go -- which processes may be using the caches
//
// This file answers how old a cache entry must be before the store trim and
// scratch clean may remove it. The entries a cleaner must keep are the ones a
// running go command looked up and may still open. That command looked them up
// after it started, and Go refreshes an entry's mtime when it uses one unless
// the mtime is under an hour old. So an entry whose mtime is more than an hour
// before the oldest running build started belongs to no running build.
package scratch

import (
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/job"
	"github.com/ze-software/ze/internal/le/procscan"
)

// cacheEntryUnseen is how long before a build's start an entry it uses can
// have its mtime: the hour Go leaves an mtime alone (mtimeInterval, in Go's
// cmd/go/internal/cache), and five minutes for a start time measured to the
// second and for a clock step.
const cacheEntryUnseen = time.Hour + 5*time.Minute

// workDirSpare is how long before the start of the oldest build a work directory
// must have last changed. A build needs none of it, because its directory is
// never older than itself: it is the time left to look at one kept with `-work`.
const workDirSpare = 30 * time.Minute

// cacheFloor is the age floor of one run, and why it is that long.
//
// workDir is the floor of a go command's work directory, which only the command
// that made it uses. That command started before the directory last changed, so
// one that last changed before the oldest running build started has no owner.
// It never exceeds goBuildIdleAge.
type cacheFloor struct {
	age     time.Duration
	workDir time.Duration
	why     string
}

// floorReader is what cacheFloorNow reads. A test replaces each one.
type floorReader struct {
	scope     func(root string) procscan.ScopeAnswer
	scan      func() ([]procscan.Process, error)
	holders   func(root string) ([]job.Holder, error)
	startedAt func(pid int) time.Time
	lookup    func(pid int) (procscan.Process, bool, error)
	self      []int
}

// cacheFloorNow answers the floor for a run that starts at now: the age of the
// oldest process that may be using the caches plus cacheEntryUnseen, and never
// more than cacheEntryAgeFloor, which bounds what a long build may keep. When
// it cannot tell which builds run, or when one of them started, the floor is
// cacheEntryAgeFloor, and why says so.
//
// A build that starts after the scan refreshes every entry it uses that is
// over an hour old, and removeOldest reads each mtime again before it removes.
func cacheFloorNow(root string, now time.Time, read floorReader) cacheFloor {
	most := func(why string) cacheFloor {
		return cacheFloor{age: cacheEntryAgeFloor, workDir: goBuildIdleAge, why: why}
	}
	if answer := read.scope(root); answer.Scope != procscan.ProcessScopeHost {
		return most("the builds of the host are not visible from here")
	}
	processes, err := read.scan()
	if err != nil {
		return most("the process table could not be read: " + err.Error())
	}
	holders, err := read.holders(root)
	if err != nil {
		return most("the job registry could not be read: " + err.Error())
	}

	users := cacheUsers(processes, holders, read.self)
	started := make(map[int]time.Time, len(processes))
	for _, process := range processes {
		started[process.PID] = process.StartedAt
		if startsHiddenBuilds(process.Argv) {
			users = append(users, CacheUser{PID: process.PID, Command: shownCommand(process.Argv)})
		}
	}

	floor := cacheFloor{age: cacheEntryUnseen, workDir: workDirSpare, why: "no build is running"}
	for _, user := range users {
		start := started[user.PID]
		if start.IsZero() {
			start = read.startedAt(user.PID)
		}
		if start.IsZero() {
			// A compile can exit between the scan and the measurement. The go
			// command that ran it is older, and is in the same scan.
			if _, running, err := read.lookup(user.PID); err == nil && !running {
				continue
			}
			return most("the start of " + user.line() + " could not be measured")
		}
		running := now.Sub(start).Truncate(time.Second)
		if running+cacheEntryUnseen <= floor.age {
			continue
		}
		var why textbuf.Buffer
		floor = cacheFloor{
			age: running + cacheEntryUnseen, workDir: running + workDirSpare,
			why: why.Str("set by ").Str(user.line()).String(),
		}
	}
	floor.age = min(floor.age, cacheEntryAgeFloor)
	floor.workDir = min(floor.workDir, goBuildIdleAge)
	return floor
}

// startsHiddenBuilds answers whether a command line runs a guest or a
// container, whose builds read the caches through a mount and are in no
// process table here. Its own start is before theirs.
func startsHiddenBuilds(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	program := argv[0][strings.LastIndexByte(argv[0], '/')+1:]
	return program == "docker" || strings.HasPrefix(program, "qemu-system-")
}
