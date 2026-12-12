package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ProfileDetectionMatch records why a profile matched a repository directory.
type ProfileDetectionMatch struct {
	Profile string   `json:"profile"`
	Reasons []string `json:"reasons"`
}

// KnownProfiles returns a sorted, deduplicated list of all profile names
// defined in cfg.Profiles or referenced by any resource's Profiles slice.
func (c *Config) KnownProfiles() []string {
	if c == nil {
		return nil
	}
	seen := make(map[string]bool)
	for name := range c.Profiles {
		norm := normalizeProfileName(name)
		if norm != "" {
			seen[norm] = true
		}
	}
	for _, k := range allResourceKinds {
		for _, r := range c.Resources(k) {
			for _, p := range r.Profiles {
				norm := normalizeProfileName(p)
				if norm != "" {
					seen[norm] = true
				}
			}
		}
	}
	for _, r := range c.Commands {
		for _, p := range r.Profiles {
			norm := normalizeProfileName(p)
			if norm != "" {
				seen[norm] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func normalizeProfileName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// normalizeProfileList splits comma-separated items, trims, lowercases, and
// deduplicates in first-seen order.
func normalizeProfileList(names []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, raw := range names {
		for _, part := range strings.Split(raw, ",") {
			norm := normalizeProfileName(part)
			if norm == "" || seen[norm] {
				continue
			}
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

// ValidateProfiles checks that every requested profile name exists in cfg's
// known profiles. If a name is unknown, it returns an error with a "did you mean"
// suggestion when a close match exists.
func (c *Config) ValidateProfiles(requested []string) ([]string, error) {
	normalized := normalizeProfileList(requested)
	if len(normalized) == 0 {
		return nil, usageErrorf("at least one profile name is required")
	}
	known := c.KnownProfiles()
	knownSet := make(map[string]bool, len(known))
	for _, k := range known {
		knownSet[k] = true
	}

	for _, name := range normalized {
		if knownSet[name] {
			continue
		}
		if suggestion := closestProfileName(name, known); suggestion != "" {
			return nil, notFoundError(
				fmt.Errorf("unknown profile %q (did you mean %q?); run 'sage profile list' to see available profiles", name, suggestion),
				"sage profile list",
			)
		}
		return nil, notFoundError(
			fmt.Errorf("unknown profile %q; run 'sage profile list' to see available profiles", name),
			"sage profile list",
		)
	}
	return normalized, nil
}

// ExpandProfiles transitively expands profile `includes` in deterministic order
// while guarding against cycles.
func (c *Config) ExpandProfiles(requested []string) []string {
	seed := normalizeProfileList(requested)
	var expanded []string
	visited := make(map[string]bool)

	var visit func(name string)
	visit = func(name string) {
		norm := normalizeProfileName(name)
		if norm == "" || visited[norm] {
			return
		}
		visited[norm] = true
		expanded = append(expanded, norm)
		if c == nil || c.Profiles == nil {
			return
		}
		spec, ok := lookupProfileSpec(c.Profiles, norm)
		if !ok {
			return
		}
		for _, inc := range spec.Includes {
			visit(inc)
		}
	}

	for _, name := range seed {
		visit(name)
	}
	return expanded
}

func lookupProfileSpec(profiles map[string]ProfileSpec, name string) (ProfileSpec, bool) {
	if spec, ok := profiles[name]; ok {
		return spec, true
	}
	for k, spec := range profiles {
		if normalizeProfileName(k) == name {
			return spec, true
		}
	}
	return ProfileSpec{}, false
}

// ResourceMatchesProfiles reports whether r belongs to any profile in expandedProfiles.
func ResourceMatchesProfiles(r Resource, expandedProfiles []string) bool {
	if len(expandedProfiles) == 0 || len(r.Profiles) == 0 {
		return false
	}
	for _, rp := range r.Profiles {
		norm := normalizeProfileName(rp)
		if slices.Contains(expandedProfiles, norm) {
			return true
		}
	}
	return false
}

func resourceMatchesProfileSet(r Resource, expandedSet map[string]bool) bool {
	if len(expandedSet) == 0 || len(r.Profiles) == 0 {
		return false
	}
	for _, rp := range r.Profiles {
		if expandedSet[normalizeProfileName(rp)] {
			return true
		}
	}
	return false
}

func profileSet(expanded []string) map[string]bool {
	set := make(map[string]bool, len(expanded))
	for _, p := range expanded {
		set[p] = true
	}
	return set
}

// FilterResourcesByProfiles returns all resources of kind in cfg that match the
// transitively expanded profile set for requested.
func (c *Config) FilterResourcesByProfiles(kind ResourceKind, requested []string) []Resource {
	if c == nil {
		return nil
	}
	expanded := c.ExpandProfiles(requested)
	if len(expanded) == 0 {
		return nil
	}
	set := profileSet(expanded)
	var out []Resource
	for _, r := range c.Resources(kind) {
		if resourceMatchesProfileSet(r, set) {
			out = append(out, r)
		}
	}
	return out
}

// ProfileAgentNames returns the sorted, deduplicated union of KindAgent
// resources matching requested profiles and any agent names listed directly on
// each expanded profile's ProfileSpec.Agents slice.
func (c *Config) ProfileAgentNames(requested []string) []string {
	if c == nil {
		return nil
	}
	expanded := c.ExpandProfiles(requested)
	if len(expanded) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	for _, r := range c.FilterResourcesByProfiles(KindAgent, requested) {
		seen[r.Name] = true
	}
	for _, prof := range expanded {
		if spec, ok := lookupProfileSpec(c.Profiles, prof); ok {
			for _, a := range spec.Agents {
				a = strings.TrimSpace(a)
				if a != "" {
					seen[a] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// DetectProfiles inspects repoDir against every profile's DetectFiles and
// DetectGrep rules in cfg and returns the matching profiles in sorted order.
func (c *Config) DetectProfiles(repoDir string) ([]ProfileDetectionMatch, error) {
	if c == nil || len(c.Profiles) == 0 {
		return nil, nil
	}
	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		absRepo = filepath.Clean(repoDir)
	}

	names := make([]string, 0, len(c.Profiles))
	for k := range c.Profiles {
		names = append(names, k)
	}
	sort.Strings(names)

	realRepo, _ := filepath.EvalSymlinks(absRepo)
	if realRepo == "" {
		realRepo = absRepo
	}

	var matches []ProfileDetectionMatch
	for _, rawName := range names {
		spec := c.Profiles[rawName]
		norm := normalizeProfileName(rawName)
		var reasons []string

		for _, pattern := range spec.DetectFiles {
			pattern = strings.TrimSpace(pattern)
			if pattern == "" {
				continue
			}
			cleanPat, perr := repoRelPath(pattern)
			if perr != nil || filepath.IsAbs(cleanPat) {
				continue
			}
			fullPattern := filepath.Join(absRepo, cleanPat)
			globMatches, gerr := filepath.Glob(fullPattern)
			if gerr == nil && len(globMatches) > 0 {
				contained := false
				for _, gm := range globMatches {
					if rel, rerr := filepath.Rel(absRepo, gm); rerr == nil && !escapesRel(rel) {
						contained = true
						break
					}
				}
				if contained {
					reasons = append(reasons, fmt.Sprintf("file %s", pattern))
					continue
				}
			}
			// Check direct stat in case pattern is a relative path without globs.
			if rel, rerr := filepath.Rel(absRepo, fullPattern); rerr == nil && !escapesRel(rel) {
				if _, serr := os.Stat(fullPattern); serr == nil {
					reasons = append(reasons, fmt.Sprintf("file %s", pattern))
				}
			}
		}

		for _, rule := range spec.DetectGrep {
			rule = strings.TrimSpace(rule)
			filePart, needle, ok := strings.Cut(rule, ":")
			filePart = strings.TrimSpace(filePart)
			if !ok || filePart == "" || needle == "" {
				continue
			}
			cleanRel, perr := repoRelPath(filePart)
			if perr != nil || filepath.IsAbs(cleanRel) {
				continue
			}
			targetPath, cerr := containedRepoPath(absRepo, cleanRel)
			if cerr != nil {
				continue
			}
			data, rerr := readContainedFile(realRepo, targetPath, 1<<20)
			if rerr != nil {
				continue
			}
			if strings.Contains(string(data), needle) {
				reasons = append(reasons, fmt.Sprintf("match %s:%s", filePart, needle))
			}
		}

		if len(reasons) > 0 {
			matches = append(matches, ProfileDetectionMatch{
				Profile: norm,
				Reasons: reasons,
			})
		}
	}
	return matches, nil
}

// closestProfileName returns the closest candidate within Levenshtein distance <= 2
// (or a unique prefix match), or "" if none is close.
func closestProfileName(input string, candidates []string) string {
	input = normalizeProfileName(input)
	if input == "" || len(candidates) == 0 {
		return ""
	}
	best := ""
	bestDist := 3
	for _, cand := range candidates {
		if strings.HasPrefix(cand, input) || strings.HasPrefix(input, cand) {
			dist := absInt(len(cand) - len(input))
			if dist < bestDist {
				bestDist = dist
				best = cand
			}
		}
		d := levenshteinDistance(input, cand)
		if d < bestDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func levenshteinDistance(a, b string) int {
	if a == b {
		return 0
	}
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = min(del, min(ins, sub))
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
