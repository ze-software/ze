// Design: docs/architecture/testing/interop.md -- reading Ze's peer rows in a check.
package bgp

import "testing"

// VALIDATES: decodeZePeerRows reads the two shapes `show bgp peer` answers in:
// the bare row list, and the {"data","pipe"} envelope a `| limit` adds.
// PREVENTS: a check reading the retired {"peers":[...]} record, an envelope no
// `| limit` shaped, or any other shape, as an answer that holds no peer.
func TestDecodeZePeerRows(t *testing.T) {
	type row struct {
		Address string `json:"address"`
		Name    string `json:"name"`
	}
	tests := []struct {
		name    string
		output  string
		want    []row
		wantErr bool
	}{
		{
			name:   "bare list",
			output: ` [{"address":"172.30.0.3","name":"frr"},{"address":"172.30.0.4"}]` + "\n",
			want:   []row{{Address: "172.30.0.3", Name: "frr"}, {Address: "172.30.0.4"}},
		},
		{
			name:   "limit envelope",
			output: `{"data":[{"address":"172.30.0.3","name":"frr"}],"pipe":[{"op":"limit","arg":"peer 172.30.0.3"}]}`,
			want:   []row{{Address: "172.30.0.3", Name: "frr"}},
		},
		{name: "empty envelope", output: `{"data":[],"pipe":[{"op":"limit","arg":"peer 172.30.0.3"}]}`, want: []row{}},
		{name: "retired overview record", output: `{"peers":[{"address":"172.30.0.3"}]}`, wantErr: true},
		{name: "envelope without a list", output: `{"data":{"address":"172.30.0.3"},"pipe":[{"op":"limit","arg":"peer 172.30.0.3"}]}`, wantErr: true},
		{name: "envelope without a chain", output: `{"data":[{"address":"172.30.0.3"}]}`, wantErr: true},
		{name: "envelope no limit shaped", output: `{"data":[{"address":"172.30.0.3"}],"pipe":[{"op":"match","arg":"frr"}]}`, wantErr: true},
		{name: "null", output: `null`, wantErr: true},
		{name: "not JSON", output: `peer 172.30.0.3 established`, wantErr: true},
		{name: "list of non-rows", output: `["172.30.0.3"]`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeZePeerRows[row](tt.output)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("decodeZePeerRows(%s) = %v, want an error", tt.output, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeZePeerRows(%s): %v", tt.output, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("decodeZePeerRows(%s) = %v, want %v", tt.output, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("row %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
