package fixture

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The messages below are the octets the Python feeders of the three
// show-rib-bmp-*.ci files built, with every timestamp zero. They were printed by
// those scripts, so they judge this encoder and not the reverse.
const (
	bmpFeedPeerHeaderA     = "00000000000000000000" + "00000000000000000000ffff0a000001" + "0000fde9" + "01020304" + "0000000000000000"
	bmpFeedPeerHeaderAPost = "00400000000000000000" + "00000000000000000000ffff0a000001" + "0000fde9" + "01020304" + "0000000000000000"
	bmpFeedPeerHeaderB     = "00000000000000000000" + "00000000000000000000ffff0a000002" + "0000fdea" + "01020305" + "0000000000000000"
	bmpFeedMarker          = "ffffffffffffffffffffffffffffffff"
	bmpFeedLocalSide       = "00000000000000000000ffff0a000064" + "00b3d431" + bmpFeedMarker + "001d0104fde8005a0102030500"

	bmpFeedUpA = "030000007e03" + bmpFeedPeerHeaderA + bmpFeedLocalSide + bmpFeedMarker + "001d0104fde9005a0102030400"
	bmpFeedUpB = "030000007e03" + bmpFeedPeerHeaderB + bmpFeedLocalSide + bmpFeedMarker + "001d0104fdea005a0102030500"

	bmpFeedAttributed = bmpFeedMarker + "004102000000264001010040020a02020000fde90000fe4c400304c00002018004040000000ac00804fde90064180a0100"
	bmpFeedIPv6       = "030000007300" + bmpFeedPeerHeaderA + bmpFeedMarker +
		"0043020000002c4001010040020602010000fde9800e1c0002011020010db8000000000000000000000001003020010db80001"
)

func bmpFeedProviderWant() []string {
	return []string{
		"030000002a040002000a626d702d726f75746572000100127a652d66756e6374696f6e616c2d74657374",
		bmpFeedUpA,
		"030000007100" + bmpFeedPeerHeaderA + bmpFeedAttributed,
		"030000006600" + bmpFeedPeerHeaderA + bmpFeedMarker + "0036020000001b4001010040020602010000fde9400304c000020180040400000014180a0101",
		bmpFeedIPv6,
		"030000007100" + bmpFeedPeerHeaderAPost + bmpFeedAttributed,
		bmpFeedUpB,
		"030000006600" + bmpFeedPeerHeaderB + bmpFeedMarker + "0036020000001b4001010040020602010000fdea400304c0000202c00804fdea00c8180a0200",
	}
}

func bmpFeedSharedWant() []string {
	return []string{
		"03000000310400020011626d702d7368617265642d726f75746572000100127a652d66756e6374696f6e616c2d74657374",
		bmpFeedUpA,
		"030000005f00" + bmpFeedPeerHeaderA + bmpFeedMarker + "002f02000000144001010040020602010000fde9400304c0000201180a0100",
		"030000005f00" + bmpFeedPeerHeaderA + bmpFeedMarker + "002f02000000144001010040020602010000fde9400304c0000201180a0101",
		bmpFeedIPv6,
		bmpFeedUpB,
		"030000005f00" + bmpFeedPeerHeaderB + bmpFeedMarker + "002f02000000144001010040020602010000fdea400304c0000202180a0200",
	}
}

func bmpFeedHex(frames [][]byte) []string {
	text := make([]string, 0, len(frames))
	for _, frame := range frames {
		text = append(text, hex.EncodeToString(frame))
	}
	return text
}

