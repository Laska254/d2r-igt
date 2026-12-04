package phone

// tokenFile is the name of the file in d2r-igt's config folder that keeps the
// Phone View's token between starts.
const tokenFile = "phone-token"

// LoadToken returns the Phone View's token kept in dir/phone-token. When the
// file is missing, or holds no usable token (empty after trimming white
// space, or a character outside A-Z a-z 0-9 _ -), it makes a new random one
// and writes it there (dir is created when missing; the file is readable by
// its owner only).
func LoadToken(dir string) (string, error) {
	return "", nil
}
