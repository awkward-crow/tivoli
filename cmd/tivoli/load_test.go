package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRepo(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "myproject")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := `
title:
  text: My Project
  fg: 0xffffff
  size: large
short:
  text: a short description
image: ./img.png
url: https://github.com/example/myproject
theme: dark
description:
  text: ./desc.md
  fg: 0x222222
  bg: 0xf0f0f2
`
	mustWrite(t, filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644)
	mustWrite(t, filepath.Join(dir, "img.png"), []byte("PNG"), 0o644)
	mustWrite(t, filepath.Join(dir, "desc.md"), []byte("hello **world**"), 0o644)

	repo, err := loadRepo(context.Background(), base, "myproject")
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if repo.TitleText != "My Project" {
		t.Errorf("TitleText: got %q", repo.TitleText)
	}
	if repo.URL != "https://github.com/example/myproject" {
		t.Errorf("URL: got %q", repo.URL)
	}
	if repo.Theme != "dark" {
		t.Errorf("Theme: got %q", repo.Theme)
	}
	if repo.ImagePath != "img/myproject.png" {
		t.Errorf("ImagePath: got %q", repo.ImagePath)
	}
	if !strings.Contains(string(repo.DescHTML), "hello") {
		t.Errorf("DescHTML: %q", repo.DescHTML)
	}
	if !strings.Contains(string(repo.TitleStyle), "clamp(3.5rem") {
		t.Errorf("TitleStyle large keyword not applied: %q", repo.TitleStyle)
	}
}

func TestShortInheritsTitle(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "p", "")
	cfg := "title:\n  text: T\n  font: courier\n  fg: 0x112233\n  style: italic\n" +
		"short:\n  text: S\nurl: https://example.com\n" +
		"description:\n  fg: 0x000000\n  bg: 0xffffff\n"
	mustWrite(t, filepath.Join(base, "p", "config.yaml"), []byte(cfg), 0o644)
	r, err := loadRepo(context.Background(), base, "p")
	if err != nil {
		t.Fatal(err)
	}
	short := string(r.ShortStyle)
	if !strings.Contains(short, fontStack["courier"]) || !strings.Contains(short, "color: #112233") {
		t.Errorf("short should inherit title font and colour: %q", short)
	}
	if !strings.Contains(short, "font-style: normal") {
		t.Errorf("short should not inherit title font-style: %q", short)
	}
}

func TestLoadReposOrder(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "a-unset", "")
	writeRepo(t, base, "b-one", "order: 1\n")
	writeRepo(t, base, "c-zero", "order: 0\n")
	writeRepo(t, base, "d-neg", "order: -1\n")
	repos, err := loadRepos(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range repos {
		got = append(got, r.DirName)
	}
	want := "d-neg c-zero b-one a-unset"
	if strings.Join(got, " ") != want {
		t.Errorf("order: got %v, want %s", got, want)
	}
}

func TestRenderMarkdown(t *testing.T) {
	cases := []struct {
		input, want string
	}{
		{"hello", "<p>hello</p>"},
		{"**bold**", "<strong>bold</strong>"},
		{"[link](https://example.com)", `href="https://example.com"`},
		{"", ""},
	}
	for _, c := range cases {
		got := string(renderMarkdown(c.input, true))
		if c.want == "" {
			if got != "" {
				t.Errorf("renderMarkdown(%q): got %q, want empty", c.input, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("renderMarkdown(%q): %q not in %q", c.input, c.want, got)
		}
	}
}

func TestRenderMarkdownUntrusted(t *testing.T) {
	in := "hi <script>alert(1)</script> [x](javascript:alert(1))"
	got := string(renderMarkdown(in, false))
	if strings.Contains(got, "<script") || strings.Contains(got, "javascript:") {
		t.Errorf("untrusted markdown kept dangerous content: %q", got)
	}
	if got := string(renderMarkdown(in, true)); !strings.Contains(got, "<script>") {
		t.Errorf("trusted markdown dropped raw HTML: %q", got)
	}
}

func TestLoadReposStopsWhenCancelled(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "a", "")
	writeRepo(t, base, "b", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repos, err := loadRepos(ctx, base)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if len(repos) != 0 {
		t.Errorf("loaded %d repo(s) after cancel", len(repos))
	}
}
