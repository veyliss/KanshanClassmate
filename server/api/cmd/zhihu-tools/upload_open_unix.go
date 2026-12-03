//go:build unix

package main

import (
	"os"
	"syscall"
)

func openUploadDescriptor(path string) (*os.File, error) {
	// A regular path may become a FIFO after the initial Stat. Opening without
	// blocking lets the descriptor check reject that change without waiting.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
