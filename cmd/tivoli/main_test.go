package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Shared test helpers.

func mustWrite(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatal(err)
	}
}

func mustMkdirAll(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(path, perm); err != nil {
		t.Fatal(err)
	}
}

func writeRepo(t *testing.T, base, name, extra string) {
	t.Helper()
	dir := filepath.Join(base, name)
	mustMkdirAll(t, dir, 0o755)
	cfg := "title:\n  text: " + name + "\nurl: https://example.com\n" +
		"description:\n  fg: 0x000000\n  bg: 0xffffff\n" + extra
	mustWrite(t, filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644)
	mustWrite(t, filepath.Join(dir, "img.png"), []byte("PNG"), 0o644)
}
