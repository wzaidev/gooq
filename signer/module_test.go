package signer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPinnedProfiles(t *testing.T) {
	profiles := Profiles()
	if len(profiles) != 3 {
		t.Fatalf("got %d profiles, want 3", len(profiles))
	}
	dependencies := map[string]string{
		"libbugly.so":  "b4c78ae60326e7c68b9f026d5c43a8db1ad19ab4069a11a3468a498b9ee8599d",
		"libcrbase.so": "5c4ef5b297291301eb40c4ae48d31083830132b146bac3c21a68e080ec71fc8e",
	}
	checks := []struct {
		version string
		offset  uint64
		hex     string
		module  string
	}{
		{Version39038, 0x5ADE220, "0x5ADE220", "129a5f92575a3ca86e00e03359df48abb40357234f67813bf5cfb1113022068b"},
		{Version54395, 0x6856284, "0x6856284", "dc5209e20002735e31a20c9cded0a807d1db4779277dec66c9221ea28a870328"},
		{Version55123, 0x69225AC, "0x69225AC", "9587c669adbfc5e785bdc4c5eed063ff4c19833dad2558afac88410f84d3a973"},
	}
	for index, check := range checks {
		profile := profiles[index]
		if profile.Version != check.version || profile.Offset != check.offset || profile.OffsetHex() != check.hex || profile.ModuleSHA256 != check.module {
			t.Errorf("profile %d does not match pinned values: %+v", index, profile)
		}
		if !reflect.DeepEqual(profile.Dependencies, dependencies) {
			t.Errorf("profile %s dependencies differ: %#v", profile.Version, profile.Dependencies)
		}
	}
	profiles[0].Dependencies["libbugly.so"] = "changed"
	fresh, err := LookupProfile(Version39038)
	if err != nil || fresh.Dependencies["libbugly.so"] == "changed" {
		t.Fatal("profile dependency map was not copied")
	}
	if _, err := LookupProfile("3.2.26-46494"); !errors.Is(err, ErrUnsupportedProfile) {
		t.Fatalf("unpinned version error = %v", err)
	}
}

func TestVersion55123QUAMatchesPinnedProfile(t *testing.T) {
	if !matchesBackendQUA("V1_LNX_NQ_3.2.36_55123_GW_B", Version55123) {
		t.Fatal("3.2.36-55123 Linux QUA did not match pinned profile")
	}
	if matchesBackendQUA("V1_LNX_NQ_3.2.35_54395_GW_B", Version55123) {
		t.Fatal("older QUA matched newer profile")
	}
}

func TestVerifyModuleWithCheckedHashes(t *testing.T) {
	for _, profile := range Profiles() {
		t.Run(profile.Version, func(t *testing.T) {
			directory := t.TempDir()
			writeManifest(t, directory, profile)
			for _, name := range []string{"wrapper.node", "libbugly.so", "libcrbase.so"} {
				if err := os.WriteFile(filepath.Join(directory, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var hashed []string
			fakeHash := func(path string) (string, error) {
				if _, err := os.Stat(path); err != nil {
					return "", err
				}
				name := filepath.Base(path)
				hashed = append(hashed, name)
				if name == "wrapper.node" {
					return profile.ModuleSHA256, nil
				}
				return profile.Dependencies[name], nil
			}
			module, err := verifyModule(directory, "", fakeHash)
			if err != nil {
				t.Fatalf("verifyModule: %v", err)
			}
			if !module.verified || module.Version() != profile.Version || module.ModuleSHA256() != profile.ModuleSHA256 {
				t.Fatalf("unexpected verified module: %+v", module)
			}
			wantHashed := []string{"wrapper.node", "libbugly.so", "libcrbase.so"}
			if !reflect.DeepEqual(hashed, wantHashed) {
				t.Fatalf("hashed files = %v, want %v", hashed, wantHashed)
			}
			if _, err := verifyModule(directory, profile.Version, fakeHash); err != nil {
				t.Fatalf("explicit matching version: %v", err)
			}
		})
	}
}

func TestVerifyModuleRejectsBeforeNativeInputIsAccepted(t *testing.T) {
	profile, _ := LookupProfile(DefaultVersion)
	t.Run("real module SHA256 mismatch", func(t *testing.T) {
		directory := t.TempDir()
		writeManifest(t, directory, profile)
		for _, name := range []string{"wrapper.node", "libbugly.so", "libcrbase.so"} {
			if err := os.WriteFile(filepath.Join(directory, name), []byte("not the official module"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := VerifyModule(directory, ""); !errors.Is(err, ErrModuleHashMismatch) {
			t.Fatalf("error = %v, want ErrModuleHashMismatch", err)
		}
	})

	tests := []struct {
		name    string
		mutate  func(map[string]any)
		version string
		want    error
	}{
		{"unknown manifest version", func(manifest map[string]any) { manifest["version"] = "9.9.9-1" }, "", ErrUnsupportedProfile},
		{"explicit version mismatch", nil, Version54395, ErrInvalidManifest},
		{"offset mismatch", func(manifest map[string]any) { manifest["offset"] = "0x1" }, "", ErrInvalidManifest},
		{"manifest module hash mismatch", func(manifest map[string]any) { manifest["sha256"] = "wrong" }, "", ErrModuleHashMismatch},
		{"dependency declaration mismatch", func(manifest map[string]any) {
			manifest["dependencies"] = map[string]string{"libbugly.so": "bad", "libcrbase.so": profile.Dependencies["libcrbase.so"]}
		}, "", ErrModuleHashMismatch},
		{"dependencies missing", func(manifest map[string]any) { delete(manifest, "dependencies") }, "", ErrInvalidManifest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			writeManifest(t, directory, profile)
			path := filepath.Join(directory, "module.json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var manifest map[string]any
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			if test.mutate != nil {
				test.mutate(manifest)
			}
			data, err = json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			called := false
			_, err = verifyModule(directory, test.version, func(string) (string, error) {
				called = true
				return "", errors.New("unexpected hash call")
			})
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if called {
				t.Fatal("native input hashing occurred after invalid manifest")
			}
		})
	}
}

func TestVerifyModuleRejectsDependencyHashMismatch(t *testing.T) {
	profile, _ := LookupProfile(DefaultVersion)
	directory := t.TempDir()
	writeManifest(t, directory, profile)
	_, err := verifyModule(directory, "", func(path string) (string, error) {
		if filepath.Base(path) == "wrapper.node" {
			return profile.ModuleSHA256, nil
		}
		return "wrong dependency hash", nil
	})
	if !errors.Is(err, ErrModuleHashMismatch) {
		t.Fatalf("error = %v", err)
	}
}

func TestSHA256File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := sha256File(path)
	if err != nil {
		t.Fatal(err)
	}
	const expected = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if digest != expected {
		t.Fatalf("digest = %q, want %q", digest, expected)
	}
}

func writeManifest(t *testing.T, directory string, profile Profile) {
	t.Helper()
	manifest := map[string]any{
		"version":      profile.Version,
		"architecture": "linux-x86_64",
		"offset":       profile.OffsetHex(),
		"sha256":       profile.ModuleSHA256,
		"dependencies": profile.Dependencies,
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "module.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
