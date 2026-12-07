package main

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ── Template data ────────────────────────────────────────────────────────────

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

// ── Output files ─────────────────────────────────────────────────────────────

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
