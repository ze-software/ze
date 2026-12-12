// Design: docs/architecture/pki/pki-store.md -- PKI show command handlers

package pki

import (
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"slices"
	"sort"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pipeOpLimit  = "limit"
	limitKeyName = "name"

	// fieldAlgorithm is the leaf of the fingerprint form's algorithm choice
	// group (ze-pki-cmd.yang), which the handler reads bound, and the field
	// of its answer that echoes the digest taken.
	fieldAlgorithm = "algorithm"

	cmdPKICertificates           = "show pki certificates"
	cmdPKICertificate            = "show pki certificate"
	cmdPKICertificatePEM         = "show pki certificate pem"
	cmdPKICertificateBundlePEM   = "show pki certificate bundle pem"
	cmdPKICertificateFingerprint = "show pki certificate fingerprint"
	cmdPKILocalCAPEM             = "show pki local-ca pem"

	fixPKICertificate            = "show pki certificate | limit name <name>"
	fixPKICertificatePEM         = "show pki certificate pem | limit name <name>"
	fixPKICertificateBundlePEM   = "show pki certificate bundle pem confirm | limit name <name>"
	fixPKICertificateFingerprint = "show pki certificate fingerprint | limit name <name>"
)

func init() {
	registerHealth()

	command.RegisterChildBoundary(cmdPKICertificate, nil)

	command.RegisterShape([]string{cmdPKICertificates}, command.ShapeTab)
	command.RegisterColumns([]string{cmdPKICertificates},
		command.ColumnOrder{fieldName, fieldType, "subject-cn", "issuer-cn", fieldNotAfter, fieldKeyAlgorithm, "valid"},
	)
	command.RegisterAddressFields([]string{cmdPKICertificates})

	command.RegisterShape([]string{cmdPKICertificate}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdPKICertificate},
		command.ColumnOrder{fieldName, fieldType, fieldSubject, "issuer", "not-before", fieldNotAfter, fieldKeyAlgorithm, "key-size", "serial", "has-private-key", "chain-valid", "sans", "key-usage", "chain-error"},
	)
	command.RegisterAddressFields([]string{cmdPKICertificate})

	command.RegisterShape([]string{cmdPKICertificatePEM, cmdPKICertificateBundlePEM}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdPKICertificatePEM, cmdPKICertificateBundlePEM},
		command.ColumnOrder{fieldPEM},
	)
	command.RegisterAddressFields([]string{cmdPKICertificatePEM, cmdPKICertificateBundlePEM})

	command.RegisterShape([]string{cmdPKICertificateFingerprint}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdPKICertificateFingerprint},
		command.ColumnOrder{fieldName, fieldAlgorithm, "fingerprint"},
	)
	command.RegisterAddressFields([]string{cmdPKICertificateFingerprint})

	command.RegisterShape([]string{cmdPKILocalCAPEM}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdPKILocalCAPEM},
		command.ColumnOrder{fieldSubject, fieldNotAfter, fieldPEM},
	)
	command.RegisterAddressFields([]string{cmdPKILocalCAPEM})

	command.RegisterPipeFilters(
		[]string{
			cmdPKICertificate,
			cmdPKICertificatePEM,
			cmdPKICertificateBundlePEM,
			cmdPKICertificateFingerprint,
		},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Select one certificate by configured store name",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyName},
			KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
		},
	)
	// One word after each output form is the certificate name: the dispatcher
	// rewrites it into `| limit name <name>` after the keywords the model
	// claims (`confirm`, the fingerprint algorithm), and refuses any other
	// word (command.CanonicalLine), so no handler below reads a positional
	// word. The selector registry is exact-path, so each form names its own.
	command.RegisterDefaultSelector(
		[]string{
			cmdPKICertificate,
			cmdPKICertificatePEM,
			cmdPKICertificateBundlePEM,
			cmdPKICertificateFingerprint,
		},
		command.SelectByKey(limitKeyName),
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-pki:show-certificates",
			Handler:    handleShowPKICertificates,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-pki:show-certificate",
			Handler:    handleShowPKICertificate,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-pki:show-certificate-pem",
			Handler:    handleShowPKICertificatePEM,
		},
		pluginserver.RPCRegistration{
			WireMethod:           "ze-pki:show-certificate-bundle-pem",
			Handler:              handleShowPKICertificateBundlePEM,
			NotReadOnly:          true,
			RequireExplicitAuthz: true,
			AuditAction:          audit.ActionPKIPrivateKeyExport,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-pki:show-certificate-fingerprint",
			Handler:    handleShowPKICertificateFingerprint,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-pki:show-local-ca-pem",
			Handler:    handleShowPKILocalCAPEM,
		},
	)
}

