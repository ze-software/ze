# Monitoring and observability

## Monitoring & Observability

<!-- comparison:monitoring -->

<!-- source: internal/component/telemetry/exporter/server.go -- server.start -->
<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- container bmp -->
<!-- source: internal/plugins/mrt/yang/ze-mrt-conf.yang -- container mrt -->

The session status row gives examples of what each implementation reports for
a peer. Ze's `show bgp | status` also reports whether all configured sessions
are healthy. It counts peers that an operator shut down separately. Only an
unexpectedly down peer makes the overall result unhealthy.
<!-- source: internal/component/bgp/plugins/cmd/peer/health.go -- buildBgpStatusResponse, buildStatusPeerRow -->

Ze can [record inbound messages][ze-replay] for replay in the test harness.
`show capture-raw dump bgp pcap` exports a capture and [`ze bgp decode pcap`][ze-pcap]
reassembles TCP streams. An MRT route dump and a byte capture answer different questions.
<!-- source: internal/component/bgp/reactor/capture_replay.go -- sessionCapture, teeCapture -->
<!-- source: internal/test/cli/cmd_replay.go -- runReplay -->
<!-- source: internal/plugins/diag/cmd/pcap.go -- exportBGPPcap -->
<!-- source: internal/component/bgp/cli/decode_pcap.go -- decodePcapInput -->
