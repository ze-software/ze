// Design: docs/architecture/pki/pki-store.md -- local CA source, validation, and issuance.
package pki

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-5 -- the same inline issuer loads from brace, set, and set-meta
// configuration, survives authored serialization, and signs usable TLS.
// PREVENTS: private PEM or its encoded spelling reaching the config display.
func TestInlineLocalCAConfigRoundTrip(t *testing.T) {
	template := testLocalCATemplate()
	template.Subject = pkix.Name{CommonName: "ze-plugin-hub", Organization: []string{"Configured CA"}}
	cert, key := testLocalCAPair(t, template)
	bundle := string(cert) + string(key)
	quoted := config.QuoteIfNeeded(bundle)
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	meta := config.NewMetaTree()
	meta.GetOrCreateContainer("pki").GetOrCreateContainer("local-ca").SetEntry("blob", config.MetaEntry{User: "operator"})
	for _, tc := range []struct {
		name      string
		input     string
		format    config.ConfigFormat
		serialize func(*config.Tree, *config.Schema) string
	}{
		{
			name: "brace", format: config.FormatHierarchical, serialize: config.Serialize,
			input: "pki { local-ca { type blob; blob " + quoted + "; } }\n",
		},
		{
			name: "set", format: config.FormatSet, serialize: config.SerializeSet,
			input: "set pki local-ca type blob\nset pki local-ca blob " + quoted + "\n",
		},
		{
			name: "set-meta", format: config.FormatSetMeta,
			input: "set pki local-ca type blob\n#operator set pki local-ca blob " + quoted + "\n",
			serialize: func(tree *config.Tree, schema *config.Schema) string {
				return config.SerializeSetWithMeta(tree, meta, schema)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if config.DetectFormat(tc.input) != tc.format {
				t.Fatal("the fixture does not select the requested config parser")
			}
			initial, source := testReadInlineLocalCA(t, tc.input)
			shown := tc.serialize(config.MaskSecrets(initial, schema), schema)
			if !strings.Contains(shown, config.SecretDataPlaceholder) || strings.Contains(shown, "-----BEGIN ") || strings.Contains(shown, "$9$") {
				t.Fatal("config display did not mask the local CA bundle")
			}
			saved := tc.serialize(initial, schema)
			if config.DetectFormat(saved) != tc.format || !strings.Contains(saved, "$9$") || strings.Contains(saved, "-----BEGIN ") {
				t.Fatal("authored serialization did not preserve the format and encode the local CA bundle")
			}
			roundTrip, reloaded := testReadInlineLocalCA(t, saved)
			if !reloaded.Equal(source) {
				t.Fatal("authored serialization changed the selected issuer")
			}
			value, found := roundTrip.GetContainer("pki").GetContainer("local-ca").Get("blob")
			if !found || value != bundle {
				t.Fatal("the saved declaration did not round-trip the exact bundle")
			}
			inspection, err := reloaded.Inspect(nil)
			if err != nil {
				t.Fatal(err)
			}
			root, err := inspection.Activate()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(PublishLocalCARoot(root))
			export, ok := exportedRoot(t, nil)[fieldPEM].(string)
			if !ok || export != string(cert) {
				t.Fatal("the public export differs from the inline certificate")
			}
			testInlineLocalCAHandshake(t, root, export)
		})
	}
}

