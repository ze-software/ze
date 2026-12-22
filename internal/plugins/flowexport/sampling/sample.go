// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- Sampled packet types
// Related: link_linux.go -- ResolveLink and ListLinks, which build a Link

package sampling

// SampledPacket holds a packet captured via tc sample + psample.
// Value type: Header is an owned copy of the truncated packet bytes.
type SampledPacket struct {
	// IfIndex is the ingress interface as Linux gives it: the low 16 bits of
	// its index (Link.MatchesIndex), or 0 when Linux knows no ingress interface.
	IfIndex uint32
	// EgressIfIndex is the interface the packet leaves by, in the same form, or 0
	// when Linux does not name it. A tc filter names it for a packet sampled as it left,
	// and Header then starts as that interface sends the packet. A switch driver
	// (mlxsw) can also name it for a packet sampled as it arrived.
	EgressIfIndex uint32
	Rate          uint32 // Linux samples one packet in Rate
	OrigSize      uint32
	Group         uint32 // the psample group the packet was sampled into
	GroupSeq      uint32 // the number of the sample in its group
	Protocol      uint16 // the packet's EtherType
	Header        []byte
}

// Link is an interface whose samples Ze can export.
type Link struct {
	Index    uint32
	Name     string
	Ethernet bool // a sample starts at the Ethernet header, and at the IP header when false
}

// HostLink is an interface of this host, whether Ze can export its samples or not.
type HostLink struct {
	Link          // Index and Name are set in both cases
	Refusal error // why Ze cannot export its samples, nil when it can
}

// MatchesIndex reports whether an ifindex read from psample can be this
// link's. Linux writes it with nla_put_u16 (net/psample/psample.c,
// psample_sample_packet), so an index above 65535 arrives as its low 16 bits. A
// value above 65535 is a whole index, and only the same index matches it.
func (l Link) MatchesIndex(read uint32) bool {
	if l.Index == read {
		return true
	}
	return l.Index&0xffff == read
}

const (
	// DefaultGroup is the default psample group ID.
	DefaultGroup uint32 = 1

	// DefaultTruncSize is the default number of header bytes to capture.
	DefaultTruncSize uint32 = 128

	// SampleFilterPriority is the tc filter priority for the sample action.
	// Mirror uses priority 1; sampling uses 100 to avoid conflict.
	SampleFilterPriority uint16 = 100
)
