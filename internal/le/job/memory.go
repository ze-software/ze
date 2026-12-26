// Design: docs/architecture/le-tooling.md -- memory limits for admitted commands

package job

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/hostload"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// MemoryPoll bounds the interval between scheduled samples of a running job.
	MemoryPoll = 250 * time.Millisecond
	// MutationBytes covers all the workers and the build that starts them.
	MutationBytes = 8 * bytesPerGiB
	// MutationTestBytes limits a single test running deliberately broken code.
	MutationTestBytes = 2 * bytesPerGiB

	jobBytes     = 16 * bytesPerGiB
	reserveBytes = 8 * bytesPerGiB
	memoryReport = "./le job report"
)

// The zero value protects an ordinary job. Tests can lower the group budget
// in bytes to exercise the real stop path without filling the host's memory.
type memoryWatch struct {
	limit uint64
}

// check(0) tests both readers before launch. Only the running job's group
// counts against its budget. In particular the parent shell never counts.
func (w memoryWatch) check(pgid int) error {
	if err := checkHostReserve(); err != nil {
		return err
	}
	group, err := sampleMemory(pgid)
	if err != nil {
		return unreadMemory(err)
	}
	if pgid == 0 {
		if group == 0 {
			return opererr.New("the memory reader could not see this process",
				"the job needs a working process table to protect other applications", memoryReport)
		}
		return nil
	}
	return w.checkGroup(group)
}

func checkHostReserve() error {
	total, err := hostload.MemoryTotal()
	if err != nil {
		return unreadMemory(err)
	}
	available, err := hostload.MemoryAvailable()
	if err != nil {
		return unreadMemory(err)
	}
	return checkReserve(total, available)
}

func unreadMemory(err error) error {
	return opererr.Wrap(err, "cannot measure memory for this job",
		"running without memory limits could exhaust the host", memoryReport)
}

func checkReserve(total, available uint64) error {
	if total == 0 {
		return unreadMemory(errors.New("the host reported zero bytes of physical memory"))
	}
	reserve := min(total/8, reserveBytes)
	if available >= reserve {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("the host has ").Uint(available).Str(" bytes available, below its reserve of ").
		Uint(reserve).Str(" bytes")
	return opererr.New(tb.String(), "wait for other jobs to finish and check available memory", memoryReport)
}

func (w memoryWatch) checkGroup(group uint64) error {
	limit := uint64(jobBytes)
	if w.limit != 0 {
		limit = min(limit, w.limit)
	}
	if group <= limit {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("the process group used ").Uint(group).Str(" bytes, above its limit of ").
		Uint(limit).Str(" bytes")
	return opererr.New(tb.String(), "reduce parallelism or split the workload before retrying", memoryReport)
}
