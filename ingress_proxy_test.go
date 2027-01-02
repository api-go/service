package service_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/api-go/log"

	gohttp "github.com/api-go/http"
	"github.com/api-go/service"
)

func TestProxyProtocolPolicies(t *testing.T) {
	ws := service.NewWebServer()
	for _, tc := range []struct {
		client   service.ClientIPPolicy
		external gohttp.ExternalAddressPolicy
	}{
		{client: service.ClientIPPolicy{TrustedProxies: []string{"invalid"}}},
		{external: gohttp.ExternalAddressPolicy{TrustedProxies: []string{"invalid"}}},
	} {
		if err := ws.EnableProxyProtocol(tc.client, tc.external); err == nil {
			t.Errorf("accepted invalid policy %+v", tc)
		}
	}
	if err := ws.EnableProxyProtocol(service.ClientIPPolicy{}, gohttp.ExternalAddressPolicy{}); err != nil {
		t.Fatal(err)
	}
}

func TestProxyProtocolRetainsInternalRelay(t *testing.T) {
	ws := service.NewWebServer()
	if err := ws.EnableProxyProtocol(service.ClientIPPolicy{}, gohttp.ExternalAddressPolicy{}); err != nil {
		t.Fatal(err)
	}
	ws.Config.Listen = "127.0.0.1:0,http"
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool {
		w.WriteString(r.ClientIp())
		return true
	})
	if err := ws.Start(context.Background(), log.DefaultLogger); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	for _, tc := range []struct{ headers, want string }{
		{"", "127.0.0.1"},
		{"X-Real-IP: 192.0.2.8\r\n", "127.0.0.1"},
		{"X-Request-ID: relay\r\nX-Real-IP: 192.0.2.8\r\nX-Forwarded-For: 203.0.113.9\r\n", "192.0.2.8"},
	} {
		c, err := net.DialTimeout("tcp", ws.Addrs[0], 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := io.WriteString(c, "PROXY TCP4 198.51.100.7 192.0.2.1 1234 80\r\nGET / HTTP/1.1\r\nHost: example.test\r\n"+tc.headers+"\r\n"); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(body) != tc.want {
			t.Fatalf("headers %q got %q, %v, want %s", tc.headers, body, err, tc.want)
		}
	}
}

func TestSecureClientIPConfig(t *testing.T) {
	for _, tc := range []struct{ peer, header, real, want string }{
		{"", "", "192.0.2.8", "127.0.0.1"},
		{"192.0.2.1", "", "192.0.2.8", "127.0.0.1"},
		{"127.0.0.1", "", "192.0.2.8", "192.0.2.8"},
		{"127.0.0.0/8", "", "", "198.51.100.8"},
		{"127.0.0.1", "", "invalid", "127.0.0.1"},
		{"127.0.0.1", "X-Forwarded-For", "192.0.2.8", "198.51.100.8"},
	} {
		ws := service.NewWebServer()
		ws.Config.Listen = "127.0.0.1:0,http"
		ws.Config.AcceptXRealIpWithoutRequestId = true
		ws.Config.ClientIP = service.ClientIPPolicy{Mode: "secure", Header: tc.header}
		if tc.peer != "" {
			ws.Config.ClientIP.TrustedProxies = []string{tc.peer}
		}
		ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteString(r.ClientIp()); return true })
		if err := ws.Start(context.Background(), log.DefaultLogger); err != nil {
			t.Fatal(err)
		}
		defer ws.Stop(context.Background())
		req := httptest.NewRequest("GET", "http://example.test/", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-Request-ID", "forged")
		if tc.real != "" {
			req.Header.Set("X-Real-IP", tc.real)
		}
		req.Header.Set("X-Forwarded-For", "198.51.100.8")
		rec := httptest.NewRecorder()
		ws.Handler().ServeHTTP(rec, req)
		if rec.Body.String() != tc.want {
			t.Fatalf("%+v: got %s", tc, rec.Body.String())
		}
	}
}

func BenchmarkProxyProtocolHTTP(b *testing.B) {
	for _, keep := range []bool{true, false} {
		for _, enabled := range []bool{false, true} {
			b.Run(fmt.Sprintf("keep=%t/proxy=%t", keep, enabled), func(b *testing.B) {
				ws := service.NewWebServer()
				ws.Config.Listen = "127.0.0.1:0,http"
				ws.Config.NoLogGets = true
				if enabled {
					if err := ws.EnableProxyProtocol(service.ClientIPPolicy{}, gohttp.ExternalAddressPolicy{}); err != nil {
						b.Fatal(err)
					}
				}
				ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteHeader(200); return true })
				if err := ws.Start(context.Background(), log.DefaultLogger); err != nil {
					b.Fatal(err)
				}
				defer ws.Stop(context.Background())
				client := http.Client{Transport: &http.Transport{DisableKeepAlives: !keep}}
				defer client.CloseIdleConnections()
				url := "http://" + ws.Addrs[0] + "/"
				b.ReportAllocs()
				for b.Loop() {
					resp, err := client.Get(url)
					if err != nil {
						b.Fatal(err)
					}
					resp.Body.Close()
				}
			})
		}
	}
}

func TestTCPMuxTrustedProxyMetadata(t *testing.T) {
	const addr = "127.0.0.1:0"
	ws := service.NewWebServer()
	if err := ws.EnableProxyProtocol(service.ClientIPPolicy{Mode: "secure", TrustedProxies: []string{"127.0.0.1"}}, gohttp.ExternalAddressPolicy{}); err != nil {
		t.Fatal(err)
	}
	ws.Config.Listen = addr + ",http"
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteString(r.ClientIp()); return true })
	ws.SetTCPMux(addr, service.TCPMux{Handlers: map[byte]func(context.Context, net.Conn){
		5: func(_ context.Context, c net.Conn) { io.CopyN(c, c, 3) },
	}})
	if err := ws.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	for _, tc := range []struct{ header, want string }{
		{"PROXY TCP4 192.0.2.8 192.0.2.1 1234 80\r\n", "192.0.2.8"},
		{"PROXY TCP6 2001:db8::8 2001:db8::1 1234 80\r\n", "2001:db8::8"},
	} {
		c := muxDial(t, ws.Addr)
		if _, err := io.WriteString(c, tc.header+"GET / HTTP/1.1\r\nHost: example.test\r\nX-Real-IP: 192.0.2.7\r\nConnection: close\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(body) != tc.want {
			t.Fatalf("got %s, %v, want %s", body, err, tc.want)
		}
		raw := muxDial(t, ws.Addr)
		if _, err = io.WriteString(raw, tc.header+"\x05ok"); err != nil {
			t.Fatal(err)
		}
		var out [3]byte
		if _, err = io.ReadFull(raw, out[:]); err != nil || string(out[:]) != "\x05ok" {
			t.Fatal("raw payload", err)
		}
	}
}
