package cmd

import (
	"os"
	"testing"
)

// TestMain makes the suite hermetic: sage reads these variables from the
// process environment, so a developer's ambient configuration or home/cache
// dirs would otherwise change test behavior or collect lock files. Tests that
// exercise a variable set it explicitly with t.Setenv.
func TestMain(m *testing.M) {
	for _, name := range []string{
		"SAGE_GEMINI_PLUGIN",
		"SAGE_CODE_ROOTS",
		"SAGE_CODE_DIR",
		"SAGE_HOSTNAME",
		"SAGE_COLOR",
		"SAGE_CLONE_STALL_TIMEOUT",
		"SAGE_CLONE_TIMEOUT",
	} {
		_ = os.Unsetenv(name)
	}
	tmp, err := os.MkdirTemp("", "sage-test-env-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "LOCALAPPDATA"} {
		if err := os.Setenv(key, tmp); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}
