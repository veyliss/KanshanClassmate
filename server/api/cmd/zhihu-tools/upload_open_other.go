//go:build !unix

package main

import "os"

func openUploadDescriptor(path string) (*os.File, error) {
	return os.Open(path)
}
