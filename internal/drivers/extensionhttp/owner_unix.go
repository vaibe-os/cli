//go:build linux || darwin

package extensionhttp

import (
	"os"
	"syscall"
)

func privateOwner(s os.FileInfo, file bool) bool {
	stat, ok := s.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && (!file || stat.Nlink == 1)
}
