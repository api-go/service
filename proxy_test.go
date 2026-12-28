package service_test

import (
	"context"
	"github.com/api-go/discover"
	"github.com/api-go/service"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRewrite(t *testing.T) {
	ws := service.NewWebServer()
	// 注册重写规则
	ws.Host("*").Rewrite("/old", "/new")
	ws.Host("*").Rewrite("/regex/(.*)", "/target/$1")

	// 注册目标服务
	ws.Host("*").ANY("/new", func() string { return "new content" }).Memo("new")
	ws.Host("*").ANY("/target/123", func() string { return "target content" }).Memo("target")

	rh := ws.Handler()

	// 测试精确匹配重写
	req1 := httptest.NewRequest("GET", "/old", nil)
	w1 := httptest.NewRecorder()
	rh.ServeHTTP(w1, req1)
	if w1.Body.String() != "new content" {
		t.Errorf("Expected 'new content', got '%s'", w1.Body.String())
	}

	// 测试正则匹配重写
	req2 := httptest.NewRequest("GET", "/regex/123", nil)
	w2 := httptest.NewRecorder()
	rh.ServeHTTP(w2, req2)
	if w2.Body.String() != "target content" {
		t.Errorf("Expected 'target content', got '%s'", w2.Body.String())
	}
}

func TestProxyDirect(t *testing.T) {
	ws := service.NewWebServer()
	// 启动后端服务器
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Backend", "ok")
		w.Write([]byte("backend content"))
	}))
	defer backend.Close()

	// 注册代理规则
	ws.Host("*").Proxy(0, "/proxy", backend.URL+"/hello")

	rh := ws.Handler()
	req := httptest.NewRequest("GET", "/proxy", nil)
	w := httptest.NewRecorder()
	rh.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", w.Code)
	}
	if w.Header().Get("X-Backend") != "ok" {
		t.Error("Header X-Backend mismatch")
	}
	if w.Body.String() != "backend content" {
		t.Errorf("Expected 'backend content', got '%s'", w.Body.String())
	}
}

func TestProxyDiscoverCookieIsolation(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "sid=alice; Path=/; HttpOnly")
		w.Header().Add("Set-Cookie", "theme=light; Path=/")
		w.Write([]byte("cookie=" + r.Header.Get("Cookie")))
	}))
	defer backend.Close()
	const app = "service-cookie-upstream"
	addr := backend.Listener.Addr().String()
	ws := service.NewWebServer()
	ws.Config.Listen = "127.0.0.1:0,h2c"
	ws.Config.Register = "redis://127.0.0.1:6379/15"
	ws.Config.App = "service-cookie-ingress-test"
	if err := ws.Start(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	discover.AddExternalApp(app, "1")
	registerDiscoverFixture(t, ws.Config.Register, app, addr)
	ws.Host("*").Proxy(0, "/proxy", app+"/")
	handler := ws.Handler()
	for _, cookie := range []string{"sid=alice", "", "sid=bob", ""} {
		req := httptest.NewRequest(http.MethodGet, "/proxy", nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusOK || response.Body.String() != "cookie="+cookie {
			t.Fatalf("cookie %q: status %d, body %q", cookie, response.Code, response.Body.String())
		}
		if got := response.Header().Values("Set-Cookie"); len(got) != 2 || got[0] != "sid=alice; Path=/; HttpOnly" || got[1] != "theme=light; Path=/" {
			t.Fatalf("Set-Cookie: %q", got)
		}
	}
}
