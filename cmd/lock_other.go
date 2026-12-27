//go:build !unix && !windows

package cmd

// acquireAgentsLock is a no-op on platforms without flock or LockFileEx
// support in this package (e.g. js/wasm).
func acquireAgentsLock(_ string) (func(), error) {
	return func() {}, nil
}
