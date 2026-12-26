// VALIDATES: the local certificate authority export command answers the root
// certificate in PEM, answers nothing else, and the text it prints is directly
// usable as a client trust anchor (AC-8, AC-10).
// PREVENTS: the root private key reaching an operator-facing surface, an export
// that answers an empty certificate when this process loaded no root, and an
// export that silently ignores a token the operator typed after it.
package pki

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

func limitCertNameArgs(name string, tokens ...string) command.ValidatedArgs {
	return commandtest.Args(tokens...).WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, name}},
	})
}

// exportedRoot runs the export handler and returns the payload it answered,
// failing the test on any status other than done.
func exportedRoot(t *testing.T, args []string) plugin.Map {
	t.Helper()

	resp, err := handleShowPKILocalCAPEM(nil, commandtest.Args(args...))
	if err != nil {
		t.Fatalf("export handler returned an error: %v", err)
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("export status = %v, error %q, want done", resp.Status, resp.Error)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("export payload is %T, want plugin.Map", resp.Data)
	}
	return data
}

func TestExportRootPrintsTheCertificateOnly(t *testing.T) {
	store, _ := newRootStore(t)
	previous := loadedRoot()
	root, err := LoadOrGenerateRoot(store)
	if err != nil {
		t.Fatalf("LoadOrGenerateRoot: %v", err)
	}
	if loadedRoot() != previous {
		t.Fatal("constructing an issuer changed the active export")
	}
	t.Cleanup(PublishLocalCARoot(root))

	data := exportedRoot(t, nil)

	text, ok := data[fieldPEM].(string)
	if !ok {
		t.Fatalf("export payload has no %s string: %v", fieldPEM, data)
	}

	block, rest := pem.Decode([]byte(text))
	if block == nil {
		t.Fatalf("exported text is not PEM: %q", text)
	}
	if block.Type != pemBlockCertificate {
		t.Fatalf("exported PEM block is %q, want %q", block.Type, pemBlockCertificate)
	}
	if strings.TrimSpace(string(rest)) != "" {
		t.Fatalf("export carries a second PEM block: %q", rest)
	}
	exported, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse exported certificate: %v", err)
	}
	if !exported.Equal(root.Certificate()) {
		t.Fatal("the exported certificate is not this daemon's root")
	}

	// The whole response, not only the PEM field: a key that reached any other
	// field would be just as published.
	rendered, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal export payload: %v", err)
	}
	if strings.Contains(string(rendered), pemBlockPrivateKey) {
		t.Fatalf("the export names a private key: %s", rendered)
	}
	storedKey, err := store.ReadFile(zefs.KeyCAKey.Pattern)
	if err != nil {
		t.Fatalf("read stored root key: %v", err)
	}
	keyBlock, _ := pem.Decode(storedKey)
	if keyBlock == nil {
		t.Fatal("the stored root key is not PEM")
	}
	if strings.Contains(string(rendered), base64.StdEncoding.EncodeToString(keyBlock.Bytes)) {
		t.Fatalf("the export carries the root private key: %s", rendered)
	}

	// AC-8 asks for text a client can trust an issuer by, so verify a leaf this
	// root issued against a pool built from the exported text alone.
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(text)) {
		t.Fatal("the exported text is not usable as a trust anchor")
	}
	issued, err := root.IssueLeaf("ze-plugin-hub", []string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("IssueLeaf: %v", err)
	}
	leaf, err := x509.ParseCertificate(issued.Certificate[0])
	if err != nil {
		t.Fatalf("parse issued leaf: %v", err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("a leaf this root issued does not validate against the exported anchor: %v", err)
	}
}

