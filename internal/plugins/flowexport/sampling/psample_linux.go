// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample generic netlink reader

//go:build linux

package sampling

import (
	"errors"
	"fmt"

	"github.com/mdlayher/genetlink"
)

const psampleFamilyName = "psample"

// PsampleReader receives sampled packet metadata from the kernel
// psample module via generic netlink multicast.
type PsampleReader struct {
	conn   *genetlink.Conn
	family genetlink.Family
	// pending holds the messages of the last receive that Read has not returned.
	pending []genetlink.Message
}

// NewPsampleReader connects to the psample generic netlink family and
// joins the sample multicast group.
func NewPsampleReader() (*PsampleReader, error) {
	conn, err := genetlink.Dial(nil)
	if err != nil {
		return nil, fmt.Errorf("psample: dial genetlink: %w", err)
	}

	family, err := conn.GetFamily(psampleFamilyName)
	if err != nil {
		closeErr := conn.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("psample: get family %q: %w (close: %w)", psampleFamilyName, err, closeErr)
		}
		return nil, fmt.Errorf("psample: get family %q: %w", psampleFamilyName, err)
	}

	var groupID uint32
	for _, g := range family.Groups {
		if g.Name == "packets" {
			groupID = g.ID
			break
		}
	}
	if groupID == 0 {
		closeErr := conn.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("psample: multicast group %q not found (close: %w)", "packets", closeErr)
		}
		return nil, fmt.Errorf("psample: multicast group %q not found in family %q", "packets", psampleFamilyName)
	}

	if err := conn.JoinGroup(groupID); err != nil {
		closeErr := conn.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("psample: join group %d: %w (close: %w)", groupID, err, closeErr)
		}
		return nil, fmt.Errorf("psample: join group %d: %w", groupID, err)
	}

	return &PsampleReader{conn: conn, family: family}, nil
}

// Read blocks until a psample message arrives and returns the parsed
// SampledPacket. The returned Header slice is a copy owned by the caller.
// A message Ze cannot parse is an error that names the cause; it costs only
// itself, and the next Read returns the message after it. One goroutine reads.
func (r *PsampleReader) Read() (SampledPacket, error) {
	for len(r.pending) == 0 {
		msgs, _, err := r.conn.Receive()
		if err != nil {
			return SampledPacket{}, fmt.Errorf("psample: receive: %w", err)
		}
		r.pending = msgs
	}

	msg := r.pending[0]
	r.pending = r.pending[1:]
	pkt, err := parsePsampleMessage(msg.Data)
	if err != nil {
		return SampledPacket{}, fmt.Errorf("psample: parse sample: %w", err)
	}
	// Linux writes both in every sample, and neither is ever zero.
	if pkt.Rate == 0 {
		return SampledPacket{}, errors.New("psample: the sample has no sampling rate")
	}
	if pkt.OrigSize == 0 {
		return SampledPacket{}, errors.New("psample: the sample has no original packet size")
	}
	return pkt, nil
}

// Close shuts down the genetlink connection.
func (r *PsampleReader) Close() error {
	return r.conn.Close()
}
