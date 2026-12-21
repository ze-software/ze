// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample constants and parser

package sampling

import (
	"encoding/binary"
	"fmt"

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
//
// psample_sample_packet (net/psample/psample.c) writes the original size and the
// rate with nla_put_u32, and the ingress ifindex with nla_put_u16.
const (
	psampleAttrIIfIndex   = 0
	psampleAttrOrigSize   = 2
	psampleAttrSampleRate = 5
	psampleAttrData       = 6
)

// parsePsampleMessage extracts a SampledPacket from the raw netlink
// attribute bytes of a psample genetlink message.
func parsePsampleMessage(data []byte) (SampledPacket, error) {
	ad, err := netlink.NewAttributeDecoder(data)
	if err != nil {
		return SampledPacket{}, err
	}

	var pkt SampledPacket
	for ad.Next() {
		switch ad.Type() {
		case psampleAttrIIfIndex:
			ad.Do(func(b []byte) error {
				index, err := decodeIfIndex(b)
				pkt.IfIndex = index
				return err
			})
		case psampleAttrOrigSize:
			pkt.OrigSize = ad.Uint32()
		case psampleAttrSampleRate:
			pkt.Rate = ad.Uint32()
		case psampleAttrData:
			pkt.Header = ad.Bytes() // a copy
		}
	}

	return pkt, ad.Err()
}

// decodeIfIndex reads PSAMPLE_ATTR_IIFINDEX, in host byte order. Linux writes it
// with nla_put_u16 (net/psample/psample.c, psample_sample_packet), so it holds
// only the low 16 bits of an ifindex above 65535. Four octets are read as the
// whole ifindex, so a kernel that widens the attribute needs no change here.
func decodeIfIndex(b []byte) (uint32, error) {
	switch len(b) {
	case 2:
		return uint32(binary.NativeEndian.Uint16(b)), nil
	case 4:
		return binary.NativeEndian.Uint32(b), nil
	}
	return 0, fmt.Errorf("psample: ingress ifindex attribute holds %d octets, want 2 or 4", len(b))
}
