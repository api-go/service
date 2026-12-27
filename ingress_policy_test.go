package service_test

import (
	"github.com/api-go/service"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientIPPolicyTrustBoundary(t *testing.T) {
	cases := []struct{ name, mode, peer, forward, real, id, want string }{
		{"direct ignores forged ID", "direct", "192.0.2.5:3000", "203.0.113.1", "203.0.113.2", "forged", "192.0.2.5"},
		{"untrusted peer", "trusted", "192.0.2.5:3000", "203.0.113.1", "", "forged", "192.0.2.5"},
		{"rightmost untrusted hop", "trusted", "10.0.0.2:3000", "203.0.113.1, 198.51.100.4, 10.0.0.3", "", "", "198.51.100.4"},
		{"invalid hop stops trust", "trusted", "10.0.0.2:3000", "203.0.113.1, invalid", "", "", "10.0.0.2"},
		{"IPv6", "trusted", "[::1]:3000", "2001:db8::9", "", "", "2001:db8::9"},
		{"legacy compatibility", "legacy", "192.0.2.5:3000", "", "203.0.113.2", "relay", "203.0.113.2"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			ws := service.NewWebServer()
			ws.Config.NoLogGets = true
			if err := ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: test.mode, TrustedProxies: []string{"10.0.0.0/8", "::1/128"}}); err != nil {
				t.Fatal(err)
			}
			ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteString(r.ClientIp()); return true })
			request := httptest.NewRequest("GET", "http://example.test/", nil)
			request.RemoteAddr = test.peer
			request.Header.Set("X-Forwarded-For", test.forward)
			request.Header.Set("X-Real-IP", test.real)
			request.Header.Set("X-Request-Id", test.id)
			response := httptest.NewRecorder()
			ws.Handler().ServeHTTP(response, request)
			if response.Body.String() != test.want {
				t.Fatalf("got %q want %q", response.Body.String(), test.want)
			}
		})
	}
	ws := service.NewWebServer()
	if err := ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: "trusted", TrustedProxies: []string{"invalid"}}); err == nil {
		t.Fatal("accepted malformed CIDR")
	}
}

type unreadBody struct{ read bool }

func (b *unreadBody) Read(p []byte) (int, error) { b.read = true; return 0, io.EOF }
func (b *unreadBody) Close() error               { return nil }
func TestGateRunsBeforeProxyRedirectAndBody(t *testing.T) {
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	ws.Host("*").Proxy(0, "/upload", "http://127.0.0.1:1/upload")
	ws.ReplaceForceHTTPS("*", true)
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteHeader(429); return true })
	body := &unreadBody{}
	request := httptest.NewRequest("POST", "http://example.test/upload", nil)
	request.Body = body
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, request)
	if response.Code != 429 || body.read {
		t.Fatalf("code %d body read %v", response.Code, body.read)
	}
}
func TestManagedSnapshotPinnedAcrossPublish(t *testing.T) {
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	old, _ := service.PrepareHostPolicy(service.HostPolicy{Rewrites: []service.RewriteRule{{Path: "/x", To: "https://old.test/"}}})
	next, _ := service.PrepareHostPolicy(service.HostPolicy{Rewrites: []service.RewriteRule{{Path: "/x", To: "https://new.test/"}}})
	ws.ReplaceHostPolicies(map[string]*service.PreparedHostPolicy{"example.test": old})
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool {
		ws.ReplaceHostPolicies(map[string]*service.PreparedHostPolicy{"example.test": next})
		return false
	})
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, httptest.NewRequest("GET", "http://example.test/x", nil))
	if response.Header().Get("Location") != "https://old.test/" {
		t.Fatalf("mixed snapshot: %v", response.Header())
	}
}
func TestManagedPolicyValidationAndStaticBoundary(t *testing.T) {
	if _, err := service.PrepareHostPolicy(service.HostPolicy{Proxies: []service.ProxyRule{{Path: "/(", To: "http://example.test/"}}}); err == nil {
		t.Fatal("invalid regex accepted")
	}
	if _, err := service.PrepareHostPolicy(service.HostPolicy{Proxies: []service.ProxyRule{{Path: "/", To: "file:///secret"}}}); err == nil {
		t.Fatal("unsupported scheme accepted")
	}
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	ws.Host("*").Rewrite("/fallback", "https://fallback.test/")
	policy, _ := service.PrepareHostPolicy(service.HostPolicy{})
	ws.ReplaceHostPolicies(map[string]*service.PreparedHostPolicy{"*.example.test": policy})
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, httptest.NewRequest("GET", "http://a.example.test/fallback", nil))
	if response.Code != 404 {
		t.Fatalf("managed host fell back: %d", response.Code)
	}
}
func TestProxyAuthenticationDoesNotDefaultToAllow(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("upstream")) }))
	defer upstream.Close()
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	ws.Host("*").Proxy(1, "/private", upstream.URL+"/")
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, httptest.NewRequest("GET", "http://example.test/private", strings.NewReader("")))
	if response.Code != 403 {
		t.Fatalf("unauthenticated proxy status %d", response.Code)
	}
}
func BenchmarkIngressDirectGate(b *testing.B) {
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: "direct"})
	ws.SetRequestGate(func(r *service.Request, w *service.Response) bool { w.WriteHeader(200); return true })
	b.ReportAllocs()
	for b.Loop() {
		ws.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://example.test/", nil))
	}
}

