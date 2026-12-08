package main

import (
	"context"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

// ── Slide data ───────────────────────────────────────────────────────────────

// Repo holds all computed values needed to render one slide.
type Repo struct {
	DirName       string
	Order         int
	hasOrder      bool // Order was set in config
	URL           string
	Theme         string // "light" or "dark"
	ImagePath     string // destination path within site/, e.g. "img/myproject.webp"
	ImageSize     string // CSS background-size
	ImagePosition string // CSS background-position
	imageSrc      string // full source path on disk
	descSrc       string // resolved description path, for logging
	TitleText     string
	TitleStyle    template.CSS // inline CSS applied to the <h2>
	ShortText     string
	ShortStyle    template.CSS // inline CSS applied to the <p>
	DescFG        string
	DescBG        string
	DescHTML      template.HTML
	tempDir       string // non-empty if fetched from a remote repo; cleaned up after build
}

var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true,
	".gif": true, ".webp": true, ".svg": true,
}

// ── Loading ──────────────────────────────────────────────────────────────────

// source is where a repo's config was read from: a directory under repos/,
// or the .tivoli/ directory of a remote clone.
type source struct {
	dir       string // directory holding config.yaml; relative paths start here
	cloneRoot string // root of the remote clone; "" for local repos
	stubOrder *int   // order set in a remote repo's local stub, for logging
}

func (s source) remote() bool { return s.cloneRoot != "" }

// cleanup removes the remote clone, if any.
func (s source) cleanup() {
	if s.remote() {
		_ = os.RemoveAll(s.cloneRoot)
	}
}

// resolve turns a config path into a clean absolute one.  Remote paths must
// stay inside the clone.
func (s source) resolve(p string) (string, error) {
	if s.remote() {
		return resolveRemotePath(s.cloneRoot, s.dir, p)
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.dir, p)
	}
	return filepath.Clean(p), nil
}

// checkReal rejects remote files that are symlinks out of the clone.
func (s source) checkReal(p string) error {
	if !s.remote() {
		return nil
	}
	return checkRealPath(s.cloneRoot, p)
}

// loadRepos loads every repo under dir, skipping (with a warning) any that
// fail.  If ctx is cancelled it stops and returns the repos loaded so far, so
// the caller can still remove their clones.
func loadRepos(ctx context.Context, dir string) ([]Repo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for _, e := range entries {
		if ctx.Err() != nil {
			return repos, ctx.Err()
		}
		if !e.IsDir() {
			continue
		}
		r, err := loadRepo(ctx, dir, e.Name())
		if err != nil {
			if ctx.Err() != nil {
				return repos, ctx.Err()
			}
			fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", e.Name(), err)
			continue
		}
		repos = append(repos, r)
	}
	sort.SliceStable(repos, func(i, j int) bool {
		ri, rj := repos[i], repos[j]
		switch {
		case !ri.hasOrder && !rj.hasOrder:
			return ri.DirName < rj.DirName
		case !ri.hasOrder:
			return false
		case !rj.hasOrder:
			return true
		default:
			return ri.Order < rj.Order
		}
	})
	return repos, nil
}

// loadRepo loads base/name/config.yaml (fetching the upstream config for a
// stub) and builds the slide.  On success a remote clone is handed to the
// caller in Repo.tempDir; on error it has already been removed.
func loadRepo(ctx context.Context, base, name string) (Repo, error) {
	cfg, src, err := loadConfig(ctx, filepath.Join(base, name))
	if err != nil {
		return Repo{}, err
	}
	r, err := buildRepo(name, cfg, src)
	if err != nil {
		src.cleanup()
		return Repo{}, err
	}
	logSource(r, src)
	return r, nil
}

// loadConfig reads dir/config.yaml.  A stub config has a url but no title:
// for those the upstream repo's .tivoli/config.yaml is fetched and used
// instead.  The config is validated before it is returned.
func loadConfig(ctx context.Context, dir string) (rawConfig, source, error) {
	cfg, err := readConfig(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return rawConfig{}, source{}, err
	}
	src := source{dir: dir}
	if cfg.Title.Text == "" {
		if cfg.URL == "" {
			return rawConfig{}, source{}, fmt.Errorf("config.yaml: url is required when no title is set")
		}
		if cfg, src, err = loadRemoteConfig(ctx, cfg); err != nil {
			return rawConfig{}, source{}, err
		}
	}
	if err := validateConfig(cfg); err != nil {
		src.cleanup()
		return rawConfig{}, source{}, err
	}
	return cfg, src, nil
}

