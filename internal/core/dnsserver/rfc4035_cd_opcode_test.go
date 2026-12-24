// Design: docs/architecture/dns/server-harness.md -- the authoritative wrapper
// copies CD on every reply, whatever the opcode and whatever the answer func did
// RFC: standards/rfc/short/rfc4035.md -- the CD bit of a query and its response
// Related: rfc4035_test.go -- CD and AD on a standard query

package dnsserver

import (
	"testing"

	"github.com/miekg/dns"
)

// notifyReply sends one NOTIFY with the given CD bit through Authoritative and
// returns the reply as a client reads it: packed, then parsed.
func notifyReply(t *testing.T, cd bool) *dns.Msg {
	t.Helper()
	q := new(dns.Msg)
	q.SetNotify("example.test.")
	q.CheckingDisabled = cd
	return wireReply(t, Authoritative(nil, answerOne), q)
}

// wireReply runs handler over q and returns the reply decoded from its wire form.
func wireReply(t *testing.T, handler dns.HandlerFunc, q *dns.Msg) *dns.Msg {
	t.Helper()
	w := &fakeResponseWriter{}
	handler(w, q)
	if w.written == nil {
		t.Fatal("no reply written")
	}
	raw, err := w.written.Pack()
	if err != nil {
		t.Fatalf("pack the reply: %v", err)
	}
	reply := new(dns.Msg)
	if err := reply.Unpack(raw); err != nil {
		t.Fatalf("unpack the reply: %v", err)
	}
	return reply
}

// VALIDATES: a NOTIFY, which Ze does not serve, is answered with its own CD bit,
// so the Not Implemented reply obeys the same rule as an answer.
// PREVENTS: the copy left to the DNS library, which copies CD for opcode QUERY
// only and so answered a NOTIFY with CD set by a reply with CD clear.
// RFC requirement: RFC4035-3-8 positive -- a NOTIFY with CD set draws an encoded
// Not Implemented reply with CD set.
// RFC requirement: RFC4035-3-8 negative -- the same NOTIFY with CD clear draws an
// encoded Not Implemented reply with CD clear.
func TestRFC4035_CDCopiedOnNotImplementedNotify(t *testing.T) {
	for _, cd := range []bool{true, false} {
		reply := notifyReply(t, cd)
		if reply.Opcode != dns.OpcodeNotify {
			t.Fatalf("CD=%v: the reply carries opcode %d, want NOTIFY", cd, reply.Opcode)
		}
		if reply.Rcode != dns.RcodeNotImplemented {
			t.Fatalf("CD=%v: the reply carries RCODE %d, want Not Implemented", cd, reply.Rcode)
		}
		if reply.CheckingDisabled != cd {
			t.Errorf("a NOTIFY with CD=%v drew a reply with CD=%v; CD must be copied from the query", cd, reply.CheckingDisabled)
		}
	}
}

// VALIDATES: the CD bit on the wire is the query's, even when the answer func
// wrote the opposite one into the message it was given.
// PREVENTS: a DNS service changing the one bit RFC 4035 leaves to the resolver.
// RFC requirement: RFC4035-3-8 positive -- a query with CD set draws an encoded
// reply with CD set although the answer func cleared the bit.
// RFC requirement: RFC4035-3-8 negative -- a query with CD clear draws an encoded
// reply with CD clear although the answer func set the bit.
func TestRFC4035_AnswerFuncCannotChangeCD(t *testing.T) {
	flip := func(msg, r *dns.Msg, p Peer) bool {
		msg.CheckingDisabled = !r.CheckingDisabled
		return answerOne(msg, r, p)
	}
	for _, cd := range []bool{true, false} {
		q := new(dns.Msg)
		q.SetQuestion("example.test.", dns.TypeA)
		q.CheckingDisabled = cd
		reply := wireReply(t, Authoritative(nil, flip), q)
		if len(reply.Answer) != 1 {
			t.Fatalf("CD=%v: the reply carries %d answers, want 1", cd, len(reply.Answer))
		}
		if reply.CheckingDisabled != cd {
			t.Errorf("a query with CD=%v drew a reply with CD=%v; an answer func must not change CD", cd, reply.CheckingDisabled)
		}
	}
}
