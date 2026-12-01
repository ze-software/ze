// Design: docs/architecture/api/process-protocol.md -- transaction-scoped restore state reads.

package zefs

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

const filterRestoreViewPrefix = "meta/filter-restore-view"

// keyFilterRestoreView is a transport-only key, served by the plugin server.
// Values never reside in this namespace. The server checks each read against
// the original record's grants and bound.
var keyFilterRestoreView = MustRegister(KeyEntry{
	Pattern: filterRestoreViewPrefix + "/{transaction}/{digest}", Description: "Transaction-scoped view of one saved filter record",
	Private: true, ValueMax: IRRDatasetValueMax,
})

var keyFilterRestoreKeys = MustRegister(KeyEntry{
	Pattern: filterRestoreViewPrefix + "/{transaction}/keys/{page}", Description: "Page of captured original keys visible to a restore owner", Private: true,
})

// FilterRestoreKeysPage names one page of a restore owner's captured key list.
func FilterRestoreKeysPage(txID string, page int) string {
	return keyFilterRestoreKeys.Key(txID, strconv.Itoa(page))
}

// ParseFilterRestoreKeysPage interprets the transaction and page number.
func ParseFilterRestoreKeysPage(key string) (txID string, page int, ok bool) {
	reference, scoped := strings.CutPrefix(key, filterRestoreViewPrefix+"/")
	if !scoped {
		return "", 0, false
	}
	txID, rawPage, present := strings.Cut(reference, "/keys/")
	if !present {
		return "", 0, false
	}
	if txID == "" {
		return "", 0, false
	}
	if strings.Contains(txID, "/") {
		return "", 0, false
	}
	page, err := strconv.Atoi(rawPage)
	if err != nil {
		return "", 0, false
	}
	if page < 0 {
		return "", 0, false
	}
	if strconv.Itoa(page) != rawPage {
		return "", 0, false
	}
	return txID, page, true
}

// FilterRestoreViewKey names a captured state record within a reload. It fits
// the RPC key bound even when original is itself a maximum-size key.
func FilterRestoreViewKey(transactionID, original string) string {
	digest := sha256.Sum256([]byte(original))
	return keyFilterRestoreView.Key(transactionID, hex.EncodeToString(digest[:]))
}

// IsFilterRestoreViewKey reports whether a request uses the reserved virtual
// namespace, including its root and malformed references within it.
func IsFilterRestoreViewKey(key string) bool {
	return key == filterRestoreViewPrefix || strings.HasPrefix(key, filterRestoreViewPrefix+"/")
}

// ParseFilterRestoreViewKey returns a view's transaction and original key
// digest. Malformed references never reach the underlying state store.
func ParseFilterRestoreViewKey(key string) (transactionID, digest string, ok bool) {
	reference, scoped := strings.CutPrefix(key, filterRestoreViewPrefix+"/")
	if !scoped {
		return "", "", false
	}
	transactionID, digest, ok = strings.Cut(reference, "/")
	if !ok {
		return "", "", false
	}
	if transactionID == "" {
		return "", "", false
	}
	if len(digest) != 2*sha256.Size {
		return "", "", false
	}
	if strings.ToLower(digest) != digest {
		return "", "", false
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", "", false
	}
	return transactionID, digest, true
}
