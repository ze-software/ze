// Design: docs/architecture/irr-owner.md -- system irr server and source-address validation
// Related: register.go -- registers this validator and closed leaves at init
// Related: internal/component/resolve/irr/consumers.go -- IRR consumers declaring whois needs

package irr

import (
	"github.com/ze-software/ze/internal/component/config"
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	irrFixServer = "set system irr server " + resolveirr.SuggestedWhoisServer
	irrFixSource = "set system irr source-address auto"
)

func irrFixBoth() string {
	return irrFixServer + "\n     " + irrFixSource
}

// validateIRRServerTree refuses a configuration where a consumer needs IRR and
// system irr server/source-address are absent, where source-address is set
// without server, or where server cannot name a stored dataset.
// When server is set and valid, config.RegisterSourceAddress validates
// source-address on system/irr/source-address.
func validateIRRServerTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	var server, sourceAddr string
	if block := tree.GetContainerPath(configPathIRR); block != nil {
		server, _ = block.Get(fieldServer)
		sourceAddr, _ = block.Get("source-address")
	}
	if server != "" {
		if _, err := store.DatasetServer(server); err != nil {
			return opererr.Wrap(err,
				"system irr server "+server+" cannot name a stored dataset",
				"Each IRR dataset is stored under its server, so a server Ze cannot key is never fetched",
				irrFixServer,
			)
		}
		return nil
	}
	var consumer string
	needed := false
	if needs := resolveirr.NeededBy(tree); len(needs) > 0 {
		consumer = needs[0].Where
		needed = true
	}
	if sourceAddr != "" {
		var what textbuf.Buffer
		what.Str("system irr: server is not set")
		if needed {
			what.Str(", and ").Str(consumer)
		}
		return opererr.New(
			what.String(),
			"Ze contacts no whois server that the configuration does not name",
			irrFixServer,
		)
	}
	if needed {
		var what textbuf.Buffer
		what.Str("system irr: server and source-address are not set, and ").Str(consumer)
		return opererr.New(
			what.String(),
			"Ze contacts no whois server that the configuration does not name",
			irrFixBoth(),
		)
	}
	return nil
}
