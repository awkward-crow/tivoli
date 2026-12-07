package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaleImages(t *testing.T) {
	setup := func() string {
		dir := t.TempDir()
		for _, n := range []string{"keep.png", "old.webp", "notes.txt"} {
			mustWrite(t, filepath.Join(dir, n), []byte("x"), 0o644)
		}
		mustMkdirAll(t, filepath.Join(dir, "sub"), 0o755)
		return dir
	}
	list := func(dir string) string {
		var names []string
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	repos := []Repo{{ImagePath: "img/keep.png"}, {ImagePath: ""}}

	dir := setup()
	if err := staleImages(dir, repos, false); err != nil {
		t.Fatal(err)
	}
	if got := list(dir); got != "keep.png notes.txt old.webp sub" {
		t.Errorf("without prune, files changed: %s", got)
	}

	dir = setup()
	if err := staleImages(dir, repos, true); err != nil {
		t.Fatal(err)
	}
	if got := list(dir); got != "keep.png notes.txt sub" {
		t.Errorf("with prune, left: %s", got)
	}
}

func TestRunNoImageURLWhenCopyFails(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "proj", "")
	out := t.TempDir()
	// Make the image destination a directory so the copy fails.
	mustMkdirAll(t, filepath.Join(out, "img", "proj.png"), 0o755)
	if err := run(base, out, false); err != nil {
		t.Fatal(err)
	}
	html, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if strings.Contains(string(html), "url(") {
		t.Errorf("index.html has a background url despite failed copy")
	}
}
