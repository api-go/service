package service_test

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/api-go/service"
	"golang.org/x/net/http2"
)

func TestHTTP2ProxyRequestGate(t *testing.T) {
	ws := service.NewWebServer()
	ws.Config.Listen = "127.0.0.1:0,https"
	ws.Config.AutoCertDir = t.TempDir()
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	ws.SetCertificateProvider(func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert.TLS.Certificates[0], nil })
	ws.SetProxyRequestGate(func(r *service.Request, w *service.Response) bool {
		if r.TLS == nil || r.TLS.ServerName != "example.com" || !r.TLS.HandshakeComplete {
			t.Error("lost outer TLS state")
		}
		w.Header().Set("URL", r.URL.String())
		w.WriteHeader(204)
		return true
	})
	if err := ws.Start(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	cfg := cert.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	cfg.ServerName = "example.com"
	cfg.NextProtos = []string{"h2"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", ws.Addrs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cc, err := new(http2.Transport).NewClientConn(c)
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	for _, tc := range []struct{ method, uri, want string }{
		{"CONNECT", "https://target.test:443", "//target.test:443"},
		{"GET", "http://target.test/file?q=1", "http://target.test/file?q=1"},
		{"GET", "https://example.com/file", "/file"},
	} {
		req, err := http.NewRequestWithContext(ctx, tc.method, tc.uri, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-Proto", "http")
		res, err := cc.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 204 || res.ProtoMajor != 2 || res.Header.Get("URL") != tc.want {
			t.Error(tc.method, tc.uri, res.Status, res.Proto, res.Header.Get("URL"))
		}
	}
}

func TestRelayWriterStatus(t *testing.T) {
	for _, code := range []int{200, 403, 407, 502} {
		rec := httptest.NewRecorder()
		response := service.NewResponse(rec, nil)
		w := service.RelayWriter(response)
		if code != 200 {
			w.WriteHeader(code)
		}
		if _, err := w.Write([]byte("private response")); err != nil {
			t.Fatal(err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil || !rec.Flushed {
			t.Fatal("flush", err)
		}
		if response.Code != code || rec.Code != code || len(response.GetBody()) != 0 || rec.Body.String() != "private response" {
			t.Fatal("unexpected relay status or body sample", code)
		}
	}
}
