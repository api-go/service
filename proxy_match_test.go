package service_test

import (
	"errors"
	"github.com/api-go/service"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxyMatchAfterPath(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Seen", r.RequestURI) }))
	defer origin.Close()
	rules := []service.ProxyRule{{Path: "/item/(.*)", To: origin.URL + "/v1/$1", Match: &service.ProxyMatch{Script: "predicate"}}, {Path: "/*", To: origin.URL + "/v2/*"}}
	cfg := service.HostPolicy{Proxies: rules}
	if _, e := service.PrepareHostPolicy(cfg); e == nil {
		t.Fatal("ignored predicate")
	}
	compiled, runs := 0, 0
	cfg.CompileProxyMatch = func(m service.ProxyMatch) (service.ProxyPredicate, error) {
		compiled++
		return func(r *service.Request) (bool, error) {
			runs++
			if r.Method == "DELETE" {
				return false, errors.New("failed")
			}
			return r.Method == "POST", nil
		}, nil
	}
	p, e := service.PrepareHostPolicy(cfg)
	if e != nil {
		t.Fatal(e)
	}
	ws := service.NewWebServer()
	if e = ws.ReplaceHostPolicies(map[string]*service.PreparedHostPolicy{"example.test": p}); e != nil {
		t.Fatal(e)
	}
	for _, item := range []struct {
		method, path, want string
		code               int
	}{
		{"GET", "/item/x", "/v2/item/x", 200}, {"POST", "/item/x?p=1", "/v1/x?p=1", 200},
		{"DELETE", "/item/x", "", 403}, {"GET", "/other", "/v2/other", 200},
	} {
		r := httptest.NewRequest(item.method, "http://example.test"+item.path, nil)
		w := httptest.NewRecorder()
		ws.Handler().ServeHTTP(w, r)
		if w.Code != item.code || w.Header().Get("Seen") != item.want {
			t.Fatal(item, w.Code, w.Header().Get("Seen"))
		}
	}
	if compiled != 1 || runs != 3 {
		t.Fatal(compiled, runs)
	}
	for _, target := range []string{"orders.v2:rpc/*", "orders.v2:bad:name/*"} {
		_, e = service.PrepareHostPolicy(service.HostPolicy{Proxies: []service.ProxyRule{{Path: "/*", To: target}}})
		if (e == nil) != (target == "orders.v2:rpc/*") {
			t.Fatal(target, e)
		}
	}
}
