package service_test

import (
	"fmt"
	"github.com/api-go/crypto"
	"github.com/api-go/discover"
	"github.com/api-go/service"
	"github.com/api-go/service/credential"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

var testCallAES *crypto.Symmetric

func init() { crypto.OnSetDefaultAES(func(a *crypto.Symmetric) { testCallAES = a }) }

func checkLiveCalls(t *testing.T, ws *service.WebServer, registry string) {
	t.Helper()
	const app = "calls-live-target"
	root, err := credential.NewRoot(testCallAES)
	if err != nil {
		t.Fatal(err)
	}
	target := service.NewWebServer()
	target.Config.App = app
	target.Config.AccessTokenRoot = root
	caller := ws.Config.App
	token, err := credential.Issue(testCallAES, testCallAES, root, caller, app)
	if err != nil {
		t.Fatal(err)
	}
	grants := map[string]int{caller: 2}
	if err = target.UpdateAccessTokenCallers(grants); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if level, ok := target.ValidateAccessToken(r.Header.Get("Access-Token")); ok && level == 2 {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(403)
	}))
	defer server.Close()
	socket := fmt.Sprintf(".calls-%d", os.Getpid())
	push := func(tokens map[string]string) error {
		return service.PushLocalCalls(t.Context(), socket, caller, tokens)
	}
	if err = push(map[string]string{app: token}); err != nil {
		t.Fatal(err)
	}
	registerDiscoverFixture(t, registry, app, server.Listener.Addr().String())
	check := func(status int) {
		t.Helper()
		res, _ := discover.NewCaller(nil, nil).ManualDoWithNode("GET", app, "", "/", nil)
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		res.Response.Body.Close()
		if res.Response.StatusCode != status {
			t.Fatalf("got %d, expected %d", res.Response.StatusCode, status)
		}
	}
	check(204)
	if ws.UpdateCalls(map[string]service.CallConfig{app: {Token: root}}) == nil {
		t.Fatal("accepted root as token")
	}
	check(204)
	if err = target.UpdateAccessTokenCallers(nil); err != nil {
		t.Fatal(err)
	}
	check(403)
	if err = target.UpdateAccessTokenCallers(grants); err != nil {
		t.Fatal(err)
	}
	check(204)
	if push(map[string]string{app: root}) == nil {
		t.Fatal("root accepted")
	}
	check(204)
	if err = push(map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if (&discover.AppClient{}).CheckApp(app) || !discover.IsRegistered() {
		t.Fatal("call revocation or registration lost")
	}
}
