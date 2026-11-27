package service_test

import (
	"github.com/api-go/service"
	"net/http/httptest"
	"testing"
)

func TestDiscoverHealthPathIsNotMounted(t *testing.T) {
	ws := service.NewWebServer()
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, httptest.NewRequest("GET", "/_discover/health", nil))
	if response.Code != 404 {
		t.Fatalf("retired health path returned %d", response.Code)
	}
}

func TestDiscoverIngressMetadataUsesResolvedIP(t *testing.T) {
	ws := service.NewWebServer()
	ws.Config.NoLogGets = true
	if err := ws.SetClientIPPolicy(service.ClientIPPolicy{Mode: "direct"}); err != nil {
		t.Fatal(err)
	}
	ws.SetRequestGate(func(request *service.Request, response *service.Response) bool {
		headers := request.Request.Header
		for name, want := range map[string]string{"X-Real-IP": "192.0.2.8", "X-Host": "entry.example", "X-Scheme": "http", "X-User-Agent": "browser"} {
			if headers.Get(name) != want {
				t.Errorf("%s=%q want %q", name, headers.Get(name), want)
			}
		}
		if headers.Get("X-Request-ID") == "" || len(headers.Values("X-App-Labels")) != 2 {
			t.Error(headers)
		}
		response.WriteString("OK")
		return true
	})
	incoming := httptest.NewRequest("GET", "http://entry.example/", nil)
	incoming.RemoteAddr = "192.0.2.8:3000"
	incoming.Header.Set("X-Real-IP", "203.0.113.1")
	incoming.Header.Set("User-Agent", "browser")
	incoming.Header["X-App-Labels"] = []string{"a", "b"}
	response := httptest.NewRecorder()
	ws.Handler().ServeHTTP(response, incoming)
	if response.Body.String() != "OK" {
		t.Fatal(response.Body.String())
	}
}
