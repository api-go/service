package service

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"sync"
	"time"
)

// TCPMux dispatches client-first protocols by their first byte. Both a handler
// and the fallback listener see the full stream. A handler runs synchronously
// for one connection, outside HTTP middleware, and returns to close it.
type TCPMux struct {
	Handlers map[byte]func(context.Context, net.Conn)
	// Optional fast path for disabling inspection on new connections.
	Enabled               func() bool
	Timeout               time.Duration // time to receive the first byte, default 8s
	MaxPending, MaxActive int           // independent limits, defaults 128 and 512
}

// SetTCPMux adds explicit binary handlers to one http or h2c binding. Call
// before Start with the listen address, including the colon. Other HTTP
// addresses, TLS and dedicated TCP/UDP bindings remain untouched.
func (ws *WebServer) SetTCPMux(address string, mux TCPMux) {
	if ws.transport.muxes == nil {
		ws.transport.muxes = make(map[string]TCPMux)
	}
	mux.Handlers = maps.Clone(mux.Handlers)
	ws.transport.muxes[address] = mux
}

// Wrap adapts a caller-owned listener, e.g. for net/http. Unmatched streams
// pass to Accept. Closing the listener cancels binary handlers and pending
// reads. Connections already passed to Accept belong to the caller.
func (m TCPMux) Wrap(ctx context.Context, l net.Listener) net.Listener {
	if len(m.Handlers) == 0 {
		return l
	}
	return m.listener(ctx, l, make(chan net.Conn))
}

// Serve accepts only the registered client-first protocols. An unmatched
// stream or one arriving while disabled is closed without an HTTP fallback.
// On cancellation or a listener error it closes the listener and streams,
// waits for the handlers to exit, and returns the cause.
func (m TCPMux) Serve(ctx context.Context, l net.Listener) error {
	if len(m.Handlers) == 0 {
		return errors.New("TCPMux.Serve requires a protocol handler")
	}
	x := m.listener(ctx, l, nil)
	x.run()
	x.work.Wait()
	return context.Cause(x.life)
}

func (m TCPMux) listener(ctx context.Context, l net.Listener, ready chan net.Conn) *muxListener {
	if m.Timeout <= 0 {
		m.Timeout = 8 * time.Second
	}
	if m.MaxPending <= 0 {
		m.MaxPending = 128
	}
	if m.MaxActive <= 0 {
		m.MaxActive = 512
	}
	m.Handlers = maps.Clone(m.Handlers)
	life, stop := context.WithCancelCause(ctx)
	x := &muxListener{
		Listener: l, mux: m, life: life, stop: stop, close: sync.OnceValue(l.Close),
		ready: ready, pending: make(chan struct{}, m.MaxPending),
		active: make(chan struct{}, m.MaxActive),
	}
	context.AfterFunc(life, func() { x.close() })
	return x
}

type muxListener struct {
	net.Listener
	mux             TCPMux
	life            context.Context
	stop            context.CancelCauseFunc
	close           func() error
	once            sync.Once
	work            sync.WaitGroup
	ready           chan net.Conn
	pending, active chan struct{}
}

func (l *muxListener) Close() error {
	l.stop(net.ErrClosed)
	return l.close()
}

func (l *muxListener) Accept() (net.Conn, error) {
	l.once.Do(func() { go l.run() })
	select {
	case <-l.life.Done():
		return nil, context.Cause(l.life)
	case c := <-l.ready:
		return c, nil
	}
}
func (l *muxListener) run() {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			l.stop(err)
			l.close()
			return
		}
		if enabled := l.mux.Enabled; enabled != nil && !enabled() {
			l.pass(c)
			continue
		}
		select {
		case l.pending <- struct{}{}:
			l.work.Go(func() { l.route(c) })
		default:
			c.Close()
		}
	}
}

func (l *muxListener) pass(c net.Conn) {
	if l.ready == nil {
		c.Close()
		return
	}
	select {
	case l.ready <- c:
	case <-l.life.Done():
		c.Close()
	}
}

// Keep a pending slot until the HTTP server takes ownership. A slow Accept
// loop must not allow an unlimited queue of buffered connections.
func (l *muxListener) route(c net.Conn) {
	cancel := context.AfterFunc(l.life, func() { c.Close() })
	defer cancel()
	if c.SetReadDeadline(time.Now().Add(l.mux.Timeout)) != nil {
		<-l.pending
		c.Close()
		return
	}
	first := make([]byte, 2048)
	n, err := io.ReadAtLeast(c, first, 1)
	if err != nil || c.SetReadDeadline(time.Time{}) != nil {
		<-l.pending
		c.Close()
		return
	}
	stream := &muxConn{Conn: c, prefix: first[:n]}
	if handle := l.mux.Handlers[first[0]]; handle != nil {
		<-l.pending
		defer c.Close()
		select {
		case l.active <- struct{}{}:
			defer func() { <-l.active }()
			if l.life.Err() == nil {
				handle(l.life, stream)
			}
		default:
		}
		return
	}
	if cancel() {
		l.pass(stream)
	}
	<-l.pending
}

type muxConn struct {
	net.Conn
	mu     sync.Mutex
	prefix []byte
}

// Satisfy net.Conn's concurrent Read contract. Once the prefetched bytes
// have been delivered, release the buffer and read directly from the socket.
func (c *muxConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	if len(c.prefix) == 0 {
		c.mu.Unlock()
		return c.Conn.Read(p)
	}
	n := copy(p, c.prefix)
	c.prefix = c.prefix[n:]
	if len(c.prefix) == 0 {
		c.prefix = nil
	}
	c.mu.Unlock()
	return n, nil
}

func (c *muxConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return errors.ErrUnsupported
}
