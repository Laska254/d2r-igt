package saves

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func mkdir(t *testing.T, path ...string) string {
	t.Helper()
	dir := filepath.Join(path...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func user(prefix, name string) string {
	return filepath.Join(prefix, "drive_c", "users", name, "Saved Games", FolderName)
}

func sorted(dirs []string) []string {
	out := append([]string{}, dirs...)
	sort.Strings(out)
	return out
}

// Each row is one layout from the issue, in a fake home.
func TestFindDirsFindsEachLayout(t *testing.T) {
	layouts := map[string]string{
		"Windows profile":   "Saved Games/" + FolderName,
		"default Wine":      user(".wine", "steamuser"),
		"Faugus":            user("Faugus/battlenet", "steamuser"),
		"Lutris":            user("Games/battlenet", "steamuser"),
		"Steam compatdata":  user(".local/share/Steam/steamapps/compatdata/2536520/pfx", "steamuser"),
		"Steam Flatpak":     user(".var/app/com.valvesoftware.Steam/.local/share/Steam/steamapps/compatdata/1/pfx", "steamuser"),
		"Bottles":           user(".local/share/bottles/bottles/Diablo", "steamuser"),
		"Bottles Flatpak":   user(".var/app/com.usebottles.bottles/data/bottles/bottles/Diablo", "steamuser"),
		"login name (Wine)": user(".wine", "laska"),
	}
	for name, rel := range layouts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			want := mkdir(t, home, rel)
			got := FindDirs(home)
			if !reflect.DeepEqual(got, []string{want}) {
				t.Errorf("FindDirs = %q, want [%q]", got, want)
			}
		})
	}
}

func TestFindDirsFindsEveryWineUser(t *testing.T) {
	home := t.TempDir()
	want := []string{
		mkdir(t, home, user(".wine", "steamuser")),
		mkdir(t, home, user(".wine", "laska")),
	}
	mkdir(t, home, ".wine", "drive_c", "users", "Public", "Documents")
	got := FindDirs(home)
	if !reflect.DeepEqual(sorted(got), sorted(want)) {
		t.Errorf("FindDirs = %q, want %q", got, want)
	}
}

func TestFindDirsFindsAllLayoutsAtOnceSortedWithoutDuplicates(t *testing.T) {
	home := t.TempDir()
	rels := []string{
		"Saved Games/" + FolderName,
		user(".wine", "steamuser"),
		user("Faugus/a", "steamuser"),
		user("Faugus/b", "steamuser"),
		user("Games/c", "laska"),
		user(".local/share/Steam/steamapps/compatdata/9/pfx", "steamuser"),
		user(".local/share/bottles/bottles/d", "steamuser"),
	}
	var want []string
	for _, r := range rels {
		want = append(want, mkdir(t, home, r))
	}
	got := FindDirs(home)
	if !reflect.DeepEqual(got, sorted(want)) {
		t.Errorf("FindDirs = %q, want sorted %q", got, sorted(want))
	}
}

func TestFindDirsSkipsPrefixesWithoutSaves(t *testing.T) {
	home := t.TempDir()
	mkdir(t, home, "Faugus", "other", "drive_c", "users", "steamuser", "Documents")
	mkdir(t, home, ".wine", "drive_c", "users", "steamuser", "Saved Games")
	// A file with the Save Folder's name is not a folder.
	path := filepath.Join(home, "Saved Games", FolderName)
	mkdir(t, home, "Saved Games")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindDirs(home); len(got) != 0 {
		t.Errorf("FindDirs = %q, want none", got)
	}
}

func TestFindDirsOnMissingHomeFindsNothing(t *testing.T) {
	if got := FindDirs(filepath.Join(t.TempDir(), "nope")); len(got) != 0 {
		t.Errorf("FindDirs = %q, want none", got)
	}
}

// The prototype passed home into filepath.Glob unescaped, so a home with glob
// characters in its name found nothing.
func TestFindDirsTakesGlobCharactersInHomeLiterally(t *testing.T) {
	home := mkdir(t, t.TempDir(), "we[ir]d*home?")
	want := mkdir(t, home, user(".wine", "steamuser"))
	got := FindDirs(home)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("FindDirs = %q, want [%q]", got, want)
	}
}

// A Faugus/Proton prefix links users/<login> to steamuser: the same Save
// Folder is reachable twice and must be returned once, as the real
// (steamuser) path. The login sorts before "steamuser", so keeping the first
// sorted path would keep the wrong one.
func TestFindDirsReturnsALinkedWineUserOnceAsTheRealPath(t *testing.T) {
	home := t.TempDir()
	want := mkdir(t, home, user("Faugus/battlenet", "steamuser"))
	users := filepath.Join(home, "Faugus", "battlenet", "drive_c", "users")
	if err := os.Symlink("steamuser", filepath.Join(users, "laska")); err != nil {
		t.Fatal(err)
	}
	got := FindDirs(home)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("FindDirs = %q, want [%q]", got, want)
	}
}

// A Save Folder that is itself a link to another found folder is the same
// folder: only the real path is returned.
func TestFindDirsReturnsALinkedSaveFolderOnceAsTheRealPath(t *testing.T) {
	home := t.TempDir()
	want := mkdir(t, home, user(".wine", "steamuser"))
	saved := mkdir(t, home, ".wine", "drive_c", "users", "alice", "Saved Games")
	if err := os.Symlink(want, filepath.Join(saved, FolderName)); err != nil {
		t.Fatal(err)
	}
	got := FindDirs(home)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("FindDirs = %q, want [%q]", got, want)
	}
}

// A Saved Games folder that is a link leading outside home keeps its real
// path: only folders inside home are written back under home.
func TestFindDirsKeepsTheRealPathOfALinkLeadingOutsideHome(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := mkdir(t, root, "home")
	want := mkdir(t, root, "elsewhere", "Saved Games", FolderName)
	if err := os.Symlink(filepath.Join(root, "elsewhere", "Saved Games"), filepath.Join(home, "Saved Games")); err != nil {
		t.Fatal(err)
	}
	got := FindDirs(home)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("FindDirs = %q, want [%q]", got, want)
	}
}
