// Design: docs/architecture/iface/management.md -- a unit does not say which network instance it is in
// Related: config.go -- parseUnits, which reads a unit
// Related: register_interface_use.go -- unitListKinds, the interface lists that hold units

package iface

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unitVRFLeaf is the leaf that a unit no longer has. No version of Ze accepted a
// value for it, so no config needs a migration.
const unitVRFLeaf = "vrf"

// Both config parsers refuse the word with the place that replaced it. Without
// this they would list the keys of a unit, and none of those is the answer. The
// loopback keeps that list, because no instance can take it.
func init() {
	for _, holder := range append([]string{zeTypeCrossConnect + "/port"}, unitListKinds...) {
		path := strings.Split(configRootInterface+"/"+holder+"/unit", "/")
		config.MustRegisterRetiredLeaf(path, unitVRFLeaf, nil, "network instance <name> interface <interface>")
	}
}

// unitVRFRefusal refuses the key `vrf` in unit, for a config that reaches the
// component without the parsers above. ifacePath is the config path of the
// interface that holds the unit, and label is the name of the unit.
func unitVRFRefusal(unit map[string]any, ifacePath, label string) error {
	var path, problem textbuf.Buffer
	path.Str(ifacePath).Str(" unit ").Str(configtext.QuoteCommandWord(label))
	unitPath := path.String() // A Buffer gives its text once.
	problem.Str(unitPath).Str(": a unit has no setting ").Str(unitVRFLeaf)

	// The last word of ifacePath is the name of the interface: it holds no
	// space, or the kernel could not have a device of that name.
	name := ifacePath[strings.LastIndexByte(ifacePath, ' ')+1:]
	if name == loopbackConfigName {
		return opererr.New(problem.String(), "the loopback is in the default network instance only",
			"remove "+unitVRFLeaf+" from "+unitPath)
	}
	if vlanID, _ := unit["vlan-id"].(string); vlanID != "" { // a unit with no vlan-id is the interface itself
		name += "." + vlanID
	}
	instance, _ := unit[unitVRFLeaf].(string) // a value of another form names no instance, and gets the general fix
	if ni.ValidateName(instance) != nil {
		instance = "<name>"
	}
	return opererr.New(problem.String(),
		"a network instance lists its interfaces, and a unit does not name its instance",
		"set network instance "+instance+" interface "+name)
}
