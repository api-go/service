package service_test

import (
	"context"
	"github.com/api-go/dns"
	"github.com/api-go/service"
	"net"
	"testing"
)

func TestDNSLifecycle(t *testing.T) {
	p, err := dns.Compile(dns.Config{Rules: []dns.Rule{{Action: "records", Domain: "service.test", Value: "A 192.0.2.42"}}}, dns.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ws := service.NewWebServer()
	ws.Config.Listen = "127.0.0.1:0,http"
	ws.SetDNSHandler(p)
	if err = ws.Start(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	defer ws.Stop(context.Background())
	if err = ws.ReconcileForTest(ws.Config.Listen + "|127.0.0.1:0,dns"); err != nil {
		t.Fatal(err)
	}
	addr := ws.Addrs[1]
	if len(ws.DNSBindings()) != 1 || ws.DNSBindings()[0] != addr {
		t.Fatal("binding not visible")
	}
	r, err := service.DNSResolver(addr)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := r.LookupHost(t.Context(), "service.test.")
	if err != nil || len(ips) != 1 || ips[0] != "192.0.2.42" {
		t.Fatal(ips, err)
	}
	if len(ws.TransportBindings()) != 0 {
		t.Fatal("DNS exposed as L4")
	}
	if err = ws.ReconcileForTest(ws.Config.Listen); err != nil {
		t.Fatal(err)
	}
	if len(ws.DNSBindings()) != 0 {
		t.Fatal("binding not removed")
	}
	tcp, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	udp.Close()
}
