package yang

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

func TestCompiledParticipantGraftsPreserveTargetsAndDefinitionOrder(t *testing.T) {
	const owner = "ze-alpha-conf"
	const early = "ze-aaa-extra"
	const late = "ze-zulu-extra"
	startsAt := model.QualifiedName{Module: owner, Local: "alpha"}
	host := model.QualifiedName{Module: owner, Local: "host"}
	bus := model.QualifiedName{Module: busParticipantsModuleName, Local: "bus"}
	plainBus := participantTestContainer(owner, "bus")
	before := participantTestContainer(early, "from-early")
	after := participantTestContainer(late, "from-late")
	worker := participantTestContainer(late, "worker")
	module := &model.Module{Name: owner, Nodes: []*model.Node{
		participantTestContainer(owner, "alpha",
			participantTestContainer(owner, "host", participantTestContainer(owner, "declared")),
			participantTestContainer(owner, "provided", plainBus),
			&model.Node{Name: "state", Module: owner, Kind: model.NodeContainer, Config: model.False, EffectiveConfig: model.False}),
	}}
	plugin := &model.Module{
		Name: busPluginConfModuleName,
		Groupings: []model.Grouping{{Name: busParticipantGroupingName, Nodes: []*model.Node{
			participantTestContainer("", "receive"),
			participantTestContainer("", "send"),
		}}},
	}
	extensions := &model.Module{Name: busExtensionsModuleName}
	modules := []*model.Module{module, plugin, extensions, {
		Name: early,
		Grafts: []model.Graft{{
			Target: []model.QualifiedName{startsAt, host}, Order: model.OrderKey{Module: early}, Nodes: []*model.Node{before},
		}},
	}, {
		Name: late,
		Grafts: []model.Graft{
			{Target: []model.QualifiedName{startsAt, host}, Order: model.OrderKey{Module: late, Position: []int{0}}, Nodes: []*model.Node{after}},
			{Target: []model.QualifiedName{startsAt}, Order: model.OrderKey{Module: late, Position: []int{1}}, Nodes: []*model.Node{worker}},
			{Target: []model.QualifiedName{startsAt, host, bus}, Order: model.OrderKey{Module: late, Position: []int{2}}, Nodes: []*model.Node{participantTestContainer(late, "extension")}},
		},
	}}
	targets := []string{"/alpha/host", "/alpha/missing", "/alpha/provided", "/alpha/state", "/alpha/worker"}
	linked, err := LinkWithBusParticipants(modules, targets)
	require.NoError(t, err)
	root := linked.ModuleRoot(owner).Child("alpha")
	hostBlock := root.Child("host")
	require.Equal(t, []string{"declared", "from-early", "bus", "from-late"}, participantTestChildNames(hostBlock))
	hostBus := hostBlock.Child("bus")
	require.Equal(t, []string{"receive", "send", "extension"}, participantTestChildNames(hostBus))
	require.Equal(t, []string{"receive", "send"}, participantTestChildNames(root.Child("worker").Child("bus")))
	require.Same(t, plainBus, root.Child("provided").Child("bus").Node())
	require.False(t, root.Child("missing").Valid())
	require.False(t, root.Child("state").Child("bus").Valid())
	require.True(t, hostBus.Node().Presence)
	require.Equal(t, busParticipantDescription, hostBus.Node().Description)
	require.Equal(t, busParticipantHelp, GetHelpExtension(hostBus.Node().Extensions))
	require.Equal(t, busParticipantsModuleName, hostBus.Child("send").Node().Module)
	require.Equal(t, []string{"declared"}, participantTestChildNames(NodeCursor(module.Nodes[0]).Child("host")))

	virtual, found := linked.Module(busParticipantsModuleName)
	require.True(t, found)
	require.Len(t, virtual.Grafts, 2)
	require.Equal(t, []model.QualifiedName{startsAt, host}, virtual.Grafts[0].Target)
	require.Equal(t, []model.QualifiedName{startsAt, {Module: late, Local: "worker"}}, virtual.Grafts[1].Target)
	require.Empty(t, virtual.Sources[0].Text, "linking does not render the virtual source")
	source, found := linked.ModuleSource(busParticipantsModuleName)
	require.True(t, found)
	require.Equal(t, busParticipantsSource, source.File)
	require.Contains(t, source.Text, `import ze-alpha-conf { prefix m0; }`)
	require.Contains(t, source.Text, `import ze-zulu-extra { prefix m1; }`)
	require.Equal(t, 2, strings.Count(source.Text, "\n    augment "))
	require.Contains(t, source.Text, `augment "/m0:alpha/m0:host"`)
	require.Contains(t, source.Text, `augment "/m0:alpha/m1:worker"`)
}

