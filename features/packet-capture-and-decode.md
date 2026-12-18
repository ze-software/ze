# Packet Capture and Decode

## Meta

| Field | Value |
|-------|-------|
| Name | Packet Capture and Decode |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/core/pcap, internal/plugins/diag/cmd/pcap.go, internal/plugins/diag/cmd/capture_raw.go, internal/component/bgp/cli/decode_pcap.go |
| Real-path tests | test/ui/bgp-decode-pcap-file.ci, test/ui/bgp-decode-pcap-stdin.ci, test/ui/bgp-decode-pcap-no-bgp.ci |
| Docs | docs/guide/production-diagnostics.md |
| Doc review | 2026-11-28: checked the guide's raw capture start and dump against captureRawStartRefusal and captureRawDump, BGP framing against exportBGPPcap and BGPRawCaptureRing.Append, and file and stdin decoding against decodePcapInput. |
| Defect review | 2026-11-28: the 2026-10-07 silent-fall-through record marks the empty success for a named capture fixed. captureRawStartRefusal now names the unavailable BGP or BFD provider. |
| Extra criteria | supported: a real daemon starts BGP capture, dumps pcap and decodes it with ze bgp decode pcap = test/plugin/capture-raw-bgp-roundtrip.ci |

## Description

`show capture raw action start protocol bgp` records up to 4096 bytes of each BGP message in memory, and `show capture raw action dump protocol bgp format pcap` returns a base64-encoded pcap in `bgp-pcap` under `LINKTYPE_RAW` (101) with a synthetic IP and TCP header around each message, so Wireshark dissects the file as BGP. The 19-byte BGP header is rebuilt at the tap, sequence numbers advance per direction, checksums are computed, and IPv6 peers are written in their own family. A truncated message declares its on-wire length, so a reader shows truncation rather than a malformed packet. Reading back: `ze bgp decode pcap <file>` decodes every BGP message in a capture ze wrote or tcpdump wrote, reassembling each TCP direction first; `ze bgp decode pcap -` and `ze bgp decode -` take a capture and hex lines from standard input. A hole in the capture is reported and never read across, and a file with no BGP in it exits non-zero naming what it examined. The TCP ports are fabricated as 179 at both ends, because reading the real pair costs two mutexes on the session read path, so a ze-written capture is a readable reconstruction rather than a packet-level record. A start that names BGP or BFD reports an error if that capture cannot start. With no protocol selected, `started` lists the captures that actually started and can be empty. <!-- source: internal/core/pcap/frame.go -- Framer.WriteMessage --> <!-- source: internal/component/bgp/reactor/raw_capture.go -- BGPRawCaptureRing.Append --> <!-- source: internal/core/pcap/reassemble.go -- Reassemble --> <!-- source: internal/plugins/diag/cmd/pcap.go -- exportBGPPcap, exportBFDPcap --> <!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStartRefusal, captureRawStart, captureRawDump --> <!-- source: internal/component/bgp/cli/decode_pcap.go -- decodePcapInput, frameMessages -->
