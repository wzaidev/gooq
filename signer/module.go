package signer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxManifestSize = 64 << 10

var errFileTooLarge = errors.New("file exceeds size limit")

var (
	// ErrInvalidManifest indicates malformed or inconsistent module metadata.
	ErrInvalidManifest = errors.New("signer: invalid module manifest")
	// ErrModuleHashMismatch indicates that a module or one of its dependencies
	// does not match the reviewed SHA-256 digest.
	ErrModuleHashMismatch = errors.New("signer: module hash mismatch")
)

// VerifiedModule is proof that VerifyModule checked module.json, wrapper.node,
// libbugly.so, and libcrbase.so against one pinned profile. Its fields are
// private so callers cannot construct a native input without verification.
type VerifiedModule struct {
	modulePath string
	profile    Profile
	verified   bool
}

// Version returns the verified protocol version.
func (m VerifiedModule) Version() string { return m.profile.Version }

// ModuleSHA256 returns the verified wrapper.node digest.
func (m VerifiedModule) ModuleSHA256() string { return m.profile.ModuleSHA256 }

// Profile returns an independent copy of the verified profile.
func (m VerifiedModule) Profile() Profile { return cloneProfile(m.profile) }

// VerifyModule selects a profile from module.json (or requestedVersion when
// non-empty), validates the manifest declarations, and hashes every native
// input using pure Go. No native library is loaded by this function.
func VerifyModule(directory, requestedVersion string) (VerifiedModule, error) {
	return verifyModule(directory, requestedVersion, sha256File)
}

type hashFileFunc func(string) (string, error)

func verifyModule(directory, requestedVersion string, hashFile hashFileFunc) (VerifiedModule, error) {
	if requestedVersion != "" {
		if _, err := LookupProfile(requestedVersion); err != nil {
			return VerifiedModule{}, err
		}
	}
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil {
		return VerifiedModule{}, fmt.Errorf("%w: resolve directory", ErrInvalidManifest)
	}
	manifestPath := filepath.Join(absoluteDirectory, "module.json")
	manifestData, err := readBoundedFile(manifestPath, maxManifestSize)
	if err != nil {
		return VerifiedModule{}, fmt.Errorf("%w: read module.json", ErrInvalidManifest)
	}
	fields, err := decodeJSONObject(manifestData, nil)
	if err != nil {
		return VerifiedModule{}, fmt.Errorf("%w: decode module.json", ErrInvalidManifest)
	}
	manifestVersion, err := requiredJSONField[string](fields, "version")
	if err != nil {
		return VerifiedModule{}, fmt.Errorf("%w: version", ErrInvalidManifest)
	}
	version := manifestVersion
	if requestedVersion != "" {
		version = requestedVersion
	}
	profile, err := LookupProfile(version)
	if err != nil {
		return VerifiedModule{}, err
	}
	if manifestVersion != version {
		return VerifiedModule{}, fmt.Errorf("%w: version does not match requested profile", ErrInvalidManifest)
	}
	offset, err := requiredJSONField[string](fields, "offset")
	if err != nil || offset != profile.OffsetHex() {
		return VerifiedModule{}, fmt.Errorf("%w: unrecognized entry offset", ErrInvalidManifest)
	}
	manifestModuleHash, err := requiredJSONField[string](fields, "sha256")
	if err != nil || manifestModuleHash != profile.ModuleSHA256 {
		return VerifiedModule{}, fmt.Errorf("%w: module declaration", ErrModuleHashMismatch)
	}
	if err := verifyManifestDependencies(fields, profile); err != nil {
		return VerifiedModule{}, err
	}

	modulePath := filepath.Join(absoluteDirectory, "wrapper.node")
	actualModuleHash, err := hashFile(modulePath)
	if err != nil {
		return VerifiedModule{}, fmt.Errorf("%w: read wrapper.node", ErrModuleHashMismatch)
	}
	if actualModuleHash != profile.ModuleSHA256 {
		return VerifiedModule{}, fmt.Errorf("%w: wrapper.node", ErrModuleHashMismatch)
	}
	for _, name := range []string{"libbugly.so", "libcrbase.so"} {
		actualHash, err := hashFile(filepath.Join(absoluteDirectory, name))
		if err != nil {
			return VerifiedModule{}, fmt.Errorf("%w: read %s", ErrModuleHashMismatch, name)
		}
		if actualHash != profile.Dependencies[name] {
			return VerifiedModule{}, fmt.Errorf("%w: %s", ErrModuleHashMismatch, name)
		}
	}
	return VerifiedModule{
		modulePath: modulePath,
		profile:    cloneProfile(profile),
		verified:   true,
	}, nil
}

func verifyManifestDependencies(fields map[string]json.RawMessage, profile Profile) error {
	raw, ok := fields["dependencies"]
	if !ok {
		return fmt.Errorf("%w: dependencies are required", ErrInvalidManifest)
	}
	dependencyFields, err := decodeJSONObject(raw, nil)
	if err != nil {
		return fmt.Errorf("%w: dependencies", ErrInvalidManifest)
	}
	if len(dependencyFields) != len(profile.Dependencies) {
		return fmt.Errorf("%w: dependency declaration", ErrModuleHashMismatch)
	}
	for name, expectedHash := range profile.Dependencies {
		digest, err := requiredJSONField[string](dependencyFields, name)
		if err != nil || digest != expectedHash {
			return fmt.Errorf("%w: dependency declaration", ErrModuleHashMismatch)
		}
	}
	return nil
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errFileTooLarge
	}
	return data, nil
}

func sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
