package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/memory"
)

// ResourceKind identifies the type of a .agents resource.
type ResourceKind string

const (
	KindSkill   ResourceKind = "skill"
	KindAgent   ResourceKind = "agent"
	KindTask    ResourceKind = "task"
	KindMemory  ResourceKind = "memory"
	KindCommand ResourceKind = "command"
)

func isCommitSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// cloneRepo clones a repo to a temp directory and returns the path.
// The caller is responsible for cleaning up the temp directory.
func cloneRepo(repo, ref string) (string, error) {
	return cloneRepoContext(context.Background(), repo, ref)
}

// cloneRepoContext clones a repo to a temp directory while honoring ctx
// cancellation and removing the temporary directory if cloning is aborted.
func cloneRepoContext(ctx context.Context, repo, ref string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if hasCredentials(repo) {
		return "", usageErrorf("source URL must not contain credentials: %s", redactURL(repo))
	}

	auth := gitAuthForRepoContext(ctx, repo)

	// If ref is empty, shallow-clone default branch.
	if ref == "" {
		tmpDir, err := os.MkdirTemp("", "sage-clone-*")
		if err != nil {
			return "", fmt.Errorf("creating temp dir: %w", err)
		}
		cloneOpts := &git.CloneOptions{
			URL:   repo,
			Depth: 1,
			Auth:  auth,
		}
		_, err = git.PlainCloneContext(ctx, tmpDir, false, cloneOpts)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}

	// ref != "": resolve branches, tags, and commit SHAs.
	// Inspect remote refs first to detect branch vs tag and catch ambiguity or missing refs
	// before any filesystem mutation.
	rem := git.NewRemote(memory.NewStorage(), &gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{repo},
	})
	remoteRefs, listErr := rem.ListContext(ctx, &git.ListOptions{
		Auth: auth,
	})
	if errors.Is(listErr, context.Canceled) || errors.Is(listErr, context.DeadlineExceeded) || ctx.Err() != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", listErr
	}

	var (
		matchedBranch plumbing.ReferenceName
		matchedTag    plumbing.ReferenceName
		hasBranch     bool
		hasTag        bool
	)

	if listErr == nil {
		if strings.HasPrefix(ref, "refs/heads/") {
			target := plumbing.ReferenceName(ref)
			for _, r := range remoteRefs {
				if r.Name() == target {
					hasBranch = true
					matchedBranch = target
					break
				}
			}
		} else if strings.HasPrefix(ref, "refs/tags/") {
			target := plumbing.ReferenceName(ref)
			for _, r := range remoteRefs {
				if r.Name() == target || r.Name() == target+"^{}" {
					hasTag = true
					matchedTag = target
					break
				}
			}
		} else {
			for _, r := range remoteRefs {
				if r.Name().IsBranch() && r.Name().Short() == ref {
					hasBranch = true
					matchedBranch = r.Name()
				} else if r.Name().IsTag() && (r.Name().Short() == ref || r.Name().Short() == ref+"^{}") {
					hasTag = true
					matchedTag = plumbing.NewTagReferenceName(ref)
				}
			}
		}

		if hasBranch && hasTag {
			return "", conflictErrorf("ref %q in %s is ambiguous: matches both branch and tag", ref, redactURL(repo))
		}

		if !hasBranch && !hasTag && !isCommitSHA(ref) {
			return "", notFoundErrorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
		}
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	// Now proceed with clone.
	tmpDir, err := os.MkdirTemp("", "sage-clone-*")
	if err != nil {
		return "", fmt.Errorf("creating temp dir: %w", err)
	}

	if hasBranch {
		cloneOpts := &git.CloneOptions{
			URL:           repo,
			ReferenceName: matchedBranch,
			SingleBranch:  true,
			Depth:         1,
			Auth:          auth,
		}
		if _, err := git.PlainCloneContext(ctx, tmpDir, false, cloneOpts); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}

	if hasTag {
		cloneOpts := &git.CloneOptions{
			URL:           repo,
			ReferenceName: matchedTag,
			SingleBranch:  true,
			Depth:         1,
			Auth:          auth,
		}
		if _, err := git.PlainCloneContext(ctx, tmpDir, false, cloneOpts); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}

	// Commit SHA path
	if isCommitSHA(ref) {
		hash := plumbing.NewHash(ref)
		if hash.IsZero() {
			_ = os.RemoveAll(tmpDir)
			return "", notFoundErrorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
		}
		cloneOpts := &git.CloneOptions{
			URL:  repo,
			Auth: auth,
		}
		r, err := git.PlainCloneContext(ctx, tmpDir, false, cloneOpts)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		wt, err := r.Worktree()
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", fmt.Errorf("opening worktree: %w", err)
		}
		if err := wt.Checkout(&git.CheckoutOptions{Hash: hash}); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", notFoundErrorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
		}
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}

	// Fallback if rem.List was unavailable: try branch, then tag
	cloneOptsBranch := &git.CloneOptions{
		URL:           repo,
		ReferenceName: plumbing.NewBranchReferenceName(ref),
		SingleBranch:  true,
		Depth:         1,
		Auth:          auth,
	}
	branchErr := func() error {
		_, err := git.PlainCloneContext(ctx, tmpDir, false, cloneOptsBranch)
		return err
	}()
	if branchErr == nil {
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}
	_ = os.RemoveAll(tmpDir)
	if err := ctx.Err(); err != nil {
		return "", err
	}

	tmpDir, err = os.MkdirTemp("", "sage-clone-*")
	if err != nil {
		return "", fmt.Errorf("creating temp dir: %w", err)
	}
	cloneOptsTag := &git.CloneOptions{
		URL:           repo,
		ReferenceName: plumbing.NewTagReferenceName(ref),
		SingleBranch:  true,
		Depth:         1,
		Auth:          auth,
	}
	tagErr := func() error {
		_, err := git.PlainCloneContext(ctx, tmpDir, false, cloneOptsTag)
		return err
	}()
	if tagErr == nil {
		if err := ctx.Err(); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", err
		}
		return tmpDir, nil
	}
	_ = os.RemoveAll(tmpDir)
	if err := ctx.Err(); err != nil {
		return "", err
	}

	// Only report a missing ref when every attempt actually failed to resolve
	// one; a transport/auth failure must not be disguised as a bad ref.
	for _, cerr := range []error{branchErr, tagErr} {
		if cerr != nil && !errors.Is(cerr, plumbing.ErrReferenceNotFound) {
			return "", formatCloneError(repo, cerr)
		}
	}
	return "", notFoundErrorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
}

