//go:build linux

package signer

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// pureCheckEnvironment rejects every currently known native contradiction that
// can be observed without injection or hooks. It is deliberately conservative:
// passing it is not proof that all native environment workers are equivalent.
func pureCheckEnvironment() error {
	comm, err := readPureEnvironmentFile("/proc/self/comm", 4096)
	if err != nil {
		return fmt.Errorf("%w: comm unavailable", ErrUnsupportedPureEnvironment)
	}
	if string(comm) == "qq\n" {
		return fmt.Errorf("%w: qq comm changes native comm flags", ErrUnsupportedPureEnvironment)
	}

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%w: executable path unavailable", ErrUnsupportedPureEnvironment)
	}
	if strings.Contains(strings.ToLower(executable), "wrapper.node") {
		return fmt.Errorf("%w: wrapper.node caller path changes native flags", ErrUnsupportedPureEnvironment)
	}

	hostname, err := os.Hostname()
	if err != nil {
		return fmt.Errorf("%w: hostname unavailable", ErrUnsupportedPureEnvironment)
	}
	if len(hostname) == 12 && pureASCIIHex(hostname) {
		return fmt.Errorf("%w: 12-digit hexadecimal hostname changes delayed native reserved bytes", ErrUnsupportedPureEnvironment)
	}

	maps, err := readPureEnvironmentFile("/proc/self/maps", 4<<20)
	if err != nil {
		return fmt.Errorf("%w: maps unavailable or too large", ErrUnsupportedPureEnvironment)
	}
	if pureKnownMapsModifier(string(maps)) {
		return fmt.Errorf("%w: known native maps modifier present", ErrUnsupportedPureEnvironment)
	}
	for _, path := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%w: container marker changes native reserved bytes", ErrUnsupportedPureEnvironment)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("%w: container marker cannot be checked", ErrUnsupportedPureEnvironment)
		}
	}
	cgroup, err := readPureEnvironmentFile("/proc/self/cgroup", 1<<20)
	if err != nil {
		return fmt.Errorf("%w: cgroup unavailable or too large", ErrUnsupportedPureEnvironment)
	}
	lowerCgroup := strings.ToLower(string(cgroup))
	for _, needle := range []string{"docker", "containerd", "kubepods", "podman", "lxc"} {
		if strings.Contains(lowerCgroup, needle) {
			return fmt.Errorf("%w: known container runtime changes native reserved bytes", ErrUnsupportedPureEnvironment)
		}
	}
	return nil
}

func pureKnownMapsModifier(maps string) bool {
	lowerMaps := strings.ToLower(maps)
	// R7-followup identified the native needle as frida-agent, not the broad
	// frida substring (which incorrectly rejects an unrelated friday.so).
	for _, needle := range []string{"frida-agent", "napcat", "napi2native", "bot"} {
		if strings.Contains(lowerMaps, needle) {
			return true
		}
	}
	return false
}

func pureASCIIHex(value string) bool {
	for index := range len(value) {
		character := value[index]
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') && (character < 'A' || character > 'F') {
			return false
		}
	}
	return true
}

func readPureEnvironmentFile(path string, limit int64) ([]byte, error) {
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
		return nil, fmt.Errorf("environment file exceeds %d bytes", limit)
	}
	return data, nil
}
