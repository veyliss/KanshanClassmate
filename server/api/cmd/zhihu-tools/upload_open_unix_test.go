//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func requireImmediateRejection(t *testing.T, open func() (*os.File, int64, error)) {
	t.Helper()
	rejected := make(chan bool, 1)
	go func() {
		file, _, err := open()
		if file != nil {
			file.Close()
		}
		rejected <- err != nil && file == nil
	}()
	select {
	case refused := <-rejected:
		if !refused {
			t.Fatal("FIFO accepted for upload")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upload waited for a FIFO writer")
	}
}

func TestUploadRejectsFIFOWithoutWaitingForWriter(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "input.pdf")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	requireImmediateRejection(t, func() (*os.File, int64, error) { return openUpload(path) })

	regular := filepath.Join(directory, "regular.pdf")
	if err := os.WriteFile(regular, []byte("%PDF-test"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(regular)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(regular, filepath.Join(directory, "previous.pdf")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(regular, 0600); err != nil {
		t.Fatal(err)
	}
	// Exercise a path changing after Stat but before Open. No writer exists.
	requireImmediateRejection(t, func() (*os.File, int64, error) { return openUploadAfterStat(regular, before) })
}
