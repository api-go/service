package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	"golang.org/x/net/http2"
)

// x/net/http2 gives a stream TLS state only for :scheme=https. The
// net/http ALPN handler then restores the outer TLS state on every stream.
// Retain :scheme=http before that distinction is lost. CONNECT is identified
// by its method alone and must retain the original authority.
type proxyALPNHandler struct{ http.Handler }

func (h proxyALPNHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil && r.Method != http.MethodConnect && !r.URL.IsAbs() {
		r.URL.Scheme, r.URL.Host = "http", r.Host
	}
	h.Handler.ServeHTTP(w, r)
}

// Preserve the underlying connection context, including PROXY protocol and
// graceful shutdown, just as the standard HTTP/2 handler does.
func (h proxyALPNHandler) BaseContext() context.Context {
	if origin, ok := h.Handler.(interface{ BaseContext() context.Context }); ok {
		return origin.BaseContext()
	}
	return context.Background()
}

func configureProxyHTTP2(server *http.Server) error {
	if err := http2.ConfigureServer(server, nil); err != nil {
		return err
	}
	serve := server.TLSNextProto[http2.NextProtoTLS]
	if serve == nil {
		return errors.New("no HTTP/2 proxy handler")
	}
	server.TLSNextProto[http2.NextProtoTLS] = func(s *http.Server, c *tls.Conn, h http.Handler) {
		serve(s, c, proxyALPNHandler{h})
	}
	return nil
}
