//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package livetest

import (
	"errors"
	"os"
	"syscall"
)

func verifySessionFileProtection(_ string, info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("livetest: protected session permissions must not grant group/other access")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return errors.New("livetest: protected session file must be owned by the current user")
	}
	return nil
}
