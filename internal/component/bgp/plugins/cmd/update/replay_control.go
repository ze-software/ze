// Design: docs/architecture/api/process-protocol.md -- session-bound replay transaction controls.
// Related: update_text.go -- DispatchNLRIGroups, which routes validated replay controls.
// Related: replay_input.go -- pre-policy export input decoding beside replay controls.
package update

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	replayActionTokenRenew  = "renew"
	replayActionTokenOffer  = "offer"
	replayActionTokenCommit = "commit"
	replayActionTokenStatus = "status"
	replayActionTokenCancel = "cancel"
	replayActionTokenAck    = "ack"

	replayDenialReceiptMaxBytes = 1024
	replayDigestMaxHexLen       = 128
	replayCandidateMaxBytes     = 65535 - 19
	replayKeyNLRIMaxBytes       = 4096
	replayExcludedOwnerMaxBytes = 256
	replayStaleLevelMax         = 3
)

func hasReplayActionMeta(meta map[string]any) bool {
	if meta == nil {
		return false
	}
	_, ok := meta[bgptypes.ReplayActionMeta]
	return ok
}

// replayControlFromMeta strictly validates session-bound replay transaction
// controls before any route side effects occur. Unknown actions, malformed
// decimal strings, non-canonical hex, ambiguous authority, missing required
// fields, or oversized payloads fail closed.
func replayControlFromMeta(meta map[string]any, sentOwnerMessage uint64, groups []bgptypes.NLRIGroup) (bgptypes.ReplayControl, error) {
	if meta == nil {
		return bgptypes.ReplayControl{}, nil
	}
	rawAction, present := meta[bgptypes.ReplayActionMeta]
	// refuse-by-default: guards DispatchNLRIGroups -- absent replay-action means an ordinary update-route command; stray replay-* keys are refused below
	if !present {
		for _, key := range [...]string{
			bgptypes.ReplayTxMeta,
			bgptypes.ReplayCutMeta,
			bgptypes.ReplayDenialReceiptMeta,
			bgptypes.ReplayDigestMeta,
			bgptypes.ReplayCandidateMeta,
			bgptypes.ReplayFamilyMeta,
			bgptypes.ReplayKeyNLRIMeta,
			bgptypes.ReplayStaleLevelMeta,
			bgptypes.ReplayExcludedOwnerMeta,
			bgptypes.ReplayConfiguredKeyMeta,
			bgptypes.ReplayLeaveToElectionMeta,
		} {
			if _, exists := meta[key]; exists {
				return bgptypes.ReplayControl{}, errors.New(key + " requires replay-action")
			}
		}
		return bgptypes.ReplayControl{}, nil
	}
	actionText, ok := rawAction.(string)
	if !ok {
		return bgptypes.ReplayControl{}, errors.New("replay-action must be a string")
	}
	action, ok := parseReplayAction(actionText)
	if !ok {
		return bgptypes.ReplayControl{}, fmt.Errorf("unknown replay-action %q; valid: renew, offer, commit, status, cancel, ack", actionText)
	}
	ctrl := bgptypes.ReplayControl{Action: action}

	txID, hasTx, err := replayMetaUint64(meta, bgptypes.ReplayTxMeta)
	if err != nil {
		return bgptypes.ReplayControl{}, err
	}
	if !hasTx {
		return bgptypes.ReplayControl{}, errors.New("replay-action requires a nonzero decimal replay-tx")
	}
	if txID == 0 {
		return bgptypes.ReplayControl{}, errors.New("replay-action requires a nonzero decimal replay-tx")
	}
	ctrl.TxID = txID

	cut, hasCut, err := replayMetaUint64(meta, bgptypes.ReplayCutMeta)
	if err != nil {
		return bgptypes.ReplayControl{}, err
	}
	ctrl.Cut, ctrl.HasCut = cut, hasCut

	if rawReceipt, exists := meta[bgptypes.ReplayDenialReceiptMeta]; exists {
		receipt, valid := rawReceipt.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-denial-receipt must be a nonempty string")
		}
		if receipt == "" {
			return bgptypes.ReplayControl{}, errors.New("replay-denial-receipt must be a nonempty string")
		}
		if len(receipt) > replayDenialReceiptMaxBytes {
			return bgptypes.ReplayControl{}, errors.New("replay-denial-receipt exceeds maximum length")
		}
		ctrl.DenialReceipt = receipt
	}

	if rawDigest, exists := meta[bgptypes.ReplayDigestMeta]; exists {
		digest, valid := rawDigest.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-digest must be a nonempty lowercase hex string")
		}
		if digest == "" {
			return bgptypes.ReplayControl{}, errors.New("replay-digest must be a nonempty lowercase hex string")
		}
		if len(digest) > replayDigestMaxHexLen {
			return bgptypes.ReplayControl{}, errors.New("replay-digest exceeds maximum length")
		}
		if !isCanonicalLowerHex(digest) {
			return bgptypes.ReplayControl{}, errors.New("replay-digest must be canonical even-length lowercase hex")
		}
		ctrl.Digest = digest
	}

	if rawCand, exists := meta[bgptypes.ReplayCandidateMeta]; exists {
		candHex, valid := rawCand.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate must be a nonempty canonical lowercase hex string")
		}
		if candHex == "" {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate must be a nonempty canonical lowercase hex string")
		}
		if len(candHex) > 2*replayCandidateMaxBytes {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate exceeds maximum UPDATE size")
		}
		if len(candHex) > 2*rpc.MaxMessageSize {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate exceeds maximum UPDATE size")
		}
		if !isCanonicalLowerHex(candHex) {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate must be canonical even-length lowercase hex")
		}
		decoded, decErr := hex.DecodeString(candHex)
		if decErr != nil {
			return bgptypes.ReplayControl{}, fmt.Errorf("replay-candidate: %w", decErr)
		}
		if len(decoded) > replayCandidateMaxBytes {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate exceeds maximum UPDATE size")
		}
		if len(decoded) > rpc.MaxMessageSize {
			return bgptypes.ReplayControl{}, errors.New("replay-candidate exceeds maximum UPDATE size")
		}
		ctrl.Candidate = decoded
	}

	if rawFam, exists := meta[bgptypes.ReplayFamilyMeta]; exists {
		famStr, valid := rawFam.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-family must be a registered family string")
		}
		if famStr == "" {
			return bgptypes.ReplayControl{}, errors.New("replay-family must be a registered family string")
		}
		fam, found := family.LookupFamily(famStr)
		if !found {
			return bgptypes.ReplayControl{}, fmt.Errorf("replay-family %q is not a registered address family", famStr)
		}
		ctrl.Family = fam
		ctrl.HasFamily = true
	}

	if rawKey, exists := meta[bgptypes.ReplayKeyNLRIMeta]; exists {
		keyHex, valid := rawKey.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-key-nlri must be a nonempty canonical lowercase hex string")
		}
		if keyHex == "" {
			return bgptypes.ReplayControl{}, errors.New("replay-key-nlri must be a nonempty canonical lowercase hex string")
		}
		if len(keyHex) > 2*replayKeyNLRIMaxBytes {
			return bgptypes.ReplayControl{}, errors.New("replay-key-nlri exceeds maximum length")
		}
		if !isCanonicalLowerHex(keyHex) {
			return bgptypes.ReplayControl{}, errors.New("replay-key-nlri must be canonical even-length lowercase hex")
		}
		decoded, decErr := hex.DecodeString(keyHex)
		if decErr != nil {
			return bgptypes.ReplayControl{}, fmt.Errorf("replay-key-nlri: %w", decErr)
		}
		ctrl.KeyNLRI = decoded
	}

	if rawStale, exists := meta[bgptypes.ReplayStaleLevelMeta]; exists {
		level, valid := parseReplayStaleLevel(rawStale)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-stale-level must be an integer 0..3")
		}
		ctrl.StaleLevel = level
	}

	if rawExcluded, exists := meta[bgptypes.ReplayExcludedOwnerMeta]; exists {
		excluded, valid := rawExcluded.(string)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-excluded-owner must be a string")
		}
		if len(excluded) > replayExcludedOwnerMaxBytes {
			return bgptypes.ReplayControl{}, errors.New("replay-excluded-owner exceeds maximum length")
		}
		ctrl.ExcludedOwner = excluded
	}

	if rawCfg, exists := meta[bgptypes.ReplayConfiguredKeyMeta]; exists {
		cfg, valid := rawCfg.(bool)
		if !valid {
			return bgptypes.ReplayControl{}, errors.New("replay-configured-key must be a boolean")
		}
		ctrl.ConfiguredKey = cfg
	}

	if rawLeave, exists := meta[bgptypes.ReplayLeaveToElectionMeta]; exists {
		if rawLeave != any(true) {
			return bgptypes.ReplayControl{}, errors.New("replay-leave-to-election must be the boolean true")
		}
		ctrl.LeaveToElection = true
	}

	if err := validateReplayControlShape(&ctrl, sentOwnerMessage, groups); err != nil {
		return bgptypes.ReplayControl{}, err
	}
	return ctrl, nil
}

