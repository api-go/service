package service

import (
	"context"
	"crypto/tls"
	"net"

	gohttp "github.com/api-go/http"
	proxyproto "github.com/pires/go-proxyproto"
)

// EnableProxyProtocol accepts optional v1/v2 framing before TLS. Call before
// Start. Empty policies retain internal Request-ID relay and ignore the PROXY
// address. The caller owns both policies across service config reloads.
func (ws *WebServer) EnableProxyProtocol(client ClientIPPolicy, external gohttp.ExternalAddressPolicy) error {
	policy, err := compileClientIPPolicy(client)
	if err != nil {
		return err
	}
	resolver, err := gohttp.NewExternalAddressResolver(external)
	if err != nil {
		return err
	}
	ws.clientIPPolicy.Store(policy)
	ws.externalAddressPolicy.Store(resolver)
	ws.proxyProtocol = true
	return nil
}

type proxyListener struct{ net.Listener }

// Keep both socket addresses intact for HTTP, TLS and peer trust checks.
// Parse lazily on first Read, under the server's normal read deadlines.
type proxyConn struct{ *proxyproto.Conn }

func (c *proxyConn) RemoteAddr() net.Addr { return c.Raw().RemoteAddr() }
func (c *proxyConn) LocalAddr() net.Addr  { return c.Raw().LocalAddr() }

func (l proxyListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &proxyConn{proxyproto.NewConn(c)}, nil
}

type proxyConnKey struct{}

func proxyContext(ctx context.Context, c net.Conn) context.Context {
	if t, ok := c.(*tls.Conn); ok {
		c = t.NetConn()
	}
	if m, ok := c.(*muxConn); ok {
		c = m.Conn
	}
	if p, ok := c.(*proxyConn); ok {
		return context.WithValue(ctx, proxyConnKey{}, p)
	}
	return ctx
}
