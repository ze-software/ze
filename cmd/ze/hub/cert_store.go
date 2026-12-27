//go:build ze_lg || ze_web

// Design: docs/architecture/hub-architecture.md -- zefs-backed TLS certificate storage
//
// The build constraint is the DISJUNCTION of its two consumers'. service_web.go
// (ze_web) and service_lg.go (ze_lg) each build a blobCertStore for their
// listener's TLS material, and nothing else refers to it. A daemon with neither
// listener has no self-signed certificate to store.

package hub

import (
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/pkg/zefs"
)

// blobCertStore implements selfcert.CertStore backed by zefs blob storage.
// When certKey and keyKey are empty, it uses the default-instance web
// certificate keys (zefs.KeyWebCert / zefs.KeyWebKey).
type blobCertStore struct {
	store   storage.Storage
	certKey string
	keyKey  string
}

func (s *blobCertStore) certPath() string {
	if s.certKey != "" {
		return s.certKey
	}
	return zefs.KeyWebCert.Pattern
}

func (s *blobCertStore) keyPath() string {
	if s.keyKey != "" {
		return s.keyKey
	}
	return zefs.KeyWebKey.Pattern
}

func (s *blobCertStore) ReadCert() ([]byte, error) { return s.store.ReadFile(s.certPath()) }
func (s *blobCertStore) ReadKey() ([]byte, error)  { return s.store.ReadFile(s.keyPath()) }
func (s *blobCertStore) WriteCert(data []byte) error {
	return s.store.WriteFile(s.certPath(), data, 0o600)
}
func (s *blobCertStore) WriteKey(data []byte) error {
	return s.store.WriteFile(s.keyPath(), data, 0o600)
}
func (s *blobCertStore) Exists() bool {
	return s.store.Exists(s.certPath()) && s.store.Exists(s.keyPath())
}

// blobCertStoreForScope returns the zefs-backed self-signed certificate store
// for scope. The default network instance keeps zefs.KeyWebCert / KeyWebKey so
// existing router certificates do not rotate; each named network instance keeps
// its own pair under zefs.KeyWebInstanceCert / KeyWebInstanceKey.
func blobCertStoreForScope(store storage.Storage, scope networkinstance.Scope) selfcert.CertStore {
	if store == nil {
		return nil
	}
	if scope.IsDefault() {
		return &blobCertStore{store: store}
	}
	return &blobCertStore{
		store:   store,
		certKey: zefs.KeyWebInstanceCert.Key(scope.Name()),
		keyKey:  zefs.KeyWebInstanceKey.Key(scope.Name()),
	}
}
