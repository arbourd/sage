package cmd

import (
	"os"
	"testing"
)

// TestMain makes the suite hermetic: sage reads these variables from the
// process environment, so a developer's ambient configuration would otherwise
// change test behavior (a real SAGE_GEMINI_PLUGIN turns on Gemini rule
// mirroring; SAGE_CODE_ROOTS rewrites local paths). Tests that exercise a
// variable set it explicitly with t.Setenv.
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
	os.Exit(m.Run())
}
