// Design: docs/architecture/appliance/self-update.md -- custom validator for system update-check trusted-key.
// Related: validators_register.go -- startup registration of YANG custom validators.

package config

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

const updateTrustedKeyFix = `set system update-check trusted-key "ecdsa-sha2-nistp384 <base64> [comment]"`

// UpdateTrustedKeyValidator validates each system update-check trusted-key
// entry as a single plain OpenSSH public key line (ecdsa-sha2-nistp384 or
// ssh-mldsa-87) without authorized_keys options. Any malformed line,
// multi-line value, or unsupported key type is refused.
func UpdateTrustedKeyValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("expected string for %s, got %T", path, value)
			}
			_, err := updatesig.ParsePublicKey(str)
			if err == nil {
				return nil
			}
			if keyTypeErr, ok := errors.AsType[*updatesig.UnsupportedKeyTypeError](err); ok {
				return opererr.New(
					path+" uses unsupported SSH key type "+keyTypeErr.KeyType,
					"Ze accepts only "+updatesig.SupportedKeyTypesSummary+" public keys for update verification",
					updateTrustedKeyFix,
				)
			}
			return opererr.Wrap(
				err,
				path+" is not a valid OpenSSH "+updatesig.SupportedKeyTypesSummary+" public key line",
				"trusted-key requires a single plain "+updatesig.SupportedKeyTypesSummary+" public key line without authorized_keys options",
				updateTrustedKeyFix,
			)
		},
	}
}