// afterLocalCAPEM names the export keyword in an unexpected-argument answer.
const afterLocalCAPEM = "the local certificate authority export"

// handleShowPKILocalCAPEM answers the local certificate authority root in PEM,
// which an operator pastes into a client's `pki ca <name> certificate` block so
// that client trusts the ISSUER rather than a copy of one leaf.
//
// The private key is not reachable from here. Root exposes no accessor for it,
// by design: it leaves the pki package only into a signing operation.
//
// The subject and the expiry travel with the PEM because an operator
// distributing a root has to know which root they copied and how long it lasts,
// and reading either out of the PEM needs a second tool.
func handleShowPKILocalCAPEM(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if extra := unexpectedAfter(args, afterLocalCAPEM, "show pki local-ca pem"); extra != nil {
		return extra, nil
	}

	root := loadedRoot()
	if root == nil {
		why := "a public trust anchor can only be exported after startup loads an issuer"
		if observation := localCAObservation.Load(); observation != nil && observation.failure != nil {
			why = localCAFailure(observation.source.Description(), observation.failure).Message
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"this daemon has loaded no local certificate authority root", why, "show doctor",
		)), nil
	}

	cert := root.Certificate()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPEM:      string(root.CertificatePEM()),
			fieldSubject:  cert.Subject.String(),
			fieldNotAfter: cert.NotAfter.UTC().Format(time.RFC3339),
		},
	}, nil
}

func handleShowPKICertificates(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	now := time.Now()
	s := get()

	rows := make([]certSummary, 0, len(s.caCerts)+len(s.certificates))

	for _, ca := range s.caCerts {
		rows = append(rows, newCertSummary(ca.Name, "ca", ca.Certificate, now.Before(ca.Certificate.NotAfter)))
	}
	for _, entry := range s.certificates {
		rows = append(rows, newCertSummary(entry.Name, "device", entry.Certificate, now.Before(entry.Certificate.NotAfter)))
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Type != rows[j].Type {
			return rows[i].Type < rows[j].Type
		}
		return rows[i].Name < rows[j].Name
	})

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"certificates": rows,
			"count":        len(rows),
		},
	}, nil
}

// selectedCert is what one output form acts on: the certificate the operator
// named and the store entry it resolved to. Exactly one of ca and entry is set,
// because a name reaches one store or the other.
type selectedCert struct {
	name  string
	ca    *CACertEntry
	entry *CertificateEntry
}

// certNamed resolves the certificate selected by `| limit name <name>`. It
// answers an operator error for a missing name, multiple names, or a name the
// store does not hold, so each form handler starts from one resolved
// certificate or from an answer to give back.
func certNamed(validated command.ValidatedArgs, fix string) (selectedCert, *plugin.Response) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) == 0 {
		return selectedCert{}, plugin.OperatorErrorResponse(opererr.New(
			"pki: certificate name is required",
			"narrow this command with | limit name <name>, or list loaded certificates with show pki certificates",
			fix,
		))
	}
	if len(names) > 1 {
		return selectedCert{}, plugin.OperatorErrorResponse(opererr.New(
			"pki: multiple certificate names supplied",
			"narrow to one certificate per invocation",
			fix,
		))
	}
	name, ca, entry, errResp := lookupCert(names[0])
	if errResp != nil {
		return selectedCert{}, errResp
	}
	return selectedCert{name: name, ca: ca, entry: entry}, nil
}

// unexpectedAfter refuses a token the form declares no value for, naming what
// the token followed.
//
// `show pki local-ca pem` declares no `| limit` key and so no default
// selector, and the dispatcher passes such a command's unmatched tokens
// through to its handler, so a tail nobody declared reaches here (ai/rules/
// evidence.md: fail closed). The certificate forms declare a default selector,
// and the dispatcher judges every word typed after them instead.
func unexpectedAfter(rest []string, after, fix string) *plugin.Response {
	if len(rest) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return plugin.OperatorErrorResponse(opererr.New(
		tb.Str("pki: unexpected argument ").Quoted(rest[0]).Str(" after ").Str(after).String(),
		"this command accepts no additional positional arguments here",
		fix,
	))
}