// TestBMPFeederFrames compares both feeds with the octets of the feeders they
// replace.
//
// VALIDATES: the provider feed under both router names and the shared feed, octet
// for octet, and the timestamp in the seconds field of every per-peer header.
// PREVENTS: a feed that loses the post-policy route, an attribute or a peer, so
// that a .ci passes over fewer routes than it names.
func TestBMPFeederFrames(t *testing.T) {
	assert.Equal(t, bmpFeedProviderWant(), bmpFeedHex(bmpFeederProvider("bmp-router", 0)))
	assert.Equal(t, bmpFeedSharedWant(), bmpFeedHex(bmpFeederShared("bmp-shared-router", 0)))

	forked := bmpFeedProviderWant()
	forked[0] = "03000000310400020011626d702d726f757465722d666f726b6564000100127a652d66756e6374696f6e616c2d74657374"
	assert.Equal(t, forked, bmpFeedHex(bmpFeederProvider("bmp-router-forked", 0)))

	const at, seconds = 0x68d0a1b2, 6 + 34
	stamped := bmpFeederProvider("bmp-router", at)
	for index, frame := range stamped[1:] {
		require.Equal(t, uint32(at), binary.BigEndian.Uint32(frame[seconds:]), "message %d", index+1)
		clear(frame[seconds : seconds+4])
	}
	assert.Equal(t, bmpFeedProviderWant(), bmpFeedHex(stamped), "the timestamp changed another octet")
}

// acceptBMPFeed reads octets from the first client of listener, posts them on
// received, then calls after with the session still open.
func acceptBMPFeed(t *testing.T, listener net.Listener, octets int, received chan<- []byte, after func(net.Conn)) {
	conn, err := listener.Accept()
	if !assert.NoError(t, err) {
		close(received)
		return
	}
	defer conn.Close() //nolint:errcheck // the test is over
	assert.NoError(t, conn.SetReadDeadline(time.Now().Add(10*time.Second)))
	feed := make([]byte, octets)
	_, err = io.ReadFull(conn, feed)
	assert.NoError(t, err)
	received <- feed
	after(conn)
}

// TestBMPFeeder runs the client against a local listener.
//
// VALIDATES: one connection carries the whole feed, and the client returns
// without an error when the receiver closes the session and when the runner
// stops the client.
func TestBMPFeeder(t *testing.T) {
	octets := len(slices.Concat(bmpFeederShared("r", 0)...))
	for name, after := range map[string]func(cancel context.CancelFunc, conn net.Conn){
		"the receiver closes": func(_ context.CancelFunc, conn net.Conn) {
			assert.NoError(t, conn.Close())
		},
		"the runner stops it": func(cancel context.CancelFunc, conn net.Conn) {
			cancel()
			_, err := conn.Read(make([]byte, 1))
			assert.ErrorIs(t, err, io.EOF, "the client sent more, or kept the session")
		},
	} {
		t.Run(name, func(t *testing.T) {
			listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer listener.Close() //nolint:errcheck // the test is over
			_, port, err := net.SplitHostPort(listener.Addr().String())
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			received := make(chan []byte, 1)
			go acceptBMPFeed(t, listener, octets, received, func(conn net.Conn) { after(cancel, conn) })
			require.NoError(t, bmpFeeder(ctx, []string{port, "r", "shared"}))
			feed := <-received
			require.Len(t, feed, octets)
			assert.True(t, strings.HasPrefix(hex.EncodeToString(feed), "0300000021040002000172"), "the first message is not the Initiation")
		})
	}
}

// TestBMPFeederRefuses pins the arguments the client refuses and a receiver that
// does not listen.
func TestBMPFeederRefuses(t *testing.T) {
	for name, refused := range map[string]struct {
		args  []string
		cause string
	}{
		"too few words": {[]string{"1", "r"}, bmpFeederUsage},
		"port":          {[]string{"bmp", "r", "shared"}, "port: "},
		"router name":   {[]string{"1", "", "shared"}, "an empty router name"},
		"feed":          {[]string{"1", "r", "all"}, `feed "all"`},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, bmpFeeder(t.Context(), refused.args), refused.cause)
		})
	}
	t.Run("nothing listens", func(t *testing.T) {
		listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)
		_, port, err := net.SplitHostPort(listener.Addr().String())
		require.NoError(t, err)
		require.NoError(t, listener.Close())
		require.ErrorContains(t, bmpFeeder(t.Context(), []string{port, "r", "shared"}), "connect to the BMP receiver")
	})
}
