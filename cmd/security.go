package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

var githubTreeRe = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/tree/([^/]+)/(.+)$`)

var urlCredRegex = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)

var credentialQueryRe = regexp.MustCompile(`(?i)(?:^|[&;])(access_?token|private_?token|token|api_?key|apikey|auth|authorization|password|passwd|secret|client_secret|signature|sig|credential|credentials)=([^&;]*)`)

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
		rest := arg[i+3:]
		if slash := strings.IndexByte(rest, '/'); slash < 0 || at < i+3+slash {
			return arg, "", false, nil
		}
	} else if !strings.Contains(arg[:at], "/") {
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

// hasCredentialQueryParam reports whether a raw query string carries a credential.
func hasCredentialQueryParam(rawQuery string) bool {
	for _, m := range credentialQueryRe.FindAllStringSubmatch(rawQuery, -1) {
		if strings.TrimSpace(m[2]) != "" {
			return true
		}
	}
	return false
}

// redactCredentialQuery replaces the value of every credential-carrying query parameter.
func redactCredentialQuery(rawQuery string) string {
	return credentialQueryRe.ReplaceAllStringFunc(rawQuery, func(m string) string {
		i := strings.IndexByte(m, '=')
		return m[:i+1] + "REDACTED"
	})
}

// redactCredURLs strips userinfo from every credentialed URL found in s.
func redactCredURLs(s string) string {
	return urlCredRegex.ReplaceAllStringFunc(s, func(m string) string {
		sub := urlCredRegex.FindStringSubmatch(m)
		if len(sub) == 3 {
			scheme := strings.ToLower(sub[1])
			if scheme == "ssh://" || scheme == "git+ssh://" {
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

// redactURL removes userinfo (credentials or tokens) from a URL string.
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
		if hasCredentialQueryParam(u.RawQuery) {
			return true
		}
	}
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		if u.Scheme == "http" || u.Scheme == "https" {
			if _, hasPass := u.User.Password(); hasPass {
				return true
			}
			return u.User.Username() != "" && u.User.Username() != "git"
		}
		if u.Scheme == "ssh" || u.Scheme == "git+ssh" {
			if _, hasPass := u.User.Password(); hasPass {
				return true
			}
		}
	}
	if strings.Contains(raw, "@") {
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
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

// resolveGitHubToken returns a GitHub token from, in order:
//  1. the GITHUB_TOKEN environment variable
//  2. the GH_TOKEN environment variable
//  3. the output of `gh auth token`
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
