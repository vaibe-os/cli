//go:build linux || darwin

package mailbox

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockJournal(dir, file string) (func(), error) {
	fd, e := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, invalid
	}
	var s unix.Stat_t
	if unix.Fstat(fd, &s) != nil || int(s.Uid) != os.Geteuid() || s.Mode&0777 != 0700 || unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		unix.Close(fd)
		return nil, invalid
	}
	f, e := unix.Open(file, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if e != nil {
		unix.Close(fd)
		return nil, invalid
	}
	defer unix.Close(f)
	if unix.Fstat(f, &s) != nil || s.Mode&unix.S_IFMT != unix.S_IFREG || int(s.Uid) != os.Geteuid() || s.Mode&0777 != 0600 || s.Nlink != 1 {
		unix.Close(fd)
		return nil, invalid
	}
	return func() { unix.Close(fd) }, nil
}
