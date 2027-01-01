// Design: docs/architecture/isis/isis-7-flooding.md -- exporting the database away from the receive path
// Related: lsdb_wiring.go -- publishLSPChange, which asks for an export
// Related: bgpls_export.go, locator_origin.go -- the two exports one run makes

package isis

import "time"

// exportSpacing is the shortest time between the starts of two exports of the
// database. A consumer of an export is at most this much behind the database.
const exportSpacing = 100 * time.Millisecond

// startExportWorker makes publishLSPChange leave its exports to a worker of their
// own. One export decodes every stored LSP, and any host on the link can send the
// LSP that asks for one, so an export on the receive goroutine would keep the Hellos
// of every circuit waiting. The worker ends with the engine's context.
func (e *engine) startExportWorker() {
	wake := make(chan struct{}, 1)
	if !e.exportWake.CompareAndSwap(nil, &wake) {
		return
	}
	e.wg.Go(func() { e.runExports(wake) })
}

// runExports exports the current database once for the requests that arrived since
// the last time it started.
func (e *engine) runExports(wake <-chan struct{}) {
	pause := time.NewTimer(0)
	defer pause.Stop()
	for {
		// The pause comes first, so a burst that follows an export becomes one.
		select {
		case <-e.ctx.Done():
			return
		case <-pause.C:
		}
		select {
		case <-e.ctx.Done():
			return
		case <-wake:
		}
		pause.Reset(exportSpacing)
		e.exportDatabase()
	}
}

// requestExport asks the worker for an export, or makes it at once on an engine with
// no worker. One waiting request stands for every one that follows it, because an
// export reads the whole database when it starts.
func (e *engine) requestExport() {
	wake := e.exportWake.Load()
	if wake == nil {
		e.exportDatabase()
		return
	}
	select {
	case *wake <- struct{}{}:
	default:
	}
}

// exportDatabase publishes the database to BGP-LS and to the locator consumers.
func (e *engine) exportDatabase() {
	e.publishBGPLS()
	e.publishLocatorOrigin()
}
