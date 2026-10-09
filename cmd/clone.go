package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	securejoin "github.com/cyphar/filepath-securejoin"
	"github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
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

const (
	dirMode  os.FileMode = 0755
	fileMode os.FileMode = 0644
)

func specialFileType(mode os.FileMode) string {
	switch {
	case mode&os.ModeNamedPipe != 0:
		return "named pipe (FIFO)"
	case mode&os.ModeSocket != 0:
		return "socket"
	case mode&os.ModeDevice != 0 || mode&os.ModeCharDevice != 0:
		return "device file"
	default:
		return "special file"
	}
}

var githubTreeRe = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/tree/([^/]+)/(.+)$`)

// parseGitHubTreeURL parses a GitHub tree URL of the form
// https://github.com/<owner>/<repo>/tree/<branch>/<path>
// and returns (repoURL, ref, skillPath, true) when matched.
func parseGitHubTreeURL(u string) (repoURL, ref, skillPath string, ok bool) {
	m := githubTreeRe.FindStringSubmatch(strings.TrimRight(u, "/"))
	if m == nil {
		return
	}
	repoURL = "https://github.com/" + m[1]
	ref = m[2]
	skillPath = m[3]
	ok = true
	return
}

// parseGitHubShorthand parses a shorthand of the form <owner>/<repo> or
// <owner>/<repo>/<path> (e.g. "sickn33/antigravity-awesome-skills" or
// "mattpocock/skills/tdd") and returns (repoURL, skillPath, true).
// It requires at least two slash-separated segments and no URL scheme.
func parseGitHubShorthand(s string) (repoURL, skillPath string, ok bool) {
	if strings.Contains(s, "://") {
		return
	}
	parts := strings.SplitN(s, "/", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return
	}
	repoURL = "https://github.com/" + parts[0] + "/" + parts[1]
	if len(parts) == 3 && parts[2] != "" {
		skillPath = parts[2]
	}
	ok = true
	return
}

// parseNpxInstallCommand detects an npx-style install command of the form
// "npx <package> add <owner>/<repo>/<path>" and returns the owner/repo/path
// shorthand so it can be resolved via parseGitHubShorthand.
func parseNpxInstallCommand(s string) (shorthand string, ok bool) {
	fields := strings.Fields(s)
	// Require at least: npx <pkg> add <shorthand>
	if len(fields) < 4 || fields[0] != "npx" || fields[len(fields)-2] != "add" {
		return
	}
	shorthand = fields[len(fields)-1]
	ok = true
	return
}

// parseRepoArg is the shared URL resolver used by all add commands.
// It accepts any supported input format (full URL, GitHub tree URL, GitHub shorthand,
// or npx install command) together with the current flag values for ref and path,
// and returns the canonical repo URL, resolved ref, and resolved resource path.
//
// A trailing "@<ref>" version selector is accepted on GitHub shorthand, full git
// URLs, and tree URLs. The resolved ref follows the precedence --ref, then the
// tree-URL ref, then the "@ref" selector. Local paths are resolved verbatim:
// "@" sugar is refused there, and an empty selector ("owner/repo@") is an error.
func parseRepoArg(arg, flagRef, flagPath string) (repo, ref, path string, err error) {
	repo, ref, path = arg, flagRef, flagPath

	// Local paths are symlinked verbatim, so a version selector has no meaning.
	if isLocalPath(arg) {
		if strings.Contains(arg, "@") {
			return "", "", "", fmt.Errorf(`"@" ref sugar is not supported on local paths: %s`, arg)
		}
		return repo, ref, path, nil
	}

	base, sugarRef, hasSugar, err := splitRefSugar(arg)
	if err != nil {
		return "", "", "", err
	}
	withSugar := func(cur string) string {
		if cur == "" && hasSugar {
			return sugarRef
		}
		return cur
	}

	if repoURL, treeRef, treePath, ok := parseGitHubTreeURL(base); ok {
		repo = repoURL
		if ref == "" {
			ref = treeRef
		}
		if path == "" {
			path = treePath
		}
		ref = withSugar(ref)
		return repo, ref, path, nil
	}

	// Resolve an npx command before the shorthand: its package spec
	// ("skills@latest") carries an "@" that is not a version selector.
	shorthand := base
	if sh, ok := parseNpxInstallCommand(base); ok {
		shorthand = sh
	}
	if repoURL, shortPath, ok := parseGitHubShorthand(shorthand); ok {
		repo = repoURL
		if path == "" {
			path = shortPath
		}
		ref = withSugar(ref)
		return repo, ref, path, nil
	}

	repo = base
	ref = withSugar(ref)
	return repo, ref, path, nil
}

// splitRefSugar separates a trailing "@<ref>" version selector from a remote
// argument. The "@" in URL userinfo ("scheme://user@host") is not a selector and
// is left in place. It returns the base argument, the selector, and whether one
// was present; a selector is required to be non-empty.
func splitRefSugar(arg string) (base, ref string, has bool, err error) {
	at := strings.LastIndex(arg, "@")
	if at < 0 {
		return arg, "", false, nil
	}
	if i := strings.Index(arg, "://"); i >= 0 {
		// In a URL the selector follows the authority, so require the "@" to
		// come after the first slash past the scheme ("://").
		rest := arg[i+3:]
		if slash := strings.IndexByte(rest, '/'); slash < 0 || at < i+3+slash {
			return arg, "", false, nil
		}
	} else if !strings.Contains(arg[:at], "/") {
		// A shorthand selector always follows a path; a bare "user@host" is not one.
		return arg, "", false, nil
	}
	ref = arg[at+1:]
	if ref == "" {
		return "", "", false, fmt.Errorf(`empty ref after "@"`)
	}
	return arg[:at], ref, true, nil
}

// isAuthError reports whether a git error is an authentication/authorization failure.
func isAuthError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "authentication required") ||
		strings.Contains(msg, "repository not found") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "403")
}

var urlCredRegex = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)

// credentialQueryRe matches a query parameter whose name identifies a credential,
// written as `?name=value`, `&name=value` or `;name=value`. Hosts such as GitLab
// accept a token in the query string, so a value named like this is a credential
// and not ordinary data: it is refused on input and redacted wherever a URL is
// rendered.
var credentialQueryRe = regexp.MustCompile(`(?i)(?:^|[&;])(access_?token|private_?token|token|api_?key|apikey|auth|authorization|password|passwd|secret|client_secret|signature|sig|credential|credentials)=([^&;]*)`)

// hasCredentialQueryParam reports whether a raw query string carries a
// credential. A parameter present with an empty value carries nothing.
func hasCredentialQueryParam(rawQuery string) bool {
	for _, m := range credentialQueryRe.FindAllStringSubmatch(rawQuery, -1) {
		if strings.TrimSpace(m[2]) != "" {
			return true
		}
	}
	return false
}

// redactCredentialQuery replaces the value of every credential-carrying query
// parameter, leaving the rest of the query as it was.
func redactCredentialQuery(rawQuery string) string {
	return credentialQueryRe.ReplaceAllStringFunc(rawQuery, func(m string) string {
		i := strings.IndexByte(m, '=')
		return m[:i+1] + "REDACTED"
	})
}

// redactCredURLs strips userinfo from every credentialed URL found in s, keeping
// a bare `git` username on ssh URLs.
func redactCredURLs(s string) string {
	return urlCredRegex.ReplaceAllStringFunc(s, func(m string) string {
		sub := urlCredRegex.FindStringSubmatch(m)
		if len(sub) == 3 {
			scheme := strings.ToLower(sub[1])
			if scheme == "ssh://" || scheme == "git+ssh://" {
				// A bare remote account name is not a secret; only userinfo
				// carrying a password is. Mirrors redactURL/hasCredentials.
				if !strings.Contains(sub[2], ":") {
					return m
				}
				return sub[1]
			}
			return sub[1]
		}
		return m
	})
}

// redactURL removes userinfo (credentials or tokens) from a URL string,
// e.g. "https://user:token@github.com/org/repo" -> "https://github.com/org/repo".
// If the input is not a URL with credentials, it is returned unchanged.
func redactURL(raw string) string {
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil {
		redacted := false
		if hasCredentialQueryParam(u.RawQuery) {
			u.RawQuery = redactCredentialQuery(u.RawQuery)
			redacted = true
		}
		if u.User != nil {
			if u.Scheme == "ssh" || u.Scheme == "git+ssh" {
				// A bare remote account name is not a secret, but a password is.
				if _, hasPass := u.User.Password(); hasPass {
					u.User = nil
				} else {
					u.User = url.User(u.User.Username())
				}
			} else {
				u.User = nil
			}
			redacted = true
		}
		if redacted {
			return u.String()
		}
	}
	// Fallback for strings containing credentialed URLs.
	return redactCredURLs(raw)
}

// redactError wraps an error so any credential-bearing URLs in its message are redacted.
func redactError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(redactCredURLs(redactURL(err.Error())))
}

// hasCredentials reports whether a source URL contains user credentials or tokens.
func hasCredentials(raw string) bool {
	if u, err := url.Parse(raw); err == nil {
		// A credential in the query string carries a secret exactly as userinfo
		// does, and nothing else in this function would notice it.
		if hasCredentialQueryParam(u.RawQuery) {
			return true
		}
	}
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		if u.Scheme == "http" || u.Scheme == "https" {
			if _, hasPass := u.User.Password(); hasPass {
				return true
			}
			// A bare `git` username is conventional and carries no secret.
			return u.User.Username() != "" && u.User.Username() != "git"
		}
		if u.Scheme == "ssh" || u.Scheme == "git+ssh" {
			// The SSH username is the remote account (auth lives in keys), so
			// only a password is a credential.
			if _, hasPass := u.User.Password(); hasPass {
				return true
			}
		}
	}
	if strings.Contains(raw, "@") {
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			// Only the authority may carry userinfo: require the '@' to appear
			// before the first '/' after the scheme, so a path-borne '@' or a
			// bare `git@host` username is not mistaken for a secret.
			rest := raw[strings.Index(raw, "://")+3:]
			if at := strings.Index(rest, "@"); at >= 0 {
				if slash := strings.Index(rest, "/"); slash < 0 || at < slash {
					return true
				}
			}
		}
	}
	return false
}

// isCommitSHA reports whether s is a full SHA-1 commit hash, the only hash
// length go-git's plumbing.Hash supports.
func isCommitSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// resolveGitHubToken returns a GitHub token from, in order:
//  1. the GITHUB_TOKEN environment variable
//  2. the GH_TOKEN environment variable
//  3. the output of `gh auth token`
//
// Returns an empty string if no token is available.
func resolveGitHubToken() string {
	for _, env := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if t := os.Getenv(env); t != "" {
			return t
		}
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func gitAuthForRepo(repo string) transport.AuthMethod {
	if strings.HasPrefix(repo, "https://github.com/") {
		if token := resolveGitHubToken(); token != "" {
			return &githttp.BasicAuth{
				Username: "x-access-token",
				Password: token,
			}
		}
	}
	return nil
}

func formatCloneError(repo string, err error) error {
	cleanRepo := redactURL(repo)
	cleanErr := redactError(err)
	if strings.HasPrefix(repo, "https://github.com/") && isAuthError(err) {
		return fmt.Errorf("cloning %s: authentication required: Repository not found.\n\nTo access private GitHub repositories, authenticate via one of:\n  • gh auth login\n  • export GITHUB_TOKEN=<your-token>\n  • export GH_TOKEN=<your-token>", cleanRepo)
	}
	return fmt.Errorf("cloning %s: %w", cleanRepo, cleanErr)
}

// cloneRepo clones a repo to a temp directory and returns the path.
// The caller is responsible for cleaning up the temp directory.
func cloneRepo(repo, ref string) (string, error) {
	if hasCredentials(repo) {
		return "", fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
	}

	auth := gitAuthForRepo(repo)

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
		_, err = git.PlainClone(tmpDir, false, cloneOpts)
		if err != nil {
			os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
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
	remoteRefs, listErr := rem.List(&git.ListOptions{
		Auth: auth,
	})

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
			return "", fmt.Errorf("ref %q in %s is ambiguous: matches both branch and tag", ref, redactURL(repo))
		}

		if !hasBranch && !hasTag && !isCommitSHA(ref) {
			return "", fmt.Errorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
		}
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
		if _, err := git.PlainClone(tmpDir, false, cloneOpts); err != nil {
			os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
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
		if _, err := git.PlainClone(tmpDir, false, cloneOpts); err != nil {
			os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		return tmpDir, nil
	}

	// Commit SHA path
	if isCommitSHA(ref) {
		hash := plumbing.NewHash(ref)
		if hash.IsZero() {
			os.RemoveAll(tmpDir)
			return "", fmt.Errorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
		}
		cloneOpts := &git.CloneOptions{
			URL:  repo,
			Auth: auth,
		}
		r, err := git.PlainClone(tmpDir, false, cloneOpts)
		if err != nil {
			os.RemoveAll(tmpDir)
			return "", formatCloneError(repo, err)
		}
		wt, err := r.Worktree()
		if err != nil {
			os.RemoveAll(tmpDir)
			return "", fmt.Errorf("opening worktree: %w", err)
		}
		if err := wt.Checkout(&git.CheckoutOptions{Hash: hash}); err != nil {
			os.RemoveAll(tmpDir)
			return "", fmt.Errorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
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
		_, err := git.PlainClone(tmpDir, false, cloneOptsBranch)
		return err
	}()
	if branchErr == nil {
		return tmpDir, nil
	}
	os.RemoveAll(tmpDir)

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
		_, err := git.PlainClone(tmpDir, false, cloneOptsTag)
		return err
	}()
	if tagErr == nil {
		return tmpDir, nil
	}
	os.RemoveAll(tmpDir)

	// Only report a missing ref when every attempt actually failed to resolve
	// one; a transport/auth failure must not be disguised as a bad ref.
	for _, cerr := range []error{branchErr, tagErr} {
		if cerr != nil && !errors.Is(cerr, plumbing.ErrReferenceNotFound) {
			return "", formatCloneError(repo, cerr)
		}
	}
	return "", fmt.Errorf("no branch, tag, or commit named %q in %s", ref, redactURL(repo))
}

// resolveLatestTag lists a remote's tags and returns the newest by semver-aware
// comparison: the highest valid semver tag wins, and when no tag is a valid
// semver the tag whose commit is newest wins. Listing is read-only; the selected
// tag is later cloned through the existing cloneRepo ref path.
func resolveLatestTag(repo string) (string, error) {
	auth := gitAuthForRepo(repo)
	names, err := listRemoteTags(repo, auth)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no tags found in %s", redactURL(repo))
	}
	if best, ok := newestSemverTag(names); ok {
		return best, nil
	}
	return newestTagByCommitDate(repo, auth, names)
}

// listRemoteTags returns the short names of every tag advertised by the remote,
// folding peeled ("^{}") duplicates away.
func listRemoteTags(repo string, auth transport.AuthMethod) ([]string, error) {
	rem := git.NewRemote(memory.NewStorage(), &gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{repo},
	})
	refs, err := rem.List(&git.ListOptions{Auth: auth})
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

// newestTagByCommitDate is the fallback ordering for repositories whose tags are
// not semantic versions: it fetches the tags into memory and returns the one
// pointing at the most recent commit.
func newestTagByCommitDate(repo string, auth transport.AuthMethod, names []string) (string, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}

	storer := memory.NewStorage()
	rem := git.NewRemote(storer, &gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{repo},
	})
	err := rem.Fetch(&git.FetchOptions{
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
		return "", fmt.Errorf("no tags found in %s", redactURL(repo))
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

// ignoredDirNames lists directory names that never hold sage resources.
// Discovery prunes these with filepath.SkipDir: version-control metadata plus
// scaffolding, fixture, vendored, and dependency trees that may happen to
// contain marker files without being installable resources. The names are
// matched exactly; the walk root itself is never pruned.
var ignoredDirNames = map[string]bool{
	".git":         true,
	"templates":    true,
	"testdata":     true,
	"vendor":       true,
	"node_modules": true,
}

// shouldSkipDir reports whether discovery must prune a directory with this name.
func shouldSkipDir(name string) bool {
	return ignoredDirNames[name]
}

// findSkills walks a cloned repo and returns the paths (relative to root)
// of all directories containing a SKILL.md file.
func findSkills(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "SKILL.md")
	}, true)
}

// findAgents walks a cloned repo and returns the paths (relative to root)
// of all directories containing an agent.md file.
func findAgents(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "agent.md")
	}, true)
}

// findTasks walks a cloned repo and returns the paths (relative to root)
// of all directories containing a task.md file.
func findTasks(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "task.md")
	}, true)
}

// findCommands walks a cloned repo and returns the file paths (relative to root)
// of all files inside any commands/ directory.
func findCommands(repoDir string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		// Any file directly inside a directory named "commands".
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "commands") {
			rel, err := filepath.Rel(repoDir, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}

// findMemories walks a cloned repo and returns the file paths (relative to root)
// of all .md files inside any memories/ directory.
func findMemories(repoDir string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		// Only .md files inside a directory named "memories".
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "memories") &&
			strings.EqualFold(filepath.Ext(path), ".md") {
			rel, err := filepath.Rel(repoDir, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}

// findByMarker is a generic walker that returns the parent directory (relative
// to repoDir) of every file whose name matches markerFn.
// When returnDir is true it returns the directory containing the marker;
// callers that want the file path itself should set it false.
func findByMarker(repoDir string, markerFn func(string) bool, returnDir bool) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && markerFn(d.Name()) {
			target := path
			if returnDir {
				target = filepath.Dir(path)
			}
			rel, err := filepath.Rel(repoDir, target)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}

// detectKinds scans a cloned repo directory and returns a map from ResourceKind
// to the relative paths of all items of that kind found.
func detectKinds(repoDir string) (map[ResourceKind][]string, error) {
	result := make(map[ResourceKind][]string)

	skills, err := findSkills(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindSkill] = skills

	agents, err := findAgents(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindAgent] = agents

	tasks, err := findTasks(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindTask] = tasks

	memories, err := findMemories(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindMemory] = memories

	commands, err := findCommands(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindCommand] = commands

	return result, nil
}

// subDir returns the directory name used inside agentsDir for a given kind.
func subDir(kind ResourceKind) string {
	switch kind {
	case KindSkill:
		return "skills"
	case KindAgent:
		return "agents"
	case KindTask:
		return "tasks"
	case KindMemory:
		return "memories"
	case KindCommand:
		return "commands"
	default:
		return string(kind) + "s"
	}
}

// installTxn represents an in-flight resource update transaction on one install root.
type installTxn struct {
	dest    string
	backup  string
	stage   string
	hadDest bool
	swapped bool
}

var (
	testCopyFileHook func(src, dst string) error
	testSwapHook     func(stage, dest string) error
	testRepairHook   func(stage string) error
	symlinkFn        = os.Symlink
)

// Commit finalizes the update on this root by removing backup and staging paths.
func (t *installTxn) Commit() error {
	var errs []error
	if t.backup != "" {
		if err := os.RemoveAll(t.backup); err != nil {
			errs = append(errs, fmt.Errorf("removing backup %s: %w", t.backup, err))
		}
	}
	if t.stage != "" {
		_ = os.RemoveAll(t.stage)
	}
	return errors.Join(errs...)
}

// Rollback restores the previous state on this root and cleans up staging/backup.
func (t *installTxn) Rollback() error {
	var errs []error
	if t.swapped {
		if err := os.RemoveAll(t.dest); err != nil {
			errs = append(errs, fmt.Errorf("removing failed destination %s: %w", t.dest, err))
		}
		if t.hadDest && t.backup != "" {
			if err := os.Rename(t.backup, t.dest); err != nil {
				errs = append(errs, fmt.Errorf("restoring backup %s to %s: %w", t.backup, t.dest, err))
			}
		}
	} else if t.hadDest && t.backup != "" {
		if _, err := os.Lstat(t.backup); err == nil {
			if _, destErr := os.Lstat(t.dest); os.IsNotExist(destErr) {
				if err := os.Rename(t.backup, t.dest); err != nil {
					errs = append(errs, fmt.Errorf("restoring backup %s to %s: %w", t.backup, t.dest, err))
				}
			}
		}
	}
	if t.stage != "" {
		_ = os.RemoveAll(t.stage)
	}
	return errors.Join(errs...)
}

func commitAll(txns []installTxn) error {
	var errs []error
	for i := range txns {
		if err := txns[i].Commit(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func rollbackAll(txns []installTxn) error {
	var errs []error
	for i := len(txns) - 1; i >= 0; i-- {
		if err := txns[i].Rollback(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// recoverAbandoned restores or cleans any abandoned backup or staging paths for dest.
// If dest is missing and dest.sage-backup exists, it restores the backup to dest.
// If dest exists and dest.sage-backup exists, it removes the backup.
// It unconditionally cleans any dest.sage-stage path.
func recoverAbandoned(dest string) error {
	staging := dest + ".sage-stage"
	backup := dest + ".sage-backup"

	_, backupErr := os.Lstat(backup)
	_, destErr := os.Lstat(dest)

	if backupErr == nil {
		if os.IsNotExist(destErr) {
			if err := os.Rename(backup, dest); err != nil {
				return fmt.Errorf("recovering backup %s to %s: %w", backup, dest, err)
			}
		} else if destErr == nil {
			if err := os.RemoveAll(backup); err != nil {
				return fmt.Errorf("removing abandoned backup %s: %w", backup, err)
			}
		}
	}

	if _, stageErr := os.Lstat(staging); stageErr == nil {
		if err := os.RemoveAll(staging); err != nil {
			return fmt.Errorf("removing abandoned staging %s: %w", staging, err)
		}
	}
	return nil
}

// allResourceKinds lists every resource kind sage manages. Recovery walks it so
// no kind is silently left out.
var allResourceKinds = []ResourceKind{KindSkill, KindAgent, KindTask, KindMemory, KindCommand}

// recoverAbandonedInRoots scans all managed resource subdirectories under agentsDir
// (and Gemini mirror roots) and recovers any abandoned staging or backup files.
func recoverAbandonedInRoots(agentsDir string) error {
	seenDirs := make(map[string]bool)

	for _, kind := range allResourceKinds {
		for _, root := range resourceInstallRoots(agentsDir, kind) {
			kindDir := filepath.Join(root, subDir(kind))
			if seenDirs[kindDir] {
				continue
			}
			seenDirs[kindDir] = true

			entries, err := os.ReadDir(kindDir)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return fmt.Errorf("reading %s for recovery: %w", kindDir, err)
			}

			for _, entry := range entries {
				name := entry.Name()
				suffix := ""
				switch {
				case strings.HasSuffix(name, ".sage-backup"):
					suffix = ".sage-backup"
				case strings.HasSuffix(name, ".sage-stage"):
					suffix = ".sage-stage"
				default:
					continue
				}
				// An entry named exactly ".sage-backup" or ".sage-stage" carries
				// no resource name. Recovering it would take the kind directory
				// itself as the destination and act on its sibling paths, which
				// belong to no resource: skip it instead of deleting them.
				targetName := strings.TrimSuffix(name, suffix)
				if targetName == "" {
					continue
				}
				if err := recoverAbandoned(filepath.Join(kindDir, targetName)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// syncResource clones the repo, copies the resource path into
// agentsDir/<subDir(kind)>/<name>, and cleans up the temp clone.
func syncResource(agentsDir string, kind ResourceKind, r Resource, tracker ...*skillManifestCollisionTracker) ([]installTxn, error) {
	tmpDir, err := cloneRepo(r.Repo, r.Ref)
	if err != nil {
		return nil, redactError(err)
	}
	defer os.RemoveAll(tmpDir)
	return syncResourceFromDir(agentsDir, kind, tmpDir, r, tracker...)
}

// syncResourceFromDir copies the resource from an already-cloned tmpDir.
//
// Conflict policy for managed destinations:
//  1. Existing directory/file: updated transactionally by copying new content
//     to a sibling .sage-stage path on the same filesystem, backing up the current
//     destination to .sage-backup, and renaming staging into place. The backup is
//     retained until the caller successfully persists the manifest.
//  2. Existing symlink: replaced safely without traversing it. The symlink itself
//     is moved to .sage-backup and replaced with the new resource; rollback restores
//     the symlink, and commit removes the backup symlink. The external target is never
//     modified.
//  3. Type mismatch: if destination exists as a file when incoming is a directory,
//     or vice versa, an explicit conflict error is returned.
func syncResourceFromDir(agentsDir string, kind ResourceKind, tmpDir string, r Resource, tracker ...*skillManifestCollisionTracker) ([]installTxn, error) {
	cleanTmp, err := filepath.Abs(tmpDir)
	if err != nil {
		cleanTmp = filepath.Clean(tmpDir)
	}
	cleanRel, err := repoRelPath(r.Path)
	if err != nil {
		return nil, err
	}

	// Reject any symlink or special file in the path components before resolving.
	curr := cleanTmp
	for _, part := range strings.Split(cleanRel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		curr = filepath.Join(curr, part)
		fi, lerr := os.Lstat(curr)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				break
			}
			return nil, fmt.Errorf("checking path %q in repo: %w", r.Path, lerr)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unsupported symlink in remote resource: %s", curr)
		}
		if !fi.Mode().IsRegular() && !fi.IsDir() {
			return nil, fmt.Errorf("unsupported special file (%s): %s", specialFileType(fi.Mode()), curr)
		}
	}

	srcPath, err := containedRepoPath(cleanTmp, cleanRel)
	if err != nil {
		return nil, err
	}
	lstatInfo, err := os.Lstat(srcPath)
	if err != nil {
		return nil, fmt.Errorf("path %q not found in repo: %w", r.Path, err)
	}
	if lstatInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("unsupported symlink in remote resource: %s", srcPath)
	}
	if !lstatInfo.Mode().IsRegular() && !lstatInfo.IsDir() {
		return nil, fmt.Errorf("unsupported special file (%s): %s", specialFileType(lstatInfo.Mode()), srcPath)
	}
	info := lstatInfo
	var skillRepair skillManifestRepair
	var checkedTracker bool

	roots := resourceInstallRoots(agentsDir, kind)
	var txns []installTxn

	for _, root := range roots {
		dest, err := containedResourceDestination(root, kind, r.Name)
		if err != nil {
			_ = rollbackAll(txns)
			if tr := firstCollisionTracker(tracker); tr != nil {
				tr.forget(skillRepair)
			}
			return nil, err
		}

		if err := recoverAbandoned(dest); err != nil {
			_ = rollbackAll(txns)
			if tr := firstCollisionTracker(tracker); tr != nil {
				tr.forget(skillRepair)
			}
			return nil, fmt.Errorf("recovering abandoned paths for %s: %w", dest, err)
		}

		var hadDest bool
		if fi, err := os.Lstat(dest); err == nil {
			if fi.Mode()&os.ModeSymlink == 0 {
				if info.IsDir() && !fi.IsDir() {
					_ = rollbackAll(txns)
					if tr := firstCollisionTracker(tracker); tr != nil {
						tr.forget(skillRepair)
					}
					return nil, fmt.Errorf("destination %s already exists as a file, but incoming resource is a directory", dest)
				}
				if !info.IsDir() && fi.IsDir() {
					_ = rollbackAll(txns)
					if tr := firstCollisionTracker(tracker); tr != nil {
						tr.forget(skillRepair)
					}
					return nil, fmt.Errorf("destination %s already exists as a directory, but incoming resource is a file", dest)
				}
			}
			hadDest = true
		} else if !os.IsNotExist(err) {
			_ = rollbackAll(txns)
			if tr := firstCollisionTracker(tracker); tr != nil {
				tr.forget(skillRepair)
			}
			return nil, fmt.Errorf("checking destination %s: %w", dest, err)
		}

		staging := dest + ".sage-stage"
		backup := dest + ".sage-backup"

		_ = os.RemoveAll(staging)

		if err := os.MkdirAll(filepath.Dir(dest), dirMode); err != nil {
			_ = rollbackAll(txns)
			if tr := firstCollisionTracker(tracker); tr != nil {
				tr.forget(skillRepair)
			}
			return nil, fmt.Errorf("creating parent dir for %s: %w", dest, err)
		}

		if info.IsDir() {
			if err := copyDir(srcPath, staging); err != nil {
				_ = os.RemoveAll(staging)
				_ = rollbackAll(txns)
				if tr := firstCollisionTracker(tracker); tr != nil {
					tr.forget(skillRepair)
				}
				return nil, fmt.Errorf("staging %s: %w", dest, err)
			}
		} else {
			if err := copyFile(srcPath, staging); err != nil {
				_ = os.RemoveAll(staging)
				_ = rollbackAll(txns)
				if tr := firstCollisionTracker(tracker); tr != nil {
					tr.forget(skillRepair)
				}
				return nil, fmt.Errorf("staging %s: %w", dest, err)
			}
		}

		if kind == KindSkill && info.IsDir() {
			had, err := hasSkillManifest(staging)
			if err != nil {
				_ = os.RemoveAll(staging)
				_ = rollbackAll(txns)
				if tr := firstCollisionTracker(tracker); tr != nil && checkedTracker {
					tr.forget(skillRepair)
				}
				return nil, err
			}
			if had {
				rep, err := repairCopiedSkillManifest(staging, true)
				if err != nil {
					_ = os.RemoveAll(staging)
					_ = rollbackAll(txns)
					if tr := firstCollisionTracker(tracker); tr != nil && checkedTracker {
						tr.forget(skillRepair)
					}
					return nil, fmt.Errorf("repairing staged skill %s: %w", staging, err)
				}
				skillRepair = rep
				tr := firstCollisionTracker(tracker)
				if tr != nil && !checkedTracker {
					if err := tr.check(skillRepair); err != nil {
						_ = os.RemoveAll(staging)
						_ = rollbackAll(txns)
						return nil, err
					}
					checkedTracker = true
				}
			}
		}

		txn := installTxn{
			dest:    dest,
			stage:   staging,
			backup:  backup,
			hadDest: hadDest,
		}

		if hadDest {
			if err := os.Rename(dest, backup); err != nil {
				_ = os.RemoveAll(staging)
				_ = rollbackAll(txns)
				if tr := firstCollisionTracker(tracker); tr != nil {
					tr.forget(skillRepair)
				}
				return nil, fmt.Errorf("backing up %s to %s: %w", dest, backup, err)
			}
		}

		if testSwapHook != nil {
			if err := testSwapHook(staging, dest); err != nil {
				if hadDest {
					_ = os.Rename(backup, dest)
				}
				_ = os.RemoveAll(staging)
				_ = rollbackAll(txns)
				if tr := firstCollisionTracker(tracker); tr != nil {
					tr.forget(skillRepair)
				}
				return nil, fmt.Errorf("activating staged resource at %s: %w", dest, err)
			}
		}

		if err := os.Rename(staging, dest); err != nil {
			if hadDest {
				_ = os.Rename(backup, dest)
			}
			_ = os.RemoveAll(staging)
			_ = rollbackAll(txns)
			if tr := firstCollisionTracker(tracker); tr != nil {
				tr.forget(skillRepair)
			}
			return nil, fmt.Errorf("activating staged resource at %s: %w", dest, err)
		}

		txn.swapped = true
		txns = append(txns, txn)
	}

	if kind == KindSkill && skillRepair.Applied {
		fmt.Printf("repaired skill manifest name %q -> %q\n", skillRepair.OriginalName, skillRepair.SanitizedName)
	}

	return txns, nil
}

// resourceInstallRoots returns each root that should receive a resource.
// Gemini discovers global skills directly from ~/.gemini/skills.
func resourceInstallRoots(agentsDir string, kind ResourceKind) []string {
	roots := []string{agentsDir}
	if kind != KindSkill {
		return roots
	}

	home, err := os.UserHomeDir()
	if err != nil || !samePath(agentsDir, filepath.Join(home, ".agents")) {
		return roots
	}
	return append(roots, filepath.Join(home, ".gemini"))
}

func mirrorExistingSkills(agentsDir string) error {
	roots := resourceInstallRoots(agentsDir, KindSkill)
	if len(roots) < 2 {
		return nil
	}

	sourceRoot := filepath.Join(roots[0], "skills")
	entries, err := os.ReadDir(sourceRoot)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", sourceRoot, err)
	}

	for _, entry := range entries {
		source := filepath.Join(sourceRoot, entry.Name())
		info, err := os.Stat(source)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("checking %s: %w", source, err)
		}
		if !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(source, "SKILL.md")); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("checking skill marker in %s: %w", source, err)
		}

		dest, err := containedResourceDestination(roots[1], KindSkill, entry.Name())
		if err != nil {
			var valErr *validationError
			if errors.As(err, &valErr) {
				fmt.Printf("warning: skipping unportable skill directory: %v\n", err)
				continue
			}
			return fmt.Errorf("resolving mirror destination for %q: %w", entry.Name(), err)
		}
		if _, err := os.Lstat(dest); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("checking %s: %w", dest, err)
		}

		sourceInfo, err := os.Lstat(source)
		if err != nil {
			return fmt.Errorf("checking %s: %w", source, err)
		}
		if sourceInfo.Mode()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(source)
			if err != nil {
				return fmt.Errorf("resolving %s: %w", source, err)
			}
			if err := linkPath(target, dest, KindSkill); err != nil {
				return err
			}
			continue
		}
		if err := copyDir(source, dest); err != nil {
			return err
		}
	}
	return nil
}

func samePath(left, right string) bool {
	left, err := filepath.Abs(left)
	if err != nil {
		return false
	}
	right, err = filepath.Abs(right)
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

// syncSkill is kept for backward compat with the existing skills subcommand.
func syncSkill(dir string, s Resource, tracker ...*skillManifestCollisionTracker) ([]installTxn, error) {
	return syncResource(dir, KindSkill, s, tracker...)
}

// syncSkillFromDir is kept for backward compat.
func syncSkillFromDir(dir, tmpDir string, s Resource, tracker ...*skillManifestCollisionTracker) ([]installTxn, error) {
	return syncResourceFromDir(dir, KindSkill, tmpDir, s, tracker...)
}

// isLocalPath reports whether s looks like a local filesystem path
// (absolute, home-relative ~/…, explicitly relative ./… / ../…, or bare . / ..).
// repoRelPath cleans a repository-relative resource path and rejects one that
// leaves the repository. Callers that also reject symlinked components walk the
// returned cleaned path themselves, before resolving it.
func repoRelPath(resPath string) (string, error) {
	cleanRel := filepath.Clean(filepath.FromSlash(resPath))
	if escapesRel(cleanRel) {
		return "", fmt.Errorf("path %q escapes repo root", resPath)
	}
	return cleanRel, nil
}

// containedRepoPath resolves an already-cleaned repository-relative path inside
// repoDir and rejects anything that lands outside it. The install path and the
// path used to inspect a resource before installing both go through this, so the
// rule cannot drift between them.
func containedRepoPath(repoDir, cleanRel string) (string, error) {
	abs, err := securejoin.SecureJoin(repoDir, cleanRel)
	if err != nil {
		return "", fmt.Errorf("invalid path %q in repo: %w", cleanRel, err)
	}
	rel, err := filepath.Rel(repoDir, abs)
	if err != nil || escapesRel(rel) {
		return "", fmt.Errorf("path %q escapes repo root", cleanRel)
	}
	return abs, nil
}

func isLocalPath(s string) bool {
	return s == "." || s == ".." ||
		s == "~" ||
		strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) ||
		strings.HasPrefix(s, "./") || strings.HasPrefix(s, `.\`) ||
		strings.HasPrefix(s, "../") || strings.HasPrefix(s, `..\`) ||
		strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) ||
		filepath.VolumeName(s) != "" ||
		filepath.IsAbs(s)
}

// expandPath resolves a leading ~ and returns an absolute path.
func expandPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolving home directory: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		rel := strings.ReplaceAll(p[2:], `\`, "/")
		p = filepath.Join(home, filepath.FromSlash(rel))
	}
	return filepath.Abs(p)
}

// removalHint names the command that removes a resource of this kind. Every hint
// must name a command the CLI actually implements - pointing a stuck user at a
// command that does not exist is worse than saying nothing - and
// cmd/root_test.go fails the build if one ever drifts.
func removalHint(kind ResourceKind, name string) string {
	switch kind {
	case KindSkill:
		return fmt.Sprintf("sage skills remove %s", name)
	case KindAgent:
		return fmt.Sprintf("sage agents remove %s", name)
	case KindTask:
		return fmt.Sprintf("sage tasks remove %s", name)
	case KindMemory:
		return fmt.Sprintf("sage memories remove %s", name)
	default:
		// Commands have no subcommand of their own, so removing one means
		// deleting both the manifest entry and the installed file.
		return fmt.Sprintf("delete the %q entry from sage.yaml and the installed file", name)
	}
}

// existingDestinationError reports a destination sage refuses to overwrite,
// together with the exact command that clears it.
func existingDestinationError(kind ResourceKind, dst string) error {
	return fmt.Errorf(
		"%s already exists as a real file/directory.\n"+
			"To replace it with a local link, remove it first:\n"+
			"  %s\n"+
			"  (or rm -rf %s)",
		dst, removalHint(kind, filepath.Base(dst)), dst,
	)
}

// linkPath creates a symlink at dst pointing to src.
// An existing symlink at dst is silently replaced.
// A regular file or directory at dst causes an error so the user can decide.
func linkPath(src, dst string, kind ResourceKind) error {
	fi, err := os.Lstat(dst)
	if err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return existingDestinationError(kind, dst)
		}
		if err := os.Remove(dst); err != nil {
			return fmt.Errorf("removing existing symlink %s: %w", dst, err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking %s: %w", dst, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return fmt.Errorf("creating parent dir for %s: %w", dst, err)
	}
	if err := symlinkFn(src, dst); err != nil {
		return fmt.Errorf("creating symlink %s → %s: %w", dst, src, err)
	}
	return nil
}

// syncLocalResource creates (or refreshes) a symlink for a locally-sourced resource.
// The symlink destination is agentsDir/<subDir(kind)>/<r.Name>.
// The symlink source is r.LocalPath when r.Path is empty or ".", otherwise r.LocalPath/r.Path.
//
// Conflict policy for local (symlinked) resources:
//  1. Existing real file or directory: refused with an explicit error to prevent
//     accidental destruction of unmanaged or previously cloned data.
//  2. Existing symlink: updated transactionally by backing up the existing symlink
//     to .sage-backup, linking to the new local path, and retaining the backup
//     until caller commits. Rollback restores the prior symlink.
func syncLocalResource(agentsDir string, kind ResourceKind, r Resource, tracker ...*skillManifestCollisionTracker) ([]installTxn, error) {
	src := r.LocalPath
	if r.Path != "" && r.Path != "." {
		src = filepath.Join(r.LocalPath, filepath.FromSlash(r.Path))
	}
	info, err := os.Stat(src)
	if err != nil {
		return nil, fmt.Errorf("local source %q: %w", src, err)
	}

	var sourceHadManifest bool
	var skillRepair skillManifestRepair
	if kind == KindSkill && info.IsDir() {
		had, err := hasSkillManifest(src)
		if err != nil {
			return nil, err
		}
		sourceHadManifest = had
		if sourceHadManifest {
			rep, err := inspectSkillManifestRepair(src)
			if err != nil {
				return nil, err
			}
			skillRepair = rep
			tr := firstCollisionTracker(tracker)
			if tr != nil {
				if err := tr.check(skillRepair); err != nil {
					return nil, err
				}
			}
		}
	}

	needsMirror := (kind == KindSkill && info.IsDir() && sourceHadManifest && skillRepair.Applied)

	var txns []installTxn
	var firstErr error

	if needsMirror {
		for _, root := range resourceInstallRoots(agentsDir, kind) {
			dst, err := containedResourceDestination(root, kind, r.Name)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := recoverAbandoned(dst); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("recovering abandoned paths for %s: %w", dst, err)
				}
				continue
			}

			var hadDest bool
			backup := dst + ".sage-backup"
			staging := dst + ".sage-stage"
			_ = os.RemoveAll(staging)

			if fi, err := os.Lstat(dst); err == nil {
				if fi.Mode()&os.ModeSymlink == 0 {
					if !fi.IsDir() {
						if firstErr == nil {
							firstErr = existingDestinationError(kind, dst)
						}
						continue
					}
					managed, merr := isLocalMirroredSkillInstallManagedBySage(dst)
					if merr != nil {
						if firstErr == nil {
							firstErr = merr
						}
						continue
					}
					if !managed {
						if firstErr == nil {
							firstErr = existingDestinationError(kind, dst)
						}
						continue
					}
				}
				hadDest = true
			} else if !os.IsNotExist(err) {
				if firstErr == nil {
					firstErr = fmt.Errorf("checking %s: %w", dst, err)
				}
				continue
			}

			if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("creating dir for %s: %w", dst, err)
				}
				continue
			}

			if err := copyDir(src, staging); err != nil {
				_ = os.RemoveAll(staging)
				if firstErr == nil {
					firstErr = fmt.Errorf("staging %s: %w", dst, err)
				}
				continue
			}

			if _, err := repairCopiedSkillManifest(staging, true); err != nil {
				_ = os.RemoveAll(staging)
				if firstErr == nil {
					firstErr = fmt.Errorf("repairing staged skill %s: %w", dst, err)
				}
				continue
			}

			if err := writeLocalMirroredSkillInstallMarker(staging, src); err != nil {
				_ = os.RemoveAll(staging)
				if firstErr == nil {
					firstErr = fmt.Errorf("writing mirror marker for %s: %w", dst, err)
				}
				continue
			}

			txn := installTxn{
				dest:    dst,
				stage:   staging,
				backup:  backup,
				hadDest: hadDest,
			}

			if hadDest {
				if err := os.Rename(dst, backup); err != nil {
					_ = os.RemoveAll(staging)
					if firstErr == nil {
						firstErr = fmt.Errorf("backing up %s to %s: %w", dst, backup, err)
					}
					continue
				}
			}

			if testSwapHook != nil {
				if err := testSwapHook(staging, dst); err != nil {
					if hadDest {
						_ = os.Rename(backup, dst)
					}
					_ = os.RemoveAll(staging)
					if firstErr == nil {
						firstErr = fmt.Errorf("activating staged resource at %s: %w", dst, err)
					}
					continue
				}
			}

			if err := os.Rename(staging, dst); err != nil {
				if hadDest {
					_ = os.Rename(backup, dst)
				}
				_ = os.RemoveAll(staging)
				if firstErr == nil {
					firstErr = fmt.Errorf("activating staged resource at %s: %w", dst, err)
				}
				continue
			}

			txn.swapped = true
			txns = append(txns, txn)
		}
	} else {
		for _, root := range resourceInstallRoots(agentsDir, kind) {
			dst, err := containedResourceDestination(root, kind, r.Name)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := recoverAbandoned(dst); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("recovering abandoned paths for %s: %w", dst, err)
				}
				continue
			}

			var hadDest bool
			var replacedManagedMirror bool
			backup := dst + ".sage-backup"
			if fi, err := os.Lstat(dst); err == nil {
				if fi.Mode()&os.ModeSymlink == 0 {
					if kind == KindSkill && fi.IsDir() {
						managed, merr := hasLocalMirroredSkillInstallMarker(dst, src)
						if merr != nil {
							if firstErr == nil {
								firstErr = merr
							}
							continue
						}
						if !managed {
							managedAny, _ := isLocalMirroredSkillInstallManagedBySage(dst)
							if managedAny {
								managed = true
							}
						}
						if managed {
							replacedManagedMirror = true
						}
					}
					if !replacedManagedMirror {
						if firstErr == nil {
							firstErr = existingDestinationError(kind, dst)
						}
						continue
					}
				}
				hadDest = true
			} else if !os.IsNotExist(err) {
				if firstErr == nil {
					firstErr = fmt.Errorf("checking %s: %w", dst, err)
				}
				continue
			}

			if replacedManagedMirror {
				parentDir := filepath.Dir(dst)
				if err := os.MkdirAll(parentDir, dirMode); err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("creating parent dir for %s: %w", dst, err)
					}
					continue
				}

				stageLink := filepath.Join(parentDir, fmt.Sprintf(".%s.link-%d", filepath.Base(dst), time.Now().UnixNano()))
				if err := symlinkFn(src, stageLink); err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("creating staged symlink %s → %s: %w", stageLink, src, err)
					}
					continue
				}

				if err := os.Rename(dst, backup); err != nil {
					_ = os.Remove(stageLink)
					if firstErr == nil {
						firstErr = fmt.Errorf("backing up %s to %s: %w", dst, backup, err)
					}
					continue
				}

				if err := os.Rename(stageLink, dst); err != nil {
					_ = os.Rename(backup, dst)
					_ = os.Remove(stageLink)
					if firstErr == nil {
						firstErr = fmt.Errorf("activating symlink at %s: %w", dst, err)
					}
					continue
				}

				txns = append(txns, installTxn{
					dest:    dst,
					backup:  backup,
					hadDest: true,
					swapped: true,
				})
			} else {
				if hadDest {
					if err := os.Rename(dst, backup); err != nil {
						if firstErr == nil {
							firstErr = fmt.Errorf("backing up %s to %s: %w", dst, backup, err)
						}
						continue
					}
				}

				if err := linkPath(src, dst, kind); err != nil {
					if hadDest {
						_ = os.Rename(backup, dst)
					}
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				txns = append(txns, installTxn{
					dest:    dst,
					backup:  backup,
					hadDest: hadDest,
					swapped: true,
				})
			}
		}
	}

	if len(txns) == 0 && firstErr != nil {
		if tr := firstCollisionTracker(tracker); tr != nil {
			tr.forget(skillRepair)
		}
		return nil, firstErr
	}

	if skillRepair.Applied && len(txns) > 0 {
		fmt.Printf("repaired skill manifest name %q -> %q\n", skillRepair.OriginalName, skillRepair.SanitizedName)
	}

	return txns, firstErr
}

// managedDestinations resolves the install destinations for a tracked resource
// and splits the ones that exist into paths Sage manages (a symlink created by
// a local install, or any destination of a repo-sourced resource) and paths it
// must not delete. A real file or directory at a local resource's destination is
// unmanaged: the install path deliberately refuses to overwrite it, so removal
// must leave it alone. Absent destinations are returned in neither slice.
func managedDestinations(agentsDir string, kind ResourceKind, r Resource) (managed, skipped []string, err error) {
	for _, root := range resourceInstallRoots(agentsDir, kind) {
		dest, derr := containedResourceDestination(root, kind, r.Name)
		if derr != nil {
			return nil, nil, derr
		}
		// A memory may be stored either as <name> or as <name>.md, so each
		// variant is classified on its own.
		candidates := []string{dest}
		if kind == KindMemory {
			candidates = append(candidates, dest+".md")
		}
		for _, candidate := range candidates {
			fi, lerr := os.Lstat(candidate)
			if lerr != nil {
				if os.IsNotExist(lerr) {
					continue
				}
				return nil, nil, fmt.Errorf("checking %s: %w", candidate, lerr)
			}
			if r.LocalPath != "" && fi.Mode()&os.ModeSymlink == 0 {
				if kind == KindSkill && fi.IsDir() {
					managedBySage, err := isLocalMirroredSkillInstallManagedBySage(candidate)
					if err == nil && managedBySage {
						managed = append(managed, candidate)
						continue
					}
				}
				skipped = append(skipped, candidate)
				continue
			}
			managed = append(managed, candidate)
		}
	}
	return managed, skipped, nil
}

// localResourceKind returns the ResourceKind if dir contains a recognised
// resource marker file (SKILL.md, agent.md, task.md).
func localResourceKind(dir string) (ResourceKind, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		switch strings.ToLower(e.Name()) {
		case "skill.md":
			return KindSkill, true
		case "agent.md":
			return KindAgent, true
		case "task.md":
			return KindTask, true
		}
	}
	return "", false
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
			return os.MkdirAll(target, dirMode)
		}

		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsupported symlink in remote resource: %s", path)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported special file (%s): %s", specialFileType(d.Type()), path)
		}

		return copyFile(path, target)
	})
}

// copyFile copies a single file from src to dst.
func copyFile(src, dst string) error {
	if testCopyFileHook != nil {
		if err := testCopyFileHook(src, dst); err != nil {
			return err
		}
	}

	srcInfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsupported symlink in remote resource: %s", src)
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("unsupported special file (%s): %s", specialFileType(srcInfo.Mode()), src)
	}

	mode := srcInfo.Mode().Perm()
	if mode == 0 {
		mode = fileMode
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return err
	}

	// Non-regular destination guard: remove any existing symlink or
	// non-regular leaf before writing.
	// On Unix systems, openOutputFile uses O_NOFOLLOW to atomically refuse
	// symlinked leaves and prevent TOCTOU races. On Windows, this
	// Lstat-then-remove sequence is the practical approximation under a
	// static on-disk threat model.
	if fi, err := os.Lstat(dst); err == nil && !fi.Mode().IsRegular() {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}

	out, err := openOutputFile(dst, mode)
	if err != nil {
		return err
	}
	defer func() {
		if out != nil {
			_ = out.Close()
		}
	}()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	if err := out.Close(); err != nil {
		out = nil
		return err
	}
	out = nil

	return os.Chmod(dst, mode)
}