func testReadInlineLocalCA(t *testing.T, input string) (*config.Tree, LocalCASource) {
	t.Helper()
	first, err := config.FirstPass(input, "router.conf", nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := config.ReadConfig(input, "router.conf", nil)
	if err != nil {
		t.Fatal(err)
	}
	early, err := ParseLocalCASource(first.EarlyConfig())
	if err != nil {
		t.Fatal(err)
	}
	full, err := ParseLocalCASource(loaded.Tree)
	if err != nil {
		t.Fatal(err)
	}
	if !full.UsesInline() || !full.Equal(early) {
		t.Fatal("the early and full loaders did not select the same inline CA")
	}
	return loaded.Tree, full
}

func testInlineLocalCAHandshake(t *testing.T, root *Root, export string) {
	t.Helper()
	const hostname = "ze.example.net"
	issued, err := root.IssueLeaf("ze-plugin-hub", []string{hostname})
	if err != nil {
		t.Fatal(err)
	}
	anchors := x509.NewCertPool()
	if !anchors.AppendCertsFromPEM([]byte(export)) {
		t.Fatal("the exported certificate cannot supply a TLS trust anchor")
	}
	clientEnd, serverEnd := net.Pipe()
	defer clientEnd.Close() //nolint:errcheck // close the test connection
	defer serverEnd.Close() //nolint:errcheck // close the test connection
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := tls.Server(serverEnd, &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{issued}, SessionTicketsDisabled: true,
	})
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.HandshakeContext(ctx) }()
	client := tls.Client(clientEnd, &tls.Config{MinVersion: tls.VersionTLS13, ServerName: hostname, RootCAs: anchors})
	if err := client.HandshakeContext(ctx); err != nil {
		t.Fatalf("TLS client refused the selected issuer: %v", err)
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("TLS server handshake: %v", err)
	}
}

