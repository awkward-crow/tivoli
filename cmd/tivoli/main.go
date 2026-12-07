package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	"gopkg.in/yaml.v3"
)

//go:embed static/* templates/*
var assets embed.FS

// ── Color type ─────────────────────────────────────────────────────────────

// Color unmarshals from YAML as either a bare 0xRRGGBB[AA] integer literal
// (no quotes needed) or any CSS color string.  0x notation is converted to
// the #RRGGBB[AA] form expected by CSS.
type Color string

func (c *Color) UnmarshalYAML(value *yaml.Node) error {
	raw := value.Value
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		*c = Color("#" + raw[2:])
	} else {
		*c = Color(raw)
	}
	return nil
}

func (c Color) IsZero() bool { return c == "" }

// ── Raw config types (YAML) ────────────────────────────────────────────────

// textCfg configures a line of slide text: the title or the short text.
type textCfg struct {
	Text  string `yaml:"text"`
	Font  string `yaml:"font"`  // short name (georgia, times, …) or any CSS font-family
	Style string `yaml:"style"` // CSS font-style, e.g. "italic"
	FG    Color  `yaml:"fg"`
	Size  string `yaml:"size"` // keyword (small/medium/large/xlarge) or any CSS value
}

// textStyle is the resolved styling of a textCfg.
type textStyle struct {
	Font, FontStyle, FG, Size string
}

// resolve fills in unset fields from d and expands font and size keywords.
func (c textCfg) resolve(d textStyle) textStyle {
	return textStyle{
		Font:      resolveFont(c.Font, d.Font),
		FontStyle: orStr(c.Style, d.FontStyle),
		FG:        orStr(string(c.FG), d.FG),
		Size:      resolveSize(c.Size, d.Size),
	}
}

// css returns the inline style for the text's element.  Values from config
// have been checked with cssValueOK.
func (s textStyle) css() template.CSS {
	return template.CSS(fmt.Sprintf("font-family: %s; font-style: %s; color: %s; font-size: %s",
		s.Font, s.FontStyle, s.FG, s.Size))
}

type descCfg struct {
	Text string `yaml:"text"` // path to .md file (required)
	FG   Color  `yaml:"fg"`   // required
	BG   Color  `yaml:"bg"`   // required
}

// imageCfg accepts either a plain path string or a mapping with path/size/position.
//
//	image: ./foo.webp                     # plain string
//	image:
//	  path: ./foo.webp
//	  size: contain                       # any CSS background-size value
//	  position: top center               # any CSS background-position value
type imageCfg struct {
	Path     string // resolved source path
	Size     string // CSS background-size, default "cover"
	Position string // CSS background-position, default "center"
}

func (ic *imageCfg) UnmarshalYAML(value *yaml.Node) error {
	if value.Tag == "!!str" {
		ic.Path = strings.TrimSpace(value.Value)
		return nil
	}
	var m struct {
		Path     string `yaml:"path"`
		Size     string `yaml:"size"`
		Position string `yaml:"position"`
	}
	if err := value.Decode(&m); err != nil {
		return err
	}
	ic.Path = strings.TrimSpace(m.Path)
	ic.Size = m.Size
	ic.Position = m.Position
	return nil
}

type rawConfig struct {
	Title textCfg  `yaml:"title"`
	Short textCfg  `yaml:"short"`
	Image imageCfg `yaml:"image"`
	Desc  descCfg  `yaml:"description"`
	URL   string   `yaml:"url"`
	Order *int     `yaml:"order"` // nil when not set; 0 is a valid order
	Theme string   `yaml:"theme"` // "light" or "dark" (default "dark")
}

// ── Template types ─────────────────────────────────────────────────────────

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
	TitleText     string
	TitleStyle    template.CSS // inline CSS applied to the <h2>
	ShortText     string
	ShortStyle    template.CSS // inline CSS applied to the <p>
	DescFG        string
	DescBG        string
	DescHTML      template.HTML
	tempDir       string // non-empty if fetched from a remote repo; cleaned up after build
}

// descItem is per-slide description data embedded as JSON for carousel.js.
type descItem struct {
	FG   string `json:"fg"`
	BG   string `json:"bg"`
	HTML string `json:"html"`
}

// TemplateData is the top-level value passed to index.html.tmpl.
type TemplateData struct {
	Repos    []Repo
	DescJSON template.JS
}

// ── Helpers ────────────────────────────────────────────────────────────────

var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true,
	".gif": true, ".webp": true, ".svg": true,
}

