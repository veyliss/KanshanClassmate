package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadOpensOnlyTheValidatedRegularFile(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "input.pdf")
	const content = "%PDF-local-test"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	file, size, err := openUpload(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil || string(data) != content || size != int64(len(content)) {
		t.Fatalf("regular file was changed: size %d, error %v", size, err)
	}
	if file, _, err := openUpload(directory); err == nil || file != nil {
		t.Fatal("directory accepted for upload")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the original inode alive so a replacement cannot reuse its identity.
	if err := os.Rename(path, filepath.Join(directory, "previous.pdf")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if file, _, err := openUploadAfterStat(path, before); err == nil || file != nil {
		t.Fatal("a replaced file was accepted after validation")
	}
}