func validateReplayControlShape(ctrl *bgptypes.ReplayControl, sentOwnerMessage uint64, groups []bgptypes.NLRIGroup) error {
	if sentOwnerMessage != 0 && ctrl.DenialReceipt != "" {
		return errors.New("ambiguous replay authority: cannot specify both sent-owner-message and replay-denial-receipt")
	}
	if ctrl.LeaveToElection {
		// An election decides over a route the destination holds.
		if ctrl.Action != bgptypes.ReplayActionOffer {
			return errors.New("replay-leave-to-election is accepted only on replay-action offer")
		}
		if sentOwnerMessage == 0 {
			return errors.New("replay-leave-to-election requires sent-owner-message")
		}
	}
	// Open wire enum: closed ReplayAction values parsed above.
	switch ctrl.Action {
	case bgptypes.ReplayActionOffer:
		if len(ctrl.Candidate) != 0 {
			return errors.New("replay-action offer cannot carry replay-candidate")
		}
		if ctrl.Digest != "" {
			return errors.New("replay-action offer cannot carry replay-digest")
		}
		if sentOwnerMessage == 0 && ctrl.DenialReceipt == "" {
			return errors.New("replay-action offer requires sent-owner-message or replay-denial-receipt")
		}
		if ctrl.DenialReceipt != "" && !ctrl.HasCut {
			return errors.New("replay-action offer with replay-denial-receipt requires replay-cut")
		}
		if len(groups) != 1 {
			return errors.New("replay-action offer must carry exactly one announced NLRI and no withdrawals")
		}
		if len(groups[0].Announce) != 1 {
			return errors.New("replay-action offer must carry exactly one announced NLRI and no withdrawals")
		}
		if len(groups[0].Withdraw) != 0 {
			return errors.New("replay-action offer must carry exactly one announced NLRI and no withdrawals")
		}
		return nil

	case bgptypes.ReplayActionCommit:
		if sentOwnerMessage != 0 {
			return errors.New("replay-action commit cannot carry sent-owner-message")
		}
		if ctrl.DenialReceipt != "" {
			return errors.New("replay-action commit cannot carry replay-denial-receipt")
		}
		if !ctrl.HasCut {
			return errors.New("replay-action commit requires replay-cut")
		}
		if ctrl.Digest == "" {
			return errors.New("replay-action commit requires replay-digest")
		}
		if len(ctrl.Candidate) == 0 {
			return errors.New("replay-action commit requires replay-candidate")
		}
		if len(groups) != 0 {
			return errors.New("replay-action commit cannot carry route NLRI groups")
		}
		return nil

	case bgptypes.ReplayActionRenew:
		if sentOwnerMessage != 0 {
			return errors.New("replay-action renew cannot carry sent-owner-message")
		}
		if ctrl.DenialReceipt != "" {
			return errors.New("replay-action renew cannot carry replay-denial-receipt")
		}
		if len(ctrl.Candidate) != 0 {
			return errors.New("replay-action renew cannot carry replay-candidate")
		}
		if ctrl.Digest != "" {
			return errors.New("replay-action renew cannot carry replay-digest")
		}
		if !ctrl.HasFamily {
			return errors.New("replay-action renew requires replay-family and replay-key-nlri")
		}
		if len(ctrl.KeyNLRI) == 0 {
			return errors.New("replay-action renew requires replay-family and replay-key-nlri")
		}
		if len(groups) != 0 {
			return errors.New("replay-action renew cannot carry route NLRI groups")
		}
		return nil

	case bgptypes.ReplayActionStatus, bgptypes.ReplayActionCancel, bgptypes.ReplayActionAck:
		if sentOwnerMessage != 0 {
			return errors.New("replay-action control cannot carry sent-owner-message")
		}
		if ctrl.DenialReceipt != "" {
			return errors.New("replay-action control cannot carry replay-denial-receipt")
		}
		if len(ctrl.Candidate) != 0 {
			return errors.New("replay-action control cannot carry replay-candidate")
		}
		if len(groups) != 0 {
			return errors.New("replay-action control cannot carry route NLRI groups")
		}
		return nil

	case bgptypes.ReplayActionNone:
		return nil
	default:
		return errors.New("unknown replay-action")
	}
}

