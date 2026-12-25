// Package signer implements the authenticated local HTTP signer and its
// pinned, verified Linux native backend.
package signer

import (
	"errors"
	"fmt"
)

const (
	// DefaultVersion is the profile used by clients that do not explicitly
	// select a newer supported build.
	DefaultVersion = "3.2.19-39038"
	// Version39038, Version54395 and Version55123 identify supported official builds.
	Version39038 = "3.2.19-39038"
	Version54395 = "3.2.35-54395"
	Version55123 = "3.2.36-55123"
)

// ErrUnsupportedProfile indicates that no reviewed entry point and hashes are
// pinned for a requested client build.
var ErrUnsupportedProfile = errors.New("signer: unsupported module profile")

// Profile is an immutable-by-convention description of a supported official
// Linux x86-64 client module. LookupProfile returns an independent copy.
type Profile struct {
	Version      string
	Offset       uint64
	ModuleSHA256 string
	Dependencies map[string]string
}

var pinnedProfiles = map[string]Profile{
	Version39038: {
		Version:      Version39038,
		Offset:       0x5ADE220,
		ModuleSHA256: "129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b",
		Dependencies: map[string]string{
			"libbugly.so":  "b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d",
			"libcrbase.so": "5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e",
		},
	},
	Version54395: {
		Version:      Version54395,
		Offset:       0x6856284,
		ModuleSHA256: "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328",
		Dependencies: map[string]string{
			"libbugly.so":  "b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d",
			"libcrbase.so": "5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e",
		},
	},
	Version55123: {
		Version:      Version55123,
		Offset:       0x69225AC,
		ModuleSHA256: "9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973",
		Dependencies: map[string]string{
			"libbugly.so":  "b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d",
			"libcrbase.so": "5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e",
		},
	},
}

// LookupProfile returns the reviewed profile for version. It never derives a
// profile or entry offset from module bytes.
func LookupProfile(version string) (Profile, error) {
	profile, ok := pinnedProfiles[version]
	if !ok {
		return Profile{}, fmt.Errorf("%w: %q", ErrUnsupportedProfile, version)
	}
	return cloneProfile(profile), nil
}

// Profiles returns independent copies of every supported profile.
func Profiles() []Profile {
	profiles := make([]Profile, 0, len(pinnedProfiles))
	for _, version := range []string{Version39038, Version54395, Version55123} {
		profiles = append(profiles, cloneProfile(pinnedProfiles[version]))
	}
	return profiles
}

// OffsetHex is the exact representation required in module.json.
func (p Profile) OffsetHex() string {
	return fmt.Sprintf("0x%X", p.Offset)
}

func cloneProfile(profile Profile) Profile {
	profile.Dependencies = cloneStrings(profile.Dependencies)
	return profile
}

func cloneStrings(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}