func TestProxyPreservesHeadersAndResolvedIP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Real-IP") != "192.0.2.1" || r.Header.Get("Cookie") != "account=abc" || r.Header.Get("X-Api-Key") != "test-value" || r.Header.Get("X-Hop") != "" {
			t.Errorf("unexpected relay headers: %v", r.Header)
		}
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: "direct"})
	ws.ReplaceProxies("*", []service.ProxyRule{{Path: "/", To: upstream.URL + "/", DiscoverHeaders: true}})
	request := httptest.NewRequest("GET", "/", nil)
	request.Host = "example.test"
	request.Header.Set("X-Real-IP", "203.0.113.1")
	request.Header.Set("Cookie", "account=abc")
	request.Header.Set("X-Api-Key", "test-value")
	request.Header.Set("Connection", "X-Hop")
	request.Header.Set("X-Hop", "remove")
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("code %d", response.Code)
	}
}

func TestExternalProxyDefault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, k := range []string{"X-Device-ID", "X-Session-ID", "X-User-Agent", "X-Host", "X-Scheme", "X-Real-IP", "X-Discover-From-Node"} {
			if r.Header.Get(k) != "" {
				t.Errorf("internal %s", k)
			}
		}
		if r.Header.Get("Cookie") != "business=kept" || r.Header.Get("X-Forwarded-For") != "192.0.2.1" || r.Header.Get("X-Request-ID") == "" {
			t.Error("missing business cookie, client IP or trace")
		}
		w.Header().Add("Set-Cookie", "account=one; HttpOnly")
		w.Header().Add("Set-Cookie", "locale=zh")
		io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	ws := service.NewWebServer()
	ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: "direct"})
	ws.Host("*").Proxy(0, "/", upstream.URL+"/")
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Cookie", "business=kept")
	req.Header.Set("X-Discover-From-Node", "spoof")
	req.Header.Set("X-Forwarded-For", "203.0.113.1")
	rec := httptest.NewRecorder()
	ws.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "ok" || rec.Header().Get("Session-ID") != "" || rec.Header().Get("Device-ID") != "" || len(rec.Header().Values("Set-Cookie")) != 2 {
		t.Fatal("altered upstream response")
	}
}

func TestIdentityModesCustomKeys(t *testing.T) {
	for _, disabled := range []bool{true, false} {
		ws := service.NewWebServer()
		if !disabled {
			ws.Config.SessionMode, ws.Config.DeviceMode = "all", "all"
		}
		ws.SetClientKeys("Custom-Device", "Custom-App", "Custom-Session")
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Request-Id") == "" || r.Header.Get("X-User-Agent") == "" || r.Header.Get("X-Client-App-Name") != "sample" {
				t.Error("missing discovery metadata")
			}
			for _, key := range []string{"X-Session-Id", "X-Device-Id"} {
				if (r.Header.Get(key) == "") != disabled {
					t.Errorf("unexpected %s for disabled=%v", key, disabled)
				}
			}
			w.Header().Add("Set-Cookie", "account=1; Path=/")
		}))
		ws.ReplaceProxies("*", []service.ProxyRule{{Path: "/", To: upstream.URL + "/", DiscoverHeaders: true}})
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("User-Agent", "test")
		req.Header.Set("Custom-App-Name", "sample")
		rec := httptest.NewRecorder()
		ws.Handler().ServeHTTP(rec, req)
		upstream.Close()
		if rec.Code != 200 || (rec.Header().Get("Custom-Device") == "") != disabled || (rec.Header().Get("Custom-Session") == "") != disabled {
			t.Errorf("unexpected identities disabled=%v status=%d", disabled, rec.Code)
		}
		if disabled && (len(rec.Header().Values("Set-Cookie")) != 1 || rec.Header().Get("Set-Cookie") != "account=1; Path=/") {
			t.Error("business cookie altered")
		}
	}
}

