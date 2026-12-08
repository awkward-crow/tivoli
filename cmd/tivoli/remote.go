package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ── Fetching ─────────────────────────────────────────────────────────────────

// loadRemoteConfig fetches stub.URL and reads its .tivoli/config.yaml.  The
// stub's url is authoritative and its order, if set, overrides upstream's.
// The returned source owns the clone; on error the clone is removed.
func loadRemoteConfig(ctx context.Context, stub rawConfig) (_ rawConfig, _ source, err error) {
	clone, err := fetchRemoteRepo(ctx, stub.URL)
	if err != nil {
		return rawConfig{}, source{}, fmt.Errorf("fetching remote repo: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(clone)
		}
	}()
	src := source{dir: filepath.Join(clone, ".tivoli"), cloneRoot: clone, stubOrder: stub.Order}

	cfgPath := filepath.Join(src.dir, "config.yaml")
	if _, err := os.Stat(cfgPath); err != nil {
		return rawConfig{}, source{}, fmt.Errorf("upstream repo has no .tivoli/config.yaml")
	}
	if err := src.checkReal(cfgPath); err != nil {
		return rawConfig{}, source{}, fmt.Errorf("remote .tivoli/config.yaml: %w", err)
	}
	cfg, err := readConfig(cfgPath)
	if err != nil {
		return rawConfig{}, source{}, fmt.Errorf("remote .tivoli/config.yaml: %w", err)
	}
	cfg.URL = stub.URL
	if stub.Order != nil {
		cfg.Order = stub.Order
	}
	if err := checkoutReferencedDirs(ctx, cfg, src); err != nil {
		return rawConfig{}, source{}, err
	}
	return cfg, src, nil
}

// checkoutReferencedDirs adds directories outside .tivoli/ that the config's
// image or description refers to (e.g. ../docs/summary.md) to the sparse
// checkout, so the files can be read.  Paths that leave the clone are errors.
func checkoutReferencedDirs(ctx context.Context, cfg rawConfig, src source) error {
	var extraDirs []string
	for _, p := range []string{cfg.Image.Path, strings.TrimSpace(cfg.Desc.Text)} {
		if p == "" {
			continue
		}
		abs, err := src.resolve(p)
		if err != nil {
			return err
		}
		if !isWithinDir(src.dir, abs) {
			if rel, err := filepath.Rel(src.cloneRoot, filepath.Dir(abs)); err == nil && rel != "." {
				extraDirs = append(extraDirs, rel)
			}
		}
	}
	if len(extraDirs) > 0 {
		if err := expandSparseCone(ctx, src.cloneRoot, extraDirs); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %s: expanding sparse checkout: %v\n", cfg.URL, err)
		}
	}
	return nil
}

// fetchRemoteRepo does a depth-1 sparse clone of repoURL, checking out only
// the .tivoli/ directory.  Returns the path to the temp dir (the repo root).
// The caller is responsible for os.RemoveAll when done.  Cancelling ctx kills
// a running git command.
func fetchRemoteRepo(ctx context.Context, repoURL string) (string, error) {
	tmp, err := os.MkdirTemp("", "tivoli-*")
	if err != nil {
		return "", fmt.Errorf("mktemp: %w", err)
	}
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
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
func expandSparseCone(ctx context.Context, repoDir string, dirs []string) error {
	args := append([]string{"-C", repoDir, "sparse-checkout", "add", "--"}, dirs...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// ── Path confinement ─────────────────────────────────────────────────────────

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