// resolveLatestTag lists a remote's tags and returns the newest by semver-aware
// comparison: the highest valid semver tag wins, and when no tag is a valid
// semver the tag whose commit is newest wins. Listing is read-only; the selected
// tag is later cloned through the existing cloneRepo ref path.
func resolveLatestTag(repo string) (string, error) {
	return resolveLatestTagContext(context.Background(), repo)
}

func resolveLatestTagContext(ctx context.Context, repo string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	auth := gitAuthForRepoContext(ctx, repo)
	names, err := listRemoteTagsContext(ctx, repo, auth)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", notFoundErrorf("no tags found in %s", redactURL(repo))
	}
	if best, ok := newestSemverTag(names); ok {
		return best, nil
	}
	return newestTagByCommitDateContext(ctx, repo, auth, names)
}

// listRemoteTagsContext returns the short names of every tag advertised by the remote,
// folding peeled ("^{}") duplicates away.
func listRemoteTagsContext(ctx context.Context, repo string, auth transport.AuthMethod) ([]string, error) {
	rem := git.NewRemote(memory.NewStorage(), &gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{repo},
	})
	refs, err := rem.ListContext(ctx, &git.ListOptions{Auth: auth})
	if err != nil {
		return nil, formatCloneError(repo, err)
	}
	seen := make(map[string]bool)
	var names []string
	for _, r := range refs {
		if !r.Name().IsTag() {
			continue
		}
		name := strings.TrimSuffix(r.Name().Short(), "^{}")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}