// handleShowPKICertificate answers the detail form: everything the store knows
// about one certificate selected with `| limit name <name>`.
func handleShowPKICertificate(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	cert, errResp := certNamed(validated, fixPKICertificate)
	if errResp != nil {
		return errResp, nil
	}
	return certDetail(cert.name, cert.ca, cert.entry)
}

// handleShowPKICertificatePEM answers the `pem` form: the certificate and its
// intermediates, and never a private key.
func handleShowPKICertificatePEM(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	cert, errResp := certNamed(validated, fixPKICertificatePEM)
	if errResp != nil {
		return errResp, nil
	}
	return certPEM(cert.ca, cert.entry)
}

// flagConfirm is the mandatory confirmation keyword declared on
// `show pki certificate bundle pem confirm | limit name <name>`.
const flagConfirm = "confirm"

// handleShowPKICertificateBundlePEM answers the `bundle pem` form: the
// certificate, its intermediates and its private key. As defense-in-depth
// behind the YANG mandatory confirm leaf and dispatcher explicit-authz gate,
// it refuses any call that lacks the validated confirm flag before touching
// private-key material.
func handleShowPKICertificateBundlePEM(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if !validated.Flag(flagConfirm) {
		names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
		certName := "<name>"
		if len(names) == 1 {
			if names[0] != "" {
				certName = names[0]
			}
		}
		var fix textbuf.Buffer
		fix.Str("show pki certificate bundle pem confirm | limit name ").Str(certName)
		refusal := opererr.New(
			"required argument missing: confirm",
			"exporting a certificate bundle outputs the private key in cleartext and requires explicit confirmation",
			fix.String(),
		)
		return plugin.OperatorErrorResponse(refusal), nil
	}
	cert, errResp := certNamed(validated, fixPKICertificateBundlePEM)
	if errResp != nil {
		return errResp, nil
	}
	return certBundlePEM(cert.entry)
}

// handleShowPKICertificateFingerprint answers the `fingerprint` form. The
// algorithm is the leaf of the model's algorithm choice group: every route
// binds the choice word typed to it, lowered as the model declares it
// (command.ValidateCommandArgs, command.ValidateModelArgs), and the handler
// reads that bound value, taking SHA-256, the model's stated default, when
// the operator typed none. A word the group does not claim never reaches
// here as an algorithm: the dispatcher takes it as the certificate name or
// refuses it as a leftover word (command.CanonicalLine).
func handleShowPKICertificateFingerprint(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	cert, errResp := certNamed(validated, fixPKICertificateFingerprint)
	if errResp != nil {
		return errResp, nil
	}
	algo, typed := validated.Value(fieldAlgorithm)
	if !typed {
		algo = algoSHA256
	}
	return certFingerprint(cert.name, cert.ca, cert.entry, algo)
}

func lookupCert(name string) (string, *CACertEntry, *CertificateEntry, *plugin.Response) {
	s := get()

	if ca, ok := s.caCerts[name]; ok {
		return name, ca, nil, nil
	}
	if entry, ok := s.certificates[name]; ok {
		return name, nil, entry, nil
	}

	names := make([]string, 0, len(s.caCerts)+len(s.certificates))
	for n := range s.caCerts {
		names = append(names, n)
	}
	for n := range s.certificates {
		names = append(names, n)
	}
	slices.Sort(names)

	var tb textbuf.Buffer
	tb.Str("pki: certificate ").Str(name).Str(" not found")
	if len(names) > 0 {
		tb.Str(" (available: ").Join(names, ", ").Byte(')')
	}
	return "", nil, nil, plugin.OperatorErrorResponse(opererr.New(
		tb.String(),
		"the configured PKI store holds no CA or device certificate with that name",
		"show pki certificates",
	))
}

func certRawDER(ca *CACertEntry, entry *CertificateEntry) []byte {
	if ca != nil {
		return ca.Raw
	}
	return entry.Raw
}

func certDetail(name string, ca *CACertEntry, entry *CertificateEntry) (*plugin.Response, error) {
	s := get()
	now := time.Now()

	if ca != nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map(certDetailMap(name, "ca", ca.Certificate, false, now, s)),
		}, nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(certDetailMap(name, "device", entry.Certificate, entry.PrivateKey != nil, now, s)),
	}, nil
}

func certPEM(ca *CACertEntry, entry *CertificateEntry) (*plugin.Response, error) {
	raw := certRawDER(ca, entry)
	out := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: raw})

	if entry != nil {
		for _, inter := range entry.RawIntermediates {
			out = append(out, pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: inter})...)
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldPEM: string(out)},
	}, nil
}

