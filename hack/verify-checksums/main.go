// Command verify-checksums verifies release archives against the checksums.txt
// that the release pipeline writes beside them.
//
//	go run github.com/spf13/sage/hack/verify-checksums@v0.1.0 <dir-or-checksums-file>
//
// With no argument it reads ./checksums.txt. It exits non-zero on the first
// mismatch, missing file, or malformed line, so it can gate a release job on
// every platform. It is the same check CI runs after building a snapshot, which
// is why it is a program rather than a shell snippet: one code path runs on
// Windows, macOS, and Linux.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "verify-checksums: %v\n", err)
		os.Exit(1)
	}
}

// run verifies every entry of the checksum file. path is either the directory
// holding checksums.txt or the checksum file itself.
func run(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: verify-checksums [dir-or-checksums-file]")
	}

	dir, file := ".", "checksums.txt"
	if len(args) == 1 {
		info, err := os.Stat(args[0])
		if err != nil {
			return err
		}
		if info.IsDir() {
			dir = args[0]
			file = filepath.Join(dir, "checksums.txt")
		} else {
			dir = filepath.Dir(args[0])
			file = args[0]
		}
	}

	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	var verified int
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) != 2 {
			return fmt.Errorf("%s:%d: want \"<sha256>  <file>\", got %q", file, line, text)
		}
		want := strings.ToLower(fields[0])
		if len(want) != sha256.Size*2 {
			return fmt.Errorf("%s:%d: %q is not a sha256 digest", file, line, fields[0])
		}
		if _, err := hex.DecodeString(want); err != nil {
			return fmt.Errorf("%s:%d: %w", file, line, err)
		}

		// Dependencies are the archives staged beside the checksum file. A
		// name that is not a plain file name would make this tool read
		// somewhere the checksum file does not describe.
		name := strings.TrimPrefix(fields[1], "*")
		if name != filepath.Base(name) {
			return fmt.Errorf("%s:%d: entry %q is not a plain file name", file, line, name)
		}

		got, err := hashFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s: checksum mismatch for %s\n  recorded: %s\n  actual:   %s", file, name, want, got)
		}
		fmt.Printf("ok  %s  %s\n", name, got)
		verified++
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if verified == 0 {
		return fmt.Errorf("%s: no checksums found", file)
	}
	fmt.Printf("verified %d file(s) against %s\n", verified, file)
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
