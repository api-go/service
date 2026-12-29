package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"github.com/api-go/cast"
	"github.com/api-go/file"
	"github.com/api-go/safe"
	"github.com/api-go/service/credential"
)

type callSnapshot struct {
	App    string
	Clear  bool
	Tokens map[string]string
}

// EncodeManagedCalls serializes encrypted caller envelopes for private deployment channels.
func EncodeManagedCalls(app string, tokens map[string]string) ([]byte, error) {
	if app == "" || tokens == nil {
		return nil, errors.New("missing call snapshot")
	}
	return cast.ToJSONBytes(callSnapshot{app, len(tokens) == 0, tokens})
}

// PushLocalCalls delivers a full set of Gateway-issued caller envelopes.
// The endpoint must be a trusted instance's private Unix socket.
func PushLocalCalls(ctx context.Context, socket, app string, tokens map[string]string) error {
	if tokens == nil {
		return errors.New("missing call snapshot")
	}
	data, err := EncodeManagedCalls(app, tokens)
	if err != nil {
		return err
	}
	defer safe.ZeroMemory(data)
	req, err := http.NewRequestWithContext(ctx, "PUT", "http://localhost/calls", bytes.NewReader(data))
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		return errors.New("local call snapshot rejected")
	}
	return nil
}

func (ws *WebServer) startCallSocket(app string) error {
	path := fmt.Sprintf(".calls-%d", os.Getpid())
	mode := os.FileMode(0600)
	switch os.Getenv("GATEWAY_CALLS_SOCKET") {
	case "1":
		dir, err := os.Stat(".")
		if err != nil || dir.Mode().Perm()&0077 != 0 {
			return errors.New("Gateway calls require a private working directory")
		}
	case "container":
		// Gateway mounts one directory per revision under a host-only 0700 parent.
		// Inherit the deployment user's group from its setgid directory.
		path = "/run/gateway-calls/control.sock"
		mode = 0660
		dir, e := os.Stat("/run/gateway-calls")
		if e != nil || !dir.IsDir() || dir.Mode()&os.ModeSetgid == 0 {
			return errors.New("invalid Gateway calls mount")
		}
	default:
		return nil
	}
	if old, e := os.Lstat(path); e == nil && old.Mode()&os.ModeSocket != 0 {
		if c, e := net.DialTimeout("unix", path, time.Second); e == nil {
			c.Close()
			return errors.New("Gateway calls socket in use")
		} else if errors.Is(e, syscall.ECONNREFUSED) {
			if e = file.Remove(path); e != nil {
				return e
			}
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err = os.Chmod(path, mode); err != nil {
		l.Close()
		return err
	}
	owned := map[string]bool{}
	if raw := os.Getenv("CALLS"); raw != "" {
		initial, e := cast.FromJSON[map[string]CallConfig](raw)
		if e != nil {
			l.Close()
			return errors.New("invalid Gateway initial calls")
		}
		aes, _ := currentServiceAES()
		for name, c := range initial {
			wire, managed, e := credential.OpenCaller(aes, c.Token)
			safe.ZeroMemory(wire)
			if managed && e == nil {
				owned[name] = true
			}
		}
	}
	server := &http.Server{ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second, MaxHeaderBytes: 4096}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/calls" {
			w.WriteHeader(404)
			return
		}
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		defer safe.ZeroMemory(raw)
		if e != nil {
			w.WriteHeader(400)
			return
		}
		snap, e := cast.FromJSON[callSnapshot](raw)
		if e != nil || snap.App != app || snap.Clear != (len(snap.Tokens) == 0) {
			w.WriteHeader(400)
			return
		}
		ws.lifecycleMu.Lock()
		defer ws.lifecycleMu.Unlock()
		if ws.callSocket != server || !ws.discoverStarted {
			w.WriteHeader(409)
			return
		}
		next := maps.Clone(ws.Config.Calls)
		if next == nil {
			next = map[string]CallConfig{}
		}
		aes, _ := currentServiceAES()
		for name := range owned {
			if _, ok := snap.Tokens[name]; !ok {
				delete(next, name)
			}
		}
		for name, token := range snap.Tokens {
			wire, ok, e := credential.OpenCaller(aes, token)
			safe.ZeroMemory(wire)
			if !ok || e != nil {
				w.WriteHeader(422)
				return
			}
			c := next[name]
			c.Token = token
			next[name] = c
		}
		if ws.updateCallsLocked(next) != nil {
			w.WriteHeader(422)
			return
		}
		clear(owned)
		for name := range snap.Tokens {
			owned[name] = true
		}
		w.WriteHeader(204)
	})
	ws.callSocket = server
	go server.Serve(l)
	return nil
}
