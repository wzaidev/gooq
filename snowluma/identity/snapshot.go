package identity

import (
	"encoding/json"
	"fmt"
	"sort"
)

type snapshotPair struct {
	UID string `json:"uid"`
	UIN uint64 `json:"uin"`
}

type snapshotRoster struct {
	GroupID uint64        `json:"groupId"`
	Members []GroupMember `json:"members"`
}

type diskSnapshot struct {
	Version     int              `json:"version"`
	Mappings    []snapshotPair   `json:"mappings,omitempty"`
	Friends     []Friend         `json:"friends,omitempty"`
	Groups      []Group          `json:"groups,omitempty"`
	Rosters     []snapshotRoster `json:"rosters,omitempty"`
	Profiles    []Profile        `json:"profiles,omitempty"`
	SelfProfile *Profile         `json:"selfProfile,omitempty"`
}

func (s *Service) snapshotLocked() diskSnapshot {
	snapshot := diskSnapshot{
		Version:  SnapshotVersion,
		Mappings: make([]snapshotPair, 0, len(s.uinByUID)),
		Friends:  make([]Friend, 0, len(s.friends)),
		Groups:   make([]Group, 0, len(s.groups)),
		Rosters:  make([]snapshotRoster, 0, len(s.members)),
		Profiles: make([]Profile, 0, len(s.profiles)),
	}
	for uid, uin := range s.uinByUID {
		snapshot.Mappings = append(snapshot.Mappings, snapshotPair{UID: uid, UIN: uin})
	}
	sort.Slice(snapshot.Mappings, func(i, j int) bool {
		return snapshot.Mappings[i].UID < snapshot.Mappings[j].UID
	})
	for _, friend := range s.friends {
		snapshot.Friends = append(snapshot.Friends, friend)
	}
	sort.Slice(snapshot.Friends, func(i, j int) bool {
		return snapshot.Friends[i].UIN < snapshot.Friends[j].UIN
	})
	for _, group := range s.groups {
		snapshot.Groups = append(snapshot.Groups, group)
	}
	sort.Slice(snapshot.Groups, func(i, j int) bool {
		return snapshot.Groups[i].GroupID < snapshot.Groups[j].GroupID
	})
	groupIDs := make([]uint64, 0, len(s.members))
	for groupID := range s.members {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Slice(groupIDs, func(i, j int) bool { return groupIDs[i] < groupIDs[j] })
	for _, groupID := range groupIDs {
		roster := snapshotRoster{GroupID: groupID, Members: make([]GroupMember, 0, len(s.members[groupID]))}
		for _, member := range s.members[groupID] {
			roster.Members = append(roster.Members, cloneGroupMember(member))
		}
		sort.Slice(roster.Members, func(i, j int) bool {
			return roster.Members[i].UIN < roster.Members[j].UIN
		})
		snapshot.Rosters = append(snapshot.Rosters, roster)
	}
	for _, profile := range s.profiles {
		snapshot.Profiles = append(snapshot.Profiles, profile)
	}
	sort.Slice(snapshot.Profiles, func(i, j int) bool {
		return snapshot.Profiles[i].UIN < snapshot.Profiles[j].UIN
	})
	if s.selfProfile != nil {
		copy := *s.selfProfile
		snapshot.SelfProfile = &copy
	}
	return snapshot
}

func (s *Service) loadSnapshot(data []byte) error {
	var snapshot diskSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("identity: decode JSON snapshot: %w", err)
	}
	if snapshot.Version != SnapshotVersion {
		return fmt.Errorf("identity: unsupported snapshot version %d", snapshot.Version)
	}
	// Load domain records first. The dedicated mapping index is applied last so
	// a newer rebind cannot be overwritten by a stale roster/profile record.
	for _, friend := range snapshot.Friends {
		friend.UID = NormalizeUID(friend.UID)
		if friend.UIN > 0 {
			s.friends[friend.UIN] = friend
		}
		s.rememberPairLocked(friend.UID, friend.UIN)
	}
	for _, group := range snapshot.Groups {
		if group.GroupID > 0 {
			s.groups[group.GroupID] = group
		}
	}
	for _, roster := range snapshot.Rosters {
		if roster.GroupID == 0 {
			continue
		}
		members := make(map[uint64]GroupMember, len(roster.Members))
		for _, member := range roster.Members {
			member.UID = NormalizeUID(member.UID)
			if member.UIN > 0 {
				members[member.UIN] = member
			}
			s.rememberPairLocked(member.UID, member.UIN)
		}
		s.members[roster.GroupID] = members
	}
	for _, profile := range snapshot.Profiles {
		profile.UID = NormalizeUID(profile.UID)
		if profile.UIN > 0 {
			s.profiles[profile.UIN] = profile
		}
		s.rememberPairLocked(profile.UID, profile.UIN)
	}
	for _, pair := range snapshot.Mappings {
		s.rememberPairLocked(pair.UID, pair.UIN)
	}
	if snapshot.SelfProfile != nil {
		profile := *snapshot.SelfProfile
		profile.UID = NormalizeUID(profile.UID)
		s.selfProfile = &profile
	}
	return nil
}
