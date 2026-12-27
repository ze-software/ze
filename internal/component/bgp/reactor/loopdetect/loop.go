// Design: docs/architecture/core-design.md — route loop detection ingress filter
// RFC: standards/rfc/short/rfc4271.md
// RFC: standards/rfc/short/rfc4456.md
//
// Package loopdetect implements the protocol-mandated loop checks of the BGP
// reactor's ingress. It is engine code, registers nothing, and holds no plugin:
// the reactor names LoopIngress as the protocol-stage step of its ordered
// ingress pass and calls it for each received UPDATE, and config resolution
// binds loop-detection chain members through BindLoopDetection. The registered
// loop plugin (reactor/filter) carries only the loop-detection YANG and filter
// type, and depends on this package, never the reverse.
package loopdetect

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/slogutil"
)

var logger = slogutil.LazyLogger("bgp.filter")

// LoopIngress checks for route loops in received UPDATE messages.
// Returns accept=false if a loop is detected.
//
// Three checks:
//  1. AS loop: local ASN in AS_PATH (all sessions, RFC 4271 Section 9.1.2)
//  2. Originator-ID loop: ORIGINATOR_ID == local Router ID (iBGP only, RFC 4456 Section 8)
//  3. Cluster-list loop: local Router ID in CLUSTER_LIST (iBGP only, RFC 4456 Section 8)
func LoopIngress(src filterapi.PeerFilterInfo, payload []byte, _ map[string]any) (bool, []byte) {
	if src.LoopDisabled {
		return true, nil
	}
	if len(payload) < 4 {
		return true, nil
	}

	withdrawnLen := int(binary.BigEndian.Uint16(payload[0:2]))
	offset := 2 + withdrawnLen
	if offset+2 > len(payload) {
		return true, nil
	}

	attrLen := int(binary.BigEndian.Uint16(payload[offset : offset+2]))
	offset += 2
	if offset+attrLen > len(payload) {
		return true, nil
	}

	pathAttrs := payload[offset : offset+attrLen]
	isIBGP := src.LocalAS == src.PeerAS
	localASN := src.LocalAS
	routerID := src.RouterID

	// Cluster-list loop check uses explicit ClusterID if configured, else RouterID.
	// RFC 4456 Section 8: CLUSTER_ID defaults to the BGP Identifier (Router ID).
	clusterCheck := routerID
	if src.ClusterID != 0 {
		clusterCheck = src.ClusterID
	}

	// Walk path attributes once, checking all three loop conditions.
	// asnCount tracks local ASN occurrences across all AS_PATH segments;
	// uint16 avoids overflow on pathological AS_PATHs.
	var asnCount uint16

	pos := 0
	for pos < len(pathAttrs) {
		if pos+2 > len(pathAttrs) {
			break
		}

		flags := pathAttrs[pos]
		code := attribute.AttributeCode(pathAttrs[pos+1])
		pos += 2

		var dataLen int
		if flags&0x10 == 0 {
			if pos+1 > len(pathAttrs) {
				break
			}
			dataLen = int(pathAttrs[pos])
			pos++
		} else { // Extended length
			if pos+2 > len(pathAttrs) {
				break
			}
			dataLen = int(binary.BigEndian.Uint16(pathAttrs[pos : pos+2]))
			pos += 2
		}

		if pos+dataLen > len(pathAttrs) {
			break
		}

		data := pathAttrs[pos : pos+dataLen]

		// Only AS_PATH, ORIGINATOR_ID and CLUSTER_LIST contribute to loop detection.
		//exhaustive:ignore
		switch code {
		case attribute.AttrASPath:
			// RFC 4271 Section 9.1.2: "If the AS_PATH attribute of a BGP route contains
			// an AS loop, the BGP route should be excluded from the Phase 2 decision
			// function. AS loop detection is done by scanning the full AS path (as
			// specified in the AS_PATH attribute), and checking that the autonomous
			// system number of the local system does not appear in the AS path."
			// The keyword is lower case in the RFC, so this is a recommendation.
			// The full path means every segment: the iterator yields AS_SET as well as
			// AS_SEQUENCE, and the segment type is not consulted here.
			// allow-own-as: tolerate up to AllowOwnAS occurrences before rejecting. The
			// same paragraph puts a speaker "configured to accept routes with its own
			// autonomous system number in the AS path" outside the scope of the document.
			iter := attribute.NewASPathIterator(data, src.ASN4)
			for {
				_, asns, ok := iter.Next()
				if !ok {
					break
				}
				asnIter := attribute.NewASNIterator(asns, src.ASN4)
				for {
					asn, ok := asnIter.Next()
					if !ok {
						break
					}
					if asn == localASN {
						asnCount++
						if asnCount > uint16(src.AllowOwnAS) {
							logger().Debug("AS loop detected", "peer", src.Address, "local-asn", localASN, "count", asnCount, "allow", src.AllowOwnAS)
							recordASPathLoop(src.Address.String(), src.NetworkInstance)
							return false, nil
						}
					}
				}
			}

		case attribute.AttrOriginatorID:
			// RFC 4456 Section 8: "A router that recognizes the ORIGINATOR_ID attribute
			// SHOULD ignore a route received with its BGP Identifier as the ORIGINATOR_ID."
			if isIBGP && dataLen == 4 {
				originatorID := binary.BigEndian.Uint32(data)
				if originatorID == routerID {
					logger().Debug("ORIGINATOR_ID loop detected", "peer", src.Address, "originator-id", originatorID)
					return false, nil
				}
			}

		case attribute.AttrClusterList:
			// RFC 4456 Section 8: "If the local CLUSTER_ID is found in the CLUSTER_LIST,
			// the advertisement received SHOULD be ignored."
			if isIBGP && dataLen%4 == 0 {
				for i := 0; i < dataLen; i += 4 {
					cid := binary.BigEndian.Uint32(data[i:])
					if cid == clusterCheck {
						logger().Debug("CLUSTER_LIST loop detected", "peer", src.Address, "cluster-id", cid)
						return false, nil
					}
				}
			}
		}

		pos += dataLen
	}

	return true, nil
}
