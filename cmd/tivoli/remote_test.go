package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsWithinDir(t *testing.T) {
	cases := []struct {
		dir, path string
		want      bool
	}{
		{"/a/b", "/a/b/c", true},
		{"/a/b", "/a/b", true},
		{"/a/b", "/a/c", false},
		{"/a/b", "/a/bc", false},
		{"/a/b", "/a/b/..foo", true},
		{"/a/b", "/a", false},
	}
	for _, c := range cases {
		got := isWithinDir(c.dir, c.path)
		if got != c.want {
			t.Errorf("isWithinDir(%q, %q): got %v, want %v", c.dir, c.path, got, c.want)
		}
	}
}

func TestResolveRemotePath(t *testing.T) {
	root := "/tmp/clone"
	dir := "/tmp/clone/.tivoli"
	cases := []struct {
		p  string
		ok bool
	}{
		{"./img.png", true},
		{"../docs/desc.md", true},
		{"../../etc/passwd", false},
		{"/etc/passwd", false},
		{"../.git/config", false},
	}
	for _, c := range cases {
		_, err := resolveRemotePath(root, dir, c.p)
		if (err == nil) != c.ok {
			t.Errorf("resolveRemotePath(%q): err=%v, want ok=%v", c.p, err, c.ok)
		}
	}
}

// makeRemote creates a git repo containing the given files (relative path →
// content; content starting with "->" makes a symlink) and returns its
// file:// URL.
func makeRemote(t *testing.T, files map[string]string) string {
	t.Helper()
	src := t.TempDir()
	for p, content := range files {
		full := filepath.Join(src, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		if target, ok := strings.CutPrefix(content, "->"); ok {
			err = os.Symlink(target, full)
		} else {
			err = os.WriteFile(full, []byte(content), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return "file://" + src
}

// loadStub writes a stub config pointing at url and calls loadRepo with
// TMPDIR redirected, returning the result and the temp dir used for clones.
func loadStub(t *testing.T, url string) (Repo, string, error) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	base := t.TempDir()
	dir := filepath.Join(base, "stub")
	mustMkdirAll(t, dir, 0o755)
	mustWrite(t, filepath.Join(dir, "config.yaml"), []byte("url: "+url+"\n"), 0o644)
	r, err := loadRepo(context.Background(), base, "stub")
	return r, tmp, err
}

const remoteCfg = `
title:
  text: Remote
description:
  text: %s
  fg: 0x000000
  bg: 0xffffff
image: %s
`

func TestLoadRepoRemote(t *testing.T) {
	url := makeRemote(t, map[string]string{
		".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "../docs/desc.md", "./shot.png"),
		".tivoli/shot.png":    "PNG",
		"docs/desc.md":        "hello <script>alert(1)</script>",
	})
	r, _, err := loadStub(t, url)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(r.tempDir) })
	if r.TitleText != "Remote" || r.ImagePath != "img/stub.png" {
		t.Errorf("unexpected repo: %+v", r)
	}
	if !strings.Contains(string(r.DescHTML), "hello") || strings.Contains(string(r.DescHTML), "<script") {
		t.Errorf("DescHTML: %q", r.DescHTML)
	}
}

func TestLoadRepoRemoteStubOrder(t *testing.T) {
	url := makeRemote(t, map[string]string{
		".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "", "./shot.png") + "order: 5\n",
		".tivoli/shot.png":    "PNG",
	})
	for _, c := range []struct {
		stub      string
		wantOrder int
	}{
		{"url: " + url + "\n", 5},
		{"url: " + url + "\norder: 0\n", 0},
	} {
		base := t.TempDir()
		mustMkdirAll(t, filepath.Join(base, "stub"), 0o755)
		mustWrite(t, filepath.Join(base, "stub", "config.yaml"), []byte(c.stub), 0o644)
		r, err := loadRepo(context.Background(), base, "stub")
		if err != nil {
			t.Fatalf("stub %q: %v", c.stub, err)
		}
		_ = os.RemoveAll(r.tempDir)
		if !r.hasOrder || r.Order != c.wantOrder {
			t.Errorf("stub %q: order = %d (set %v), want %d", c.stub, r.Order, r.hasOrder, c.wantOrder)
		}
		if r.URL != url {
			t.Errorf("stub %q: URL = %q, want the stub's %q", c.stub, r.URL, url)
		}
	}
}

func TestLoadRepoRemoteRejected(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.png")
	mustWrite(t, secret, []byte("SECRET"), 0o644)

	cases := map[string]map[string]string{
		"absolute image": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "./d.md", secret),
		},
		"escaping image": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "./d.md", "../../../../../../.."+secret),
		},
		"absolute description": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "/etc/hostname", "./shot.png"),
			".tivoli/shot.png":    "PNG",
		},
		"symlinked image": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "./d.md", "./shot.png"),
			".tivoli/shot.png":    "->" + secret,
		},
		"non-image file": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "./d.md", "./notes.txt"),
			".tivoli/notes.txt":   "x",
		},
		"css injection": {
			".tivoli/config.yaml": fmt.Sprintf(remoteCfg, "./d.md", "./shot.png") +
				"short:\n  fg: \"red; position: fixed\"\n",
			".tivoli/shot.png": "PNG",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			r, tmp, err := loadStub(t, makeRemote(t, files))
			if err == nil {
				_ = os.RemoveAll(r.tempDir)
				t.Fatalf("loadRepo succeeded, want error (imageSrc=%q)", r.imageSrc)
			}
			// The clone must be removed when loading fails.
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Errorf("temp clone not cleaned up: %v", left)
			}
		})
	}
}
