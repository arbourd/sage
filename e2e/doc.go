// Package e2e drives the built sage binary the way a user does: it runs real
// commands against a temporary home directory and asserts on what ends up on
// disk.
//
// Unit tests cover components. This package exists because a hand-run cycle is
// what caught the differences between the components, and nothing in CI ran
// one. The tests build the CLI once per run, isolate HOME and USERPROFILE, and
// never touch the machine's real ~/.agents or ~/.gemini.
package e2e
