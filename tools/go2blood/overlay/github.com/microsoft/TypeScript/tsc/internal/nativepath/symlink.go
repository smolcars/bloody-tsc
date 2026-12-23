package nativepath

import "os"

// IsSymlinkOrReparsePoint is for all systems. On Windows a reparse point that is not a link, such as a junction, is irregular.
func IsSymlinkOrReparsePoint(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}
