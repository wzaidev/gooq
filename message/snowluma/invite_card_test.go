package snowluma

import "testing"

func TestParseGroupInviteCard(t *testing.T) {
	card, found, err := ParseGroupInviteCard(`{"app":"com.tencent.qun.invite","meta":{"news":{"jumpUrl":"mqqapi://group/invite_join?groupcode=12345&msgseq=777"}}}`)
	if err != nil || !found || card.GroupUIN != 12345 || card.Sequence != 777 {
		t.Fatalf("card = %#v, found=%v, err=%v", card, found, err)
	}
	card, found, err = ParseGroupInviteCard(`{"app":"com.tencent.tuwen.lua","meta":{"news":{"jumpUrl":"mqqapi://group/invite_join?groupcode=0x10&msgseq=1e3"}}}`)
	if err != nil || !found || card.GroupUIN != 16 || card.Sequence != 1000 {
		t.Fatalf("numeric card = %#v, found=%v, err=%v", card, found, err)
	}
}

func TestParseGroupInviteCardRejectsOnlyRecognizedInvalidTuple(t *testing.T) {
	for _, text := range []string{
		`{"app":"other","meta":{"news":{"jumpUrl":"mqqapi://group/invite_join"}}}`,
		`{"app":"com.tencent.qun.invite","meta":{"news":{"jumpUrl":"https://group/invite_join"}}}`,
		`[]`,
	} {
		if _, found, err := ParseGroupInviteCard(text); err != nil || found {
			t.Fatalf("non-card %s = found %v, err %v", text, found, err)
		}
	}
	if _, _, err := ParseGroupInviteCard(`{"app":"com.tencent.qun.invite","meta":{"news":{"jumpUrl":"mqqapi://group/invite_join?groupcode=0&msgseq=1"}}}`); err == nil {
		t.Fatal("recognized invite with an invalid tuple was accepted")
	}
	if _, _, err := ParseGroupInviteCard(`{`); err == nil {
		t.Fatal("malformed JSON was hidden")
	}
}
