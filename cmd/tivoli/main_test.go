package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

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

// ── Color ──────────────────────────────────────────────────────────────────

func TestColorUnmarshal(t *testing.T) {
	cases := []struct {
		input string
		want  Color
	}{
		{"color: 0xffffff", "#ffffff"},
		{"color: 0xFF0000", "#FF0000"},
		{"color: 0xAABBCCDD", "#AABBCCDD"},
		{`color: "#ff0000"`, "#ff0000"},
		{"color: red", "red"},
	}
	for _, c := range cases {
		var s struct {
			Color Color `yaml:"color"`
		}
		if err := yaml.Unmarshal([]byte(c.input), &s); err != nil {
			t.Fatalf("%q: %v", c.input, err)
		}
		if s.Color != c.want {
			t.Errorf("%q: got %q, want %q", c.input, s.Color, c.want)
		}
	}
}

// ── imageCfg ───────────────────────────────────────────────────────────────

func TestImageCfgPlainString(t *testing.T) {
	var s struct {
		Image imageCfg `yaml:"image"`
	}
	if err := yaml.Unmarshal([]byte("image: ./screenshot.webp"), &s); err != nil {
		t.Fatal(err)
	}
	if s.Image.Path != "./screenshot.webp" {
		t.Errorf("path: got %q", s.Image.Path)
	}
	if s.Image.Size != "" || s.Image.Position != "" {
		t.Errorf("unexpected size/position: %q %q", s.Image.Size, s.Image.Position)
	}
}

func TestImageCfgMapping(t *testing.T) {
	input := "image:\n  path: ./screenshot.webp\n  size: contain\n  position: top center"
	var s struct {
		Image imageCfg `yaml:"image"`
	}
	if err := yaml.Unmarshal([]byte(input), &s); err != nil {
		t.Fatal(err)
	}
	if s.Image.Path != "./screenshot.webp" {
		t.Errorf("path: got %q", s.Image.Path)
	}
	if s.Image.Size != "contain" {
		t.Errorf("size: got %q", s.Image.Size)
	}
	if s.Image.Position != "top center" {
		t.Errorf("position: got %q", s.Image.Position)
	}
}

// ── resolveFont ────────────────────────────────────────────────────────────

func TestResolveFont(t *testing.T) {
	cases := []struct {
		name, fallback, want string
	}{
		{"georgia", "", `Georgia, "Times New Roman", serif`},
		{"times", "", `Times, "Times New Roman", serif`},
		{"GEORGIA", "", `Georgia, "Times New Roman", serif`},
		{"", "my-fallback", "my-fallback"},
		{"unknown-font", "", "unknown-font"},
	}
	for _, c := range cases {
		got := resolveFont(c.name, c.fallback)
		if got != c.want {
			t.Errorf("resolveFont(%q, %q): got %q, want %q", c.name, c.fallback, got, c.want)
		}
	}
}

// ── resolveSize ────────────────────────────────────────────────────────────

func TestResolveSize(t *testing.T) {
	cases := []struct {
		size, fallback, want string
	}{
		{"small", "", "clamp(1.8rem, 4vw, 3rem)"},
		{"medium", "", "clamp(2.5rem, 6vw, 4.5rem)"},
		{"large", "", "clamp(3.5rem, 10vw, 7rem)"},
		{"xlarge", "", "clamp(4.5rem, 13vw, 9rem)"},
		{"LARGE", "", "clamp(3.5rem, 10vw, 7rem)"},
		{"", "my-fallback", "my-fallback"},
		{"2rem", "", "2rem"},
	}
	for _, c := range cases {
		got := resolveSize(c.size, c.fallback)
		if got != c.want {
			t.Errorf("resolveSize(%q, %q): got %q, want %q", c.size, c.fallback, got, c.want)
		}
	}
}

// ── renderMarkdown ─────────────────────────────────────────────────────────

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

// ── isWithinDir ────────────────────────────────────────────────────────────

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

// ── loadRepo ───────────────────────────────────────────────────────────────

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

	repo, err := loadRepo(base, "myproject")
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

// ── Security ───────────────────────────────────────────────────────────────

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

func TestCSSValueOK(t *testing.T) {
	good := []string{"", "#ffffff", "rgb(10, 20, 30)", "italic", "clamp(1rem, 2vw + 1px, 3rem)",
		`"Times New Roman", serif`, "Noto Sans JP"}
	bad := []string{"red; position: fixed", "red}", "u\\72l(x)", "url(https://x)", "URL(x)",
		"red /* x */", "<b>", "image-set(\"a.png\" 1x)"}
	for _, s := range good {
		if !cssValueOK(s) {
			t.Errorf("cssValueOK(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if cssValueOK(s) {
			t.Errorf("cssValueOK(%q) = true, want false", s)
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
	r, err := loadRepo(base, "stub")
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

// ── Item 5 fixes ───────────────────────────────────────────────────────────

func writeRepo(t *testing.T, base, name, extra string) {
	t.Helper()
	dir := filepath.Join(base, name)
	mustMkdirAll(t, dir, 0o755)
	cfg := "title:\n  text: " + name + "\nurl: https://example.com\n" +
		"description:\n  fg: 0x000000\n  bg: 0xffffff\n" + extra
	mustWrite(t, filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644)
	mustWrite(t, filepath.Join(dir, "img.png"), []byte("PNG"), 0o644)
}

func TestLoadReposOrder(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "a-unset", "")
	writeRepo(t, base, "b-one", "order: 1\n")
	writeRepo(t, base, "c-zero", "order: 0\n")
	writeRepo(t, base, "d-neg", "order: -1\n")
	repos, err := loadRepos(base)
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

// ── textCfg ────────────────────────────────────────────────────────────────

func TestTextCfgResolve(t *testing.T) {
	def := textStyle{Font: "serif", FontStyle: "normal", FG: "#fff", Size: "1rem"}

	if got := (textCfg{}).resolve(def); got != def {
		t.Errorf("empty config: got %+v, want defaults %+v", got, def)
	}

	got := textCfg{Font: "courier", Style: "italic", FG: "#123456", Size: "large"}.resolve(def)
	want := textStyle{
		Font:      fontStack["courier"],
		FontStyle: "italic",
		FG:        "#123456",
		Size:      sizeKeywords["large"],
	}
	if got != want {
		t.Errorf("set config: got %+v, want %+v", got, want)
	}

	css := string(want.css())
	for _, part := range []string{"font-family: " + want.Font, "font-style: italic", "color: #123456", "font-size: " + want.Size} {
		if !strings.Contains(css, part) {
			t.Errorf("css() %q missing %q", css, part)
		}
	}
}

func TestShortInheritsTitle(t *testing.T) {
	base := t.TempDir()
	writeRepo(t, base, "p", "")
	cfg := "title:\n  text: T\n  font: courier\n  fg: 0x112233\n  style: italic\n" +
		"short:\n  text: S\nurl: https://example.com\n" +
		"description:\n  fg: 0x000000\n  bg: 0xffffff\n"
	mustWrite(t, filepath.Join(base, "p", "config.yaml"), []byte(cfg), 0o644)
	r, err := loadRepo(base, "p")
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