var fontStack = map[string]string{
	"georgia":   `Georgia, "Times New Roman", serif`,
	"times":     `Times, "Times New Roman", serif`,
	"helvetica": `Helvetica, Arial, sans-serif`,
	"arial":     `Arial, Helvetica, sans-serif`,
	"verdana":   `Verdana, Geneva, sans-serif`,
	"courier":   `"Courier New", Courier, monospace`,
}

var sizeKeywords = map[string]string{
	"small":  "clamp(1.8rem, 4vw, 3rem)",
	"medium": "clamp(2.5rem, 6vw, 4.5rem)",
	"large":  "clamp(3.5rem, 10vw, 7rem)",
	"xlarge": "clamp(4.5rem, 13vw, 9rem)",
}

// resolveFont maps short names (georgia, times, …) to full CSS font stacks.
func resolveFont(name, fallback string) string {
	if name == "" {
		return fallback
	}
	if fam, ok := fontStack[strings.ToLower(strings.TrimSpace(name))]; ok {
		return fam
	}
	return name
}

// resolveSize maps size keywords to clamp() values; passes CSS values through.
func resolveSize(s, fallback string) string {
	if s == "" {
		return fallback
	}
	if mapped, ok := sizeKeywords[strings.ToLower(strings.TrimSpace(s))]; ok {
		return mapped
	}
	return s
}

func orStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// cssValueOK reports whether s can be spliced into an inline style as a
// single property value: no declaration separators, braces, escapes,
// comments or resource-loading functions.
func cssValueOK(s string) bool {
	for _, c := range s {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune(" #,.%()-+*/\"'_", c) {
			continue
		}
		return false
	}
	l := strings.ToLower(s)
	for _, bad := range []string{"/*", "url(", "image(", "image-set(", "src(", "expression("} {
		if strings.Contains(l, bad) {
			return false
		}
	}
	return true
}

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