// buildRepo computes everything the template needs from a validated config.
func buildRepo(name string, cfg rawConfig, src source) (Repo, error) {
	// The short text inherits the title's font and colour, but not its
	// font-style or size.
	title := cfg.Title.resolve(textStyle{
		Font:      `Georgia, "Times New Roman", serif`,
		FontStyle: "normal",
		FG:        "#ffffff",
		Size:      "clamp(3rem, 9vw, 6rem)",
	})
	short := cfg.Short.resolve(textStyle{
		Font:      title.Font,
		FontStyle: "normal",
		FG:        title.FG,
		Size:      "clamp(1.2rem, 3vw, 1.6rem)",
	})

	theme := cfg.Theme
	if theme != "light" && theme != "dark" {
		theme = "dark"
	}

	r := Repo{
		DirName:       name,
		URL:           cfg.URL,
		Theme:         theme,
		ImageSize:     orStr(cfg.Image.Size, "cover"),
		ImagePosition: orStr(cfg.Image.Position, "center"),
		TitleText:     cfg.Title.Text,
		TitleStyle:    title.css(),
		ShortText:     cfg.Short.Text,
		ShortStyle:    short.css(),
		DescFG:        string(cfg.Desc.FG),
		DescBG:        string(cfg.Desc.BG),
		tempDir:       src.cloneRoot,
	}
	if cfg.Order != nil {
		r.Order, r.hasOrder = *cfg.Order, true
	}

	var err error
	if r.DescHTML, r.descSrc, err = loadDescription(name, cfg.Desc.Text, src); err != nil {
		return Repo{}, err
	}
	if r.imageSrc, err = findImage(cfg.Image.Path, src); err != nil {
		return Repo{}, err
	}
	r.ImagePath = "img/" + name + strings.ToLower(filepath.Ext(r.imageSrc))
	return r, nil
}

// loadDescription renders the Markdown file at path.  A missing or
// unreadable file is only a warning; a path a remote config may not use is
// an error.  It also returns the resolved path, for logging.
func loadDescription(name, path string, src source) (template.HTML, string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", "", nil
	}
	abs, err := src.resolve(path)
	if err != nil {
		return "", "", fmt.Errorf("description: %w", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s: reading description %s: %v\n", name, path, err)
		return "", abs, nil
	}
	if err := src.checkReal(abs); err != nil {
		return "", "", fmt.Errorf("description: %w", err)
	}
	return renderMarkdown(strings.TrimSpace(string(raw)), !src.remote()), abs, nil
}

// findImage returns the slide image: the configured path if that file
// exists, else the first image file in the config directory.
func findImage(path string, src source) (string, error) {
	if path != "" {
		abs, err := src.resolve(path)
		if err != nil {
			return "", fmt.Errorf("image: %w", err)
		}
		if ext := strings.ToLower(filepath.Ext(abs)); !imageExts[ext] {
			return "", fmt.Errorf("image: %s: unsupported file type %q", path, ext)
		}
		if _, err := os.Stat(abs); err == nil {
			if err := src.checkReal(abs); err != nil {
				return "", fmt.Errorf("image: %w", err)
			}
			return abs, nil
		}
	}
	entries, _ := os.ReadDir(src.dir)
	for _, e := range entries {
		if e.IsDir() || !imageExts[strings.ToLower(filepath.Ext(e.Name()))] {
			continue
		}
		p := filepath.Join(src.dir, e.Name())
		if src.checkReal(p) == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no image found (set image: or add an image file)")
}

// logSource prints where a slide's config, image and description came from.
func logSource(r Repo, src source) {
	if src.remote() {
		fmt.Printf("%s  ← remote (%s)\n", r.DirName, r.URL)
	} else {
		fmt.Printf("%s  ← local\n", r.DirName)
	}
	fmt.Printf("  config:  %s\n", displayPath(filepath.Join(src.dir, "config.yaml"), src.cloneRoot))
	fmt.Printf("  image:   %s\n", displayPath(r.imageSrc, src.cloneRoot))
	if r.descSrc != "" {
		fmt.Printf("  desc:    %s\n", displayPath(r.descSrc, src.cloneRoot))
	}
	if src.stubOrder != nil {
		fmt.Printf("  order:   %d (local)\n", *src.stubOrder)
	}
	fmt.Println()
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// mdTrusted renders raw HTML embedded in Markdown; it is only used for local
// descriptions.  mdSafe (goldmark's default) drops raw HTML and dangerous
// link URLs, and is used for descriptions fetched from remote repos.
var (
	mdTrusted = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
	mdSafe = goldmark.New(goldmark.WithExtensions(extension.GFM))
)

func renderMarkdown(s string, trusted bool) template.HTML {
	if s == "" {
		return ""
	}
	md := mdSafe
	if trusted {
		md = mdTrusted
	}
	var b strings.Builder
	if err := md.Convert([]byte(s), &b); err != nil {
		return template.HTML(template.HTMLEscapeString(s))
	}
	return template.HTML(strings.TrimSpace(b.String()))
}

// displayPath returns a concise path for logging.
// If path lives inside repoRoot it is shown relative to repoRoot;
// otherwise it is shown relative to the current working directory.
func displayPath(path, repoRoot string) string {
	if repoRoot != "" && isWithinDir(repoRoot, path) {
		if rel, err := filepath.Rel(repoRoot, path); err == nil {
			return rel
		}
	}
	if rel, err := filepath.Rel(".", path); err == nil {
		return rel
	}
	return path
}
