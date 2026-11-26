package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// sumRule is a SHA-256 sum, as shasum writes one.
var sumRule = regexp.MustCompile(`^[0-9a-f]{64}$`)

// SHA256 is the SHA-256 sum of the file at path, in lower-case hex.
func SHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("sum: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("sum %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SumsText is the sums of the files names in dir as shasum -a 256 writes
// them, "<sum>  <name>" a line, sorted by name as bytes.
func SumsText(dir string, names []string) (string, error) {
	var b strings.Builder
	for _, name := range slices.Sorted(slices.Values(names)) {
		sum, err := SHA256(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		b.WriteString(sum + "  " + name + "\n")
	}
	return b.String(), nil
}

// ReadSums is the sums the file at path lists, by name: each line shasum
// writes, any other passed over.
func ReadSums(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the sums: %w", err)
	}
	sums := map[string]string{}
	for line := range strings.Lines(string(data)) {
		sum, name, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "  ")
		if sumRule.MatchString(sum) && name != "" {
			sums[name] = sum
		}
	}
	return sums, nil
}
