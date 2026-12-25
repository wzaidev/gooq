package group

import (
	"context"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
)

func CallFetchGroups(ctx context.Context, dispatcher *service.Dispatcher, timeout ...time.Duration) ([]GroupData, error) {
	return service.CallNoInput(ctx, dispatcher, FetchGroups, timeout...)
}

func CallFetchGroupMembers(ctx context.Context, dispatcher *service.Dispatcher, input FetchGroupMembersInput, timeout ...time.Duration) (FetchGroupMembersResult, error) {
	return service.Call(ctx, dispatcher, FetchGroupMembers, input, timeout...)
}

// CallFetchAllGroupMembers implements SystemOps.fetchGroupMembers pagination.
// It continues for every non-nil cookie, including the first present empty
// cookie. The optional timeout covers the complete operation, not each page.
func CallFetchAllGroupMembers(ctx context.Context, dispatcher *service.Dispatcher, groupUin int64, timeout ...time.Duration) ([]GroupMemberData, error) {
	operationCtx, cancel, err := beginPagination(ctx, timeout)
	if err != nil {
		return nil, err
	}
	defer cancel()

	const operation = "group.FetchGroupMembers"
	var cookie []byte
	members := []GroupMemberData{}
	seenCookies := make(map[string]struct{})
	pages := 0
	for {
		if operationCtx.Err() != nil {
			return nil, paginationContextError(operationCtx, operation, pages)
		}
		if pages >= maxPaginationPages {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationPageLimit}
		}
		page, err := CallFetchGroupMembers(operationCtx, dispatcher, FetchGroupMembersInput{
			GroupUin: groupUin,
			Cookie:   cookie,
		}, timeout...)
		if err != nil {
			if operationCtx.Err() != nil {
				return nil, paginationContextError(operationCtx, operation, pages)
			}
			return nil, err
		}
		pages++
		members = append(members, page.MemberDataList...)
		cookie = page.Cookie
		if cookie == nil {
			return members, nil
		}
		key := string(cookie)
		if _, repeated := seenCookies[key]; repeated {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationRepeatedCursor}
		}
		seenCookies[key] = struct{}{}
	}
}

func CallFetchGroupExtraInfo(ctx context.Context, dispatcher *service.Dispatcher, input FetchGroupExtraInfoInput, timeout ...time.Duration) (FetchGroupExtraInfoResult, error) {
	return service.Call(ctx, dispatcher, FetchGroupExtraInfo, input, timeout...)
}

func CallFetchGroupNotifications(ctx context.Context, dispatcher *service.Dispatcher, input FetchGroupNotificationsInput, isFiltered bool, timeout ...time.Duration) (FetchGroupNotificationsResult, error) {
	if isFiltered {
		return service.Call(ctx, dispatcher, FetchGroupNotificationsFiltered, input, timeout...)
	}
	return service.Call(ctx, dispatcher, FetchGroupNotificationsNormal, input, timeout...)
}

func CallFetchGroupMessageReactionUsers(ctx context.Context, dispatcher *service.Dispatcher, input FetchGroupMessageReactionUsersInput, timeout ...time.Duration) (FetchGroupMessageReactionUsersResult, error) {
	return service.Call(ctx, dispatcher, FetchGroupMessageReactionUsers, input, timeout...)
}

