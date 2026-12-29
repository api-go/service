//go:build !darwin || !cgo

package service

import (
	"errors"
	"net"
)

func activateSocket(string) (net.Listener, error) {
	return nil, errors.New("launchd requires macOS with cgo")
}
