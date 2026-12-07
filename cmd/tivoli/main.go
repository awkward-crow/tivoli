package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
)

//go:embed static/* templates/*
var assets embed.FS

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