// CallFetchAllGroupMessageReactionUsers implements GroupOps pagination and UIN
// de-duplication. As in GroupOps, input.Cookie is ignored and paging starts at
// nil; paging stops at isEnd or an empty cookie. Repeated non-empty cookies are
// errors. The optional timeout covers the complete operation, not each page.
func CallFetchAllGroupMessageReactionUsers(ctx context.Context, dispatcher *service.Dispatcher, input FetchGroupMessageReactionUsersInput, timeout ...time.Duration) ([]GroupMessageReactionUser, error) {
	operationCtx, cancel, err := beginPagination(ctx, timeout)
	if err != nil {
		return nil, err
	}
	defer cancel()

	const operation = "group.FetchGroupMessageReactionUsers"
	input.Cookie = nil
	users := []GroupMessageReactionUser{}
	seenUins := make(map[int64]struct{})
	seenCookies := make(map[string]struct{})
	pages := 0
	for {
		if operationCtx.Err() != nil {
			return nil, paginationContextError(operationCtx, operation, pages)
		}
		if pages >= maxPaginationPages {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationPageLimit}
		}
		page, err := CallFetchGroupMessageReactionUsers(operationCtx, dispatcher, input, timeout...)
		if err != nil {
			if operationCtx.Err() != nil {
				return nil, paginationContextError(operationCtx, operation, pages)
			}
			return nil, err
		}
		pages++
		for _, user := range page.Users {
			if _, seen := seenUins[user.Uin]; seen {
				continue
			}
			seenUins[user.Uin] = struct{}{}
			users = append(users, user)
		}
		nextCookie := page.Cookie
		if page.IsEnd || nextCookie == nil {
			return users, nil
		}
		if _, repeated := seenCookies[*nextCookie]; repeated {
			return nil, &PaginationError{Operation: operation, Pages: pages, Reason: paginationRepeatedCursor}
		}
		seenCookies[*nextCookie] = struct{}{}
		input.Cookie = nextCookie
	}
}

func CallSendGroupNudge(ctx context.Context, dispatcher *service.Dispatcher, input SendGroupNudgeInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SendGroupNudge, input, timeout...)
}

func CallSetGroupEssenceMessage(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupEssenceMessageInput, isSet bool, timeout ...time.Duration) error {
	if isSet {
		return service.CallNoOutput(ctx, dispatcher, SetGroupEssenceMessageSet, input, timeout...)
	}
	return service.CallNoOutput(ctx, dispatcher, SetGroupEssenceMessageUnset, input, timeout...)
}

func CallSetGroupMessageReaction(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupMessageReactionInput, isAdd bool, timeout ...time.Duration) error {
	if isAdd {
		return service.CallNoOutput(ctx, dispatcher, SetGroupMessageReactionAdd, input, timeout...)
	}
	return service.CallNoOutput(ctx, dispatcher, SetGroupMessageReactionRemove, input, timeout...)
}

func CallSetGroupName(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupNameInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetGroupName, input, timeout...)
}

func CallSetGroupRequest(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupRequestInput, isFiltered bool, timeout ...time.Duration) error {
	if isFiltered {
		return service.CallNoOutput(ctx, dispatcher, SetGroupRequestFiltered, input, timeout...)
	}
	return service.CallNoOutput(ctx, dispatcher, SetGroupRequestNormal, input, timeout...)
}

// CallSetGroupRequestDecision applies GroupOps' boolean-to-protocol conversion:
// true becomes accept=1 and false becomes accept=2.
func CallSetGroupRequestDecision(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupRequestInput, accept, isFiltered bool, timeout ...time.Duration) error {
	if accept {
		input.Accept = 1
	} else {
		input.Accept = 2
	}
	return CallSetGroupRequest(ctx, dispatcher, input, isFiltered, timeout...)
}

func CallSetGroupWholeMute(ctx context.Context, dispatcher *service.Dispatcher, input SetGroupWholeMuteInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetGroupWholeMute, input, timeout...)
}

func CallSetMemberAdmin(ctx context.Context, dispatcher *service.Dispatcher, input SetMemberAdminInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetMemberAdmin, input, timeout...)
}

func CallSetMemberCard(ctx context.Context, dispatcher *service.Dispatcher, input SetMemberCardInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetMemberCard, input, timeout...)
}

func CallSetMemberMute(ctx context.Context, dispatcher *service.Dispatcher, input SetMemberMuteInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetMemberMute, input, timeout...)
}

func CallSetMemberTitle(ctx context.Context, dispatcher *service.Dispatcher, input SetMemberTitleInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetMemberTitle, input, timeout...)
}

func CallQuitGroup(ctx context.Context, dispatcher *service.Dispatcher, input QuitGroupInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, QuitGroup, input, timeout...)
}

func CallKickMember(ctx context.Context, dispatcher *service.Dispatcher, input KickMemberInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, KickMember, input, timeout...)
}