func certBundlePEM(entry *CertificateEntry) (*plugin.Response, error) {
	if entry == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"pki: bundle is only available for device certificates",
			"CA certificates in the store carry no private key",
			fixPKICertificatePEM,
		)), nil
	}
	if entry.PrivateKey == nil {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("pki: certificate ").Str(entry.Name).Str(" has no private key").String(),
			"bundle export requires both a device certificate and its private key",
			fixPKICertificatePEM,
		)), nil
	}

	out := pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: entry.Raw})
	for _, inter := range entry.RawIntermediates {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: inter})...)
	}

	keyPEM, keyErr := marshalPrivateKeyPEM(entry.PrivateKey)
	if keyErr != nil {
		return keyErr, nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldPEM: string(out) + string(keyPEM)},
	}, nil
}

// enumeration: gated by TestFingerprintAlgorithmsMatchTheModel
const (
	algoSHA256 = "sha256"
	algoSHA384 = "sha384"
	algoSHA512 = "sha512"
)

func certFingerprint(name string, ca *CACertEntry, entry *CertificateEntry, algo string) (*plugin.Response, error) {
	raw := certRawDER(ca, entry)

	var fp string
	switch algo {
	case algoSHA256:
		sum := sha256.Sum256(raw)
		fp = hex.EncodeToString(sum[:])
	case algoSHA384:
		sum := sha512.Sum384(raw)
		fp = hex.EncodeToString(sum[:])
	case algoSHA512:
		sum := sha512.Sum512(raw)
		fp = hex.EncodeToString(sum[:])
	default:
		// The model's enumeration judges the word before any route binds it,
		// and TestFingerprintAlgorithmsMatchTheModel holds that enumeration to
		// the three cases above, so a word reaches here only when the two
		// disagree: it is refused rather than hashed under a guessed digest.
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("pki: unsupported hash algorithm ").Str(algo).Str(" (use sha256, sha384, sha512)").String(),
			"certificate fingerprints support only sha256, sha384 and sha512",
			fixPKICertificateFingerprint,
		)), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldName:      name,
			fieldAlgorithm: algo,
			"fingerprint":  formatFingerprint(fp),
		},
	}, nil
}

func marshalPrivateKeyPEM(key any) ([]byte, *plugin.Response) {
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"pki: failed to marshal private key",
			"the stored private key could not be encoded as PKCS#8",
			"show pki certificates",
		))
	}
	return pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER}), nil
}

func formatFingerprint(hexStr string) string {
	var b textbuf.Buffer
	for i, c := range hexStr {
		if i > 0 && i%2 == 0 {
			b.Byte(':')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func certDetailMap(name, typ string, cert *x509.Certificate, hasKey bool, now time.Time, s *storeState) map[string]any {
	sans := make([]string, 0, len(cert.DNSNames)+len(cert.EmailAddresses))
	sans = append(sans, cert.DNSNames...)
	sans = append(sans, cert.EmailAddresses...)
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}

	chainValid := true
	chainError := ""
	if typ == "device" {
		caPool := x509.NewCertPool()
		for _, ca := range s.caCerts {
			caPool.AddCert(ca.Certificate)
		}
		intermediatePool := x509.NewCertPool()
		if entry, ok := s.certificates[name]; ok {
			for _, inter := range entry.Intermediates {
				intermediatePool.AddCert(inter)
			}
		}
		_, err := cert.Verify(x509.VerifyOptions{
			Roots:         caPool,
			Intermediates: intermediatePool,
			CurrentTime:   now,
			KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
		})
		if err != nil {
			chainValid = false
			chainError = err.Error()
		}
	}

	m := map[string]any{
		fieldName:         name,
		fieldType:         typ,
		fieldSubject:      cert.Subject.String(),
		"issuer":          cert.Issuer.String(),
		"serial":          cert.SerialNumber.String(),
		"not-before":      cert.NotBefore.UTC().Format(time.RFC3339),
		fieldNotAfter:     cert.NotAfter.UTC().Format(time.RFC3339),
		fieldKeyAlgorithm: keyAlgorithmName(cert),
		"key-size":        keySize(cert),
		"sans":            sans,
		"key-usage":       keyUsageStrings(cert.KeyUsage),
		"has-private-key": hasKey,
		"chain-valid":     chainValid,
	}
	if chainError != "" {
		m["chain-error"] = chainError
	}
	return m
}
