// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample constants and parser

package sampling

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/mdlayher/netlink"
)

// The psample netlink attribute types Ze reads. Linux numbers them from zero
// (include/uapi/linux/psample.h):
//
//	enum {
//		PSAMPLE_ATTR_IIFINDEX,		/* 0 */
//		PSAMPLE_ATTR_OIFINDEX,		/* 1 */
//		PSAMPLE_ATTR_ORIGSIZE,		/* 2 */
//		PSAMPLE_ATTR_SAMPLE_GROUP,	/* 3 */
//		PSAMPLE_ATTR_GROUP_SEQ,		/* 4 */
//		PSAMPLE_ATTR_SAMPLE_RATE,	/* 5 */
//		PSAMPLE_ATTR_DATA,		/* 6 */
//		PSAMPLE_ATTR_GROUP_REFCOUNT,	/* 7 */
//		...
//		PSAMPLE_ATTR_PROTO,		/* 14 */
//		PSAMPLE_ATTR_USER_COOKIE,	/* 15 */
//		PSAMPLE_ATTR_SAMPLE_PROBABILITY,/* 16 */
//		...
//
// psample_sample_packet (net/psample/psample.c) writes the original size, the
// group, the sequence and the rate with nla_put_u32, and the two ifindexes and
// the protocol with nla_put_u16. The probability attribute is a flag: its
// presence is its value.
const (
	psampleAttrIIfIndex    = 0
	psampleAttrOIfIndex    = 1
	psampleAttrOrigSize    = 2
	psampleAttrSampleGroup = 3
	psampleAttrGroupSeq    = 4
	psampleAttrSampleRate  = 5
	psampleAttrData        = 6
	psampleAttrProto       = 14
	psampleAttrProbability = 16
)

// parsePsampleMessage extracts a SampledPacket from the raw netlink
// attribute bytes of a psample genetlink message.
func parsePsampleMessage(data []byte) (SampledPacket, error) {
	ad, err := netlink.NewAttributeDecoder(data)
	if err != nil {
		return SampledPacket{}, err
	}

	var pkt SampledPacket
	rateIsProbability := false
	for ad.Next() {
		switch ad.Type() {
		case psampleAttrIIfIndex:
			ad.Do(func(b []byte) error {
				index, err := decodeIfIndex(b, "ingress")
				pkt.IfIndex = index
				return err
			})
		case psampleAttrOIfIndex:
			ad.Do(func(b []byte) error {
				index, err := decodeIfIndex(b, "egress")
				pkt.EgressIfIndex = index
				return err
			})
		case psampleAttrOrigSize:
			pkt.OrigSize = ad.Uint32()
		case psampleAttrSampleRate:
			pkt.Rate = ad.Uint32()
		case psampleAttrData:
			pkt.Header = ad.Bytes() // a copy
		case psampleAttrSampleGroup:
			pkt.Group = ad.Uint32()
		case psampleAttrGroupSeq:
			pkt.GroupSeq = ad.Uint32()
		case psampleAttrProto:
			pkt.Protocol = ad.Uint16()
		case psampleAttrProbability:
			rateIsProbability = true
		}
	}
	// A rate of zero is no answer in either form, and Read refuses it.
	if rateIsProbability && pkt.Rate != 0 {
		pkt.Rate = rateOfProbability(pkt.Rate)
	}

	return pkt, ad.Err()
}

// rateOfProbability answers N for a packet that Linux samples with a probability
// of 1/N. Open vSwitch gives the probability instead of N, scaled so that
// 2^32-1 is certainty (net/openvswitch/actions.c, execute_psample). sFlow has
// whole numbers only, so N is the nearest one. The probability MUST NOT be zero.
func rateOfProbability(probability uint32) uint32 {
	p := uint64(probability)
	return uint32((math.MaxUint32 + p/2) / p) //nolint:gosec // at most 2^32-1, for p = 1
}

// decodeIfIndex reads PSAMPLE_ATTR_IIFINDEX or PSAMPLE_ATTR_OIFINDEX, in host
// byte order. Linux writes both with nla_put_u16 (net/psample/psample.c,
// psample_sample_packet), so each holds only the low 16 bits of an ifindex above
// 65535. Four octets are read as the whole ifindex, so a kernel that widens the
// attribute needs no change here. side names the attribute in the error.
func decodeIfIndex(b []byte, side string) (uint32, error) {
	switch len(b) {
	case 2:
		return uint32(binary.NativeEndian.Uint16(b)), nil
	case 4:
		return binary.NativeEndian.Uint32(b), nil
	}
	return 0, fmt.Errorf("psample: %s ifindex attribute holds %d octets, want 2 or 4", side, len(b))
}