// VALIDATES: an explicit CA and a generated leaf cannot share a prepared DN.
// PREVENTS: refusing distinct DNs that contain the same common name.
func TestConfiguredLocalCAIssuerName(t *testing.T) {
	for _, tc := range []struct {
		name      string
		subject   pkix.Name
		collision bool
	}{
		{name: "same DN", subject: pkix.Name{CommonName: " PLUGIN  HUB "}, collision: true},
		{name: "distinct DN", subject: pkix.Name{CommonName: " PLUGIN  HUB ", Organization: []string{"Test"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			template := testLocalCATemplate()
			template.Subject = tc.subject
			certPEM, keyPEM := testLocalCAPair(t, template)
			root, err := parseRootMaterial(certPEM, keyPEM)
			if err != nil {
				t.Fatal(err)
			}
			root, err = explicitLocalCA(root)
			if err != nil {
				t.Fatal(err)
			}
			_, err = root.IssueLeaf("plugin hub", []string{"127.0.0.1"})
			if tc.collision {
				if !errors.Is(err, ErrIssueLeafNamesTheRoot) {
					t.Fatalf("same issuer and leaf DN returned %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("different issuer and leaf DNs: %v", err)
			}
		})
	}
}

// VALIDATES: explicit issuers can sign valid TLS leaves only within their constraints.
// PREVENTS: starting a listener with an explicit issuer its clients cannot verify.
func TestConfiguredLocalCAIssuerProfile(t *testing.T) {
	for _, tc := range []struct {
		name             string
		alter            func(*x509.Certificate)
		wantIssueError   bool
		wantInspectError bool
	}{
		{name: "usable"},
		{name: "signing usage absent", alter: func(cert *x509.Certificate) {
			cert.KeyUsage = x509.KeyUsageDigitalSignature
		}, wantInspectError: true},
		{name: "expired", alter: func(cert *x509.Certificate) {
			cert.NotAfter = time.Now().Add(-time.Minute)
		}, wantInspectError: true},
		{name: "not yet valid", alter: func(cert *x509.Certificate) {
			cert.NotBefore = time.Now().Add(time.Minute)
		}, wantInspectError: true},
		{name: "unknown critical extension", alter: func(cert *x509.Certificate) {
			cert.ExtraExtensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: []byte{5, 0}}}
		}, wantInspectError: true},
		{name: "extended usage rejects TLS server", alter: func(cert *x509.Certificate) {
			cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}, wantIssueError: true},
		{name: "name constraint rejects listener", alter: func(cert *x509.Certificate) {
			cert.PermittedDNSDomains = []string{"example.org"}
		}, wantIssueError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			template := testLocalCATemplate()
			if tc.alter != nil {
				tc.alter(template)
			}
			certPEM, keyPEM := testLocalCAPair(t, template)
			source := testParseLocalCA(t, "blob", string(certPEM)+string(keyPEM))
			inspection, err := source.Inspect(nil)
			if tc.wantInspectError {
				if err == nil {
					t.Fatal("invalid issuer passed inspection")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			root := inspection.Root()
			if root == nil {
				t.Fatal("inline CA was absent")
			}
			material, err := root.IssueLeaf("listener", []string{"ze.example.net"})
			if tc.wantIssueError {
				if err == nil {
					t.Fatal("unusable TLS material was issued")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			leaf, err := x509.ParseCertificate(material.Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			pool := x509.NewCertPool()
			pool.AddCert(root.Certificate())
			if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "ze.example.net"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// VALIDATES: AC-1 -- startup from a different working directory and import of a
// ZeFS backup both keep the same persistent signing pair.
// PREVENTS: the daemon generating a loose CA or replacing portable trust.
func TestLocalCADefaultPersistsAcrossWorkingDirectories(t *testing.T) {
	source, err := ParseLocalCASource(config.NewTree())
	if err != nil {
		t.Fatal(err)
	}
	store, path := newRootStore(t)
	var first *Root
	if !t.Run("generate", func(t *testing.T) {
		t.Chdir(t.TempDir())
		inspection, err := source.Inspect(store)
		if err != nil {
			t.Fatal(err)
		}
		if inspection.Root() != nil || inspection.Ephemeral() {
			t.Fatal("a new owned store should require persistent first generation")
		}
		first, err = inspection.Activate()
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			t.Fatal("first activation returned no persistent CA")
		}
		testNoLooseLocalCA(t)
	}) {
		return
	}
	artifact := filepath.Join(t.TempDir(), "ca-backup.zefs")
	if _, err := storage.Backup(store, artifact, false, zefs.Spare(0)); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	importDir := t.TempDir()
	for _, tc := range []struct {
		name string
		open func() (storage.Storage, error)
	}{
		{name: "reopen", open: func() (storage.Storage, error) { return storage.Open(filepath.Dir(path)) }},
		{name: "import", open: func() (storage.Storage, error) { return storage.ImportBlob(artifact, importDir) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			opened, err := tc.open()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := opened.Close(); err != nil {
					t.Error(err)
				}
			})
			inspection, err := source.Inspect(opened)
			if err != nil {
				t.Fatal(err)
			}
			if inspection.Root() == nil || inspection.Ephemeral() {
				t.Fatal("the selected store lost the existing signing pair")
			}
			root, err := inspection.Activate()
			if err != nil {
				t.Fatal(err)
			}
			if root == nil || !bytes.Equal(first.Certificate().Raw, root.Certificate().Raw) {
				t.Fatal("the persistent CA changed")
			}
			testNoLooseLocalCA(t)
			testInlineLocalCAHandshake(t, root, string(first.CertificatePEM()))
		})
	}
}

// VALIDATES: AC-2 and AC-8 -- the default storeless source creates independent
// ephemeral issuers and guards first generation against a historical CA entry.
// PREVENTS: storeless startup making loose material or replacing legacy trust.
func TestLocalCAStorelessStartUsesNewIssuer(t *testing.T) {
	t.Chdir(t.TempDir())
	source, err := ParseLocalCASource(config.NewTree())
	if err != nil {
		t.Fatal(err)
	}
	var issuers [2]*Root
	for i := range issuers {
		inspection, err := source.Inspect(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !inspection.Ephemeral() || inspection.Root() != nil {
			t.Fatal("the default source without a store should require ephemeral generation")
		}
		issuers[i], err = inspection.Activate()
		if err != nil {
			t.Fatal(err)
		}
		if issuers[i] == nil {
			t.Fatal("storeless activation returned no ephemeral CA")
		}
		testNoLooseLocalCA(t)
	}
	if bytes.Equal(issuers[0].Certificate().Raw, issuers[1].Certificate().Raw) {
		t.Fatal("independent storeless starts used the same CA")
	}
	testInlineLocalCAHandshake(t, issuers[0], string(issuers[0].CertificatePEM()))
	if err := os.MkdirAll("meta/ca", 0o700); err != nil {
		t.Fatal(err)
	}
	const legacyName = "meta/ca/cert"
	original := issuers[0].CertificatePEM()
	if err := os.WriteFile(legacyName, original, 0o600); err != nil {
		t.Fatal(err)
	}
	guarded, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guarded.Activate(); !errors.Is(err, ErrLegacyLocalCA) || !strings.Contains(err.Error(), legacyName) {
		t.Fatalf("storeless generation with a historical CA should name that path: %v", err)
	}
	if got, err := os.ReadFile(legacyName); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("storeless generation changed the historical certificate: %v", err)
	}
	if _, err := os.Lstat("meta/ca/key"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("storeless generation created a historical key: %v", err)
	}
}

func testNoLooseLocalCA(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat("meta/ca"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("local CA activation created a CA directory in the working directory: %v", err)
	}
}

// VALIDATES: existing stored roots never take the initial-generation path.
// PREVENTS: a leftover loose CA file either replacing or blocking the selected CA.
func TestLocalCASelectedSourceLifecycle(t *testing.T) {
	t.Chdir(t.TempDir())
	store, _ := newRootStore(t)
	source, err := ParseLocalCASource(config.NewTree())
	if err != nil {
		t.Fatal(err)
	}
	empty, err := source.Inspect(store)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Root() != nil || empty.Ephemeral() {
		t.Fatal("empty live store should need persistent generation")
	}
	if err := os.MkdirAll("meta/ca", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("meta/ca/key", []byte("historical test material"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Activate(); err == nil || !strings.Contains(err.Error(), "meta/ca/key") {
		t.Fatalf("legacy file did not block generation: %v", err)
	}
	if _, err := store.ReadFile(zefs.KeyCAKey.Pattern); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("generation changed the persistent store: %v", err)
	}
	certPEM, keyPEM := testLocalCAPair(t, testLocalCATemplate())
	if err := store.WriteFile(zefs.KeyCACert.Pattern, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(zefs.KeyCAKey.Pattern, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := source.Inspect(store)
	if err != nil {
		t.Fatal(err)
	}
	root, err := loaded.Activate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(root.CertificatePEM(), certPEM) {
		t.Fatal("the stored CA was not retained")
	}
	if after, err := os.ReadFile("meta/ca/key"); err != nil || string(after) != "historical test material" {
		t.Fatalf("legacy file was affected: %v", err)
	}
}

// VALIDATES: explicit source validation rejects conflicting or hidden values.
// PREVENTS: a malformed declaration falling back to the live store or echoing inline data.
func TestLocalCAExplicitSourceRequired(t *testing.T) {
	for _, build := range []func(*config.Tree){
		func(pki *config.Tree) { pki.Set("local-ca", "private-input-sentinel") },
		func(pki *config.Tree) { pki.GetOrCreateContainer("local-ca").Set("blob", "private-input-sentinel") },
		func(pki *config.Tree) {
			ca := pki.GetOrCreateContainer("local-ca")
			ca.Set("type", "location")
			ca.Set("location", filepath.Join(t.TempDir(), "ca"))
			ca.Set("blob", "private-input-sentinel")
		},
		func(pki *config.Tree) {
			ca := pki.GetOrCreateContainer("local-ca")
			ca.Set("type", "blob")
			ca.Set("blob", "private-input-sentinel")
		},
	} {
		tree := config.NewTree()
		build(tree.GetOrCreateContainer("pki"))
		_, err := ParseLocalCASource(tree)
		if err == nil || !strings.Contains(err.Error(), "pki local-ca") {
			t.Fatalf("explicit source did not return a usable error: %v", err)
		}
		if strings.Contains(err.Error(), "private-input-sentinel") {
			t.Fatal("local CA validation exposed private input")
		}
	}
}

func testParseLocalCA(t *testing.T, kind, value string) LocalCASource {
	t.Helper()
	tree := config.NewTree()
	ca := tree.GetOrCreateContainer("pki").GetOrCreateContainer("local-ca")
	ca.Set("type", kind)
	ca.Set(kind, value)
	source, err := ParseLocalCASource(tree)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func testLocalCATemplate() *x509.Certificate {
	now := time.Now()
	return &x509.Certificate{
		SerialNumber:          big.NewInt(41),
		Subject:               pkix.Name{CommonName: "Configured CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
}

func testLocalCAPair(t *testing.T, template *x509.Certificate) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: cert}),
		pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER})
}
