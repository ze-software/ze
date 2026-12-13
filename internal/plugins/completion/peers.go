// Design: docs/architecture/cli/command-completion.md -- dynamic peer selector completion over SSH
// Overview: main.go -- completion dispatch
// Related: words.go -- static YANG tree completion (peers.go provides dynamic peer data)

package completion

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"slices"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// peers outputs tab-separated "selector\tdescription" pairs for peer completion.
// Connects to the running daemon via SSH, queries `show bgp`, and outputs
// peer names, IP addresses, and deduplicated as<N> ASN selectors.
// Returns 0 on success or when daemon is unreachable (graceful fallback).
func peers() int {
	return writePeers(os.Stdout)
}

// writePeers queries the daemon and writes peer selector completions to w.
// Separated from peers() for testability.
func writePeers(w io.Writer) int {
	// NoPrompt, not LoadCredentials: completion runs with stdin on the operator's
	// terminal, so the prompting variant would ask for a password and block the
	// shell mid-completion. Missing completions are recoverable; a hung shell is not.
	creds, err := sshclient.LoadCredentialsNoPrompt()
	if err != nil {
		return 0 // Graceful fallback: no usable credentials
	}

	// ExecCommandRaw, not ExecCommand: formatPeerCompletions unmarshals this
	// answer, and the exec channel renders in the operator's configured format.
	// A table would parse as nothing and completion would silently offer no
	// peers, which is the failure this call is written to avoid.
	output, err := sshclient.ExecCommandRaw(creds, "show bgp")
	if err != nil {
		return 0 // Graceful fallback: daemon not responding
	}

	return formatPeerCompletions(w, output)
}

// peerListResponse is the JSON structure returned by "show bgp".
type peerListResponse struct {
	Peers []peerEntry `json:"peers"`
}

// peerEntry is one peer in the list response.
//
// This process reads no configuration of its own: writePeers loads SSH
// credentials and runs a remote command, and nothing here calls asn.Configure.
// The AS number is therefore shown as the DAEMON rendered it, which asn.Number
// carries. Deriving a notation here instead would be a second declaration of
// one fact, free to disagree with the show output the operator just read.
type peerEntry struct {
	Address string `json:"address"`
	Peer    string `json:"peer"`
	// RemoteAS is an asn.Number, not a uint32, because the daemon writes it in
	// the notation bgp/as-notation selected. Under asdot it is the string
	// "1.10", and a uint32 field fails the whole decode, which this function
	// answers by offering no completion at all.
	RemoteAS asn.Number `json:"remote-as"`
	State    string     `json:"state"`
}

// formatPeerCompletions parses the peer list JSON and writes completion pairs.
// Each peer produces up to 3 entries: name, IP, and as<N>. ASN entries are
// deduplicated (multiple peers with same ASN produce one as<N> entry).
func formatPeerCompletions(w io.Writer, jsonData string) int {
	var data peerListResponse
	if json.Unmarshal([]byte(jsonData), &data) != nil {
		return 0
	}

	// Sort peers by address for deterministic output.
	peers := slices.Clone(data.Peers)
	slices.SortFunc(peers, func(a, b peerEntry) int {
		return cmp.Compare(a.Address, b.Address)
	})

	seenASN := make(map[uint32]bool)

	for _, info := range peers {
		ip := info.Address
		// The operator completes on what they READ. asn.Number carries the
		// spelling the daemon wrote, so this process needs no notation of its
		// own and cannot disagree with the daemon about one.
		asnStr := info.RemoteAS.String()

		var tb textbuf.Buffer

		// Name entry
		if info.Peer != "" {
			tb.Str(info.Peer).Str("\tpeer name (").Str(ip).Str(" AS ").Str(asnStr).Str(")\n")
			if _, err := w.Write(tb.Bytes()); err != nil {
				return 1
			}
		}

		// IP entry
		tb.Reset().Str(ip).Str("\tpeer ip (")
		if info.Peer == "" {
			tb.Str("AS ").Str(asnStr).Str(")\n")
		} else {
			tb.Str(info.Peer).Str(" AS ").Str(asnStr).Str(")\n")
		}
		if _, err := w.Write(tb.Bytes()); err != nil {
			return 1
		}

		// ASN entry (deduplicated)
		if !seenASN[info.RemoteAS.Value()] {
			seenASN[info.RemoteAS.Value()] = true
			tb.Reset().Str("as").Str(asnStr).Str("\tpeer asn (")
			if info.Peer == "" {
				tb.Str(ip).Str(")\n")
			} else {
				tb.Str(info.Peer).Byte(' ').Str(ip).Str(")\n")
			}
			if _, err := w.Write(tb.Bytes()); err != nil {
				return 1
			}
		}
	}

	return 0
}
