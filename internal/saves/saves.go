package saves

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
	return nil
}