func TestProxyIdentityAndFraming(t *testing.T) {
	for _, stateless := range []bool{false, true} {
		for _, disabled := range []bool{false, true} {
			for _, compact := range []bool{false, true} {
				ws := service.NewWebServer()
				if !disabled {
					ws.Config.SessionMode, ws.Config.DeviceMode = "all", "all"
				}
				ws.Config.CompactProxyLog = compact
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					data, e := io.ReadAll(r.Body)
					if e != nil || r.Header.Get("Cookie") != "business=keep" {
						t.Error("changed body or cookie")
					}
					want := int64(len(data))
					if r.URL.Query().Get("stream") == "1" {
						want = -1
					}
					if r.ContentLength != want || (len(r.TransferEncoding) > 0) != (want < 0) {
						t.Errorf("length=%d encoding=%v want=%d", r.ContentLength, r.TransferEncoding, want)
					}
					if (r.Header.Get("X-User-Agent") == "") != stateless {
						t.Error("discover metadata mismatch")
					}
					if len(data) > 0 {
						w.Header().Add("Set-Cookie", "business=updated; HttpOnly")
					}
					w.Write(data)
				}))
				ws.ReplaceProxies("*", []service.ProxyRule{{Path: "/", To: upstream.URL + "/", DiscoverHeaders: !stateless}})
				for _, body := range []io.Reader{strings.NewReader("known 中文"), struct{ io.Reader }{strings.NewReader("stream")}, nil} {
					r := httptest.NewRequest("POST", "/", body)
					if r.ContentLength < 0 {
						r.URL.RawQuery = "stream=1"
						r.TransferEncoding = []string{"chunked"}
					}
					r.Header.Set("Cookie", "business=keep")
					r.Header.Set("User-Agent", "demo")
					rec := httptest.NewRecorder()
					ws.Handler().ServeHTTP(rec, r)
					if rec.Code != 200 || (rec.Header().Get("Session-ID") == "") != disabled || (rec.Header().Get("Device-ID") == "") != disabled {
						t.Errorf("identity stateless=%t disabled=%t status=%d", stateless, disabled, rec.Code)
					}
					got := map[string]string{}
					for _, c := range rec.Result().Cookies() {
						got[c.Name] = c.Value
					}
					if body != nil {
						if len(got) != 1 || got["business"] != "updated" {
							t.Error("upstream cookie not preserved")
						}
					} else if (got["Session-ID"] == "") != disabled || (got["Device-ID"] == "") != disabled {
						t.Errorf("cookies stateless=%t disabled=%t", stateless, disabled)
					}
				}
				upstream.Close()
			}
		}
	}
}

func TestIdentityModes(t *testing.T) {
	for _, mode := range []string{"", "off", "headerOnly", "cookieOnly", "all"} {
		t.Run(mode, func(t *testing.T) {
			ws := service.NewWebServer()
			ws.Config.SessionMode, ws.Config.DeviceMode = mode, mode
			ws.Host("*").GET("/test", func(r *service.Request) string { return r.SessionId() + "|" + r.DeviceId() })
			for _, provided := range []bool{true, false} {
				r := httptest.NewRequest("GET", "/test", nil)
				for _, key := range []string{"Session-ID", "Device-ID"} {
					r.Header.Set("X-"+key, "spoof")
					if provided {
						r.Header.Set(key, "head")
						r.AddCookie(&http.Cookie{Name: key, Value: "stored"})
					}
				}
				w := httptest.NewRecorder()
				ws.Handler().ServeHTTP(w, r)
				h := mode == "headerOnly" || mode == "all"
				c := mode == "cookieOnly" || mode == "all"
				count := 0
				if c && (!provided || h) {
					count = 2
				}
				if len(w.Result().Cookies()) != count {
					t.Errorf("cookies %v", w.Result().Cookies())
				}
				for _, key := range []string{"Session-ID", "Device-ID"} {
					if (w.Header().Get(key) != "") != (h && !provided) {
						t.Errorf("unexpected %s", key)
					}
				}
				if provided || mode == "" || mode == "off" {
					want := "head|head"
					if mode == "" || mode == "off" {
						want = "|"
					} else if mode == "cookieOnly" {
						want = "stored|stored"
					}
					if w.Body.String() != want {
						t.Fatalf("got %q want %q", w.Body.String(), want)
					}
				}
			}
		})
	}
}

