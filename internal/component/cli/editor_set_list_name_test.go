// Design: docs/architecture/config/yang-config-design.md -- refuse set on list or plain container
// Related: editor_commands.go -- refuseUnknownSetting, listTakesNoValueError, containerTakesNoValueError

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: AC-41 at SetValue: setting a value on a list or a plain
// (non-presence) container is refused and leaves the draft unchanged; setting a
// presence container, a one-line list entry (InlineListNode), a flex container
// (FlexNode), or a freeform block (FreeformNode) keeps succeeding.
// PREVENTS: answering "ok" when an operator sets a value on a list name such
// as `system authentication tacacs server` or `system name-server`.
func TestSetRefusesListName(t *testing.T) {
	presence := config.Container(config.Field("note", config.Leaf(config.TypeString)))
	presence.Presence = true

	nameServers := config.List(config.TypeIP,
		config.Field("address", config.Leaf(config.TypeIP)),
		config.Field("source-address", config.Leaf(config.TypeString)),
	)
	nameServers.KeyName = "address"

	schema := config.NewSchema()
	schema.Define("system", config.Container(
		config.Field("name-server", nameServers),
		config.Field("plain", config.Container(
			config.Field("leaf", config.Leaf(config.TypeString)),
		)),
		config.Field("presence", presence),
	))
	schema.Define("inline", config.InlineList(config.TypeString,
		config.Field("tag", config.Leaf(config.TypeString)),
	))
	schema.Define("flex", config.Flex(
		config.Field("tag", config.Leaf(config.TypeString)),
	))
	schema.Define("free", config.Freeform())

	newEditor := func() *Editor {
		return &Editor{
			tree:   config.NewTree(),
			schema: schema,
		}
	}

	t.Run("list refused with exact message and unchanged tree", func(t *testing.T) {
		ed := newEditor()
		err := ed.SetValue([]string{"system"}, "name-server", "192.0.2.53")
		require.Error(t, err)
		assert.Equal(t,
			"system name-server is a list, so it takes no value\n"+
				"each entry has a key, and a value is set on a setting of the entry\n"+
				"fix: set system name-server <address> <setting> <value>",
			err.Error(),
		)
		assert.Empty(t, ed.tree.GetList("system"))
		assert.Nil(t, ed.tree.GetContainer("system"))
	})

	t.Run("plain container refused with unchanged tree", func(t *testing.T) {
		ed := newEditor()
		err := ed.SetValue([]string{"system"}, "plain", "value")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "system plain is a container, so it takes no value")
		assert.Contains(t, err.Error(), "fix: set system plain <setting> <value>")
		assert.Nil(t, ed.tree.GetContainer("system"))
	})

	t.Run("presence, inline list, flex, and freeform accepted", func(t *testing.T) {
		cases := []struct {
			name string
			path []string
			key  string
			val  string
		}{
			{"presence container", []string{"system"}, "presence", "true"},
			{"one-line list entry", nil, "inline", "entry1"},
			{"flex container", nil, "flex", "v1"},
			{"freeform block", nil, "free", "raw"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ed := newEditor()
				require.NoError(t, ed.SetValue(tc.path, tc.key, tc.val))
			})
		}
	})
}
