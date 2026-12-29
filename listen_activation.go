package service

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// ListenTCP listens normally unless a named launchd socket is explicitly assigned.
// Never fall back to a fresh bind for a socket owned by the supervisor.
func ListenTCP(addr string) (net.Listener, error) {
	var selected string
	if spec := os.Getenv("SERVICE_LAUNCHD"); spec != "" {
		for _, part := range strings.Split(spec, ",") {
			endpoint, name, ok := strings.Cut(part, "=")
			if !ok || name == "" || endpoint == "" {
				return nil, fmt.Errorf("invalid SERVICE_LAUNCHD mapping")
			}
			if endpoint == addr {
				if selected != "" {
					return nil, fmt.Errorf("duplicate launchd address %s", addr)
				}
				selected = name
			}
		}
	}
	if selected == "" {
		return net.Listen("tcp", addr)
	}
	ln, err := activateSocket(selected)
	if err != nil {
		return nil, fmt.Errorf("launchd %s: %w", selected, err)
	}
	if _, ok := ln.(*net.TCPListener); !ok || ln.Addr().String() != addr {
		ln.Close()
		return nil, fmt.Errorf("unexpected launchd socket for %s", addr)
	}
	return ln, nil
}
