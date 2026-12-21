// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- psample generic netlink reader

//go:build linux

package sampling

import (
	"strings"
	"testing"

	"github.com/mdlayher/genetlink"
)

// VALIDATES: Read returns every message of one receive, in order. A message it
// cannot parse, or one without a rate or an original size, is an error that names
// what is wrong, and the messages after it are still returned.
// PREVENTS: a sample lost because it arrived with another one; a failure reported
// without its cause, which hid wrong attribute numbers; and a sample exported
// with a rate or a length of zero.
func TestPsampleReaderReturnsEveryMessage(t *testing.T) {
	rate := appendNLA(nil, 5, uint32ToBytes(1024)) // PSAMPLE_ATTR_SAMPLE_RATE
	size60 := appendNLA(nil, 2, uint32ToBytes(60)) // PSAMPLE_ATTR_ORIGSIZE
	size61 := appendNLA(nil, 2, uint32ToBytes(61)) // PSAMPLE_ATTR_ORIGSIZE
	oddIndex := appendNLA(nil, 0, make([]byte, 3)) // PSAMPLE_ATTR_IIFINDEX
	message := func(attributes ...[]byte) genetlink.Message {
		var data []byte
		for _, attribute := range attributes {
			data = append(data, attribute...)
		}
		return genetlink.Message{Data: data}
	}

	steps := []struct {
		name     string
		message  genetlink.Message
		origSize uint32 // of a sample that is returned
		wantErr  string
	}{
		{name: "first sample", message: message(rate, size60), origSize: 60},
		{name: "odd ifindex", message: message(oddIndex, rate, size60), wantErr: "ingress ifindex attribute holds 3 octets"},
		{name: "no rate", message: message(size60), wantErr: "no sampling rate"},
		{name: "no original size", message: message(rate), wantErr: "no original packet size"},
		{name: "last sample", message: message(rate, size61), origSize: 61},
	}
	// No connection: a Read that asks for more than these messages panics.
	r := &PsampleReader{}
	for _, step := range steps {
		r.pending = append(r.pending, step.message)
	}

	for _, step := range steps {
		pkt, err := r.Read()
		if step.wantErr != "" {
			if err == nil {
				t.Errorf("%s: Read returned %+v, want an error", step.name, pkt)
			} else if !strings.Contains(err.Error(), step.wantErr) {
				t.Errorf("%s: %v, want it to say %q", step.name, err, step.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", step.name, err)
			continue
		}
		if pkt.OrigSize != step.origSize {
			t.Errorf("%s: OrigSize = %d, want %d", step.name, pkt.OrigSize, step.origSize)
		}
		if pkt.Rate != 1024 {
			t.Errorf("%s: Rate = %d, want 1024", step.name, pkt.Rate)
		}
	}
}
