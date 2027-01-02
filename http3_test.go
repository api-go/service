package service_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/api-go/service"
	"github.com/quic-go/quic-go/http3"
)

func TestHTTP3Lifecycle(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1"} {
		t.Run(ip, func(t *testing.T) {
			cert := httptest.NewTLSServer(nil)
			defer cert.Close()
			pool := x509.NewCertPool()
			pool.AddCert(cert.Certificate())
			ws := service.NewWebServer()
			ws.Config.AutoCertDir = t.TempDir()
			ws.SetCertificateProvider(func(info *tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert.TLS.Certificates[0], nil })
			ws.SetRequestGate(func(r *service.Request, w *service.Response) bool {
				body, e := io.ReadAll(r.Body)
				if e != nil || r.TLS == nil || r.URL.IsAbs() || r.URL.Host != "" {
					w.WriteHeader(400)
					return true
				}
				w.WriteString(r.URL.RequestURI())
				w.Flush()
				w.Write(body)
				return true
			})
			tcp, e := net.Listen("tcp", net.JoinHostPort(ip, "0"))
			if e != nil {
				t.Fatal(e)
			}
			addr := tcp.Addr().String()
			tcp.Close()
			base := addr + ",https"
			both := base + "|" + addr + ",h3"
			busy, e := net.ListenPacket("udp", addr)
			if e != nil {
				t.Fatal(e)
			}
			defer busy.Close()
			ws.Config.Listen = base
			if e = ws.Start(t.Context(), nil); e != nil {
				t.Fatal(e)
			}
			t.Cleanup(func() { _ = ws.Stop(context.Background()) })
			tlsCfg := &tls.Config{RootCAs: pool}
			h2 := &http.Transport{TLSClientConfig: tlsCfg.Clone(), ForceAttemptHTTP2: true}
			defer h2.CloseIdleConnections()
			one := &http.Transport{TLSClientConfig: tlsCfg.Clone(), TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}
			defer one.CloseIdleConnections()
			check := func(tr http.RoundTripper, major int, alt bool) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, "POST", "https://"+addr+"/p?q=1", strings.NewReader("payload"))
				res, err := tr.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				b, err := io.ReadAll(res.Body)
				_, port, _ := net.SplitHostPort(addr)
				want := ""
				if alt {
					want = fmt.Sprintf(`h3=":%s"; ma=300`, port)
				}
				if err != nil || string(b) != "/p?q=1payload" || res.ProtoMajor != major || res.Header.Get("Alt-Svc") != want {
					t.Fatalf("%v %q %v %v", res.Proto, b, res.Header, err)
				}
			}
			check(h2, 2, false)
			if ws.ReconcileForTest(both) != nil {
				t.Fatal("occupied UDP broke HTTPS")
			}
			busy.Close()
			check(h2, 2, false)
			for range 2 {
				ws.Config.DisableHTTP3 = false
				if e = ws.ReconcileForTest(base); e != nil {
					t.Fatal(e)
				}
				if len(ws.TransportBindings()) != 0 {
					t.Fatal("HTTP/3 exposed as raw UDP")
				}
				check(h2, 2, true)
				check(one, 1, true)
				h3 := &http3.Transport{TLSClientConfig: tlsCfg.Clone()}
				defer h3.Close()
				check(h3, 3, false)
				ws.Config.DisableHTTP3 = true
				if e = ws.ReconcileForTest(base); e != nil {
					t.Fatal(e)
				}
				check(h2, 2, false)
			}
			ws.Config.DisableHTTP3 = false
			if e = ws.ReconcileForTest(both); e != nil {
				t.Fatal(e)
			}
			if e = ws.Stop(t.Context()); e != nil {
				t.Fatal(e)
			}
			u, e := net.ListenPacket("udp", addr)
			if e != nil {
				t.Fatal(e)
			}
			u.Close()
		})
	}
	for _, spec := range []string{":443,h3|:443,udp", ":443,h3|:443,h3", ":443,h3,x"} {
		if _, e := service.ParseBindingsForTest(spec); e == nil {
			t.Fatal(spec)
		}
	}
}