func TestSessionOffAndLazyAuth(t *testing.T) {
	ws := service.NewWebServer()
	ws.Host("*").GET("/secured", func() string { return "ok" }).Auth(1)
	id := service.IDMaker.Get(12)
	stored := service.NewSession(id, nil)
	stored.SetAuthLevel(1)
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}
	check := func(path string, status int) {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Session-ID", id)
		r.Header.Set("X-Session-ID", id)
		w := httptest.NewRecorder()
		ws.Handler().ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", path, w.Code, status)
		}
	}
	check("/secured", 403)
	ws.Host("*").GET("/disabled", func(s *service.Session) string {
		if s.Save() == nil || s.GetAuthLevel() != 0 {
			t.Error("disabled session reached storage")
		}
		return "ok"
	})
	check("/disabled", 200)
	ws.Config.SessionMode = "headerOnly"
	check("/secured", 200)
	ws.Host("*").GET("/lazy", func(s *service.Session) string {
		stored.SetAuthLevel(2)
		if err := stored.Save(); err != nil {
			t.Error(err)
		}
		if s.GetAuthLevel() != 2 {
			t.Error("session loaded before first access")
		}
		return "ok"
	})
	check("/lazy", 200)
}

func TestIdentityFromDownstream(t *testing.T) {
	backend := service.NewWebServer()
	backend.Host("*").GET("/", func(r *service.Request) string { return r.SessionId() + "|" + r.DeviceId() })
	srv := httptest.NewServer(backend.Handler())
	defer srv.Close()
	gateway := service.NewWebServer()
	backend.Config.SessionMode, backend.Config.DeviceMode = "all", "all"
	gateway.Host("*").Proxy(0, "/", srv.URL+"/")
	r := httptest.NewRequest("GET", "/", nil)
	first := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(first, r)
	session, device := first.Header().Get("Session-ID"), first.Header().Get("Device-ID")
	if session == "" || device == "" || len(first.Result().Cookies()) != 2 || first.Body.String() != session+"|"+device {
		t.Fatal("missing downstream identities")
	}
	r = httptest.NewRequest("GET", "/", nil)
	for _, ck := range first.Result().Cookies() {
		r.AddCookie(ck)
	}
	next := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(next, r)
	if next.Body.String() != first.Body.String() || len(next.Result().Cookies()) != 0 {
		t.Fatal("downstream session was not reused")
	}
}

func TestManagedDiscoverHeadersPerRule(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Business") != "kept" || r.Header.Get("X-Request-ID") == "" {
			t.Error("missing business or trace")
		}
		for _, name := range []string{"X-Session-Id", "X-Device-Id", "X-User-Id", "X-Host", "X-Scheme", "X-Client-App-Name", "X-Client-App-Version", "X-Discover-Test"} {
			if (r.Header.Get(name) != "") != (r.URL.Path == "/internal") {
				t.Errorf("%s: unexpected %s", r.URL.Path, name)
			}
		}
	}))
	defer backend.Close()
	ws := service.NewWebServer()
	policy, err := service.PrepareHostPolicy(service.HostPolicy{Proxies: []service.ProxyRule{
		{Path: "/api/*", To: backend.URL + "/*"},
		{Path: "/trusted/(.*)", To: backend.URL + "/$1", DiscoverHeaders: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = ws.ReplaceHostPolicies(map[string]*service.PreparedHostPolicy{"example.test": policy}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/public", "/trusted/internal", "/api/public"} {
		r := httptest.NewRequest("GET", "http://example.test"+path, nil)
		for _, name := range []string{"X-Business", "X-Session-Id", "X-Device-Id", "X-User-Id", "App-Name", "App-Version", "X-Discover-Test"} {
			r.Header.Set(name, "kept")
		}
		w := httptest.NewRecorder()
		ws.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
}

func TestProxyConfigDiscoverHeaders(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Seen", r.Header.Get("X-Host")) }))
	defer backend.Close()
	ws := service.NewWebServer()
	ws.Config.Proxies = map[string]map[string]any{"*": {"/trusted": map[string]any{"To": backend.URL + "/", "DiscoverHeaders": true}, "/public": backend.URL + "/"}}
	ws.ApplyConfig()
	for _, path := range []string{"/trusted", "/public"} {
		w := httptest.NewRecorder()
		ws.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://example.test"+path, nil))
		if w.Code != 200 || (w.Header().Get("Seen") != "") != (path == "/trusted") {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
	}
}
