package saves

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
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

// Watcher reports Offline and Online Characters created in one Save Folder.
// Only the names of the files are listed; their contents are never read
// (ADR-0002).
type Watcher struct {
	// Dir is the Save Folder.
	Dir string
	// Interval is the time between two listings of Dir.
	Interval time.Duration
	// Log gets one warning per streak of failed listings, and one debug line
	// per batch of Online Characters.
	Log *slog.Logger
	// OnOnline, when set, gets the names (digits cut off) of new Online
	// Characters instead of the onNew passed to Run, which then gets Offline
	// Characters only. When nil, onNew gets both kinds.
	OnOnline func(name string)
}

// batchSize is the number of new Online Characters in one listing from which
// they are taken for a whole Save Folder appearing at once (a login that
// brings in the account's characters), not for characters just created.
const batchSize = 3

// character is one character file of the Save Folder.
type character struct {
	name   string // without the suffix and, for an Online Character, the digits
	online bool
}

// Run lists Dir every Interval until ctx ends and calls onNew with the name
// (without ".d2s") of each Offline Character whose .d2s file appeared since
// the last listing, and with the name (digits cut off) of each Online
// Character whose Name<digits>.ctlo file appeared, to OnOnline when it is set.
// Files present at the first successful listing are not reported, nor are
// three or more new Online Characters in one listing (a batch); a file that
// disappears and appears again is. Shared stash tabs and other files never
// count.
func (w *Watcher) Run(ctx context.Context, onNew func(name string)) {
	tick := time.NewTicker(w.Interval)
	defer tick.Stop()
	onOnline := onNew
	if w.OnOnline != nil {
		onOnline = w.OnOnline
	}

	var known map[string]character // by file name; nil until the folder was read once
	failing := false
	for {
		found, err := characters(w.Dir)
		switch {
		case err != nil:
			if !failing {
				w.Log.Warn("cannot read the Save Folder", "dir", w.Dir, "err", err)
			}
			failing = true
		case known == nil:
			known, failing = found, false
		default:
			failing = false
			var fresh []character
			online := 0
			for _, f := range slices.Sorted(maps.Keys(found)) {
				if _, ok := known[f]; !ok {
					fresh = append(fresh, found[f])
					if found[f].online {
						online++
					}
				}
			}
			if online >= batchSize {
				w.Log.Debug("Online Characters appeared at once: not a creation", "count", online, "dir", w.Dir)
			}
			for _, c := range fresh {
				switch {
				case !c.online:
					onNew(c.name)
				case online < batchSize:
					onOnline(c.name)
				}
			}
			known = found
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// characters returns the character files of dir by file name: the .d2s files
// of Offline Characters and the Name<digits>.ctlo files of Online Characters
// (Name not empty, at least one digit, and not a shared stash tab). It lists
// names only and never opens a file.
func characters(dir string) (map[string]character, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	found := make(map[string]character)
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if name, ok := strings.CutSuffix(e.Name(), ".d2s"); ok {
			found[e.Name()] = character{name: name}
		} else if base, ok := strings.CutSuffix(e.Name(), ".ctlo"); ok {
			if name := strings.TrimRight(base, "0123456789"); name != "" && name != base && name != "stash" && name != "stash_II" {
				found[e.Name()] = character{name: name, online: true}
			}
		}
	}
	return found, nil
}
