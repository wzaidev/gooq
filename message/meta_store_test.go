package message

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMetaStorePersistsReloadsAndResolves(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	path := filepath.Join(t.TempDir(), "nested", "msg-store.json")
	store, err := OpenMetaStore(MetaStoreOptions{
		FilePath: path, Now: func() time.Time { return now }, FlushDebounce: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	group, ok := store.Record(MessageMeta{
		MsgID: "2_10001_55", ChatType: MetaChatGroup, GroupUIN: 10001,
		MsgSeq: 55, ClientSeq: 7, Random: 123456, Timestamp: now.Unix(),
	})
	if !ok || group.MsgID != "2_10001_55" {
		t.Fatalf("group record = %+v, %v", group, ok)
	}
	friend, ok := store.Record(MessageMeta{
		MsgID: "1_u_friend_abc_9", ChatType: MetaChatFriend, PeerUIN: 20002,
		PeerUID: "u_friend_abc", MsgSeq: 9, ClientSeq: 11, Random: 654321, Timestamp: now.Unix(),
	})
	if !ok || friend.Timestamp != now.Unix() {
		t.Fatalf("friend record = %+v, %v", friend, ok)
	}
	if got, ok := store.ResolveMsgIDBySeq(MetaChatGroup, "10001", 55); !ok || got != "2_10001_55" {
		t.Fatalf("group resolve = %q, %v", got, ok)
	}
	if got, ok := store.ResolveMsgIDBySeq(MetaChatFriend, "u_friend_abc", 9); !ok || got != "1_u_friend_abc_9" {
		t.Fatalf("friend resolve = %q, %v", got, ok)
	}
	if _, ok := store.ResolveMsgIDBySeq(MetaChatGroup, "10001", 999); ok {
		t.Fatal("unknown sequence resolved")
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o, want 600", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "msg-store.json" {
		t.Fatalf("leftover temp files: %v", entries)
	}

	reloaded, err := OpenMetaStore(MetaStoreOptions{
		FilePath: path, Now: func() time.Time { return now }, FlushDebounce: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Len() != 2 {
		t.Fatalf("reloaded len = %d", reloaded.Len())
	}
	if got, ok := reloaded.Get("2_10001_55"); !ok || got.GroupUIN != 10001 || got.MsgSeq != 55 {
		t.Fatalf("reloaded group = %+v, %v", got, ok)
	}
	if got, ok := reloaded.ResolveMsgIDBySeq(MetaChatFriend, "u_friend_abc", 9); !ok || got != "1_u_friend_abc_9" {
		t.Fatalf("reloaded resolve = %q, %v", got, ok)
	}
	if err := reloaded.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMetaStoreEvictsOldestAndProtectsReverseIndex(t *testing.T) {
	store := NewMetaStore(MetaStoreOptions{MaxEntries: 3})
	record := func(id string, seq int64) {
		t.Helper()
		if _, ok := store.Record(MessageMeta{MsgID: id, ChatType: MetaChatGroup, GroupUIN: 10001, MsgSeq: seq, Timestamp: 1}); !ok {
			t.Fatalf("record %s rejected", id)
		}
	}
	record("a", 1)
	record("b", 2)
	record("a", 3) // updates insertion order
	record("c", 4)
	record("d", 5) // evicts b, the oldest insertion
	if _, ok := store.Get("b"); ok {
		t.Fatal("oldest entry b was not evicted")
	}
	if store.Len() != 3 {
		t.Fatalf("len = %d, want 3", store.Len())
	}
	if _, ok := store.ResolveMsgIDBySeq(MetaChatGroup, "10001", 2); ok {
		t.Fatal("evicted sequence still resolved")
	}
	if got, ok := store.ResolveMsgIDBySeq(MetaChatGroup, "10001", 3); !ok || got != "a" {
		t.Fatalf("updated sequence resolved to %q, %v", got, ok)
	}

	owned := NewMetaStore(MetaStoreOptions{MaxEntries: 2})
	owned.Record(MessageMeta{MsgID: "first", ChatType: MetaChatGroup, GroupUIN: 7, MsgSeq: 1})
	owned.Record(MessageMeta{MsgID: "owner", ChatType: MetaChatGroup, GroupUIN: 7, MsgSeq: 1})
	owned.Record(MessageMeta{MsgID: "other", ChatType: MetaChatGroup, GroupUIN: 7, MsgSeq: 2})
	if got, ok := owned.ResolveMsgIDBySeq(MetaChatGroup, "7", 1); !ok || got != "owner" {
		t.Fatalf("reverse index ownership = %q, %v", got, ok)
	}
}

func TestMetaStoreRetainPrunesSecondsAndMilliseconds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := NewMetaStore(MetaStoreOptions{Retain: time.Hour, Now: func() time.Time { return now }})
	store.Record(MessageMeta{MsgID: "old", ChatType: MetaChatFriend, PeerUID: "u1", MsgSeq: 1, Timestamp: now.Add(-2 * time.Hour).Unix()})
	store.Record(MessageMeta{MsgID: "new", ChatType: MetaChatFriend, PeerUID: "u2", MsgSeq: 2, Timestamp: now.Unix() * 1000})
	if _, ok := store.Get("old"); ok {
		t.Fatal("expired entry returned")
	}
	if got, ok := store.Get("new"); !ok || got.MsgID != "new" {
		t.Fatalf("fresh entry = %+v, %v", got, ok)
	}
	if _, ok := store.ResolveMsgIDBySeq(MetaChatFriend, "u1", 1); ok {
		t.Fatal("expired reverse entry resolved")
	}
	store.Record(MessageMeta{MsgID: "newer-old", ChatType: MetaChatFriend, PeerUID: "u3", MsgSeq: 3, Timestamp: now.Add(-90 * time.Minute).Unix()})
	if pruned := store.Prune(time.Time{}); pruned != 1 {
		t.Fatalf("pruned = %d, want 1", pruned)
	}
}

func TestMetaStoreRecordIncomingAndDebouncedFlush(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	path := filepath.Join(t.TempDir(), "msg-store.json")
	store := NewMetaStore(MetaStoreOptions{
		FilePath: path, FlushDebounce: 5 * time.Millisecond, Now: func() time.Time { return now },
	})
	friendMeta, ok := store.RecordIncomingMessage(&BotIncomingMessage{
		Scene: MessageSceneFriend, PeerUIN: 20002, PeerUID: "u_friend", Sequence: 9,
		ClientSequence: 11, Random: 7, Timestamp: now.Unix(),
	})
	if !ok || friendMeta.MsgID != "1_u_friend_9" || friendMeta.ChatType != MetaChatFriend {
		t.Fatalf("friend incoming = %+v, %v", friendMeta, ok)
	}
	groupMeta, ok := store.RecordIncomingMessage(&BotIncomingMessage{
		Scene: MessageSceneGroup, PeerUIN: 10001, PeerUID: "10001", Sequence: 55,
		MessageUID: 987654321, Timestamp: now.Unix(),
	})
	if !ok || groupMeta.MsgID != "987654321" || groupMeta.GroupUIN != 10001 || groupMeta.PeerUID != "" {
		t.Fatalf("group incoming = %+v, %v", groupMeta, ok)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("debounced flush did not write store")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	loaded, err := OpenMetaStore(MetaStoreOptions{FilePath: path, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Len() != 2 {
		t.Fatalf("loaded len = %d", loaded.Len())
	}
}

func TestOpenMetaStoreMissingAndCorruptFiles(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenMetaStore(MetaStoreOptions{FilePath: filepath.Join(dir, "missing.json")})
	if err != nil || store.Len() != 0 {
		t.Fatalf("missing file store=%v err=%v", store, err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"version":2,"entries":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMetaStore(MetaStoreOptions{FilePath: bad}); err == nil {
		t.Fatal("unsupported schema accepted")
	}
	if err := os.WriteFile(bad, []byte(`not-json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMetaStore(MetaStoreOptions{FilePath: bad}); err == nil {
		t.Fatal("malformed JSON accepted")
	}
}
