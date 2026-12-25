package androidlogin

import (
	"bytes"
	"reflect"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/protocol/tlv"
)

func TestPasswordTicketCommitRetainsFieldsBeforeLaterParseFailure(t *testing.T) {
	h := newLoginHarness(t)
	var malformedPSKey binaryio.Writer
	malformedPSKey.U16(2)
	_ = malformedPSKey.WriteString("first.example", binaryio.U16)
	_ = malformedPSKey.WriteString("first-key", binaryio.U16)
	_ = malformedPSKey.WriteString("pt4-token", binaryio.U16)
	malformedPSKey.U16(8)
	_, _ = malformedPSKey.Write([]byte("x"))

	var internal tlv.TlvBuilder
	internal.Add(0x103, []byte("new-st-web"))
	internal.Add(0x143, []byte("new-d2"))
	internal.Add(0x512, malformedPSKey.Bytes())
	plain, err := internal.Build()
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := tea.Encrypt(plain, h.client.Session.WLoginSigs.TGTGTKey)
	if err != nil {
		t.Fatal(err)
	}
	oldUID := h.client.Session.UID
	err = h.client.commitPasswordTickets(Response{TLV: map[uint16][]byte{0x119: encrypted}})
	if err == nil {
		t.Fatal("malformed second PSKey entry unexpectedly succeeded")
	}
	if !bytes.Equal(h.client.Session.WLoginSigs.STWeb, []byte("new-st-web")) || !bytes.Equal(h.client.Session.WLoginSigs.D2, []byte("new-d2")) {
		t.Fatal("earlier tickets were rolled back instead of retaining Acidify's incremental commit")
	}
	if want := map[string]string{"first.example": "first-key"}; !reflect.DeepEqual(h.client.Session.WLoginSigs.PSKey, want) {
		t.Fatalf("partial PSKey = %#v, want %#v", h.client.Session.WLoginSigs.PSKey, want)
	}
	if h.client.Session.UID != oldUID {
		t.Fatalf("UID changed despite not reaching TLV543: %q", h.client.Session.UID)
	}
}
