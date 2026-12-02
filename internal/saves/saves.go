package saves

import (
	"os"
	"path/filepath"
	"slices"
)

// FolderName is the Save Folder's name inside "Saved Games".
const FolderName = "Diablo II Resurrected"

// FindDirs returns the Save Folders that exist under home, sorted and without
// duplicates: "Saved Games/Diablo II Resurrected" in the Windows profile
// itself (home), and in every Wine user (steamuser, the login name, any other)
// of the prefixes ~/.wine, Faugus (~/Faugus/*), Lutris (~/Games/*), Steam
// compatdata (native and Flatpak) and Bottles (native and Flatpak). Only
// folders count; it never reads their contents. home is a plain path: glob
// characters in it match themselves.
func FindDirs(home string) []string {
	save := []string{"Saved Games", FolderName}
	users := append([]string{"drive_c", "users", "*"}, save...)
	steam := []string{".local", "share", "Steam", "steamapps", "compatdata", "*", "pfx"}
	bottles := []string{"data", "bottles", "bottles", "*"}
	patterns := [][]string{
		save, // the Windows profile itself
		slices.Concat([]string{".wine"}, users),
		slices.Concat([]string{"Faugus", "*"}, users),
		slices.Concat([]string{"Games", "*"}, users), // Lutris
		slices.Concat(steam, users),
		slices.Concat([]string{".var", "app", "com.valvesoftware.Steam"}, steam, users),
		slices.Concat([]string{".local", "share", "bottles", "bottles", "*"}, users),
		slices.Concat([]string{".var", "app", "com.usebottles.bottles"}, bottles, users),
	}
	var dirs []string
	for _, p := range patterns {
		dirs = append(dirs, expand(home, p)...)
	}
	realHome, _ := filepath.EvalSymlinks(home)
	for i, d := range dirs {
		dirs[i] = underHome(home, realHome, d)
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// underHome writes real, a folder with its symlinks resolved, under home as
// given when it lies inside realHome (home itself resolved), so a home that is
// a link keeps its name. Other folders keep their real path.
func underHome(home, realHome, real string) string {
	if rel, _ := filepath.Rel(realHome, real); filepath.IsLocal(rel) {
		return filepath.Join(home, rel)
	}
	return real
}

// expand returns the folders reached from base by following parts, where "*"
// stands for every entry of a folder. base and the other parts are literal.
func expand(base string, parts []string) []string {
	if len(parts) == 0 {
		real, err := filepath.EvalSymlinks(base)
		if err != nil {
			return nil
		}
		if info, err := os.Stat(real); err == nil && info.IsDir() {
			return []string{real}
		}
		return nil
	}
	if parts[0] != "*" {
		return expand(filepath.Join(base, parts[0]), parts[1:])
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, expand(filepath.Join(base, e.Name()), parts[1:])...)
	}
	return out
}