// newestSemverTag returns the highest valid semver tag, comparing numeric
// components (so v10 outranks v2) rather than lexically.
func newestSemverTag(names []string) (string, bool) {
	var best string
	var bestV semver
	found := false
	for _, name := range names {
		v, ok := parseSemver(name)
		if !ok {
			continue
		}
		if !found || v.compare(bestV) > 0 {
			best, bestV, found = name, v, true
		}
	}
	return best, found
}

// semver is a loose semantic version: the leading "v" is optional and missing
// minor or patch components default to zero.
type semver struct {
	major, minor, patch int
	pre                 string
}

var semverRe = regexp.MustCompile(`^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:[-+](.*))?$`)

// parseSemver parses a loose semantic version, returning false for tags that are
// not version-numbered.
func parseSemver(s string) (semver, bool) {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return semver{}, false
	}
	var v semver
	var err error
	if v.major, err = strconv.Atoi(m[1]); err != nil {
		return semver{}, false
	}
	if m[2] != "" {
		if v.minor, err = strconv.Atoi(m[2]); err != nil {
			return semver{}, false
		}
	}
	if m[3] != "" {
		if v.patch, err = strconv.Atoi(m[3]); err != nil {
			return semver{}, false
		}
	}
	v.pre = m[4]
	return v, true
}

// compare orders two versions negative, zero, or positive. A release outranks
// any pre-release of the same numeric version.
func (a semver) compare(b semver) int {
	for _, d := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	default:
		return strings.Compare(a.pre, b.pre)
	}
}

// newestTagByCommitDateContext is the fallback ordering for repositories whose tags are
// not semantic versions: it fetches the tags into memory and returns the one
// pointing at the most recent commit.
func newestTagByCommitDateContext(ctx context.Context, repo string, auth transport.AuthMethod, names []string) (string, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}

	storer := memory.NewStorage()
	rem := git.NewRemote(storer, &gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{repo},
	})
	err := rem.FetchContext(ctx, &git.FetchOptions{
		Auth:     auth,
		RefSpecs: []gitconfig.RefSpec{"+refs/tags/*:refs/tags/*"},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", formatCloneError(repo, err)
	}

	iter, err := storer.IterReferences()
	if err != nil {
		return "", fmt.Errorf("reading fetched tags: %w", err)
	}
	defer iter.Close()

	best := ""
	var bestWhen time.Time
	err = iter.ForEach(func(r *plumbing.Reference) error {
		if !r.Name().IsTag() {
			return nil
		}
		name := strings.TrimSuffix(r.Name().Short(), "^{}")
		if !want[name] {
			return nil
		}
		when, ok := tagCommitTime(storer, r.Hash())
		if !ok {
			return nil
		}
		if best == "" || when.After(bestWhen) {
			best, bestWhen = name, when
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if best == "" {
		return "", notFoundErrorf("no tags found in %s", redactURL(repo))
	}
	return best, nil
}

// tagCommitTime returns the commit time a tag ultimately points at, peeling an
// annotated tag object when necessary.
func tagCommitTime(storer *memory.Storage, hash plumbing.Hash) (time.Time, bool) {
	obj, err := storer.EncodedObject(plumbing.AnyObject, hash)
	if err != nil {
		return time.Time{}, false
	}
	switch obj.Type() {
	case plumbing.CommitObject:
		c, err := gitobject.GetCommit(storer, hash)
		if err != nil {
			return time.Time{}, false
		}
		return c.Committer.When, true
	case plumbing.TagObject:
		t, err := gitobject.GetTag(storer, hash)
		if err != nil {
			return time.Time{}, false
		}
		return tagCommitTime(storer, t.Target)
	default:
		return time.Time{}, false
	}
}
