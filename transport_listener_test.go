package service_test

import (
	"context"
	"github.com/api-go/service"
	"net"
	"testing"
	"time"
)

type rawProbe struct{}

func (rawProbe) ServeTCP(ctx context.Context, l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		c.Write([]byte("echo"))
		c.Close()
	}
}
func (rawProbe) ServeUDP(ctx context.Context, u net.PacketConn) {
	for {
		_, addr, e := u.ReadFrom(make([]byte, 32))
		if e != nil {
			return
		}
		u.WriteTo([]byte("echo"), addr)
	}
}
func TestTransportListeners(t *testing.T) {
	for _, host := range []string{"127.0.0.1:0", "[::1]:0"} {
		ws := service.NewWebServer()
		ws.SetTransportHandler(rawProbe{})
		ws.Config.Listen = host + ",tcp|" + host + ",udp|" + host + ",http"
		if e := ws.Start(t.Context(), nil); e != nil {
			t.Fatal(e)
		}
		if len(ws.TransportBindings()) != 2 || len(ws.Addrs) != 3 {
			t.Fatal(ws.Addrs)
		}
		for _, b := range ws.TransportBindings() {
			c, e := net.DialTimeout(b.Network, b.Address, time.Second)
			if e != nil {
				t.Fatal(e)
			}
			c.SetDeadline(time.Now().Add(time.Second))
			if b.Network == "udp" {
				c.Write([]byte("ping"))
			}
			buf := make([]byte, 32)
			n, e := c.Read(buf)
			c.Close()
			if e != nil || string(buf[:n]) != "echo" {
				t.Fatal(e)
			}
		}
		if e := ws.Stop(t.Context()); e != nil || len(ws.TransportBindings()) != 0 {
			t.Fatal(e)
		}
	}
	for _, spec := range []string{":0,unknown", ":0,tcp,test|:0,tcp,test", ":0,udp"} {
		ws := service.NewWebServer()
		ws.Config.Listen = spec
		if ws.Start(t.Context(), nil) == nil {
			ws.Stop(t.Context())
			t.Fatal(spec)
		}
	}
}

func TestTransportStandardPorts(t *testing.T) {
	got, err := service.ParseBindingsForTest(":443,tcp|:80,tcp")
	if err != nil || len(got) != 2 || got[0] != (service.TransportBinding{Network: "tcp", Address: ":443"}) || got[1] != (service.TransportBinding{Network: "tcp", Address: ":80"}) {
		t.Fatalf("unexpected raw listeners %v, %v", got, err)
	}
	for _, value := range []string{":443,tcp,follow", ":80,tcp|:80,tcp", ":80,tcp|:443,udp,alias"} {
		if _, err := service.ParseBindingsForTest(value); err == nil {
			t.Fatal("accepted invalid transport", value)
		}
	}
}
