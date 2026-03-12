package cmd

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// syncSkill clones the repo, copies the skill path into agentsDir/skills/<name>,
// and cleans up the temp clone.
func syncSkill(dir string, s Skill) error {
	tmpDir, err := os.MkdirTemp("", "sage-clone-*")
	if err != nil {
		return fmt.Errorf("creating temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	cloneOpts := &git.CloneOptions{
		URL:   s.Repo,
		Depth: 1,
	}
	if s.Ref != "" {
		cloneOpts.ReferenceName = plumbing.NewBranchReferenceName(s.Ref)
		cloneOpts.SingleBranch = true
	}

	_, err = git.PlainClone(tmpDir, false, cloneOpts)
	if err != nil {
		return fmt.Errorf("cloning %s: %w", s.Repo, err)
	}

	srcDir := filepath.Join(tmpDir, filepath.FromSlash(s.Path))
	info, err := os.Stat(srcDir)
	if err != nil {
		return fmt.Errorf("skill path %q not found in repo: %w", s.Path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("skill path %q is not a directory", s.Path)
	}

	destDir := filepath.Join(dir, "skills", s.Name)
	if err := os.RemoveAll(destDir); err != nil {
		return fmt.Errorf("cleaning %s: %w", destDir, err)
	}
	if err := copyDir(srcDir, destDir); err != nil {
		return fmt.Errorf("copying skill: %w", err)
	}

	return nil
}

// copyDir recursively copies src to dst.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)

		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}

		return copyFile(path, target)
	})
}

// copyFile copies a single file from src to dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
