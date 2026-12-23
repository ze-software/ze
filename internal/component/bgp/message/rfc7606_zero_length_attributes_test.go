// RFC: standards/rfc/short/rfc7606.md -- revised UPDATE error handling
// Overview: rfc7606.go -- RFC 7606 UPDATE validation and action selection
// Related: rfc7606_structural_test.go -- the COMMUNITY, MULTI_EXIT_DISC and LARGE_COMMUNITY
// cases of the same rule, and the sOrigin, sASPath, sNextHop and sJoin helpers used here

package message

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestRFC7606ZeroLengthAttributeActions pins the action Ze takes for a zero length on each
// attribute that TestRFC7606ZeroLengthAttributeMalformed does not cover.
//
// VALIDATES: RFC 7606 Section 4 -- "For all path attributes other than those specified as
// having an attribute length that may be zero, it SHALL be considered a syntax error for the
// attribute to have a length of zero."
// PREVENTS: silently accepting an attribute that carries no value, or answering it with the
// action of another attribute.
//
// Each UPDATE has one error. The attribute flags are the ones the attribute's own
// specification fixes, and the description names the section whose length rule fired, so a
// flags conflict or a missing attribute cannot supply the action instead.
//
// RFC requirement: RFC7606-4-2 positive -- a zero-length ORIGIN, NEXT_HOP, Extended Community,
// IPv6 Extended Community, Traffic Engineering or ATTR_SET attribute, and a zero-length
// LOCAL_PREF, ORIGINATOR_ID or CLUSTER_LIST from an internal neighbor, is malformed and the
// UPDATE is treat-as-withdraw; a zero-length AGGREGATOR is malformed and discarded; a
// zero-length MP_REACH_NLRI or MP_UNREACH_NLRI is malformed and resets the session with
// UPDATE Message Error, Optional Attribute Error.
func TestRFC7606ZeroLengthAttributeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		pathAttrs   []byte
		isIBGP      bool
		wantAction  RFC7606Action
		wantCode    uint8
		wantSection string
	}{
		{
			name:        "ORIGIN",
			pathAttrs:   sJoin([]byte{0x40, attrCodeOrigin, 0x00}, sASPath, sNextHop),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeOrigin,
			wantSection: "Section 7.1:",
		},
		{
			name:        "NEXT_HOP",
			pathAttrs:   sJoin(sOrigin, sASPath, []byte{0x40, attrCodeNextHop, 0x00}),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeNextHop,
			wantSection: "Section 7.3:",
		},
		{
			name:        "EXTENDED_COMMUNITIES",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0xc0, attrCodeExtCommunity, 0x00}),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeExtCommunity,
			wantSection: "Section 7.14:",
		},
		{
			name:        "IPV6_EXTENDED_COMMUNITIES",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0xc0, uint8(attribute.AttrIPv6ExtCommunity), 0x00}),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    uint8(attribute.AttrIPv6ExtCommunity),
			wantSection: "Section 7.15:",
		},
		{
			name:        "TRAFFIC_ENGINEERING",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x80, uint8(attribute.AttrTrafficEngineering), 0x00}),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    uint8(attribute.AttrTrafficEngineering),
			wantSection: "Section 7.13:",
		},
		{
			name:        "ATTR_SET",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0xc0, uint8(attribute.AttrSet), 0x00}),
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    uint8(attribute.AttrSet),
			wantSection: "Section 7.16:",
		},
		{
			name:        "LOCAL_PREF from an internal neighbor",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x40, attrCodeLocalPref, 0x00}),
			isIBGP:      true,
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeLocalPref,
			wantSection: "Section 7.5:",
		},
		{
			name:        "ORIGINATOR_ID from an internal neighbor",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x80, attrCodeOriginatorID, 0x00}),
			isIBGP:      true,
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeOriginatorID,
			wantSection: "Section 7.9:",
		},
		{
			name:        "CLUSTER_LIST from an internal neighbor",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x80, attrCodeClusterList, 0x00}),
			isIBGP:      true,
			wantAction:  RFC7606ActionTreatAsWithdraw,
			wantCode:    attrCodeClusterList,
			wantSection: "Section 7.10:",
		},
		{
			name:        "AGGREGATOR",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0xc0, attrCodeAggregator, 0x00}),
			wantAction:  RFC7606ActionAttributeDiscard,
			wantCode:    attrCodeAggregator,
			wantSection: "Section 7.7:",
		},
		{
			name:        "MP_REACH_NLRI",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x80, attrCodeMPReachNLRI, 0x00}),
			wantAction:  RFC7606ActionSessionReset,
			wantCode:    attrCodeMPReachNLRI,
			wantSection: "Section 5.3:",
		},
		{
			name:        "MP_UNREACH_NLRI",
			pathAttrs:   sJoin(sOrigin, sASPath, sNextHop, []byte{0x80, attrCodeMPUnreachNLRI, 0x00}),
			wantAction:  RFC7606ActionSessionReset,
			wantCode:    attrCodeMPUnreachNLRI,
			wantSection: "Section 5.3:",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := ValidateUpdateRFC7606(tc.pathAttrs, true, tc.isIBGP, false)
			require.Equal(t, tc.wantAction, result.Action,
				"a zero length on %s is a syntax error: %s", tc.name, result.Description)
			require.Equal(t, tc.wantCode, result.AttrCode,
				"the error must be attributed to %s", tc.name)
			require.Contains(t, result.Description, tc.wantSection,
				"the length rule of %s must be the one that fired", tc.name)

			if tc.wantAction != RFC7606ActionSessionReset {
				return
			}
			require.NotNil(t, result.Notification, "the reset must carry its NOTIFICATION")
			require.Equal(t, NotifyUpdateMessage, result.Notification.ErrorCode)
			require.Equal(t, NotifyUpdateOptionalAttr, result.Notification.ErrorSubcode)
		})
	}
}

// TestRFC7606ZeroLengthInternalAttributesFromExternalNeighbor pins the discard of the three
// attributes that only an internal neighbor may send, when they also have a zero length.
//
// VALIDATES: a zero-length LOCAL_PREF, ORIGINATOR_ID or CLUSTER_LIST from an external
// neighbor is discarded, and the routes of the UPDATE stay.
// PREVENTS: withdrawing the routes for the length of an attribute that is discarded anyway.
//
// This test carries no requirement tag: RFC 7606 Sections 7.5, 7.9 and 7.10 discard these
// attributes from an external neighbor at any length, so the zero length does not decide.
func TestRFC7606ZeroLengthInternalAttributesFromExternalNeighbor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		attr []byte
	}{
		{"LOCAL_PREF", []byte{0x40, attrCodeLocalPref, 0x00}},
		{"ORIGINATOR_ID", []byte{0x80, attrCodeOriginatorID, 0x00}},
		{"CLUSTER_LIST", []byte{0x80, attrCodeClusterList, 0x00}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, sNextHop, tc.attr), true, false, false)
			require.Equal(t, RFC7606ActionAttributeDiscard, result.Action,
				"%s from an external neighbor is discarded: %s", tc.name, result.Description)
			require.Equal(t, []DiscardEntry{{Code: tc.attr[1], Reason: DiscardReasonEBGPInvalid}},
				result.DiscardEntries)
		})
	}
}
