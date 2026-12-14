//go:build !linux

package cmd

// cloneDirInUse cannot be answered without /proc on these platforms; a
// leftover clone older than staleCloneAge is reclaimed by age alone.
func cloneDirInUse(string) bool { return false }
