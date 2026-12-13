//go:build !android || !cgo

package main

import (
	"errors"
	"syscall"
)

func bindHotspot(handle uint64, raw syscall.RawConn) error {
	return errors.New("native Android routing unavailable")
}
