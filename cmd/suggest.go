package cmd

import (
	"fmt"
	"strings"
)

// didYouMean returns a suggestion line for target among candidates, or "".
// It returns the closest candidate whose edit distance is small enough to be
// a plausible typo (Hick's Law: 1 clear option beats a list). Case is
// ignored so "MySkill" still matches "my-skill".
func didYouMean(target string, candidates []string) string {
	if target == "" || len(candidates) == 0 {
		return ""
	}
	best := ""
	bestDist := 1 << 30
	low := strings.ToLower(target)
	for _, c := range candidates {
		d := editDistance(low, strings.ToLower(c))
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	// Threshold: allow up to ~1/3 of the name length, at least 1, at most 3.
	// Single-char names never suggest; very short names need exact prefix.
	limit := 2
	if len(low) >= 6 {
		limit = 3
	}
	if len(low) <= 2 {
		return ""
	}
	if bestDist <= limit {
		return fmt.Sprintf("\nDid you mean %q?", best)
	}
	return ""
}

// editDistance is the Levenshtein distance for short ASCII-ish strings.
// Candidates are resource names (portable, short) so O(n*m) is trivial.
func editDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			cur[j] = min(del, min(ins, sub))
		}
		prev, cur = cur, prev
	}
	return prev[lb]
}