func TestExportRootRefusesWhenNoRootIsLoaded(t *testing.T) {
	loaded := currentRoot.Load()
	currentRoot.Store(nil)
	t.Cleanup(func() { currentRoot.Store(loaded) })

	resp, err := handleShowPKILocalCAPEM(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("export handler returned an error: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("export status = %v, want error when no root is loaded", resp.Status)
	}
	if resp.Data != nil {
		t.Fatalf("a refused export carries a payload: %v", resp.Data)
	}
	if !strings.Contains(resp.Error, "loaded no local certificate authority root") || !strings.HasSuffix(resp.Error, "fix: show doctor") {
		t.Fatalf("a refused export should explain the missing root and how to diagnose it: %s", resp.Error)
	}
}

// VALIDATES: an unavailable local CA export answers from the boot verdict.
// PREVENTS: trying to reopen private material on a daemon request.
func TestExportRootDiagnosesUnavailableSource(t *testing.T) {
	loaded := currentRoot.Load()
	currentRoot.Store(nil)
	t.Cleanup(func() { currentRoot.Store(loaded) })
	const path = "/test/selected-local-ca"
	source := testParseLocalCA(t, "location", path)
	t.Cleanup(PublishLocalCAObservation(source, nil, opererr.New(
		"the private key is missing", "the certificate remains intact", "restore the matching private key",
	)))
	resp, err := handleShowPKILocalCAPEM(nil, commandtest.Args())
	if err != nil || resp.Status != plugin.StatusError || resp.Data != nil {
		t.Fatalf("unavailable-source response = %+v, %v", resp, err)
	}
	if !strings.Contains(resp.Error, path) || !strings.Contains(resp.Error, "the private key is missing") {
		t.Fatalf("export lost the boot reason: %s", resp.Error)
	}
}

func TestExportRootRefusesAnUnexpectedArgument(t *testing.T) {
	store, _ := newRootStore(t)
	root, err := LoadOrGenerateRoot(store)
	if err != nil {
		t.Fatalf("LoadOrGenerateRoot: %v", err)
	}
	t.Cleanup(PublishLocalCARoot(root))

	resp, err := handleShowPKILocalCAPEM(nil, commandtest.Args("garbage"))
	if err != nil {
		t.Fatalf("export handler returned an error: %v", err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("export status = %v, want error for an undeclared token", resp.Status)
	}
	if !strings.Contains(resp.Error, "garbage") {
		t.Fatalf("the refusal does not name the token: %q", resp.Error)
	}
}

// TestShowPKICertBundlePEMRequiresConfirmAndPreservesOutput proves the
// bundle pem handler enforces confirm as defense-in-depth, preserves
// certificate-before-key PEM output when confirmed, leaves certificate-only
// pem unguarded, and registers the expected explicit-authz and audit metadata.
//
// VALIDATES: AC-3-bundle, AC-4, AC-5 at the PKI handler layer: calling
// handleShowPKICertificateBundlePEM without confirm returns an operator error
// with zero private-key material; a confirmed call returns the exact
// cert-before-PKCS#8-key PEM stream; handleShowPKICertificatePEM remains
// unguarded and certificate-only.
// PREVENTS: direct handler invocation bypassing the YANG confirm requirement
// or regressing certificate-only pem or confirmed bundle PEM formatting.
func TestShowPKICertBundlePEMRequiresConfirmAndPreservesOutput(t *testing.T) {
	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	t.Run("RPC registration declares explicit authz, not read-only, and audit action", func(t *testing.T) {
		var bundleReg, pemReg *plugindispatch.RPCRegistration
		rpcs := plugindispatch.AllBuiltinRPCs()
		for i := range rpcs {
			switch rpcs[i].WireMethod {
			case "ze-pki:show-certificate-bundle-pem":
				bundleReg = &rpcs[i]
			case "ze-pki:show-certificate-pem":
				pemReg = &rpcs[i]
			}
		}
		if bundleReg == nil {
			t.Fatal("ze-pki:show-certificate-bundle-pem not registered")
		}
		if !bundleReg.NotReadOnly {
			t.Error("bundle pem NotReadOnly = false, want true")
		}
		if !bundleReg.RequireExplicitAuthz {
			t.Error("bundle pem RequireExplicitAuthz = false, want true")
		}
		if bundleReg.AuditAction != audit.ActionPKIPrivateKeyExport {
			t.Errorf("bundle pem AuditAction = %q, want %q", bundleReg.AuditAction, audit.ActionPKIPrivateKeyExport)
		}
		if pemReg == nil {
			t.Fatal("ze-pki:show-certificate-pem not registered")
		}
		if pemReg.NotReadOnly || pemReg.RequireExplicitAuthz || pemReg.AuditAction != "" {
			t.Errorf("cert-only pem should remain unguarded: NotReadOnly=%v RequireExplicitAuthz=%v AuditAction=%q",
				pemReg.NotReadOnly, pemReg.RequireExplicitAuthz, pemReg.AuditAction)
		}
	})

	t.Run("missing confirm refuses with zero private-key bytes", func(t *testing.T) {
		resp, err := handleShowPKICertificateBundlePEM(nil, limitCertNameArgs("dev-1"))
		if err != nil {
			t.Fatalf("handleShowPKICertificateBundlePEM returned unexpected error: %v", err)
		}
		if resp == nil || resp.Status != plugin.StatusError {
			t.Fatalf("status = %v, want error when confirm is missing", resp)
		}
		if resp.Data != nil {
			t.Fatalf("refused response carried payload: %v", resp.Data)
		}
		if !strings.Contains(strings.ToLower(resp.Error), "confirm") {
			t.Errorf("refusal error %q does not name confirm", resp.Error)
		}
		if !strings.Contains(resp.Error, "fix: show pki certificate bundle pem confirm | limit name dev-1") {
			t.Errorf("refusal error %q does not give updated pipe limit fix", resp.Error)
		}
		if strings.Contains(resp.Error, pemBlockPrivateKey) {
			t.Errorf("refusal error leaked private-key marker: %q", resp.Error)
		}
	})

	t.Run("confirmed call returns certificate before PKCS#8 private key", func(t *testing.T) {
		defs := []command.ArgDef{
			commandtest.Must(command.NewFlagArg("confirm", command.ArgOptions{Mandatory: true})),
		}
		validated, valErr := command.ValidateArgs([]string{"confirm"}, defs, nil)
		if valErr != nil {
			t.Fatalf("ValidateArgs: %v", valErr)
		}
		validated = validated.WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyName, "dev-1"}},
		})
		resp, err := handleShowPKICertificateBundlePEM(nil, validated)
		if err != nil {
			t.Fatalf("handleShowPKICertificateBundlePEM: %v", err)
		}
		if resp == nil || resp.Status != plugin.StatusDone {
			t.Fatalf("status = %v (err %q), want done", resp.Status, resp.Error)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("payload type = %T, want plugin.Map", resp.Data)
		}
		pemText, ok := data[fieldPEM].(string)
		if !ok || pemText == "" {
			t.Fatalf("missing %s string in response: %v", fieldPEM, data)
		}
		certIdx := strings.Index(pemText, "BEGIN CERTIFICATE")
		keyIdx := strings.Index(pemText, "BEGIN PRIVATE KEY")
		if certIdx < 0 {
			t.Fatal("confirmed bundle missing certificate PEM block")
		}
		if keyIdx < 0 {
			t.Fatal("confirmed bundle missing private-key PEM block")
		}
		if certIdx > keyIdx {
			t.Error("certificate PEM block must precede private-key PEM block")
		}
	})

	t.Run("certificate-only pem remains unguarded and omits private key", func(t *testing.T) {
		resp, err := handleShowPKICertificatePEM(nil, limitCertNameArgs("dev-1"))
		if err != nil {
			t.Fatalf("handleShowPKICertificatePEM: %v", err)
		}
		if resp == nil || resp.Status != plugin.StatusDone {
			t.Fatalf("status = %v (err %q), want done", resp.Status, resp.Error)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("payload type = %T, want plugin.Map", resp.Data)
		}
		pemText, _ := data[fieldPEM].(string)
		if !strings.Contains(pemText, "BEGIN CERTIFICATE") {
			t.Error("cert-only pem missing certificate block")
		}
		if strings.Contains(pemText, pemBlockPrivateKey) {
			t.Error("cert-only pem must never contain a private key")
		}
	})
}

