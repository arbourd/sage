package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

var providerKeyRe = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]+`)

func isGlobalAgentsDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	return samePath(dir, filepath.Join(home, ".agents"))
}

// ensureRealSkillsDirs checks <agentsDir>/skills and ~/.gemini/config/skills.
// If either path is a symlink or junction (e.g. an inverted symlink pointing to
// ~/.omp/agent/skills), it removes the symlink itself (without touching target
// contents) and creates a real directory in its place.
func ensureRealSkillsDirs(agentsDir string) error {
	return repairSkillsDirs(agentsDir, false)
}

func ensureRealSkillsDirsForSync(agentsDir string) error {
	return repairSkillsDirs(agentsDir, true)
}

func repairSkillsDirs(agentsDir string, checkGeminiTarget bool) error {
	dirs := []string{filepath.Join(agentsDir, "skills")}
	home, err := os.UserHomeDir()
	geminiSkills := ""
	if err == nil && home != "" && samePath(agentsDir, filepath.Join(home, ".agents")) {
		geminiSkills = filepath.Join(home, ".gemini", "config", "skills")
		dirs = append(dirs, geminiSkills)
	}

	for _, p := range dirs {
		fi, lerr := os.Lstat(p)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				continue
			}
			return fmt.Errorf("checking %s: %w", p, lerr)
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			if checkGeminiTarget && p == geminiSkills && !isInvertedSkillsSymlink(home, p) {
				continue
			}
			// Remove only the symlink/junction leaf, never its target contents.
			if err := os.Remove(p); err != nil {
				return fmt.Errorf("removing inverted symlink %s: %w", p, err)
			}
			if err := os.MkdirAll(p, dirMode); err != nil {
				return fmt.Errorf("creating real directory %s: %w", p, err)
			}
		}
	}
	return nil
}

func isInvertedSkillsSymlink(home, linkPath string) bool {
	target, err := os.Readlink(linkPath)
	if err != nil {
		return true
	}
	lower := strings.ToLower(filepath.ToSlash(target))
	if strings.Contains(lower, ".omp") || strings.Contains(lower, ".agents") || strings.Contains(lower, "skills") {
		return true
	}
	absTarget := target
	if !filepath.IsAbs(absTarget) {
		absTarget = filepath.Join(filepath.Dir(linkPath), absTarget)
	}
	if home != "" {
		if rel, rerr := filepath.Rel(home, absTarget); rerr == nil && !escapesRel(rel) {
			return true
		}
	}
	return false
}

// createLink creates a symlink at dst pointing to src, falling back to a
// directory junction on Windows if unprivileged symlinks are unavailable.
func createLink(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return fmt.Errorf("creating parent directory for %s: %w", dst, err)
	}
	if err := symlinkFn(src, dst); err != nil {
		if runtime.GOOS == "windows" {
			if info, serr := os.Stat(src); serr == nil && info.IsDir() {
				if jerr := exec.Command("cmd", "/c", "mklink", "/J", dst, src).Run(); jerr == nil {
					return nil
				}
			}
		}
		return fmt.Errorf("creating link %s -> %s: %w", dst, src, err)
	}
	return nil
}

// writeFileAtomic writes data to dst atomically via a temporary sibling file.
func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("creating directory %s: %w", dir, err)
	}
	if perm == 0 {
		perm = fileMode
	}
	if info, err := os.Lstat(dst); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(dst)
		} else if p := info.Mode().Perm(); p != 0 {
			perm = p
		}
	}

	tmp, err := os.CreateTemp(dir, ".sage-sync-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	closed := false
	removed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !removed {
			_ = os.Remove(tmpPath)
		}
	}()

	_ = tmp.Chmod(perm)
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("writing %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("syncing %s: %w", tmpPath, err)
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("replacing %s: %w", dst, err)
	}
	removed = true
	return nil
}

// syncHostHarnesses synchronizes global instructions, OMP/Claude agents and
// configs, and host-specific MCP configs after a global `sage sync`.
func syncHostHarnesses(agentsDir string, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	if err := ensureRealSkillsDirsForSync(agentsDir); err != nil {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return fmt.Errorf("resolving home directory: %w", err)
	}

	ompSourceDir := filepath.Join(agentsDir, "omp")
	ompAgentDir := filepath.Join(home, ".omp", "agent")
	hasOMP := dirExists(ompAgentDir) || dirExists(ompSourceDir)

	// 1. Skills Directory Link for OMP
	if hasOMP {
		targetSkills := filepath.Join(agentsDir, "skills")
		if err := os.MkdirAll(targetSkills, dirMode); err != nil {
			return fmt.Errorf("creating %s: %w", targetSkills, err)
		}
		if err := os.MkdirAll(ompAgentDir, dirMode); err != nil {
			return fmt.Errorf("creating %s: %w", ompAgentDir, err)
		}
		if err := ensureOMPSkillsLink(targetSkills, filepath.Join(ompAgentDir, "skills")); err != nil {
			return err
		}
	}

	// 2. Global Instructions (AGENTS.md)
	agentsMDPath := filepath.Join(agentsDir, "AGENTS.md")
	if data, err := os.ReadFile(agentsMDPath); err == nil {
		if dirExists(ompAgentDir) {
			if err := writeFileAtomic(filepath.Join(ompAgentDir, "RULES.md"), data, fileMode); err != nil {
				return err
			}
		}
		geminiDir := filepath.Join(home, ".gemini")
		if dirExists(geminiDir) {
			if err := writeFileAtomic(filepath.Join(geminiDir, "GEMINI.md"), data, fileMode); err != nil {
				return err
			}
		}
		claudeDir := filepath.Join(home, ".claude")
		if dirExists(claudeDir) {
			if err := writeFileAtomic(filepath.Join(claudeDir, "CLAUDE.md"), data, fileMode); err != nil {
				return err
			}
		}
		codexDir := filepath.Join(home, ".codex")
		if dirExists(codexDir) {
			if err := writeFileAtomic(filepath.Join(codexDir, "AGENTS.md"), data, fileMode); err != nil {
				return err
			}
		}
	}

	// 3. OMP Agents & Configs (<agentsDir>/omp/)
	if dirExists(ompSourceDir) {
		if err := os.MkdirAll(ompAgentDir, dirMode); err != nil {
			return fmt.Errorf("creating %s: %w", ompAgentDir, err)
		}
		ompAgentsSrc := filepath.Join(ompSourceDir, "agents")
		if dirExists(ompAgentsSrc) {
			if err := syncMarkdownFiles(ompAgentsSrc, filepath.Join(ompAgentDir, "agents")); err != nil {
				return err
			}
		}
		ompConfigSrc := filepath.Join(ompSourceDir, "config.yml")
		if data, err := os.ReadFile(ompConfigSrc); err == nil {
			if err := writeFileAtomic(filepath.Join(ompAgentDir, "config.yml"), data, fileMode); err != nil {
				return err
			}
		}
		ompModelsSrc := filepath.Join(ompSourceDir, "models.yml")
		if fileExists(ompModelsSrc) {
			if err := syncOMPModelsYML(ompModelsSrc, filepath.Join(ompAgentDir, "models.yml")); err != nil {
				return err
			}
		}
	}

	// 4. Claude Agents (<agentsDir>/claude/agents/)
	claudeAgentsSrc := filepath.Join(agentsDir, "claude", "agents")
	claudeDir := filepath.Join(home, ".claude")
	if dirExists(claudeAgentsSrc) && dirExists(claudeDir) {
		if err := syncMarkdownFiles(claudeAgentsSrc, filepath.Join(claudeDir, "agents")); err != nil {
			return err
		}
	}

	// 4b. Gemini/Antigravity Plugin Agents (<agentsDir>/gemini/agents/)
	geminiAgentsSrc := filepath.Join(agentsDir, "gemini", "agents")
	geminiPluginDir := filepath.Join(home, ".gemini", "config", "plugins", "sage-agents")
	if dirExists(geminiAgentsSrc) && dirExists(geminiPluginDir) {
		if err := syncMarkdownFiles(geminiAgentsSrc, filepath.Join(geminiPluginDir, "agents")); err != nil {
			return err
		}
	}

	// 5. Command Mirrors (<agentsDir>/commands/ -> each harness's own command dir)
	if err := syncHostCommands(agentsDir, home, ompAgentDir); err != nil {
		return err
	}

	// 5b. Claude Global Skills (isolated ~/.claude/skills/*, preserving synced/)
	if err := syncClaudeGlobalSkills(agentsDir, home); err != nil {
		return err
	}

	// 5c. Scoped Modular Rules (<agentsDir>/rules/*.md -> ~/.claude/rules & AGY sage-agents/rules)
	if err := syncScopedRules(agentsDir, home); err != nil {
		return err
	}

	// 6. Host MCP Config (<agentsDir>/mcp/)
	if err := syncHostMCPConfig(agentsDir, home, ompAgentDir); err != nil {
		return err
	}

	return nil
}

// commandMirrorManifest records which command files a harness directory received
// from <agentsDir>/commands, so a later sync can prune exactly those and nothing
// else. It is hidden, so no harness treats it as a command.
const commandMirrorManifest = ".sage-commands.json"

// commandMirrorState is the on-disk manifest body.
type commandMirrorState struct {
	Files []string `json:"files"`
}

// hostCommandDirs returns the markdown slash-command directory of every agent
// harness installed on this host. <agentsDir>/commands is the source of truth
// (harnesses that read the .agents standard scan it directly); the rest keep a
// private directory that must be mirrored.
//
// Verified harness layouts: omp reads ~/.omp/agent/commands (native provider)
// and <cwd>/.agents/commands; Claude Code reads ~/.claude/commands recursively;
// Codex reads ~/.codex/commands; OpenCode reads ~/.config/opencode/commands.
func hostCommandDirs(home, ompAgentDir string) []string {
	candidates := []struct{ probe, dir string }{
		{ompAgentDir, filepath.Join(ompAgentDir, "commands")},
		{filepath.Join(home, ".claude"), filepath.Join(home, ".claude", "commands")},
		{filepath.Join(home, ".codex"), filepath.Join(home, ".codex", "commands")},
		{filepath.Join(home, ".config", "opencode"), filepath.Join(home, ".config", "opencode", "commands")},
	}
	dirs := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if dirExists(c.probe) {
			dirs = append(dirs, c.dir)
		}
	}
	return dirs
}

// syncHostCommands mirrors <agentsDir>/commands/*.md into every harness that
// only reads slash commands from its own directory. Sources are copied (not
// symlinked) so the result works on Windows without symlink privileges, and the
// per-directory manifest lets a later sync prune commands that were deleted
// upstream without ever touching files the operator authored in that harness.
func syncHostCommands(agentsDir, home, ompAgentDir string) error {
	srcDir := filepath.Join(agentsDir, "commands")
	if !dirExists(srcDir) {
		return nil
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcDir, err)
	}
	sources := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			continue
		}
		sources[e.Name()] = filepath.Join(srcDir, e.Name())
	}
	for _, dstDir := range hostCommandDirs(home, ompAgentDir) {
		if samePath(srcDir, dstDir) {
			continue
		}
		if err := mirrorCommandsInto(srcDir, dstDir, sources); err != nil {
			return err
		}
	}
	return nil
}

// mirrorCommandsInto copies sources into dstDir and prunes files that a previous
// sync placed there but that no longer exist upstream.
func mirrorCommandsInto(srcDir, dstDir string, sources map[string]string) error {
	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dstDir, err)
	}
	manifestPath := filepath.Join(dstDir, commandMirrorManifest)
	previous := make(map[string]bool)
	if data, err := os.ReadFile(manifestPath); err == nil {
		var state commandMirrorState
		if jerr := json.Unmarshal(data, &state); jerr == nil {
			for _, name := range state.Files {
				previous[name] = true
			}
		}
	}

	written := make([]string, 0, len(sources))
	for name, src := range sources {
		data, err := os.ReadFile(src)
		if err != nil {
			return fmt.Errorf("reading %s: %w", src, err)
		}
		dst := filepath.Join(dstDir, name)
		if existing, rerr := os.ReadFile(dst); rerr == nil && !previous[name] && !bytes.Equal(existing, data) {
			return fmt.Errorf(
				"%s already exists and was not created by sage.\n"+
					"Move or delete it, then re-run `sage sync` to pick up the %q command.",
				dst, strings.TrimSuffix(name, filepath.Ext(name)))
		}
		if err := writeFileAtomic(dst, data, fileMode); err != nil {
			return err
		}
		written = append(written, name)
	}
	sort.Strings(written)

	for name := range previous {
		if _, ok := sources[name]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(dstDir, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("removing stale command %s: %w", filepath.Join(dstDir, name), err)
		}
	}

	data, err := json.Marshal(commandMirrorState{Files: written})
	if err != nil {
		return err
	}
	return writeFileAtomic(manifestPath, append(data, '\n'), fileMode)
}

func ensureOMPSkillsLink(targetSkills, ompSkills string) error {
	fi, err := os.Lstat(ompSkills)
	if err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			if dest, rerr := os.Readlink(ompSkills); rerr == nil && samePath(dest, targetSkills) {
				return nil
			}
			if err := os.Remove(ompSkills); err != nil {
				return fmt.Errorf("removing old link %s: %w", ompSkills, err)
			}
		} else {
			// Real directory: migrate any skills not yet in targetSkills, then remove it.
			if entries, rerr := os.ReadDir(ompSkills); rerr == nil {
				for _, e := range entries {
					srcEntry := filepath.Join(ompSkills, e.Name())
					dstEntry := filepath.Join(targetSkills, e.Name())
					if _, lerr := os.Lstat(dstEntry); os.IsNotExist(lerr) {
						_ = os.Rename(srcEntry, dstEntry)
					}
				}
			}
			if err := os.RemoveAll(ompSkills); err != nil {
				return fmt.Errorf("replacing directory %s with link: %w", ompSkills, err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking %s: %w", ompSkills, err)
	}
	return createLink(targetSkills, ompSkills)
}

func syncMarkdownFiles(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcDir, err)
	}
	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dstDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return fmt.Errorf("reading %s: %w", filepath.Join(srcDir, e.Name()), err)
		}
		if err := writeFileAtomic(filepath.Join(dstDir, e.Name()), data, fileMode); err != nil {
			return err
		}
	}
	return nil
}

// syncOMPModelsYML writes srcPath to dstPath while preserving a concrete
// provider API key from the environment or existing dstPath.
func syncOMPModelsYML(srcPath, dstPath string) error {
	srcBytes, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcPath, err)
	}
	content := string(srcBytes)

	resolvedKey := strings.TrimSpace(os.Getenv("SAGE_PROVIDER_API_KEY"))
	if existingBytes, err := os.ReadFile(dstPath); err == nil {
		if existingKey := providerKeyRe.FindString(string(existingBytes)); existingKey != "" && resolvedKey == "" {
			resolvedKey = existingKey
		}
	}

	if resolvedKey != "" {
		if strings.Contains(content, "${SAGE_PROVIDER_API_KEY}") || strings.Contains(content, "$SAGE_PROVIDER_API_KEY") {
			content = strings.ReplaceAll(content, "${SAGE_PROVIDER_API_KEY}", resolvedKey)
			content = strings.ReplaceAll(content, "$SAGE_PROVIDER_API_KEY", resolvedKey)
		} else if existingKeyInSrc := providerKeyRe.FindString(content); existingKeyInSrc != "" {
			content = strings.ReplaceAll(content, existingKeyInSrc, resolvedKey)
		}
	}

	return writeFileAtomic(dstPath, []byte(content), fileMode)
}

func syncHostMCPConfig(agentsDir, home, ompAgentDir string) error {
	mcpDir := filepath.Join(agentsDir, "mcp")
	if !dirExists(mcpDir) {
		return nil
	}

	host, _ := os.Hostname()
	if envHost := strings.TrimSpace(os.Getenv("SAGE_HOSTNAME")); envHost != "" {
		host = envHost
	}
	shortHost := strings.ToLower(strings.TrimSpace(host))
	if i := strings.IndexByte(shortHost, '.'); i >= 0 {
		shortHost = shortHost[:i]
	}

	var candidates []string
	if shortHost != "" {
		candidates = append(candidates, filepath.Join(mcpDir, shortHost+".json"))
	}
	candidates = append(candidates, filepath.Join(mcpDir, strings.ToLower(runtime.GOOS)+".json"))

	var srcPath string
	for _, c := range candidates {
		if fileExists(c) {
			srcPath = c
			break
		}
	}
	if srcPath == "" {
		return nil
	}

	srcData, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcPath, err)
	}

	geminiMCP := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := mergeAndWriteMCPConfig(sanitizeAntigravityMCP(srcData), geminiMCP); err != nil {
		return err
	}

	if dirExists(ompAgentDir) {
		ompMCP := filepath.Join(ompAgentDir, "mcp.json")
		if err := mergeAndWriteMCPConfig(srcData, ompMCP); err != nil {
			return err
		}
	}

	return nil
}

func mergeAndWriteMCPConfig(srcData []byte, dstPath string) error {
	var srcMap map[string]any
	if err := json.Unmarshal(srcData, &srcMap); err != nil {
		return writeFileAtomic(dstPath, srcData, fileMode)
	}

	dstMap := make(map[string]any)
	if existing, err := os.ReadFile(dstPath); err == nil {
		_ = json.Unmarshal(existing, &dstMap)
	}
	if dstMap == nil {
		dstMap = make(map[string]any)
	}

	for k, v := range srcMap {
		if k == "mcpServers" {
			if srcServers, ok := v.(map[string]any); ok {
				dstMap["mcpServers"] = srcServers
				continue
			}
		}
		dstMap[k] = v
	}

	if _, has := dstMap["mcpServers"]; !has && len(srcMap) > 0 {
		dstMap["mcpServers"] = srcMap
	}

	formatted, err := json.MarshalIndent(dstMap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling %s: %w", dstPath, err)
	}
	formatted = append(formatted, '\n')
	return writeFileAtomic(dstPath, formatted, fileMode)
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// sanitizeAntigravityMCP filters each server object in mcpServers to the keys
// accepted by Antigravity's mcp_config.json schema (dropping type/timeout/etc.).
func sanitizeAntigravityMCP(srcData []byte) []byte {
	var raw map[string]any
	if err := json.Unmarshal(srcData, &raw); err != nil {
		return srcData
	}
	servers, ok := raw["mcpServers"].(map[string]any)
	if !ok {
		return srcData
	}
	allowed := map[string]bool{
		"command": true, "args": true, "env": true, "cwd": true,
		"url": true, "headers": true, "disabled": true, "variables": true,
	}
	cleaned := make(map[string]any, len(servers))
	for name, val := range servers {
		m, ok := val.(map[string]any)
		if !ok {
			cleaned[name] = val
			continue
		}
		entry := make(map[string]any, len(m))
		for k, v := range m {
			if allowed[k] {
				entry[k] = v
			}
		}
		cleaned[name] = entry
	}
	raw["mcpServers"] = cleaned
	out, err := json.Marshal(raw)
	if err != nil {
		return srcData
	}
	return out
}