func parseReplayAction(token string) (bgptypes.ReplayAction, bool) {
	switch token {
	case replayActionTokenRenew:
		return bgptypes.ReplayActionRenew, true
	case replayActionTokenOffer:
		return bgptypes.ReplayActionOffer, true
	case replayActionTokenCommit:
		return bgptypes.ReplayActionCommit, true
	case replayActionTokenStatus:
		return bgptypes.ReplayActionStatus, true
	case replayActionTokenCancel:
		return bgptypes.ReplayActionCancel, true
	case replayActionTokenAck:
		return bgptypes.ReplayActionAck, true
	default:
		return bgptypes.ReplayActionNone, false
	}
}

func replayMetaUint64(meta map[string]any, key string) (uint64, bool, error) {
	raw, exists := meta[key]
	if !exists {
		return 0, false, nil
	}
	text, ok := raw.(string)
	if !ok {
		return 0, false, errors.New(key + " must be a lossless decimal string")
	}
	val, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("%s: %w", key, err)
	}
	return val, true, nil
}

func parseReplayStaleLevel(raw any) (uint8, bool) {
	switch v := raw.(type) {
	case uint8:
		return v, v <= replayStaleLevelMax
	case int:
		return uint8(v), v >= 0 && v <= replayStaleLevelMax //nolint:gosec // bounded by range check
	case float64:
		if v < 0 {
			return 0, false
		}
		if v > replayStaleLevelMax {
			return 0, false
		}
		if v != float64(uint8(v)) {
			return 0, false
		}
		return uint8(v), true
	case string:
		val, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return 0, false
		}
		if val > replayStaleLevelMax {
			return 0, false
		}
		return uint8(val), true
	default:
		return 0, false
	}
}

func isCanonicalLowerHex(s string) bool {
	if s == "" {
		return false
	}
	if len(s)%2 != 0 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLower := c >= 'a' && c <= 'f'
		if !isDigit && !isLower {
			return false
		}
	}
	return true
}
