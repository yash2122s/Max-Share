//go:build android && arm64

package main

import (
	"log"
	"os"
	"syscall"
)

func reserve(f *os.File, n int64) {
	// KEEP_SIZE: allocation must not change the logical EOF used for resume.
	if err := syscall.Fallocate(int(f.Fd()), 1, 0, n); err != nil {
		log.Printf("preallocation unavailable: %v", err)
	}
}
