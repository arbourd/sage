package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
)

// go-git v5 reads object IDs as 40-hex SHA-1. A SHA-256 remote advertises
// 64-hex IDs, and v5 rejects its ref advertisement with this message.
const sha256AdvertisementError = "no space after hash"

var errSHA256CommitNotFound = errors.New("commit not found")

func isSHA256RemoteError(err error) bool {
	return err != nil && strings.Contains(err.Error(), sha256AdvertisementError)
}

func isSHA256Hex(s string) bool {
	return len(s) == 64 && strings.Trim(strings.ToLower(s), "0123456789abcdef") == ""
}

// cloneRepoPathsContext clones a repo while honoring ctx cancellation and
// removing the temporary directory if cloning is aborted. When paths name real
// sub-paths of the repo and the system git supports it, only those paths are
// checked out through a blobless sparse partial clone, so a monorepo is not
// downloaded in full to read one folder. Every other case, and every sparse
// failure, takes the full shallow clone. go-git cannot read a SHA-256
// repository, so the system git clones it instead, without sparse narrowing.
func cloneRepoPathsContext(ctx context.Context, repo, ref string, paths []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir, err := cloneRepoPathsGoGit(ctx, repo, ref, paths)
	if !isSHA256RemoteError(err) {
		return dir, err
	}
	return cloneSHA256WithGitCLI(ctx, repo, ref)
}

// resolveLatestTagContext is resolveLatestTag with cancellation. For a SHA-256
// repository it lists tags with the system git and picks the highest semver.
func resolveLatestTagContext(ctx context.Context, repo string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tag, err := resolveLatestTagGoGit(ctx, repo)
	if !isSHA256RemoteError(err) {
		return tag, err
	}
	return resolveLatestTagSHA256(ctx, repo)
}

// cloneSHA256WithGitCLI clones ref of a SHA-256 repository into a temp
// directory. An empty ref takes the default branch, a 64-hex ref is a pinned
// commit, and any other ref is a branch or tag name.
func cloneSHA256WithGitCLI(ctx context.Context, repo, ref string) (string, error) {
	cliCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()

	var dir string
	var err error
	if isSHA256Hex(ref) {
		dir, err = cloneSHA256CommitWithGitCLI(cliCtx, repo, ref)
	} else {
		dir, err = cloneWithGitCLI(cliCtx, repo, plumbing.ReferenceName(ref))
	}
	switch {
	case err == nil:
		return dir, nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(cliCtx.Err(), context.DeadlineExceeded):
		return "", stalledCloneError(repo, "", errCloneTimeout, nil)
	case errors.Is(err, errGitCLIUnavailable):
		return "", fmt.Errorf("cloning %s: SHA-256 repositories need git on PATH: %w", redactURL(repo), redactError(err))
	case errors.Is(err, errSHA256CommitNotFound), strings.Contains(err.Error(), "not found in upstream"):
		return "", notFoundErrorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
	default:
		return "", formatCloneError(repo, err)
	}
}

// cloneSHA256CommitWithGitCLI takes a full clone, because a commit cannot be
// fetched shallowly by ID from every server, and checks out commit.
func cloneSHA256CommitWithGitCLI(ctx context.Context, repo, commit string) (string, error) {
	gitBin, err := gitLookPath()
	if err != nil {
		return "", fmt.Errorf("%w: %v", errGitCLIUnavailable, err)
	}
	tmpDir, err := os.MkdirTemp("", cloneTempPattern)
	if err != nil {
		return "", fmt.Errorf("creating temp dir: %w", err)
	}
	if _, err := runGitCLI(ctx, gitBin, "", "clone", "--quiet", "--no-checkout", "--", repo, tmpDir); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}
	if _, err := runGitCLI(ctx, gitBin, tmpDir, "cat-file", "-e", commit+"^{commit}"); err != nil {
		_ = os.RemoveAll(tmpDir)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errSHA256CommitNotFound
	}
	if _, err := runGitCLI(ctx, gitBin, tmpDir, "checkout", "--quiet", "--force", "--detach", commit); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}
	return tmpDir, nil
}

// resolveLatestTagSHA256 lists the tags of a SHA-256 repository with the
// system git and returns the highest semver tag. Ordering non-semver tags by
// commit date would need a fetch, so those repositories need an explicit ref.
func resolveLatestTagSHA256(ctx context.Context, repo string) (string, error) {
	gitBin, err := gitLookPath()
	if err != nil {
		return "", fmt.Errorf("listing tags of %s: SHA-256 repositories need git on PATH: %w", redactURL(repo), err)
	}
	listCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	out, err := runGitCLI(listCtx, gitBin, "", "ls-remote", "--tags", "--refs", "--", repo)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(listCtx.Err(), context.DeadlineExceeded) {
			return "", stalledCloneError(repo, "", errCloneTimeout, nil)
		}
		return "", formatCloneError(repo, err)
	}
	var names []string
	for line := range strings.Lines(out) {
		_, name, ok := strings.Cut(strings.TrimSpace(line), "\trefs/tags/")
		if ok && name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", notFoundErrorf("no tags found in %s", redactURL(repo))
	}
	if best, ok := newestSemverTag(names); ok {
		return best, nil
	}
	return "", usageErrorf("cannot pick the latest tag of SHA-256 repository %s: no tag is a semantic version; pass a ref instead", redactURL(repo))
}

// runGitCLI runs one non-interactive git step with the hardened config and
// returns its stdout.
func runGitCLI(ctx context.Context, gitBin, dir string, args ...string) (string, error) {
	hardened := append(append([]string(nil), gitHardenedConfigArgs...), args...)
	cmd := exec.CommandContext(ctx, gitBin, hardened...)
	cmd.Dir = dir
	isolateGitProcess(cmd)
	cmd.Env = gitCLIEnv()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, summarizeStderr(stderr.String()))
	}
	return stdout.String(), nil
}
