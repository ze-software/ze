// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused inbound connection tells the operator
// Related: inbound_refusal_diagnostic.go -- reportInboundRefused, which raises the code registered here

package reactor

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// The event code lets the recent-events doctor check report a refused
// connection in `show doctor` after the log line is gone.
func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeInboundRefused,
		Title:       "BGP inbound connection refused",
		Description: "Ze accepted a TCP connection on its BGP port and closed it before a session started. The message names the remote address and the reason. Compare the address, the local address and the accept setting with the output of ze show bgp peer. After a commit that changed the TCP-MD5 password of the peer, give the neighbor the same password.",
		Examples:    []string{inboundRefusalShowFix, "ze show diagnostic " + codeInboundRefused},
	}); err != nil {
		panic("BUG: bgp reactor: inbound refusal diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeInboundRefused}); err != nil {
		panic("BUG: bgp reactor: inbound refusal event registration failed: " + err.Error())
	}
}
