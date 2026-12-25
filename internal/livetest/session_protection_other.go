//go:build !windows && !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package livetest

import "os"

func verifySessionFileProtection(_ string, _ os.FileInfo) error {
	return &IntegrationError{
		Code:       "SESSION_PERMISSION_VERIFIER_REQUIRED",
		Operation:  "load protected session file",
		Dependency: "P0 platform credential-file permission verifier",
	}
}
