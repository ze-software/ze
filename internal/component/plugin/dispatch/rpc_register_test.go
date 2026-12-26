package dispatch

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestPeerSubcommandKeywordsDisplayChildrenNotColliding proves that once a
// display `show bgp peer` container drops its path `selector` leaf (narrowing
// through `| limit name <name>` or `| limit ip <addr>` instead), its children
// (`history`, `rib`) stay in Declared and are not marked Colliding, while
// action `peer` containers that accept a peer selector immediately after `peer`
// remain protected.
//
// VALIDATES: spec-fixit-selector-narrows-through-a-pipe AC-8 / R-1.
// PREVENTS: config validation refusing ordinary peer names (`history`, `rib`)
// after `show bgp peer` removes `leaf selector`, or dropping collision
// protection on action `peer` containers (`request peer`, `delete bgp peer`).
func TestPeerSubcommandKeywordsDisplayChildrenNotColliding(t *testing.T) {
	t.Parallel()

	anchoredSelector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{
		Mandatory: true,
		Anchor:    "peer",
	}))
	directSelector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{
		Mandatory: true,
	}))

	root := &command.Node{
		Children: map[string]*command.Node{
			command.VerbShow: {
				Name: command.VerbShow,
				Children: map[string]*command.Node{
					"bgp": {
						Name: "bgp",
						Children: map[string]*command.Node{
							"peer": {
								Name:       "peer",
								WireMethod: "ze-bgp:peer-list",
								Children: map[string]*command.Node{
									"history": {
										Name:       "history",
										WireMethod: "ze-bgp:peer-history",
									},
									"rib": {
										Name:       "rib",
										WireMethod: "ze-bgp:peer-rib",
									},
								},
							},
						},
					},
				},
			},
			command.VerbRequest: {
				Name: command.VerbRequest,
				Children: map[string]*command.Node{
					"peer": {
						Name: "peer",
						Children: map[string]*command.Node{
							"teardown": {
								Name:       "teardown",
								WireMethod: "ze-bgp:peer-teardown",
								ArgDefs:    []command.ArgDef{anchoredSelector},
							},
							"bare-action": {
								Name:       "bare-action",
								WireMethod: "ze-bgp:peer-bare-action",
							},
						},
					},
				},
			},
			command.VerbDelete: {
				Name: command.VerbDelete,
				Children: map[string]*command.Node{
					"bgp": {
						Name: "bgp",
						Children: map[string]*command.Node{
							"peer": {
								Name:       "peer",
								WireMethod: "ze-bgp:peer-delete",
								ArgDefs:    []command.ArgDef{directSelector},
								Children: map[string]*command.Node{
									"unscoped": {
										Name:       "unscoped",
										WireMethod: "ze-bgp:peer-unscoped",
									},
								},
							},
						},
					},
				},
			},
		},
	}

	keywords := PeerSubcommandKeywords(root)

	for _, name := range []string{"history", "rib", "teardown", "bare-action", "unscoped"} {
		if !keywords.Declared[name] {
			t.Errorf("Declared missing %q: %v", name, keywords.Declared)
		}
	}
	for _, safe := range []string{"history", "rib", "teardown"} {
		if keywords.Colliding[safe] {
			t.Errorf("%q was marked Colliding, want false: %v", safe, keywords.Colliding)
		}
	}
	for _, colliding := range []string{"bare-action", "unscoped"} {
		if !keywords.Colliding[colliding] {
			t.Errorf("%q was not marked Colliding, want true: %v", colliding, keywords.Colliding)
		}
	}
}