// isWithinDir reports whether absPath is inside (or equal to) dirPath.
func isWithinDir(dirPath, absPath string) bool {
	rel, err := filepath.Rel(dirPath, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// inRepo reports whether absPath is inside repoRoot and not inside its .git
// directory (which may hold credentials in the remote URL).
func inRepo(repoRoot, absPath string) bool {
	return isWithinDir(repoRoot, absPath) && !isWithinDir(filepath.Join(repoRoot, ".git"), absPath)
}

// resolveRemotePath resolves p, taken from a remote repo's config, relative
// to dir.  Absolute paths and paths that leave repoRoot are rejected, so a
// remote config cannot pull arbitrary local files into the site.
func resolveRemotePath(repoRoot, dir, p string) (string, error) {
	if filepath.IsAbs(p) {
		return "", fmt.Errorf("%s: absolute paths are not allowed in remote configs", p)
	}
	abs := filepath.Clean(filepath.Join(dir, p))
	if !inRepo(repoRoot, abs) {
		return "", fmt.Errorf("%s: path is outside the repository", p)
	}
	return abs, nil
}

// checkRealPath verifies that p, after following symlinks, is still inside
// repoRoot.  A remote repo can commit symlinks pointing anywhere.
func checkRealPath(repoRoot, p string) error {
	realRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	if !inRepo(realRoot, real) {
		return fmt.Errorf("%s: symlink points outside the repository", p)
	}
	return nil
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

// ── Remote repo fetching ───────────────────────────────────────────────────

// fetchRemoteRepo does a depth-1 sparse clone of repoURL, checking out only
// the .tivoli/ directory.  Returns the path to the temp dir (the repo root).
// The caller is responsible for os.RemoveAll when done.
func fetchRemoteRepo(repoURL string) (string, error) {
	tmp, err := os.MkdirTemp("", "tivoli-*")
	if err != nil {
		return "", fmt.Errorf("mktemp: %w", err)
	}
	run := func(args ...string) error {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err := run("git", "clone", "--depth=1", "--filter=blob:none",
		"--no-checkout", "--quiet", "--", repoURL, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("git clone: %w", err)
	}
	if err := run("git", "-C", tmp, "sparse-checkout", "init", "--cone"); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("git sparse-checkout init: %w", err)
	}
	if err := run("git", "-C", tmp, "sparse-checkout", "set", ".tivoli"); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("git sparse-checkout set: %w", err)
	}
	if err := run("git", "-C", tmp, "checkout"); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("git checkout: %w", err)
	}
	return tmp, nil
}

// expandSparseCone adds extra directories to the sparse checkout and
// re-materialises them so that files outside .tivoli/ can be read.
func expandSparseCone(repoDir string, dirs []string) error {
	args := append([]string{"-C", repoDir, "sparse-checkout", "add", "--"}, dirs...)
	cmd := exec.Command("git", args...)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ── Loading ────────────────────────────────────────────────────────────────

func loadRepos(dir string) ([]Repo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		r, err := loadRepo(dir, e.Name())
		if err != nil {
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

func loadRepo(base, name string) (r Repo, err error) {
	localDir := filepath.Join(base, name)

	// A remote clone is handed to the caller on success (Repo.tempDir) and
	// removed here on any error.
	var tempDir string
	defer func() {
		if err != nil && tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
	}()

	cfgData, err := os.ReadFile(filepath.Join(localDir, "config.yaml"))
	if err != nil {
		return Repo{}, fmt.Errorf("reading config.yaml: %w", err)
	}
	var cfg rawConfig
	if err := yaml.Unmarshal(cfgData, &cfg); err != nil {
		return Repo{}, fmt.Errorf("parsing config.yaml: %w", err)
	}

	// ── Remote config resolution ──────────────────────────────────────────
	// A stub config has a url but no title.  We fetch .tivoli/config.yaml
	// from the upstream repo and use that instead.  The local config may
	// only contribute an order override.

	isRemote := false
	localOrder := cfg.Order // preserved for possible override
	dir := localDir         // base dir for resolving relative paths in config

	if cfg.Title.Text == "" {
		if cfg.URL == "" {
			return Repo{}, fmt.Errorf("config.yaml: url is required when no title is set")
		}
		tmp, fetchErr := fetchRemoteRepo(cfg.URL)
		if fetchErr != nil {
			return Repo{}, fmt.Errorf("fetching remote repo: %w", fetchErr)
		}
		tempDir = tmp
		isRemote = true
		tivoliDir := filepath.Join(tmp, ".tivoli")
		remoteCfgPath := filepath.Join(tivoliDir, "config.yaml")
		if _, statErr := os.Stat(remoteCfgPath); statErr != nil {
			return Repo{}, fmt.Errorf("upstream repo has no .tivoli/config.yaml")
		}
		if err := checkRealPath(tmp, remoteCfgPath); err != nil {
			return Repo{}, fmt.Errorf("remote .tivoli/config.yaml: %w", err)
		}
		remoteCfgData, err := os.ReadFile(remoteCfgPath)
		if err != nil {
			return Repo{}, fmt.Errorf("reading remote .tivoli/config.yaml: %w", err)
		}
		var remoteCfg rawConfig
		if err := yaml.Unmarshal(remoteCfgData, &remoteCfg); err != nil {
			return Repo{}, fmt.Errorf("parsing remote .tivoli/config.yaml: %w", err)
		}
		remoteCfg.URL = cfg.URL // stub URL is authoritative
		if localOrder != nil {
			remoteCfg.Order = localOrder
		}
		cfg = remoteCfg
		dir = tivoliDir
	}

	// resolvePath turns a config path into an absolute one.  Remote paths
	// must stay inside the clone.
	resolvePath := func(p string) (string, error) {
		if isRemote {
			return resolveRemotePath(tempDir, dir, p)
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		return filepath.Clean(p), nil
	}
	// checkReal rejects remote files that are symlinks out of the clone.
	checkReal := func(p string) error {
		if !isRemote {
			return nil
		}
		return checkRealPath(tempDir, p)
	}

	// ── Validation ────────────────────────────────────────────────────────

	if cfg.Title.Text == "" {
		return Repo{}, fmt.Errorf("config.yaml: title.text is required")
	}
	if cfg.URL == "" {
		return Repo{}, fmt.Errorf("config.yaml: url is required")
	}
	if cfg.Desc.FG == "" || cfg.Desc.BG == "" {
		return Repo{}, fmt.Errorf("config.yaml: description.fg and description.bg are required")
	}
	// These values are spliced into inline styles; keep each one a single
	// CSS value so a config can't add properties or load resources.
	cssFields := []struct{ field, value string }{
		{"description.fg", string(cfg.Desc.FG)},
		{"description.bg", string(cfg.Desc.BG)},
	}
	for _, t := range []struct {
		name string
		cfg  textCfg
	}{{"title", cfg.Title}, {"short", cfg.Short}} {
		cssFields = append(cssFields, []struct{ field, value string }{
			{t.name + ".font", t.cfg.Font},
			{t.name + ".style", t.cfg.Style},
			{t.name + ".fg", string(t.cfg.FG)},
			{t.name + ".size", t.cfg.Size},
		}...)
	}
	for _, v := range cssFields {
		if !cssValueOK(v.value) {
			return Repo{}, fmt.Errorf("config.yaml: %s: invalid CSS value %q", v.field, v.value)
		}
	}

	// ── Sparse-checkout expansion for external references ─────────────────
	// Config paths (image, description) may use relative paths that escape
	// .tivoli/ (e.g. ../docs/summary.md).  Expand the sparse cone to include
	// those directories before we try to read the files.

	if isRemote {
		var extraDirs []string
		for _, rawPath := range []string{cfg.Image.Path, strings.TrimSpace(cfg.Desc.Text)} {
			if rawPath == "" {
				continue
			}
			abs, err := resolveRemotePath(tempDir, dir, rawPath)
			if err != nil {
				return Repo{}, err
			}
			if !isWithinDir(dir, abs) {
				if rel, err := filepath.Rel(tempDir, filepath.Dir(abs)); err == nil && rel != "." {
					extraDirs = append(extraDirs, rel)
				}
			}
		}
		if len(extraDirs) > 0 {
			if err := expandSparseCone(tempDir, extraDirs); err != nil {
				fmt.Fprintf(os.Stderr, "warning: %s: expanding sparse checkout: %v\n", name, err)
			}
		}
	}

	// ── Style computation ─────────────────────────────────────────────────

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

	// ── Description ───────────────────────────────────────────────────────

	var descHTML template.HTML
	var descSrc string // for logging
	if t := strings.TrimSpace(cfg.Desc.Text); t != "" {
		descPath, err := resolvePath(t)
		if err != nil {
			return Repo{}, fmt.Errorf("description: %w", err)
		}
		descSrc = descPath
		if raw, readErr := os.ReadFile(descPath); readErr == nil {
			if err := checkReal(descPath); err != nil {
				return Repo{}, fmt.Errorf("description: %w", err)
			}
			descHTML = renderMarkdown(strings.TrimSpace(string(raw)), !isRemote)
		} else {
			fmt.Fprintf(os.Stderr, "warning: %s: reading description %s: %v\n", name, cfg.Desc.Text, readErr)
		}
	}

	// ── Theme ─────────────────────────────────────────────────────────────

	theme := cfg.Theme
	if theme != "light" && theme != "dark" {
		theme = "dark"
	}

	// ── Image resolution ──────────────────────────────────────────────────

	r = Repo{
		DirName:    name,
		URL:        cfg.URL,
		Theme:      theme,
		TitleText:  cfg.Title.Text,
		TitleStyle: title.css(),
		ShortText:  cfg.Short.Text,
		ShortStyle: short.css(),
		DescFG:     string(cfg.Desc.FG),
		DescBG:     string(cfg.Desc.BG),
		DescHTML:   descHTML,
		tempDir:    tempDir,
	}

	if cfg.Order != nil {
		r.Order, r.hasOrder = *cfg.Order, true
	}
	r.ImageSize = orStr(cfg.Image.Size, "cover")
	r.ImagePosition = orStr(cfg.Image.Position, "center")

	if cfg.Image.Path != "" {
		imgPath, err := resolvePath(cfg.Image.Path)
		if err != nil {
			return Repo{}, fmt.Errorf("image: %w", err)
		}
		ext := strings.ToLower(filepath.Ext(imgPath))
		if !imageExts[ext] {
			return Repo{}, fmt.Errorf("image: %s: unsupported file type %q", cfg.Image.Path, ext)
		}
		if _, statErr := os.Stat(imgPath); statErr == nil {
			if err := checkReal(imgPath); err != nil {
				return Repo{}, fmt.Errorf("image: %w", err)
			}
			r.imageSrc = imgPath
			r.ImagePath = "img/" + name + ext
		}
	}
	if r.imageSrc == "" {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			p := filepath.Join(dir, e.Name())
			if imageExts[ext] && checkReal(p) == nil {
				r.imageSrc = p
				r.ImagePath = "img/" + name + ext
				break
			}
		}
	}
	if r.imageSrc == "" {
		return Repo{}, fmt.Errorf("no image found (set image: or add an image file)")
	}

	// ── Source log ────────────────────────────────────────────────────────

	repoRoot := "" // used by displayPath to make paths relative to the upstream repo
	if isRemote {
		repoRoot = tempDir
	}

	if isRemote {
		fmt.Printf("%s  ← remote (%s)\n", name, cfg.URL)
	} else {
		fmt.Printf("%s  ← local\n", name)
	}
	fmt.Printf("  config:  %s\n", displayPath(filepath.Join(dir, "config.yaml"), repoRoot))
	fmt.Printf("  image:   %s\n", displayPath(r.imageSrc, repoRoot))
	if descSrc != "" {
		fmt.Printf("  desc:    %s\n", displayPath(descSrc, repoRoot))
	}
	if isRemote && localOrder != nil {
		fmt.Printf("  order:   %d (local)\n", *localOrder)
	}
	fmt.Println()

	return r, nil
}

// ── Main ───────────────────────────────────────────────────────────────────

func main() {
	reposDir := flag.String("repos", "repos", "directory of repo configs")
	outDir := flag.String("out", "site", "output directory")
	prune := flag.Bool("prune", false, "delete images in DIR/img that no repo uses (default: only list them)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: tivoli [-repos DIR] [-out DIR] [-prune]\n\n")
		fmt.Fprintf(os.Stderr, "Generates a single-page carousel site from a directory of repo configs.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if err := run(*reposDir, *outDir, *prune); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(reposDir, outDir string, prune bool) error {
	repos, err := loadRepos(reposDir)
	// Remove remote clones however the build ends.
	defer func() {
		for _, r := range repos {
			if r.tempDir != "" {
				_ = os.RemoveAll(r.tempDir)
			}
		}
	}()
	if err != nil {
		return fmt.Errorf("loading repos: %w", err)
	}
	if len(repos) == 0 {
		return fmt.Errorf("no repos found in %s", reposDir)
	}

	if err := os.MkdirAll(filepath.Join(outDir, "img"), 0o755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}

	for i, r := range repos {
		if r.imageSrc == "" {
			continue
		}
		dst := filepath.Join(outDir, r.ImagePath)
		if err := copyFile(r.imageSrc, dst); err != nil {
			fmt.Fprintf(os.Stderr, "warning: skipping image for %s: %v\n", r.DirName, err)
			repos[i].ImagePath = ""
		}
	}
	if err := staleImages(filepath.Join(outDir, "img"), repos, prune); err != nil {
		fmt.Fprintf(os.Stderr, "warning: checking for unused images: %v\n", err)
	}

	if err := copyEmbedDir(assets, "static", outDir); err != nil {
		return fmt.Errorf("copying static files: %w", err)
	}

	// Build per-slide JSON blob for carousel.js.
	items := make([]descItem, len(repos))
	for i, r := range repos {
		items[i] = descItem{FG: r.DescFG, BG: r.DescBG, HTML: string(r.DescHTML)}
	}
	descJSONBytes, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("marshaling desc data: %w", err)
	}

	tmpl, err := template.New("index.html.tmpl").ParseFS(assets, "templates/index.html.tmpl")
	if err != nil {
		return fmt.Errorf("parsing template: %w", err)
	}

	f, err := os.Create(filepath.Join(outDir, "index.html"))
	if err != nil {
		return fmt.Errorf("creating index.html: %w", err)
	}
	data := TemplateData{
		Repos:    repos,
		DescJSON: template.JS(descJSONBytes),
	}
	if err := tmpl.Execute(f, data); err != nil {
		_ = f.Close()
		return fmt.Errorf("rendering template: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("writing index.html: %w", err)
	}

	fmt.Printf("generated %s with %d repo(s)\n", outDir, len(repos))
	return nil
}

// ── File utils ─────────────────────────────────────────────────────────────

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only: close errors don't matter
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// staleImages finds image files in imgDir that no repo in this build uses,
// e.g. left over from a repo that was removed or renamed.  It lists them, and
// deletes them only when prune is set: imgDir may hold the only copy.
func staleImages(imgDir string, repos []Repo, prune bool) error {
	keep := map[string]bool{}
	for _, r := range repos {
		if r.ImagePath != "" {
			keep[filepath.Base(r.ImagePath)] = true
		}
	}
	entries, err := os.ReadDir(imgDir)
	if err != nil {
		return err
	}
	var unused []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || keep[name] || !imageExts[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		if prune {
			if err := os.Remove(filepath.Join(imgDir, name)); err != nil {
				return err
			}
			fmt.Printf("removed unused image img/%s\n", name)
			continue
		}
		unused = append(unused, name)
	}
	if len(unused) > 0 {
		fmt.Fprintf(os.Stderr, "note: %d image(s) in %s not used by any repo (run with -prune to delete):\n", len(unused), imgDir)
		for _, n := range unused {
			fmt.Fprintf(os.Stderr, "  img/%s\n", n)
		}
	}
	return nil
}

func copyEmbedDir(fsys embed.FS, src, dst string) error {
	return fs.WalkDir(fsys, src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fsys.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
