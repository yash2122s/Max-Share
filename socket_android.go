//go:build android && cgo

package main

/*
#cgo LDFLAGS: -landroid
#include <android/multinetwork.h>
*/
import "C"
import (
	"errors"
	"syscall"
)

func bindHotspot(handle uint64, raw syscall.RawConn) error {
	var failed bool
	err := raw.Control(func(fd uintptr) {
		failed = C.android_setsocknetwork(C.net_handle_t(handle), C.int(fd)) != 0
	})
	if err != nil {
		return err
	}
	if failed {
		return errors.New("Android could not bind the hotspot socket")
	}
	return nil
}
