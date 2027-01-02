package service

import (
	"net"
	"os"

	"github.com/api-go/dns"
)

// DNSResolver builds an opt-in resolver without changing the host resolver.
func DNSResolver(address string) (*net.Resolver, error) { return dns.Resolver(address) }

// SERVICE_DNS is an explicit per-process opt-in for managed Go applications.
// Install before any application goroutines start. Do not mutate it on reload.
func init() {
	if address := os.Getenv("SERVICE_DNS"); address != "" {
		r, err := DNSResolver(address)
		if err != nil {
			panic("invalid SERVICE_DNS: expected IP:port")
		}
		net.DefaultResolver = r
	}
}
