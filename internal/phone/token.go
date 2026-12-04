package phone

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// tokenFile is the name of the file in d2r-igt's config folder that keeps the
// Phone View's token between starts.
const tokenFile = "phone-token"

// tokenAlphabet holds every character a token may have: those that need no
// escaping in a URL path.
const tokenAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"

// LoadToken returns the Phone View's token kept in dir/phone-token. When the
// file is missing, or holds no usable token (empty after trimming white
// space, or a character outside A-Z a-z 0-9 _ -), it makes a new random one
// and writes it there (dir is created when missing; the file is readable by
// its owner only).
func LoadToken(dir string) (string, error) {
	path := filepath.Join(dir, tokenFile)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read the token: %w", err)
	}
	if token := strings.TrimSpace(string(data)); token != "" && strings.Trim(token, tokenAlphabet) == "" {
		return token, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("keep the token: %w", err)
	}
	// An unusable file is made anew, so it does not keep wider permissions.
	// When it cannot be removed, writing it reports what is wrong.
	_ = os.Remove(path)
	token := rand.Text()
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("keep the token: %w", err)
	}
	return token, nil
}
