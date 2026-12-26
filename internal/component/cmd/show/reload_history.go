// Design: docs/architecture/diagnostics/production-diagnostics.md -- show system reload | history view
// Related: reload_status.go -- show system reload handler, its | status view and pipe declarations
// Related: op_pipe.go -- shared | limit operation <id> and | first <n> extractors

package show

import (
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const (
	defaultReloadHistoryLimit = 32
	maxReloadHistoryLimit     = 32
	reloadHistoryExample      = "ze show system reload | history | first 10"
	reloadHistoryOpExample    = "ze show system reload | history | limit operation <id>"
)

// reloadHistoryData returns the bounded circular history of recent
// configuration reload transactions, newest first, at most limit entries and
// only the transaction of opID when opID is not empty. With no daemon it
// answers an empty history, because no reload ran.
func reloadHistoryData(ctx *plugindispatch.CommandContext, limit int, opID string) plugin.Map {
	if ctx == nil {
		return emptyReloadHistoryData()
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return emptyReloadHistoryData()
	}
	if srv == nil {
		return emptyReloadHistoryData()
	}

	entries := srv.ReloadHistory(limit, opID)
	if entries == nil {
		entries = []pluginserver.ReloadRecord{}
	}
	return plugin.Map{
		diagnosticsKeyEntries: entries,
		keyCount:              len(entries),
	}
}

func emptyReloadHistoryData() plugin.Map {
	return plugin.Map{
		diagnosticsKeyEntries: []pluginserver.ReloadRecord{},
		keyCount:              0,
	}
}
