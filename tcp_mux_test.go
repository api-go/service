package service_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/api-go/service"
	"golang.org/x/net/http2"
)

func muxDial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	t.Cleanup(func() { c.Close() })
	return c
}

func TestTCPMuxHTTPAndRaw(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.URL.RequestURI()) }))
			defer target.Close()
			ws := service.NewWebServer()
			ws.Config.Listen = addr + ",http"
			ws.Host("*").Proxy(0, "/*", target.URL+"/")
			start := make(chan struct{})
			stopped := make(chan struct{})
			mux := service.TCPMux{Handlers: map[byte]func(context.Context, net.Conn){
				5: func(_ context.Context, c net.Conn) { io.CopyN(c, c, 8200) },
				7: func(ctx context.Context, c net.Conn) { close(start); <-ctx.Done(); close(stopped) },
			}}
			ws.SetTCPMux(addr, mux)
			delete(mux.Handlers, 5)
			if err := ws.Start(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ws.Stop(context.Background()) })
			// A silent client must not block HTTP or the binary protocol.
			slow := muxDial(t, ws.Addr)
			c := muxDial(t, ws.Addr)
			payload := append([]byte{5}, bytes.Repeat([]byte{0x89}, 8199)...)
			if _, err := c.Write(payload); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(payload))
			if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, payload) {
				t.Fatal("binary stream changed", err)
			}
			tr := &http.Transport{}
			defer tr.CloseIdleConnections()
			client := http.Client{Transport: tr, Timeout: 2 * time.Second}
			for _, path := range []string{"/plain?test=yes", "/again"} {
				r, err := client.Get("http://" + ws.Addr + path)
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err != nil || r.StatusCode != 200 || string(b) != path {
					t.Fatal("HTTP fallback", r.StatusCode, err)
				}
			}
			held := muxDial(t, ws.Addr)
			held.Write([]byte{7})
			select {
			case <-start:
			case <-time.After(2 * time.Second):
				t.Fatal("missing binary handler")
			}
			if err := ws.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			select {
			case <-stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("handler cancellation")
			}
			for _, conn := range []net.Conn{slow, held} {
				if _, err := conn.Read(make([]byte, 1)); err == nil {
					t.Fatal("connection survived shutdown")
				} else if e, ok := err.(net.Error); ok && e.Timeout() {
					t.Fatal("shutdown left connection open")
				}
			}
		})
	}
}
func TestTCPMuxDisabledAndTimeout(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		raw, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		m := service.TCPMux{Enabled: func() bool { return enabled }, Timeout: 80 * time.Millisecond, Handlers: map[byte]func(context.Context, net.Conn){5: func(context.Context, net.Conn) { t.Error("unexpected handler") }}}
		l := m.Wrap(ctx, raw)
		result := make(chan error, 1)
		go func() {
			c, err := l.Accept()
			if err == nil {
				c.Write([]byte("hi"))
				c.Close()
			}
			result <- err
		}()
		c := muxDial(t, l.Addr().String())
		b := make([]byte, 2)
		_, err = io.ReadFull(c, b)
		if enabled && err == nil || !enabled && (err != nil || string(b) != "hi") {
			t.Fatal("disabled must allow server-first protocols", err)
		}
		if e, ok := err.(net.Error); ok && e.Timeout() {
			t.Fatal("first byte timeout not enforced")
		}
		stop()
		select {
		case err = <-result:
			if (err == nil) == enabled {
				t.Fatal("unexpected Accept", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("blocked Accept")
		}
		l.Close()
	}
}

func TestTCPMuxH2CAndCapacity(t *testing.T) {
	ws := service.NewWebServer()
	const addr = "127.0.0.1:0"
	ws.Config.Listen = addr + ",h2c"
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteString("ok"); return true })
	started := make(chan struct{}, 2)
	ws.SetTCPMux(addr, service.TCPMux{MaxActive: 1, Handlers: map[byte]func(context.Context, net.Conn){
		5: func(ctx context.Context, c net.Conn) { started <- struct{}{}; <-ctx.Done() },
	}})
	if err := ws.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	held := muxDial(t, ws.Addr)
	held.Write([]byte{5})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("initial connection stalled")
	}
	full := muxDial(t, ws.Addr)
	full.Write([]byte{5})
	if _, err := full.Read(make([]byte, 1)); err == nil {
		t.Fatal("unbounded sessions")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("overloaded connection held")
	}
	tr := &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + ws.Addr + "/test")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.ProtoMajor != 2 || string(b) != "ok" || len(started) != 0 {
		t.Fatal("h2c fallback", resp.Status, err)
	}
}

func TestTCPMuxServeOnlyRegistered(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			l, err := net.Listen("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			stopped := make(chan struct{})
			srv := service.TCPMux{Handlers: map[byte]func(context.Context, net.Conn){
				0x16: func(ctx context.Context, c net.Conn) {
					defer close(stopped)
					if _, err := io.CopyN(c, c, 4); err != nil {
						t.Error(err)
					}
					// Cancellation must close the stream before Serve returns.
					_, err := c.Read(make([]byte, 1))
					if err == nil || ctx.Err() == nil {
						t.Error("handler not canceled")
					}
				},
			}}
			go func() { done <- srv.Serve(ctx, l) }()
			plain := muxDial(t, l.Addr().String())
			plain.Write([]byte{5})
			if _, err = plain.Read(make([]byte, 1)); err == nil {
				t.Fatal("unregistered connection accepted")
			} else if e, ok := err.(net.Error); ok && e.Timeout() {
				t.Fatal("unregistered protocol kept open")
			}
			held := muxDial(t, l.Addr().String())
			got := make([]byte, 4)
			want := []byte{0x16, 0, 9, 1}
			held.Write(want)
			if _, err = io.ReadFull(held, got); err != nil || !bytes.Equal(got, want) {
				t.Fatal("bad payload", err)
			}
			cancel()
			select {
			case err = <-done:
				if err != context.Canceled {
					t.Fatal("unexpected cause", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("did not shut down")
			}
			select {
			case <-stopped:
			default:
				t.Fatal("Serve returned before handler")
			}
		})
	}
}

// A listener adapter still has to satisfy net.Conn's concurrent Read contract.
func TestTCPMuxConcurrentRead(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := service.TCPMux{Handlers: map[byte]func(context.Context, net.Conn){5: func(context.Context, net.Conn) { t.Error("unexpected raw protocol") }}}
	wrapped := m.Wrap(t.Context(), l)
	defer wrapped.Close()
	client := muxDial(t, l.Addr().String())
	want := bytes.Repeat([]byte{55}, 2048)
	if _, err := client.Write(want); err != nil {
		t.Fatal(err)
	}
	c, err := wrapped.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	ready := make(chan struct{})
	got := make(chan int, 8)
	for range cap(got) {
		go func() {
			<-ready
			var p [1]byte
			n := 0
			for range len(want) / cap(got) {
				if _, err := io.ReadFull(c, p[:]); err != nil || p[0] != 55 {
					break
				}
				n++
			}
			got <- n
		}()
	}
	close(ready)
	total := 0
	for range cap(got) {
		total += <-got
	}
	if total != len(want) {
		t.Fatalf("read %d of %d bytes", total, len(want))
	}
}
