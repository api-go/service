package service_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/api-go/discover"
	"github.com/api-go/service"
)

func TestDiscoverHealthCanBeDisabledPerServer(t *testing.T) {
	first, second := service.NewWebServer(), service.NewWebServer()
	check := func(server *service.WebServer, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, discover.HealthPath, nil))
		if response.Code != want {
			t.Fatalf("health status %d, want %d", response.Code, want)
		}
	}
	check(first, http.StatusOK)
	first.SetDiscoverHealthEnabled(false)
	check(first, http.StatusNotFound)
	check(second, http.StatusOK)
	first.SetDiscoverHealthEnabled(true)
	check(first, http.StatusOK)
}
