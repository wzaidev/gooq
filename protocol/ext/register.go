package ext

import (
	"context"
	"time"
)

func init() {
	registrations := []struct {
		family, name string
		service      Registrable
	}{
		{"interaction", "send-poke", SendPoke},
		{"interaction", "send-like", SendLike},
		{"interaction", "set-essence", SetEssence},
		{"reaction", "set-reaction", SetReaction},
		{"reaction", "get-emoji-likes", GetEmojiLikes},
		{"reaction", "fetch-reaction-summary", FetchReactionSummary},
		{"group-admin", "mute-all", MuteAll},
		{"group-admin", "mute-member", MuteMember},
		{"group-admin", "kick-member", KickMember},
		{"group-admin", "kick-members", KickMembers},
		{"group-admin", "leave-group", LeaveGroup},
		{"group-admin", "set-admin", SetAdmin},
		{"group-admin", "set-member-card", SetMemberCard},
		{"group-admin", "set-group-name", SetGroupName},
		{"group-admin", "set-group-remark", SetGroupRemark},
		{"group-admin", "set-special-title", SetSpecialTitle},
		{"group-admin", "set-add-option", SetAddOption},
		{"group-admin", "set-add-request", SetAddRequest},
		{"group-admin", "set-search", SetSearch},
		{"group-admin", "set-member-invite-policy", SetMemberInvitePolicy},
		{"group-admin", "set-new-member-history-visibility", SetNewMemberHistoryVisibility},
		{"group-admin", "set-member-permission", SetMemberPermission},
		{"group-admin", "modify-group-ext-info", ModifyGroupExtInfo},
		{"group-admin", "get-group-ext-info", FetchGroupExtInfo},
		{"group-admin", "get-at-all-remain", GetAtAllRemain},
		{"group-admin", "set-admin-receive-verify", SetAdminReceiveVerify},
		{"group-admin", "get-admin-receive-verify", GetAdminReceiveVerify},
		{"group-admin", "set-admin-permissions", SetAdminPermissions},
		{"group-admin", "get-admin-permissions", GetAdminPermissions},
		{"group-admin", "get-group-category-tags", GetGroupCategoryTags},
		{"group-admin", "add-group-category-tag", AddGroupCategoryTag},
		{"group-admin", "delete-group-category-tag", DeleteGroupCategoryTag},
		{"friend", "set-friend-remark", SetFriendRemark},
		{"friend", "clear-friend-remark", ClearFriendRemark},
		{"friend", "delete-friend", DeleteFriend},
		{"friend", "handle-friend-request", HandleFriendRequest},
		{"friend", "get-doubt-buddy-req", GetDoubtBuddyReq},
		{"friend", "approve-doubt-buddy-req", ApproveDoubtBuddyReq},
		{"friend", "reject-doubt-buddy-req", RejectDoubtBuddyReq},
		{"contacts", "fetch-friend-list-page", FetchFriendListPage},
		{"contacts", "fetch-group-list", FetchGroupList},
		{"contacts", "fetch-group-detail", FetchGroupDetail},
		{"contacts", "fetch-group-member-list-page", FetchGroupMemberListPage},
		{"contacts", "fetch-user-profile", FetchUserProfile},
		{"contacts", "fetch-user-profile-by-uid", FetchUserProfileByUid},
		{"contacts", "fetch-group-requests", FetchGroupRequests},
		{"contacts", "fetch-group-requests-by-uid", FetchGroupRequestsByUid},
		{"contacts", "fetch-robot-uin-ranges", FetchRobotUinRanges},
		{"contacts", "fetch-download-rkeys", FetchDownloadRkeys},
		{"contacts", "get-group-share-link", GetGroupShareLink},
		{"contacts", "get-group-recommend-ark", GetGroupRecommendArk},
		{"contacts", "get-buddy-recommend-ark", GetBuddyRecommendArk},
		{"contacts", "set-friend-category", SetFriendCategory},
		{"contacts", "send-tuwen-ark", SendTuwenArk},
		{"profile", "set-input-status", SetInputStatus},
		{"profile", "set-profile", SetProfile},
		{"profile", "set-self-long-nick", SetSelfLongNick},
		{"profile", "get-like", GetLike},
		{"sys-faces", "fetch-sys-faces", FetchSysFaces},
		{"sys-faces", "fetch-sys-face", FetchSysFace},
		{"misc", "click-inline-keyboard-button", ClickInlineKeyboardButton},
		{"misc", "image-ocr", ImageOcr},
		{"misc", "request-decrypt-key", RequestDbKey},
		{"misc", "send-group-sign", SendGroupSign},
		{"misc", "translate-en-to-zh", TranslateEnToZh},
		{"extras", "get-stranger-status", GetStrangerStatus},
		{"extras", "fetch-ai-voice-list", FetchAiVoiceList},
		{"extras", "fetch-ai-voice", FetchAiVoice},
		{"extras", "get-group-todo-list", GetGroupTodoList},
		{"extras", "group-todo", GroupTodo},
		{"custom-face", "fetch-custom-face-detail", FetchCustomFaceDetail},
		{"custom-face", "modify-custom-face", ModifyCustomFace},
		{"custom-face", "move-custom-face", MoveCustomFace},
		{"custom-face", "order-custom-face", OrderCustomFace},
		{"highway", "ntv2-upload-request", Ntv2UploadRequest},
	}
	for _, registration := range registrations {
		DefaultRegistry.MustRegister(registration.family, registration.name, registration.service)
	}

	mustRegisterRaw := func(entry Entry) {
		if err := DefaultRegistry.RegisterEntry(entry); err != nil {
			panic(err)
		}
	}
	mustRegisterRaw(NewEntry("profile", "get-unidirectional-friend-list",
		func(_ context.Context, deps *Context, _ NoInput) (BuiltOidbRequest, error) {
			body, err := BuildGetUnidirectionalFriendList(deps)
			return BuiltOidbRequest{WireName: UnidirectionalFriendListWireName, Bytes: body, Command: 0xe17}, err
		},
		func(ctx context.Context, deps *Context, _ NoInput, timeout ...time.Duration) ([]UnidirectionalFriendEntry, error) {
			return InvokeGetUnidirectionalFriendList(ctx, deps, timeout...)
		}))
	mustRegisterRaw(NewEntry("custom-face", "fetch-custom-face-list",
		func(_ context.Context, _ *Context, p FetchCustomFaceListParams) (BuiltOidbRequest, error) {
			body, err := BuildFetchCustomFaceList(p)
			return BuiltOidbRequest{WireName: FaceroamService, Bytes: body}, err
		}, InvokeFetchCustomFaceList))
	mustRegisterRaw(NewEntry("custom-face", "delete-custom-face",
		func(_ context.Context, _ *Context, p DeleteCustomFaceParams) (BuiltOidbRequest, error) {
			body, err := BuildDeleteCustomFace(p)
			return BuiltOidbRequest{WireName: FaceroamService, Bytes: body}, err
		},
		func(ctx context.Context, deps *Context, p DeleteCustomFaceParams, timeout ...time.Duration) (NoOutput, error) {
			return NoOutput{}, InvokeDeleteCustomFace(ctx, deps, p, timeout...)
		}))
	mustRegisterRaw(NewEntry("custom-face", "add-custom-face",
		func(_ context.Context, _ *Context, p AddCustomFaceParams) (BuiltOidbRequest, error) {
			body, _, err := BuildBDHExpressionRoamRequest(p.UIN, p.ImageBytes)
			return BuiltOidbRequest{WireName: BDHExpressionRoamService, Bytes: body}, err
		}, InvokeAddCustomFace))
}
