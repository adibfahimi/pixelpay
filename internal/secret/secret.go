package secret

import (
	"fmt"
	"os"
	"strings"
)

// ReadFile reads a secret from a regular file and rejects files that other
// users can read. Trailing CR/LF characters are removed.
func ReadFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("stat secret file: %w", err)
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("secret file %s must not be a symlink", path)
	}

	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("secret file %s is not a regular file", path)
	}

	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("secret file %s is readable by other users; use chmod 600", path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read secret file: %w", err)
	}

	value := strings.TrimRight(string(data), "\r\n")
	if value == "" {
		return "", fmt.Errorf("secret file %s is empty", path)
	}

	return value, nil
}
