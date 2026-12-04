package http

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box/transport/http2client"
	"github.com/sagernet/sing/common/bufio/deadline"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"golang.org/x/net/http2"
)

func (c *Client) dialHTTP2(ctx context.Context, dialer tlsDialer) (net.Conn, bool, error) {
	conn, err := dialer.DialTLSContext(ctx, c.server)
	if err != nil {
		if c.tunnelMode == TunnelModeCloudflareWARP {
			err = wrapWARPAuthError(err)
		}
		return nil, false, err
	}
	negotiatedProtocol := conn.ConnectionState().NegotiatedProtocol
	if negotiatedProtocol == http2.NextProtoTLS || (c.tunnelMode == TunnelModeCloudflareWARP && negotiatedProtocol == "") {
		return conn, true, nil
	}
	if c.tunnelMode == TunnelModeCloudflareWARP {
		conn.Close()
		return nil, false, E.New("unexpected TLS ALPN for WARP HTTP/2: ", negotiatedProtocol)
	}
	if !c.disableVersionFallback {
		c.http2Unsupported.Store(true)
	}
	return conn, false, nil
}

func (c *Client) connectHTTP2(ctx context.Context, session *http2client.Session, destination M.Socksaddr) (net.Conn, error) {
	request := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Host: destination.String()},
		Host:   destination.String(),
		Header: buildRequestHeader(c.headers, c.authorization, false),
	}
	streamConn, err := roundTripHTTP2(ctx, session, request)
	if err != nil {
		return nil, err
	}
	return newClientTunnelConn(streamConn, destination), nil
}

func roundTripHTTP2(ctx context.Context, session *http2client.Session, request *http.Request) (*http2client.StreamConn, error) {
	streamConn, response, err := session.RoundTrip(ctx, request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, http2RoundTripError(err)
	}
	if response.StatusCode != http.StatusOK {
		streamConn.Close()
		return nil, statusError(response)
	}
	return streamConn, nil
}

// golang.org/x/net/http2 and net/http/internal/http2 have no exported sentinel for a peer
// that lacks SETTINGS_ENABLE_CONNECT_PROTOCOL; RoundTrip returns errExtendedConnectNotSupported
// ("net/http: extended connect not supported by peer").
func isExtendedConnectNotSupported(err error) bool {
	return strings.Contains(err.Error(), "extended connect not supported")
}

func http2RoundTripError(err error) error {
	if isExtendedConnectNotSupported(err) {
		return E.Cause1(errExtendedConnectUnsupported, err)
	}
	return E.Cause(err, "HTTP/2 CONNECT")
}

// roundTripHTTP2FastOpen returns once the transport starts reading the request body.
// The transport does that only after the extended CONNECT check passed and HEADERS
// were written, so a peer without extended CONNECT still fails here and keeps the
// HTTP/1 fallback working. The response is checked on the first read; the handshake
// timer (started by Open) bounds how long the response may take.
func (c *Client) roundTripHTTP2FastOpen(ctx context.Context, session *http2client.Session, request *http.Request, handshakeDeadline time.Time, handshakeTimeout time.Duration) (net.Conn, error) {
	fallback := handshakeTimeout
	if fallback <= 0 {
		fallback = c.effectiveHandshakeTimeout()
	}
	remaining := fastOpenRemaining(ctx, handshakeDeadline, fallback)
	if remaining <= 0 {
		return nil, context.DeadlineExceeded
	}
	bodyStarted := make(chan struct{})
	stream := session.OpenNotify(ctx, request, remaining, sync.OnceFunc(func() { close(bodyStarted) }))
	select {
	case <-bodyStarted:
		return &http2FastOpenConn{StreamConn: stream}, nil
	case <-stream.Done():
		err := stream.SetupError()
		stream.Close()
		if err == nil {
			return &http2FastOpenConn{StreamConn: stream}, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		return nil, http2RoundTripError(err)
	case <-ctx.Done():
		stream.Close()
		return nil, ctx.Err()
	}
}

// http2FastOpenConn maps handshake timeouts surfaced by the HTTP/2 stream to
// context.DeadlineExceeded, matching the HTTP/1 and HTTP/3 fast open paths.
type http2FastOpenConn struct {
	*http2client.StreamConn
}

func (c *http2FastOpenConn) Read(p []byte) (int, error) {
	n, err := c.StreamConn.Read(p)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return n, context.DeadlineExceeded
	}
	return n, err
}

func (c *Client) connectAndClose(ctx context.Context, conn net.Conn, destination M.Socksaddr) (net.Conn, error) {
	result, err := c.connect(ctx, conn, destination)
	if err != nil {
		conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return result, nil
}

type clientTunnelConn struct {
	N.ExtendedConn
	streamConn *http2client.StreamConn
	remoteAddr net.Addr
}

func newClientTunnelConn(streamConn *http2client.StreamConn, remoteAddr net.Addr) *clientTunnelConn {
	return &clientTunnelConn{ExtendedConn: deadline.NewConn(streamConn), streamConn: streamConn, remoteAddr: remoteAddr}
}

func (c *clientTunnelConn) RemoteAddr() net.Addr {
	return c.remoteAddr
}

func (c *clientTunnelConn) CloseWrite() error {
	return c.streamConn.CloseWrite()
}

func (c *clientTunnelConn) SetDeadline(t time.Time) error {
	return E.Errors(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

func (c *clientTunnelConn) Upstream() any {
	return c.ExtendedConn
}

var _ N.WriteCloser = (*clientTunnelConn)(nil)
