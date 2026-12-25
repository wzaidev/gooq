package livetest

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/wzaidev/gooq/common"
)

const maxSessionBytes = 1 << 20

// LoadProtectedSession reads a regular, non-symlink session file after applying
// the platform's fail-closed permission check. On platforms without a verifier
// it returns IntegrationError rather than treating an unverified file as safe.
func LoadProtectedSession(path string) (*common.SessionStore, error) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, errors.New("livetest: protected session path must be absolute")
	}
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return nil, errors.New("livetest: cannot inspect protected session file")
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() {
		return nil, errors.New("livetest: protected session must be a regular non-symlink file")
	}
	if pathInfo.Size() <= 0 || pathInfo.Size() > maxSessionBytes {
		return nil, errors.New("livetest: protected session file size is invalid")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("livetest: cannot open protected session file")
	}
	defer file.Close()
	openInfo, err := file.Stat()
	if err != nil || !openInfo.Mode().IsRegular() || !os.SameFile(pathInfo, openInfo) {
		return nil, errors.New("livetest: protected session file changed while opening")
	}
	if err := verifySessionFileProtection(path, openInfo); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSessionBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxSessionBytes {
		return nil, errors.New("livetest: cannot read a bounded protected session file")
	}
	session, err := common.SessionStoreFromJSON(string(data))
	if err != nil {
		return nil, fmt.Errorf("livetest: decode protected session: %w", err)
	}
	return session, nil
}
