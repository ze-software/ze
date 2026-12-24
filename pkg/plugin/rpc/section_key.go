// Design: docs/architecture/api/process-protocol.md -- the identity of a configuration section
// Related: types.go -- ConfigSection and ConfigDiffSection, which carry both parts

package rpc

// SectionKey identifies one configuration section of a message. One root
// arrives once for each network instance that has its block, so neither part
// identifies a section alone.
type SectionKey struct {
	// Root is the config root as the plugin declared it.
	Root string
	// NetworkInstance is empty for a section of the default instance.
	NetworkInstance string
}

// Key answers the identity of the section.
func (s ConfigSection) Key() SectionKey {
	return SectionKey{Root: s.Root, NetworkInstance: s.NetworkInstance}
}

// Key answers the identity of the diff section.
func (s ConfigDiffSection) Key() SectionKey {
	return SectionKey{Root: s.Root, NetworkInstance: s.NetworkInstance}
}
