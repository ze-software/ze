// Design: docs/architecture/appliance/kernel-profiles.md -- PPPIOCRELEASEUNITS

package kernel

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"
)

// recordedReleases is a kernel request that waits until the test lets it end.
type recordedReleases struct {
	mu       sync.Mutex
	requests [][]int
	known    bool
	end      chan struct{}
}

func (r *recordedReleases) send(fds []int) bool {
	r.mu.Lock()
	r.requests = append(r.requests, slices.Clone(fds))
	r.mu.Unlock()
	<-r.end
	return r.known
}

// TestUnitReleaserServesOneUnitAtOnce proves that a line that ends alone does
// not wait for a group.
func TestUnitReleaserServesOneUnitAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kernel := &recordedReleases{known: true, end: make(chan struct{})}
		close(kernel.end)
		newUnitReleaser(kernel.send).release(7)
		require.Equal(t, [][]int{{7}}, kernel.requests)
	})
}

// TestUnitReleaserGathersUnitsThatEndTogether proves that the units that arrive
// during a request share the next ones, that no request exceeds its limit, and
// that every unit is named exactly once.
func TestUnitReleaserGathersUnitsThatEndTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kernel := &recordedReleases{known: true, end: make(chan struct{})}
		releaser := newUnitReleaser(kernel.send)
		var lines sync.WaitGroup
		lines.Go(func() { releaser.release(1000) })
		synctest.Wait() // The first request runs, alone.
		const later = 2*maxUnitsPerRelease + 5
		for fd := range later {
			lines.Go(func() { releaser.release(fd) })
		}
		synctest.Wait()
		require.Len(t, kernel.requests, 1, "a request started while another one ran")
		close(kernel.end)
		lines.Wait()

		sizes := make([]int, 0, len(kernel.requests))
		var named []int
		for _, request := range kernel.requests {
			sizes = append(sizes, len(request))
			named = append(named, request...)
		}
		require.Equal(t, []int{1, maxUnitsPerRelease, maxUnitsPerRelease, 5}, sizes)
		slices.Sort(named)
		want := make([]int, 0, later+1)
		for fd := range later {
			want = append(want, fd)
		}
		require.Equal(t, append(want, 1000), named)
		require.Nil(t, releaser.waiting, "the burst's array is still held")
	})
}

// TestUnitReleaserStopsAskingAKernelWithoutTheRequest proves that every unit is
// let go for its ordinary Close when the kernel does not know the request.
func TestUnitReleaserStopsAskingAKernelWithoutTheRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kernel := &recordedReleases{end: make(chan struct{})}
		releaser := newUnitReleaser(kernel.send)
		var lines sync.WaitGroup
		for fd := range 3 * maxUnitsPerRelease {
			lines.Go(func() { releaser.release(fd) })
			if fd == 0 {
				synctest.Wait()
			}
		}
		synctest.Wait()
		close(kernel.end)
		lines.Wait()
		releaser.release(5000)
		require.Len(t, kernel.requests, 1)
	})
}
