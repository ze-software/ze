// Design: docs/architecture/ike/ipsec-11-interop-eap.md -- EAP-TLS certificate revocation
// Related: revocation.go -- parseCRLs, the loader every case drives
// Related: rfc5280_crl_critical_test.go -- which lists the gate refuses to read
//
// VALIDATES: parseCRLs reads the dates and the CRL number of a list in the forms RFC 5280
// obliges a verifier to handle. The decoding is crypto/x509's, so each case also checks
// that the octets it loads hold the form it is about.
// PREVENTS: a Go release that stops reading one of those forms, which would leave every
// certificate of that issuer with an unknown revocation status.

package eap

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// TestRFC5280CRLDateEncodings checks the instants parseCRLs reads from each encoding of a
// CRL's dates, and that the revocation gate judges the list by them.
//
// Method: one CA revokes a leaf in a list dated before 2050, which encodes as UTCTime, and
// in a list dated after it, which encodes as GeneralizedTime. The gate runs at the last
// instant of each list's window and a second past it.
func TestRFC5280CRLDateEncodings(t *testing.T) {
	ca, caKey, _ := newCA(t, "crl-dates-ca", 1)
	leafPEM, _ := newLeaf(t, ca, caKey, "crl-dates-node", 77, nil)
	block, _ := pem.Decode(leafPEM)
	if block == nil {
		t.Fatal("the leaf PEM did not decode")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse the leaf: %v", err)
	}
	chain := []*x509.Certificate{leaf, ca}

	for _, tc := range []struct {
		name                   string
		thisUpdate, nextUpdate time.Time
		tag                    byte
		thisText, nextText     string
	}{
		// RFC requirement: RFC5280-5.1.2.4-1 positive -- a list whose dates are encoded as
		// UTCTime and one whose dates are encoded as GeneralizedTime are both loaded,
		// thisUpdate and nextUpdate are read as the instants their text names, and each list
		// answers for its issuer's certificate until its nextUpdate.
		{
			"UTCTime",
			time.Date(2048, 2, 29, 6, 0, 0, 0, time.UTC), time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC),
			asn1.TagUTCTime, "480229060000Z", "491231235959Z",
		},
		{
			"GeneralizedTime",
			time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2051, 7, 1, 12, 30, 0, 0, time.UTC),
			asn1.TagGeneralizedTime, "20500101000000Z", "20510701123000Z",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
				Number:     big.NewInt(1),
				ThisUpdate: tc.thisUpdate,
				NextUpdate: tc.nextUpdate,
				RevokedCertificateEntries: []x509.RevocationListEntry{
					{SerialNumber: big.NewInt(77), RevocationTime: tc.thisUpdate},
				},
			}, ca, caKey)
			if err != nil {
				t.Fatalf("create the revocation list: %v", err)
			}
			// thisUpdate and nextUpdate are adjacent in TBSCertList (RFC 5280 Section 5.1).
			var dates []byte
			for _, text := range []string{tc.thisText, tc.nextText} {
				dates = append(dates, tc.tag, byte(len(text)))
				dates = append(dates, text...)
			}
			if !bytes.Contains(der, dates) {
				t.Fatalf("the list does not encode %s and %s with tag %d", tc.thisText, tc.nextText, tc.tag)
			}

			set, err := parseCRLs(pem.EncodeToMemory(&pem.Block{Type: pemBlockCRL, Bytes: der}))
			if err != nil {
				t.Fatalf("parseCRLs: %v", err)
			}
			if len(set.lists) != 1 {
				t.Fatalf("parseCRLs loaded %d lists, want 1", len(set.lists))
			}
			if got := set.lists[0].ThisUpdate; !got.Equal(tc.thisUpdate) {
				t.Errorf("thisUpdate reads as %s, want %s", got, tc.thisUpdate)
			}
			if got := set.lists[0].NextUpdate; !got.Equal(tc.nextUpdate) {
				t.Errorf("nextUpdate reads as %s, want %s", got, tc.nextUpdate)
			}

			if err := set.checkChain(chain, tc.nextUpdate); err == nil || !strings.Contains(err.Error(), "was revoked") {
				t.Errorf("the list did not answer at its nextUpdate: %v", err)
			}
			if err := set.checkChain(chain, tc.nextUpdate.Add(time.Second)); err == nil || !strings.Contains(err.Error(), "passed its nextUpdate") {
				t.Errorf("the list was still read a second past its nextUpdate: %v", err)
			}
		})
	}
}

// TestRFC5280CRLNumberOfTwentyOctets checks the widest CRL number a verifier must handle.
//
// Method: a CA numbers a list with a value of 20 octets. The octets are checked for that
// INTEGER, the list is loaded, and the number is read back from it and from the name a
// refusal gives the list.
//
// RFC requirement: RFC5280-5.2.3-1 positive -- a list whose cRLNumber holds 20 content
// octets is loaded, and its number is read whole.
func TestRFC5280CRLNumberOfTwentyOctets(t *testing.T) {
	ca, caKey, _ := newCA(t, "crl-number-ca", 1)
	content := []byte{0x7f, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19}
	number := new(big.Int).SetBytes(content)
	der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:     number,
		ThisUpdate: time.Now().Add(-time.Hour),
		NextUpdate: time.Now().Add(time.Hour),
	}, ca, caKey)
	if err != nil {
		t.Fatalf("create the revocation list: %v", err)
	}
	if !bytes.Contains(der, append([]byte{asn1.TagInteger, 20}, content...)) {
		t.Fatal("the list does not encode its number in 20 octets")
	}

	set, err := parseCRLs(pem.EncodeToMemory(&pem.Block{Type: pemBlockCRL, Bytes: der}))
	if err != nil {
		t.Fatalf("parseCRLs: %v", err)
	}
	if len(set.lists) != 1 {
		t.Fatalf("parseCRLs loaded %d lists, want 1", len(set.lists))
	}
	if set.lists[0].Number == nil || set.lists[0].Number.Cmp(number) != 0 {
		t.Errorf("the CRL number reads as %v, want %s", set.lists[0].Number, number)
	}
	if name := crlName(set.lists[0]); name != "CRL number "+number.String() {
		t.Errorf("the list is named %q, want its whole number %s", name, number)
	}
}
