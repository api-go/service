package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// A QUIC listener belongs to the staged listener set, never the raw UDP router.
type h3Listener struct {
	listener      *quic.Listener
	transport     *quic.Transport
	server        *http3.Server
	port          string
	advertisement string
	alive         atomic.Bool
	timeout       time.Duration
	once          sync.Once
	err           error
}

func (l *h3Listener) Addr() net.Addr            { return l.listener.Addr() }
func (l *h3Listener) Accept() (net.Conn, error) { return nil, errors.ErrUnsupported }
func (l *h3Listener) shutdown(ctx context.Context) error {
	l.once.Do(func() {
		l.alive.Store(false)
		ctx, cancel := context.WithTimeout(ctx, l.timeout)
		defer cancel()
		l.err = errors.Join(l.server.Shutdown(ctx), l.listener.Close(), l.transport.Close(), l.transport.Conn.Close())
	})
	return l.err
}
func (l *h3Listener) Close() error {
	return l.shutdown(context.Background())
}

func (ws *WebServer) openH3(addr string, tc *tls.Config) (*h3Listener, error) {
	// Bind before committing a reload. Accept only completed handshakes: no replayable early requests.
	udp, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: udp}
	ln, err := tr.Listen(http3.ConfigureTLSConfig(tc), &quic.Config{Allow0RTT: false})
	if err != nil {
		tr.Close()
		udp.Close()
		return nil, err
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	handler := &RouteHandler{ws: ws}
	read := time.Duration(ws.Config.ReadTimeout) * time.Millisecond
	write := time.Duration(ws.Config.WriteTimeout) * time.Millisecond
	lifetime := ws.lifecycleCtx
	s := &http3.Server{
		ConnContext: func(ctx context.Context, _ *quic.Conn) context.Context {
			// Bind once per connection, retaining peer cancellation and QUIC context values.
			scoped, cancel := context.WithCancel(ctx)
			stop := context.AfterFunc(lifetime, cancel)
			context.AfterFunc(ctx, func() { stop(); cancel() })
			return scoped
		},
		MaxHeaderBytes: ws.Config.MaxHeaderBytes,
		IdleTimeout:    time.Duration(ws.Config.IdleTimeout) * time.Millisecond,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// quic-go may populate URL from :scheme and :authority. Normalize
			// valid origin paths before the explicit-proxy gate checks IsAbs.
			if r.Method != http.MethodConnect {
				if (r.URL.Scheme != "" && r.URL.Scheme != "https") || (r.URL.Host != "" && r.URL.Host != r.Host) || (!strings.HasPrefix(r.RequestURI, "/") && !(r.Method == http.MethodOptions && r.RequestURI == "*")) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				r.URL.Scheme, r.URL.Host = "", ""
			}
			rc := http.NewResponseController(w)
			if read > 0 {
				_ = rc.SetReadDeadline(time.Now().Add(read))
			}
			if write > 0 {
				_ = rc.SetWriteDeadline(time.Now().Add(write))
			}
			handler.ServeHTTP(w, r)
		}),
	}
	timeout := time.Duration(ws.Config.StopTimeout) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	l := &h3Listener{port: port, timeout: timeout, listener: ln, transport: tr, server: s, advertisement: `h3=":` + port + `"; ma=300`}
	l.alive.Store(true)
	return l, nil
}

// Advertise only a matching TLS listener. A port translated by a load
// balancer must be advertised by the public edge, not guessed locally.
func (ws *WebServer) withH3(addr string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if active := ws.transport.h3.Load(); active != nil && r.Method != http.MethodConnect && !r.URL.IsAbs() {
			if l := (*active)[addr]; l != nil && l.alive.Load() {
				_, public, e := net.SplitHostPort(r.Host)
				if e != nil {
					public = "443"
				}
				if public == port || (port == "0" && public == l.port) {
					w.Header().Set("Alt-Svc", l.advertisement)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Keep standalone h3 explicit. Paired h3 entries and implicit listeners
// follow the HTTPS socket, including its actual ephemeral port.
func (ws *WebServer) planHTTP3(in []listenConfig, reload bool) []listenConfig {
	https := make(map[string]bool)
	for _, c := range in {
		if c.protocol == "https" {
			https[c.addr] = true
		}
	}
	out := make([]listenConfig, 0, len(in)+len(https))
	for _, c := range in {
		if c.protocol == "h3" && (ws.Config.DisableHTTP3 || https[c.addr]) {
			continue
		}
		if c.protocol == "udp" {
			delete(https, c.addr)
		}
		out = append(out, c)
	}
	if reload && !ws.Config.DisableHTTP3 {
		for _, c := range ws.listenConfigs {
			if c.protocol == "h3" && https[c.addr] {
				out = append(out, c)
			}
		}
	}
	return out
}

// Called after mandatory sockets have succeeded, under the lifecycle lock.
func (ws *WebServer) addHTTP3(reload bool) {
	if ws.Config.DisableHTTP3 {
		return
	}
	// Automatic transports are appended last. Keep the public address
	// list aligned with logical endpoints, including after a reload.
	https := make(map[string]bool)
	for _, c := range ws.listenConfigs {
		if c.protocol == "https" {
			https[c.addr] = true
		}
	}
	for i, c := range ws.listenConfigs {
		if c.protocol == "h3" && https[c.addr] {
			ws.Addrs = ws.Addrs[:i]
			break
		}
	}
	used := make(map[string]bool)
	for _, c := range ws.listenConfigs {
		if c.protocol == "udp" || c.protocol == "h3" {
			used[c.addr] = true
		}
	}
	for i, c := range ws.listenConfigs {
		if c.protocol != "https" || used[c.addr] {
			continue
		}
		host, _, _ := net.SplitHostPort(c.addr)
		_, port, _ := net.SplitHostPort(ws.Addrs[i])
		addr := net.JoinHostPort(host, port)
		h, err := ws.openH3(addr, ws.listenerTLSConfig())
		if err != nil {
			ws.logger.Warning("HTTP/3 unavailable, continuing with HTTPS", "addr", addr, "error", err.Error())
			continue
		}
		used[c.addr] = true
		ws.listeners = append(ws.listeners, h)
		ws.servers = append(ws.servers, nil)

		ws.listenConfigs = append(ws.listenConfigs, listenConfig{addr: c.addr, protocol: "h3"})
		if reload {
			ws.startTransport(h)
		}
	}
}
