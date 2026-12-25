package ext

import (
	"context"
	"testing"
)

func TestContextCompatibilityAliasAndNilDispatcher(t *testing.T) {
	deps := contractDeps(successfulSender())
	deps.ResolveUID = func(_ context.Context, uin uint64, groupID *uint64) (string, error) {
		if uin != 42 || groupID == nil || *groupID != 7 {
			t.Fatalf("ResolveUID(%d, %v)", uin, groupID)
		}
		return "u_42", nil
	}
	uid, err := deps.ResolveUserUid(context.Background(), 42, 7)
	if err != nil || uid != "u_42" {
		t.Errorf("uid=%q err=%v", uid, err)
	}

	dispatcherDeps := NewDispatcherContext(nil)
	_, err = dispatcherDeps.SendRawPacket(context.Background(), "test", nil)
	checkContractError(t, err, "ext: nil dispatcher")
}
