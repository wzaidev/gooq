//go:build !linux

package signer

import "fmt"

// The recovered production profile is Linux-specific. Fixture constructors
// remain available for offline differential tests on other platforms, but the
// default production constructor must not silently skip environment checks.
func pureCheckEnvironment() error {
	return fmt.Errorf("%w: default OpenPure requires the guarded Linux profile", ErrUnsupportedPureEnvironment)
}
