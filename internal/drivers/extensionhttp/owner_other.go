//go:build !linux && !darwin

package extensionhttp

import "os"

func privateOwner(os.FileInfo, bool) bool { return false }
