package web

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: spec-vrf-3-linux-instances AC-5 -- the web firewall page shows the match
// on the kind of the input device in words.
// PREVENTS: the name of a Go type on the page.
func TestInputKindMatchReaders(t *testing.T) {
	assert.Equal(t, "iif kind vrf", matchSummary([]firewall.Match{
		firewall.MatchInputInterfaceKind{Kind: "vrf"},
	}))
}
