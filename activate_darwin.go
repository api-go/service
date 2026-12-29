//go:build darwin && cgo

package service

/*
#include <launch.h>
#include <stdlib.h>
*/
import "C"
import (
	"fmt"
	"net"
	"os"
	"syscall"
	"unsafe"
)

func activateSocket(name string) (net.Listener, error) {
	key := C.CString(name)
	defer C.free(unsafe.Pointer(key))
	var raw *C.int
	var count C.size_t
	if code := C.launch_activate_socket(key, &raw, &count); code != 0 {
		return nil, syscall.Errno(code)
	}
	defer C.free(unsafe.Pointer(raw))
	fds := unsafe.Slice(raw, int(count))
	if len(fds) != 1 {
		for _, fd := range fds {
			syscall.Close(int(fd))
		}
		return nil, fmt.Errorf("expected one descriptor, got %d", count)
	}
	syscall.CloseOnExec(int(fds[0]))
	file := os.NewFile(uintptr(fds[0]), name)
	defer file.Close()
	return net.FileListener(file)
}
