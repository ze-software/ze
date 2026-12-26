// Design: docs/architecture/gtsm.md -- how a test in another package starts a reactor without kernel state
// Overview: gtsm.go -- the four vars this hook replaces

package gtsm

import "github.com/ze-software/ze/internal/component/firewall"

// PublishedForTest reports whether this process ever published, so a test in
// another package can prove that what it ran did not. Safe for concurrent use.
func PublishedForTest() bool {
	_, _, everPublished := publishedPeers()
	return everPublished
}

// KeepFromKernelForTest makes SetPeers and SetFilter reach no kernel until restore
// runs: they write no route, load no firewall backend and look for no table. A
// test in another package that starts a BGP reactor or changes its peers MUST call
// it first: both publish, and a first publication also withdraws the GTSM routes
// and the ze_gtsm table of a Ze that runs on the same machine. A package with such
// tests calls it in its TestMain and never restores. A single test MUST call
// restore after the reactor stopped (t.Cleanup(restore) before the cleanup that
// stops the reactor). Safe for concurrent use with a publication.
func KeepFromKernelForTest() (restore func()) {
	mu.Lock()
	defer mu.Unlock()
	apply, list, applyTable, listTable, held, publish := applyRoutes, listRoutes, applyRoutesInTable, listRoutesInTable, filterHeld, publishFilter
	applyRoutes = func([]Peer, []Peer) error { return nil }
	listRoutes = func() ([]Peer, error) { return nil, nil }
	applyRoutesInTable = func(uint32, string, []Peer, []Peer) error { return nil }
	listRoutesInTable = func(uint32) ([]Peer, error) { return nil, nil }
	filterHeld = func() (bool, error) { return false, nil }
	publishFilter = func([]firewall.Table) error { return nil }
	return func() {
		mu.Lock()
		defer mu.Unlock()
		applyRoutes, listRoutes, applyRoutesInTable, listRoutesInTable, filterHeld, publishFilter = apply, list, applyTable, listTable, held, publish
	}
}
