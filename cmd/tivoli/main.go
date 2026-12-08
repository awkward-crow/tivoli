package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

//go:embed static/* templates/*
var assets embed.FS

func main() {
	reposDir := flag.String("repos", "repos", "directory of repo configs")
	outDir := flag.String("out", "site", "output directory")
	prune := flag.Bool("prune", false, "delete images in DIR/img that no repo uses (default: only list them)")
	title := flag.String("title", "Projects", "page title")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: tivoli [-repos DIR] [-out DIR] [-title TEXT] [-prune]\n\n")
		fmt.Fprintf(os.Stderr, "Generates a single-page carousel site from a directory of repo configs.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	// On Ctrl-C, cancel instead of dying at once, so run can remove the
	// temporary clones of upstream repos.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *reposDir, *outDir, *title, *prune)
	stop()
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "interrupted")
		os.Exit(130)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, reposDir, outDir, title string, prune bool) error {
	repos, err := loadRepos(ctx, reposDir)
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

	tmpl, err := template.New("index.html.tmpl").ParseFS(assets, "templates/index.html.tmpl")
	if err != nil {
		return fmt.Errorf("parsing template: %w", err)
	}

	f, err := os.Create(filepath.Join(outDir, "index.html"))
	if err != nil {
		return fmt.Errorf("creating index.html: %w", err)
	}
	data := TemplateData{Title: title, Repos: repos}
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
