// Design: docs/architecture/dns/server-harness.md -- the authoritative wrapper
// copies CD on every reply, whatever the opcode
// Related: rfc4035_cd_opcode_test.go -- the same reply to a NOTIFY

package dnsserver

import (
	"testing"

	"github.com/miekg/dns"
)

// VALIDATES: a server status request, an opcode Ze does not serve, draws a Not
// Implemented reply that carries the request's own CD bit, set or clear.
// PREVENTS: a CD copy that names the opcodes it covers, which would answer STATUS
// with CD clear whatever the request carried.
func TestAuthoritativeStatusReplyCopiesCD(t *testing.T) {
	for _, cd := range []bool{true, false} {
		q := new(dns.Msg)
		q.SetQuestion("example.test.", dns.TypeA)
		q.Opcode = dns.OpcodeStatus
		q.CheckingDisabled = cd
		reply := wireReply(t, Authoritative(nil, answerOne), q)
		if reply.Opcode != dns.OpcodeStatus {
			t.Fatalf("CD=%v: the reply carries opcode %d, want STATUS", cd, reply.Opcode)
		}
		if reply.Rcode != dns.RcodeNotImplemented {
			t.Fatalf("CD=%v: the reply carries RCODE %d, want Not Implemented", cd, reply.Rcode)
		}
		if reply.CheckingDisabled != cd {
			t.Errorf("a STATUS request with CD=%v drew a reply with CD=%v", cd, reply.CheckingDisabled)
		}
	}
}
