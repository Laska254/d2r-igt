package phone

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// tokenPattern is a usable token: path-safe and at least 128 random bits
// (22 base64url or 26 base32 characters).
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22,}$`)

func TestLoadTokenMakesOneAndKeepsIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config", "d2r-igt") // missing yet
	token, err := LoadToken(dir)
	if err != nil {
		t.Fatalf("LoadToken: %v", err)
	}
	if !tokenPattern.MatchString(token) {
		t.Fatalf("token = %q, want %s", token, tokenPattern)
	}
	path := filepath.Join(dir, "phone-token")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("token file: %v", err)
	}
	if got := string(data); got != token && got != token+"\n" {
		t.Errorf("token file = %q, want %q", got, token)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("token file mode = %v, want 0600: the token keeps the page private", got)
	}

	again, err := LoadToken(dir)
	if err != nil || again != token {
		t.Errorf("second LoadToken = %q, %v, want the kept %q", again, err, token)
	}
}

func TestLoadTokenIsRandom(t *testing.T) {
	first, err := LoadToken(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadToken(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if first == second || first == "" {
		t.Errorf("tokens for two folders = %q and %q, want two different ones", first, second)
	}
}

func TestLoadTokenReadsAKeptToken(t *testing.T) {
	const kept = "Kept_token-0123456789abcdef"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "phone-token"), []byte("  "+kept+"\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := LoadToken(dir)
	if err != nil || token != kept {
		t.Errorf("LoadToken = %q, %v, want %q without the white space", token, err, kept)
	}
}

func TestLoadTokenReplacesAnUnusableToken(t *testing.T) {
	for _, content := range []string{"", " \n", "has space inside0123456789", "slash/in/it0123456789abcdef", "dots..0123456789abcdefghij", "ünïcode0123456789abcdefghij"} {
		t.Run(content, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "phone-token")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			token, err := LoadToken(dir)
			if err != nil {
				t.Fatalf("LoadToken: %v", err)
			}
			if !tokenPattern.MatchString(token) {
				t.Fatalf("token = %q, want a new one matching %s", token, tokenPattern)
			}
			again, err := LoadToken(dir)
			if err != nil || again != token {
				t.Errorf("LoadToken after the replacement = %q, %v, want the new %q kept", again, err, token)
			}
		})
	}
}

func TestLoadTokenErrors(t *testing.T) {
	t.Run("the token file is a folder", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "phone-token"), 0o755); err != nil {
			t.Fatal(err)
		}
		if token, err := LoadToken(dir); err == nil {
			t.Errorf("LoadToken = %q, nil, want an error", token)
		}
	})
	t.Run("the config folder is a file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if token, err := LoadToken(filepath.Join(file, "d2r-igt")); err == nil {
			t.Errorf("LoadToken = %q, nil, want an error", token)
		}
	})
	t.Run("the config folder cannot be created", func(t *testing.T) {
		skipAsRoot(t)
		parent := filepath.Join(t.TempDir(), "locked")
		if err := os.Mkdir(parent, 0o500); err != nil {
			t.Fatal(err)
		}
		if token, err := LoadToken(filepath.Join(parent, "d2r-igt")); err == nil {
			t.Errorf("LoadToken = %q, nil, want an error", token)
		}
	})
	t.Run("the token file cannot be written", func(t *testing.T) {
		skipAsRoot(t)
		dir := filepath.Join(t.TempDir(), "locked")
		if err := os.Mkdir(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		if token, err := LoadToken(dir); err == nil {
			t.Errorf("LoadToken = %q, nil, want an error", token)
		}
	})
}

// skipAsRoot skips a test that relies on file permissions, which root
// ignores.
func skipAsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}
