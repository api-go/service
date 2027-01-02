package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/api-go/dns"
)

// TransportHandler owns the accept/read loop until the socket is closed.
// Set before Start. Closing a listener cancels its context.
type TransportHandler interface {
	ServeTCP(context.Context, net.Listener)
	ServeUDP(context.Context, net.PacketConn)
}
type TransportBinding struct{ Network, Address string }
type transportState struct {
	h3       atomic.Pointer[map[string]*h3Listener]
	handler  TransportHandler
	dns      dns.Handler
	muxes    map[string]TCPMux
	bindings atomic.Pointer[[]TransportBinding]
	dnsAddrs atomic.Pointer[[]string]
}

// SetDNSHandler installs the handler for dedicated dns listeners before Start.
func (ws *WebServer) SetDNSHandler(h dns.Handler)            { ws.transport.dns = h }
func (ws *WebServer) SetTransportHandler(h TransportHandler) { ws.transport.handler = h }
func (ws *WebServer) TransportBindings() []TransportBinding {
	if p := ws.transport.bindings.Load(); p != nil {
		return append([]TransportBinding(nil), (*p)...)
	}
	return nil
}

// DNSBindings returns the socket addresses actually bound by this node.
func (ws *WebServer) DNSBindings() []string {
	if a := ws.transport.dnsAddrs.Load(); a != nil {
		return append([]string(nil), (*a)...)
	}
	return nil
}
func (ws *WebServer) updateBindings() {
	var dnsAddrs []string
	var list []TransportBinding
	var active map[string]*h3Listener
	for i, l := range ws.listeners {
		if h, ok := l.(*h3Listener); ok {
			if active == nil {
				active = make(map[string]*h3Listener)
			}
			active[ws.listenConfigs[i].addr] = h
		}
		if d, ok := l.(*dns.Listener); ok {
			dnsAddrs = append(dnsAddrs, d.Addr().String())
		}
		if s, ok := l.(*transportSocket); ok {
			list = append(list, s.binding)
		}
	}
	if active == nil {
		ws.transport.h3.Store(nil)
	} else {
		ws.transport.h3.Store(&active)
	}
	ws.transport.bindings.Store(&list)
	ws.transport.dnsAddrs.Store(&dnsAddrs)
}

// This wrapper keeps raw sockets in the same staged reload and rollback
// lifecycle as HTTP listeners. UDP never enters http.Server.Serve.
type transportSocket struct {
	binding TransportBinding
	ctx     context.Context
	cancel  context.CancelFunc
	tcp     net.Listener
	udp     net.PacketConn
}

func (s *transportSocket) Accept() (net.Conn, error) {
	if s.tcp == nil {
		return nil, errors.ErrUnsupported
	}
	return s.tcp.Accept()
}
func (s *transportSocket) Addr() net.Addr {
	if s.tcp != nil {
		return s.tcp.Addr()
	}
	return s.udp.LocalAddr()
}
func (s *transportSocket) Close() error {
	s.cancel()
	if s.tcp != nil {
		return s.tcp.Close()
	}
	return s.udp.Close()
}
func (ws *WebServer) openTransport(c listenConfig) (*transportSocket, error) {
	if ws.transport.handler == nil {
		return nil, fmt.Errorf("%s requires a transport handler", c.protocol)
	}
	s := &transportSocket{}
	var err error
	if c.protocol == "tcp" {
		s.tcp, err = ListenTCP(c.addr)
	} else {
		s.udp, err = net.ListenPacket("udp", c.addr)
	}
	if err != nil {
		return nil, err
	}
	s.ctx, s.cancel = context.WithCancel(ws.lifecycleCtx)
	s.binding = TransportBinding{c.protocol, s.Addr().String()}
	return s, nil
}
func (ws *WebServer) startTransport(l net.Listener) bool {
	if _, ok := l.(*dns.Listener); ok {
		return true
	}
	if h, ok := l.(*h3Listener); ok {
		go func() {
			err := h.server.ServeListener(h.listener)
			h.alive.Store(false)
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				ws.logger.Error("HTTP/3 listener stopped", "error", err.Error())
			}
		}()
		return true
	}
	s, ok := l.(*transportSocket)
	if !ok {
		return false
	}
	h := ws.transport.handler
	go func() {
		defer s.Close()
		if s.tcp != nil {
			h.ServeTCP(s.ctx, s.tcp)
		} else {
			h.ServeUDP(s.ctx, s.udp)
		}
	}()
	return true
}

func parseListenConfigs(value string) ([]listenConfig, error) {
	var web, raw []listenConfig
	seen := map[string]bool{}
	for _, part := range strings.Split(value, "|") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		fields := strings.Split(part, ",")
		c := listenConfig{addr: strings.TrimSpace(fields[0]), protocol: "http"}
		if !strings.Contains(c.addr, ":") {
			c.addr = ":" + c.addr
		}
		if len(fields) > 1 && strings.TrimSpace(fields[1]) != "" {
			c.protocol = strings.ToLower(strings.TrimSpace(fields[1]))
		}
		switch c.protocol {
		case "http", "https", "h2", "h2c":
			if len(fields) > 2 {
				return nil, fmt.Errorf("unexpected listener options %q", part)
			}
			web = append(web, c)
		case "tcp", "udp", "h3", "dns":
			_, port, e := net.SplitHostPort(c.addr)
			if e != nil || port == "" || len(fields) > 2 {
				return nil, fmt.Errorf("invalid transport %q", part)
			}
			network := c.protocol
			if network == "h3" {
				network = "udp"
			}
			networks := []string{network}
			if network == "dns" {
				networks = []string{"tcp", "udp"}
			}
			for _, network := range networks {
				key := network + "/" + c.addr
				if seen[key] {
					return nil, fmt.Errorf("duplicate transport %q", key)
				}
				seen[key] = true
			}
			raw = append(raw, c)
		default:
			return nil, fmt.Errorf("unknown listener protocol %q", c.protocol)
		}
	}
	if len(web)+len(raw) == 0 {
		return nil, fmt.Errorf("service listen config is empty")
	}
	return append(web, raw...), nil
}
