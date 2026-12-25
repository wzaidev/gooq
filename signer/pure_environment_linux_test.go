//go:build linux

package signer

import "testing"

func TestPureKnownMapsModifierUsesObservedNeedles(t *testing.T) {
	for _, test := range []struct {
		name string
		maps string
		want bool
	}{
		{"frida_agent", "/tmp/frida-agent.so", true},
		{"frida_agent_case", "/tmp/FRIDA-AGENT.so", true},
		{"friday_not_frida_agent", "/tmp/friday.so", false},
		{"napcat", "/tmp/napcat.so", true},
		{"napi2native", "/tmp/napi2native.so", true},
		{"bot", "/tmp/libresearchbot.so", true},
		{"wrapper_alone_not_a_proven_modifier", "/tmp/wrapper.node", false},
		{"liteloader_alone_not_a_proven_modifier", "/tmp/liteloader.so", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := pureKnownMapsModifier(test.maps); got != test.want {
				t.Fatalf("pureKnownMapsModifier(%q) = %v, want %v", test.maps, got, test.want)
			}
		})
	}
}