func TestParticipantGroupingLeafrefRebindsOnlyUnprefixedNames(t *testing.T) {
	local := model.PathName{Name: model.QualifiedName{Local: "local"}}
	qualified := model.PathName{Name: model.QualifiedName{Module: "ze-source-conf", Local: "other"}, Prefix: "source"}
	groupingType := &model.Type{Kind: model.TypeUnion, Union: []*model.Type{
		{Kind: model.TypeLeafref, Leafref: &model.Leafref{Steps: []model.PathStep{
			{Name: local, Keys: []model.PathKey{{Name: qualified, Nodes: []model.PathName{local, qualified}}}},
			{Name: qualified},
		}}},
		{Kind: model.TypeString},
	}}
	instantiated := instantiateParticipantType(groupingType)
	steps := instantiated.Union[0].Leafref.Steps
	require.Equal(t, busParticipantsModuleName, steps[0].Name.Name.Module)
	require.Equal(t, qualified, steps[0].Keys[0].Name)
	require.Equal(t, busParticipantsModuleName, steps[0].Keys[0].Nodes[0].Name.Module)
	require.Equal(t, qualified, steps[0].Keys[0].Nodes[1])
	require.Equal(t, qualified, steps[1].Name)
	require.Equal(t, local, groupingType.Union[0].Leafref.Steps[0].Name)
	require.Equal(t, local, groupingType.Union[0].Leafref.Steps[0].Keys[0].Nodes[0])
	require.Same(t, groupingType.Union[1], instantiated.Union[1])
}

// TestCompiledParticipantDescendantsCarryBuspartPrefix proves that nodes
// instantiated from participant-bus in ze-plugin-conf adopt the synthesized
// ze-bus-participants module prefix ("buspart") instead of keeping "plug".
//
// VALIDATES: instance-identifier resolution of synthesized participant paths.
// PREVENTS: /bgp:bgp/buspart:bus/buspart:send being refused as prefix "plug".
func TestCompiledParticipantDescendantsCarryBuspartPrefix(t *testing.T) {
	bgpMod := &model.Module{
		Name:   "ze-bgp-conf",
		Prefix: "bgp",
		Nodes: []*model.Node{{
			Name:            "bgp",
			Module:          "ze-bgp-conf",
			Prefix:          "bgp",
			Kind:            model.NodeContainer,
			EffectiveConfig: model.True,
		}},
	}
	pluginMod := &model.Module{
		Name:   busPluginConfModuleName,
		Prefix: "plug",
		Groupings: []model.Grouping{{
			Name: busParticipantGroupingName,
			Nodes: []*model.Node{{
				Name:            "send",
				Prefix:          "plug",
				Kind:            model.NodeContainer,
				EffectiveConfig: model.True,
				Children: []*model.Node{{
					Name:            "filter",
					Prefix:          "plug",
					Kind:            model.NodeLeaf,
					EffectiveConfig: model.True,
					Type:            &model.Type{Name: "string", Kind: model.TypeString},
				}},
			}},
		}},
	}
	extensionsMod := &model.Module{Name: busExtensionsModuleName, Prefix: "ze"}
	linked, err := LinkWithBusParticipants([]*model.Module{bgpMod, pluginMod, extensionsMod}, []string{"/bgp"})
	require.NoError(t, err)

	sendNode := linked.ModuleRoot("ze-bgp-conf").Child("bgp").Child("bus").Child("send").Node()
	require.NotNil(t, sendNode)
	require.Equal(t, busParticipantsModuleName, sendNode.Module)
	require.Equal(t, busParticipantsPrefix, sendNode.Prefix)
	require.Equal(t, busParticipantsPrefix, sendNode.Child("filter").Prefix)

	v := NewValidator(linked)
	idType := &model.Type{Name: "instance-identifier", Kind: model.TypeInstanceIdentifier}
	require.NoError(t, v.ValidateType("ref", idType, "/bgp:bgp/buspart:bus/buspart:send"))
	require.NoError(t, v.ValidateType("ref", idType, "/bgp:bgp/buspart:bus/buspart:send/buspart:filter"))
	err = v.ValidateType("ref", idType, "/bgp:bgp/buspart:bus/plug:send")
	require.Error(t, err)
	require.Contains(t, err.Error(), "buspart:send")
}

func participantTestContainer(module, name string, children ...*model.Node) *model.Node {
	return &model.Node{Name: name, Module: module, Kind: model.NodeContainer, EffectiveConfig: model.True, Children: children}
}

func participantTestChildNames(parent Cursor) []string {
	var names []string
	for child := range parent.Children() {
		names = append(names, child.Node().Name)
	}
	return names
}