// TestClassKDisplayCommandsLimitByKey proves the four PKI certificate display
// commands declare `| limit name <name>`, keep mandatory `confirm` and explicit
// authorization metadata on bundle export, require `| limit name <name>`, and
// refuse retired `show pki certificate name <n>` path forms.
//
// VALIDATES: Class K nodes #7-#10 (`show pki certificate`, `pem`,
// `bundle pem confirm`, `fingerprint`).
// PREVENTS: losing the `confirm` / `NotReadOnly` / `RequireExplicitAuthz` /
// `ActionPKIPrivateKeyExport` security boundary, leaking `limit` onto sibling
// PKI commands, or accepting retired `name <n>` path tokens.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	converted := []string{
		cmdPKICertificate,
		cmdPKICertificatePEM,
		cmdPKICertificateBundlePEM,
		cmdPKICertificateFingerprint,
	}
	for _, path := range converted {
		filters := command.PipeFiltersForCommand(path)
		if len(filters) != 1 || filters[0].Name != pipeOpLimit || filters[0].Argument != command.ArgText || len(filters[0].Keys) != 1 || filters[0].Keys[0] != limitKeyName {
			t.Fatalf("PipeFiltersForCommand(%q) = %+v, want single limit(name) filter", path, filters)
		}
	}
	for _, sibling := range []string{"show pki certificates", "show pki local-ca pem"} {
		if filters := command.PipeFiltersForCommand(sibling); len(filters) != 0 {
			t.Fatalf("PipeFiltersForCommand(%q) = %+v, want none", sibling, filters)
		}
	}

	t.Run("YANG command tree removes name container and preserves confirm on bundle pem", func(t *testing.T) {
		schema, err := configyang.DefaultLoader()
		if err != nil {
			t.Fatalf("DefaultLoader: %v", err)
		}
		tree := configyang.BuildCommandTree(schema)
		if retired := command.FindNode(tree, []string{"show", "pki", "certificate", "name"}); retired != nil {
			t.Fatalf("retired show pki certificate name node still exists: %+v", retired)
		}
		for _, tc := range []struct {
			path     []string
			wire     string
			wantDefs int
		}{
			{[]string{"show", "pki", "certificate"}, "ze-pki:show-certificate", 0},
			{[]string{"show", "pki", "certificate", "pem"}, "ze-pki:show-certificate-pem", 0},
			{[]string{"show", "pki", "certificate", "bundle", "pem"}, "ze-pki:show-certificate-bundle-pem", 1},
			{[]string{"show", "pki", "certificate", "fingerprint"}, "ze-pki:show-certificate-fingerprint", 0},
		} {
			node := command.FindNode(tree, tc.path)
			if node == nil {
				t.Fatalf("missing command node %v", tc.path)
			}
			if node.WireMethod != tc.wire {
				t.Errorf("%v WireMethod = %q, want %q", tc.path, node.WireMethod, tc.wire)
			}
			if len(node.ArgDefs) != tc.wantDefs {
				t.Errorf("%v ArgDefs len = %d, want %d", tc.path, len(node.ArgDefs), tc.wantDefs)
			}
		}
		bundleNode := command.FindNode(tree, []string{"show", "pki", "certificate", "bundle", "pem"})
		if bundleNode.ArgDefs[0].Name() != flagConfirm || !bundleNode.ArgDefs[0].Mandatory() || bundleNode.ArgDefs[0].Kind() != command.ArgFlag {
			t.Fatalf("bundle pem ArgDefs[0] = %+v, want mandatory confirm flag", bundleNode.ArgDefs[0])
		}
	})

	cfg := testPKIConfig(t)
	if err := Load(cfg); err != nil {
		t.Fatalf("Load: %v", err)
	}

	t.Run("bare calls refuse with limit name fix", func(t *testing.T) {
		confirmDefs := []command.ArgDef{
			commandtest.Must(command.NewFlagArg(flagConfirm, command.ArgOptions{Mandatory: true})),
		}
		confirmedBare, err := command.ValidateArgs([]string{flagConfirm}, confirmDefs, nil)
		if err != nil {
			t.Fatalf("ValidateArgs(confirm): %v", err)
		}

		for _, tc := range []struct {
			name    string
			handler plugindispatch.Handler
			args    command.ValidatedArgs
			wantFix string
		}{
			{"detail", handleShowPKICertificate, commandtest.Args(), fixPKICertificate},
			{"pem", handleShowPKICertificatePEM, commandtest.Args(), fixPKICertificatePEM},
			{"bundle-pem-confirmed", handleShowPKICertificateBundlePEM, confirmedBare, fixPKICertificateBundlePEM},
			{"fingerprint", handleShowPKICertificateFingerprint, commandtest.Args(), fixPKICertificateFingerprint},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp, callErr := tc.handler(nil, tc.args)
				if callErr != nil {
					t.Fatalf("handler error: %v", callErr)
				}
				if resp.Status != plugin.StatusError {
					t.Fatalf("status = %v, want error", resp.Status)
				}
				if !strings.Contains(resp.Error, "fix: "+tc.wantFix) {
					t.Errorf("error %q missing fix %q", resp.Error, tc.wantFix)
				}
			})
		}
	})

	t.Run("retired name positional tokens are refused", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			handler plugindispatch.Handler
			tokens  []string
		}{
			{"detail", handleShowPKICertificate, []string{"name", "dev-1"}},
			{"pem", handleShowPKICertificatePEM, []string{"name", "dev-1"}},
			{"bundle-pem", handleShowPKICertificateBundlePEM, []string{"name", "dev-1"}},
			{"fingerprint", handleShowPKICertificateFingerprint, []string{"name", "dev-1"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp, callErr := tc.handler(nil, commandtest.Args(tc.tokens...))
				if callErr != nil {
					t.Fatalf("handler error: %v", callErr)
				}
				if resp.Status != plugin.StatusError {
					t.Fatalf("status = %v, want error for retired path tokens", resp.Status)
				}
			})
		}
	})

	t.Run("multiple limit name values are refused", func(t *testing.T) {
		multi := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyName, "dev-1"}},
			{Name: pipeOpLimit, Args: []string{limitKeyName, "test-ca"}},
		})
		resp, callErr := handleShowPKICertificate(nil, multi)
		if callErr != nil {
			t.Fatalf("handler error: %v", callErr)
		}
		if resp.Status != plugin.StatusError || !strings.Contains(resp.Error, "multiple certificate names") {
			t.Fatalf("multi limit response = %+v", resp)
		}
	})
}
