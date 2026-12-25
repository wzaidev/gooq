package client

import "github.com/wzaidev/gooq/protocol/system"

// RawPackets returns the shared no-replay raw SSO packet flow. Subscribers
// receive outgoing requests, matched responses and unmatched server pushes with
// independent bounded (DROP_OLDEST) queues.
func (c *PCClient) RawPackets() *system.RawPacketFlow {
	if c == nil {
		return nil
	}
	return c.rawPacketFlow
}

func (c *PCClient) publishRawPacket(packet system.RawSsoPacket) {
	if c == nil || c.rawPacketFlow == nil {
		return
	}
	c.rawPacketFlow.Publish(packet)
}

func rawPacketMatchesCommand(packet system.RawSsoPacket, command string) bool {
	return system.RawPacketCommand(packet) == command
}

func rawPacketIsPush(packet system.RawSsoPacket) bool {
	switch packet.(type) {
	case system.RawSsoPush, *system.RawSsoPush:
		return true
	default:
		return false
	}
}

// SubscribePackets subscribes to raw SSO packets. With no command argument all
// packets are delivered; with one argument only packets whose command matches
// are delivered. More than one command argument produces an empty subscription.
func (c *PCClient) SubscribePackets(command ...string) *system.RawPacketSubscription {
	var flow *system.RawPacketFlow
	if c != nil {
		flow = c.rawPacketFlow
	}
	switch len(command) {
	case 0:
		return flow.Subscribe()
	case 1:
		return flow.SubscribeFiltered(system.DefaultRawPacketBuffer, func(packet system.RawSsoPacket) bool {
			return rawPacketMatchesCommand(packet, command[0])
		})
	default:
		return flow.SubscribeFiltered(1, func(system.RawSsoPacket) bool { return false })
	}
}

// SubscribePushes subscribes to server pushes (excluding outgoing requests and
// matched responses). With no command argument all pushes are delivered; with
// one argument only pushes whose command matches are delivered. More than one
// command argument produces an empty subscription.
func (c *PCClient) SubscribePushes(command ...string) *system.RawPacketSubscription {
	var flow *system.RawPacketFlow
	if c != nil {
		flow = c.rawPacketFlow
	}
	switch len(command) {
	case 0:
		return flow.SubscribeFiltered(system.DefaultRawPacketBuffer, rawPacketIsPush)
	case 1:
		return flow.SubscribeFiltered(system.DefaultRawPacketBuffer, func(packet system.RawSsoPacket) bool {
			return rawPacketIsPush(packet) && rawPacketMatchesCommand(packet, command[0])
		})
	default:
		return flow.SubscribeFiltered(1, func(system.RawSsoPacket) bool { return false })
	}
}
