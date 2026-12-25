package identity

// RememberGroupMemberIdentity observes an actor mentioned by a group event.
// The group hint is deliberately not a roster mutation: only the UID/UIN pair
// is authoritative here.
func (s *Service) RememberGroupMemberIdentity(groupID uint64, observation Observation) error {
	observation.GroupID = groupID
	observation.Source = "group_member"
	return s.observe("group member identity", func() {
		s.rememberPairLocked(observation.UID, observation.UIN)
	})
}

// UpdateGroupMember patches an existing group's roster entry. As in SnowLuma,
// an unknown group is a no-op; callers must not use a message-side patch to
// invent membership in a group that is not in the roster.
func (s *Service) UpdateGroupMember(groupID uint64, member GroupMember) error {
	member = cloneGroupMember(member)
	member.UID = NormalizeUID(member.UID)
	return s.observe("group member update", func() {
		if _, exists := s.groups[groupID]; !exists || member.UIN == 0 {
			return
		}
		roster := s.members[groupID]
		if roster == nil {
			roster = make(map[uint64]GroupMember)
			s.members[groupID] = roster
		}
		roster[member.UIN] = member
		s.rememberPairLocked(member.UID, member.UIN)
	})
}

// RememberGroupMemberJoined applies the live join observation immediately.
// Missing UINs, unknown groups and existing members are left untouched. Role
// and card metadata that was not present on the push is not fabricated.
func (s *Service) RememberGroupMemberJoined(groupID uint64, observation Observation) error {
	uid := NormalizeUID(observation.UID)
	uin := observation.UIN
	return s.observe("group member joined", func() {
		if uin == 0 {
			return
		}
		if _, exists := s.groups[groupID]; !exists {
			return
		}
		roster := s.members[groupID]
		if roster == nil {
			roster = make(map[uint64]GroupMember)
			s.members[groupID] = roster
		}
		if _, exists := roster[uin]; exists {
			return
		}
		s.rememberPairLocked(uid, uin)
		roster[uin] = GroupMember{UID: uid, UIN: uin, Role: "member"}
	})
}

// MarkGroupMemberInactive removes a live roster entry while retaining the
// global UID/UIN observation for later request and message translation.
func (s *Service) MarkGroupMemberInactive(groupID uint64, observation Observation) error {
	uid := NormalizeUID(observation.UID)
	uin := observation.UIN
	return s.observe("group member inactive", func() {
		roster := s.members[groupID]
		if roster == nil {
			return
		}
		if uin > 0 {
			delete(roster, uin)
			return
		}
		if uid == "" {
			return
		}
		for memberUIN, member := range roster {
			if NormalizeUID(member.UID) == uid {
				delete(roster, memberUIN)
				return
			}
		}
	})
}
