// Design: docs/architecture/cli/command-namespacing.md -- `network { instance <name> { ... } }`
// Related: register.go -- registers validateNetworkInstanceTree on every config door
// Related: reference.go -- the names a leaf that references an instance may hold

package networkinstance

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// interfaceSection is the config container whose lists are interface kinds.
const interfaceSection = "interface"

// codeConfigNetworkInstance is the diagnostic code of a refused `network`
// block. register.go registers its explanation.
const codeConfigNetworkInstance = "config-network-instance"

// validateNetworkInstanceTree judges the network instances of one config. It
// runs on every config load, so a config that declares no instance passes.
//
// It refuses a wrong instance for what is wrong with it. It then refuses a
// correct one too, because this version of Ze cannot run it. Both refusals
// carry codeConfigNetworkInstance. When the interface schema cannot be read, the
// error carries no code, so it is reported as a validator that is unavailable.
func validateNetworkInstanceTree(tree *config.Tree) error {
	if tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	root := tree.ToPluginMap()
	instances, err := ni.ParseMap(root)
	if err != nil {
		return refusedInstance(err)
	}
	named := instances.Named()
	if len(named) == 0 {
		return nil
	}
	kinds, err := interfaceKinds()
	if err != nil {
		return opererr.Wrap(err, "the names of the network instances could not be checked",
			"the compiled interface schema is unavailable, so a name that is also an interface would pass",
			"ze doctor")
	}
	if err := ni.ValidateInterfaceCollisions(instances, root, kinds); err != nil {
		return refusedInstance(err)
	}
	return refusedInstance(unsupportedInstanceRefusal(named[0].Name))
}

// refusedInstance puts codeConfigNetworkInstance on a refusal. Its text stays
// the refusal's own.
func refusedInstance(refusal error) error {
	return &config.CodedError{Code: codeConfigNetworkInstance, Err: refusal}
}

// unsupportedInstanceRefusal refuses a correct named instance. ValidateName
// accepted name, so it needs no quotes in the fix.
func unsupportedInstanceRefusal(name string) error {
	var problem, fix textbuf.Buffer
	problem.Str("network instance ").Str(name).
		Str(": named network instances are not supported in this version of Ze")
	fix.Str("delete ").Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').Str(name)
	return opererr.New(problem.String(),
		"this version of Ze supports only the default network instance", fix.String())
}

// interfaceKinds answers the lists under `interface` in the compiled schema,
// sorted: each one is a kind of interface. The `configured-interface`
// reference source (internal/component/iface) derives its kinds the same way,
// and TestInterfaceKindsMatchConfiguredInterfaceSource compares the two.
//
// It reads the schema on each call, so a kind another module adds is found.
func interfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	node, err := schema.Lookup(interfaceSection)
	if err != nil {
		return nil, err
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, fmt.Errorf("interface schema node is %T, want a container", node)
	}
	var kinds []string
	for _, child := range container.Children() {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}
