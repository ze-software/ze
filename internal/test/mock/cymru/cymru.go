// Design: docs/architecture/testing/ci-format.md — deterministic Cymru DNS mock server

package cymru

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/commandflag"
)

func Run(args []string) int {
	fs := flag.NewFlagSet("le mock cymru", flag.ContinueOnError)

	var port int
	var zone string
	var logQueries string

	fs.IntVar(&port, "port", 0, "UDP listen port (0 = auto)")
	fs.StringVar(&zone, "zone", "asn.cymru.com", "DNS zone to answer under (e.g. asn.cymru.com or asn.example.test)")
	fs.StringVar(&logQueries, "log-queries", "", "optional file path to append each received DNS query name")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage: le mock cymru [flags]

Deterministic fake DNS server returning Team Cymru-formatted TXT records.

Query format: TXT AS<N>.<zone>., <rev4>.origin.<zone>., <rev6>.origin6.<zone>.
Response:     "<N> | XX | test | 2000-01-01 | TESTNET-<N> - Test AS<N>, XX"
ASN 0:        NXDOMAIN

Flags:
`)
		fs.PrintDefaults()
	}

	if err := commandflag.Parse(fs, args); err != nil {
		return err.ExitCode()
	}

	lc := &net.ListenConfig{}
	addr := textbuf.StrInt("127.0.0.1:", int64(port))
	pc, err := lc.ListenPacket(context.Background(), "udp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: listen: %v\n", err)
		return 1
	}
	defer func() { _ = pc.Close() }()

	_, portStr, _ := net.SplitHostPort(pc.LocalAddr().String())
	fmt.Fprintf(os.Stderr, "le mock cymru: listening on port %s\n", portStr)

	normalizedZone := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone), "."))
	if normalizedZone == "" {
		normalizedZone = "asn.cymru.com"
	}

	h := &cymruHandler{
		zoneSuffix:   "." + normalizedZone + ".",
		origin4Suf:   ".origin." + normalizedZone + ".",
		origin6Suf:   ".origin6." + normalizedZone + ".",
		logQueryPath: logQueries,
	}

	server := &mdns.Server{
		PacketConn: pc,
		Handler:    mdns.HandlerFunc(h.handle),
	}

	if err := server.ActivateAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "error: serve: %v\n", err)
		return 1
	}

	return 0
}

type cymruHandler struct {
	zoneSuffix   string
	origin4Suf   string
	origin6Suf   string
	logQueryPath string
}

func (h *cymruHandler) logQuery(qname string) {
	if h.logQueryPath == "" {
		return
	}
	f, err := os.OpenFile(h.logQueryPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(qname + "\n")
	_ = f.Close()
}

func (h *cymruHandler) handle(w mdns.ResponseWriter, r *mdns.Msg) {
	m := new(mdns.Msg)
	m.SetReply(r)

	if len(r.Question) == 0 {
		m.Rcode = mdns.RcodeRefused
		_ = w.WriteMsg(m)
		return
	}

	q := r.Question[0]
	h.logQuery(q.Name)

	lowerName := strings.ToLower(q.Name)
	if q.Qtype != mdns.TypeTXT {
		m.Rcode = mdns.RcodeRefused
		_ = w.WriteMsg(m)
		return
	}
	if !strings.HasSuffix(lowerName, h.zoneSuffix) {
		m.Rcode = mdns.RcodeRefused
		_ = w.WriteMsg(m)
		return
	}

	if prefix, ok := strings.CutSuffix(lowerName, h.origin4Suf); ok {
		parts := strings.Split(prefix, ".")
		if len(parts) != 4 {
			m.Rcode = mdns.RcodeNameError
			_ = w.WriteMsg(m)
			return
		}
		var b textbuf.Buffer
		b.Str("65001 | ").Str(parts[3]).Byte('.').Str(parts[2]).Byte('.').Str(parts[1]).Str(".0/24 | XX | test | 2000-01-01")
		m.Answer = append(m.Answer, &mdns.TXT{
			Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeTXT, Class: mdns.ClassINET, Ttl: 300},
			Txt: []string{b.String()},
		})
		_ = w.WriteMsg(m)
		return
	}

	if _, ok := strings.CutSuffix(lowerName, h.origin6Suf); ok {
		m.Answer = append(m.Answer, &mdns.TXT{
			Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeTXT, Class: mdns.ClassINET, Ttl: 300},
			Txt: []string{"65001 | 2001:db8::/32 | XX | test | 2000-01-01"},
		})
		_ = w.WriteMsg(m)
		return
	}

	upperZoneSuffix := strings.ToUpper(h.zoneSuffix)
	name := strings.ToUpper(q.Name)
	asnPart := strings.TrimSuffix(name, upperZoneSuffix)
	asnPart = strings.TrimPrefix(asnPart, "AS")

	var asn uint64
	for _, c := range asnPart {
		if c < '0' || c > '9' {
			m.Rcode = mdns.RcodeNameError
			_ = w.WriteMsg(m)
			return
		}
		asn = asn*10 + uint64(c-'0')
	}
	if asn == 0 {
		m.Rcode = mdns.RcodeNameError
		_ = w.WriteMsg(m)
		return
	}

	b := textbuf.Get()
	b.Uint(asn).Str(" | XX | test | 2000-01-01 | TESTNET-").Uint(asn).Str(" - Test AS").Uint(asn).Str(", XX")
	txt := b.String()
	b.Release()

	m.Answer = append(m.Answer, &mdns.TXT{
		Hdr: mdns.RR_Header{
			Name:   q.Name,
			Rrtype: mdns.TypeTXT,
			Class:  mdns.ClassINET,
			Ttl:    300,
		},
		Txt: []string{txt},
	})

	_ = w.WriteMsg(m)
}
