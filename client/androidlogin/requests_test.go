package androidlogin

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
)

func tlv116Value(client *Client) []byte {
	var out binaryio.Writer
	out.U8(0)
	out.U32(uint32(client.AppInfo.SDKInfo.MiscBitmap))
	out.U32(uint32(client.AppInfo.SDKInfo.SubSigMap))
	out.U8(0)
	return out.Bytes()
}

func TestCaptchaAndFetchSMSRequestByteGolden(t *testing.T) {
	tests := []struct {
		name     string
		command  int16
		state    func(*Client)
		call     func(*Client) error
		body     func(*Client) []byte
		provider []string
		signData []string
	}{
		{
			name: "captcha", command: tlv.LoginCaptchaTicket,
			state: func(client *Client) {
				client.Session.State.TLV104 = []byte{0x10, 0x04}
				client.Session.State.TLV547 = []byte{0x54, 0x47}
			},
			call: func(client *Client) error {
				_, err := client.SubmitCaptchaTicket(context.Background(), "captcha-ticket")
				return err
			},
			body: func(client *Client) []byte {
				return testPack(
					testRecord(0x193, []byte("captcha-ticket")),
					testRecord(0x8, []byte{0, 0, 0, 0, 8, 4, 0, 0}),
					testRecord(0x104, []byte{0x10, 0x04}), testRecord(0x116, tlv116Value(client)),
					testRecord(0x547, []byte{0x54, 0x47}), testRecord(0x544, []byte("energy-810_2")),
					testRecord(0x553, []byte("debug-810_2")),
					testRecord(0x542, []byte{0x4a, 0x04, 0x60, 0x01, 0x78, 0x01, 0x88, 0x01, 0x01}),
				)
			},
			provider: []string{"energy", "debug", "sign"}, signData: []string{"810_2", "810_2"},
		},
		{
			name: "fetch SMS", command: tlv.LoginFetchSMSCode,
			state: func(client *Client) {
				client.Session.State.TLV104 = []byte{0x10, 0x04}
				client.Session.State.TLV174 = []byte{0x17, 0x04}
			},
			call: func(client *Client) error {
				_, err := client.FetchSMSCode(context.Background())
				return err
			},
			body: func(client *Client) []byte {
				return testPack(
					testRecord(0x8, []byte{0, 0, 0, 0, 8, 4, 0, 0}), testRecord(0x104, []byte{0x10, 0x04}),
					testRecord(0x116, tlv116Value(client)), testRecord(0x174, []byte{0x17, 0x04}),
					testRecord(0x17a, []byte{0, 0, 0, 9}), testRecord(0x197, []byte{0}),
					testRecord(0x553, []byte("debug-810_8")),
				)
			},
			provider: []string{"debug", "sign"}, signData: []string{"810_8"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newLoginHarness(t)
			test.state(h.client)
			h.client.random = bytes.NewReader(testSequence(16))
			h.queueLogin(loginInner(test.command, 0))
			if err := test.call(h.client); err != nil {
				t.Fatal(err)
			}
			if len(h.transport.requests) != 1 {
				t.Fatalf("requests = %d", len(h.transport.requests))
			}
			request := h.transport.requests[0]
			if request.Command != commandWtLogin || request.EncryptType != system.EncryptWithEmptyKey || request.SsoReservedMsgType != 32 {
				t.Fatalf("request metadata = %+v", request)
			}
			expectedPlain := append([]byte{byte(test.command >> 8), byte(test.command)}, test.body(h.client)...)
			if got := h.plaintext[test.command]; len(got) != 1 || !bytes.Equal(got[0], expectedPlain) {
				t.Fatalf("request plaintext mismatch\n got %x\nwant %x", got, expectedPlain)
			}
			// TEA deliberately uses fresh transport padding on every call. Decrypt
			// the actual transmitted bytes with the ECDH key captured at the real
			// encryption boundary instead of comparing non-deterministic ciphertext.
			reader := binaryio.NewReader(request.Payload)
			if reader.Byte() != 2 {
				t.Fatal("invalid wtlogin request header")
			}
			_ = reader.U16()
			reader.Skip(25) // request header through retryTime
			reader.Skip(2)  // two encrypt-head version bytes
			reader.Skip(16) // deterministic encrypt-head random
			_ = reader.U16()
			_ = reader.PrefixedBytes(binaryio.U16)
			ciphertext := reader.Bytes(reader.Remaining() - 1)
			if reader.Byte() != 3 || reader.Err() != nil {
				t.Fatal("invalid wtlogin request trailer")
			}
			transmittedPlain, err := tea.Decrypt(ciphertext, h.keys[test.command])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(transmittedPlain, expectedPlain) {
				t.Fatalf("transmitted request mismatch\n got %x\nwant %x", transmittedPlain, expectedPlain)
			}
			if len(h.signer.calls) != len(test.provider) {
				t.Fatalf("provider calls = %+v", h.signer.calls)
			}
			for i, kind := range test.provider {
				if h.signer.calls[i].kind != kind {
					t.Errorf("provider call %d = %s, want %s", i, h.signer.calls[i].kind, kind)
				}
			}
			for i, data := range test.signData {
				if h.signer.calls[i].data != data {
					t.Errorf("provider data %d = %q, want %q", i, h.signer.calls[i].data, data)
				}
			}
			if !bytes.Equal(h.signer.calls[len(h.signer.calls)-1].buffer, request.Payload) {
				t.Fatal("sign provider did not receive the exact transmitted body")
			}
		})
	}
}

func TestTgtgtAndSubmitSMSRequestBodies(t *testing.T) {
	t.Run("Tgtgt", func(t *testing.T) {
		h := newLoginHarness(t)
		h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 0))
		if _, err := h.client.Tgtgt(context.Background()); err != nil {
			t.Fatal(err)
		}
		plaintext := h.plaintext[tlv.LoginAndroidTgtgt]
		if len(plaintext) != 1 {
			t.Fatalf("captured requests = %d", len(plaintext))
		}
		command, tags, values := orderedTags(t, plaintext[0])
		if command != tlv.LoginAndroidTgtgt {
			t.Fatalf("internal command = %x", command)
		}
		requireTags(t, tags, []uint16{
			0x18, 0x1, 0x106, 0x116, 0x100, 0x107, 0x142, 0x144, 0x145, 0x147, 0x154, 0x141,
			0x8, 0x511, 0x187, 0x188, 0x191, 0x177, 0x516, 0x521, 0x525, 0x544, 0x545, 0x548, 0x553,
		})
		if !bytes.Equal(values[0x544], []byte("energy-810_9")) || !bytes.Equal(values[0x553], []byte("debug-810_9")) ||
			!bytes.Equal(values[0x548], []byte{0x54, 0x48}) || !bytes.Equal(values[0x545], []byte("qimei")) ||
			!bytes.Equal(values[0x191], []byte{0x82}) {
			t.Fatalf("Tgtgt values mismatch: %x", values)
		}
		if len(values[0x106]) == 0 || len(values[0x144]) == 0 {
			t.Fatal("password/report TLVs were not really encrypted")
		}
	})

	t.Run("SubmitSMS", func(t *testing.T) {
		h := newLoginHarness(t)
		h.client.Session.State.TLV104 = []byte{0x10, 0x04}
		h.client.Session.State.TLV174 = []byte{0x17, 0x04}
		h.client.random = bytes.NewReader(testSequence(32))
		h.queueLogin(loginInner(tlv.LoginSubmitSMSCode, 0))
		if _, err := h.client.SubmitSMSCode(context.Background(), "123456"); err != nil {
			t.Fatal(err)
		}
		expected := loginRequestPlain(tlv.LoginSubmitSMSCode,
			testRecord(0x8, []byte{0, 0, 0, 0, 8, 4, 0, 0}), testRecord(0x104, []byte{0x10, 0x04}),
			testRecord(0x116, tlv116Value(h.client)), testRecord(0x174, []byte{0x17, 0x04}),
			testRecord(0x17c, []byte{0, 6, '1', '2', '3', '4', '5', '6'}), testRecord(0x401, testSequence(16)),
			testRecord(0x198, []byte{0}), testRecord(0x544, []byte("energy-810_7")), testRecord(0x553, []byte("debug-810_7")),
		)
		got := h.plaintext[tlv.LoginSubmitSMSCode]
		if len(got) != 1 || !bytes.Equal(got[0], expected) {
			t.Fatalf("SubmitSMS plaintext mismatch\n got %x\nwant %x", got, expected)
		}
		command, tags, _ := orderedTags(t, got[0])
		if command != tlv.LoginSubmitSMSCode {
			t.Fatal("wrong internal command")
		}
		requireTags(t, tags, []uint16{0x8, 0x104, 0x116, 0x174, 0x17c, 0x401, 0x198, 0x544, 0x553})
	})
}

func TestLoginProviderParameters(t *testing.T) {
	h := newLoginHarness(t)
	h.queueLogin(loginInner(tlv.LoginAndroidTgtgt, 0))
	if _, err := h.client.Tgtgt(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, call := range h.signer.calls {
		if call.uin != h.client.Session.UIN || call.guid != "000102030405060708090a0b0c0d0e0f" ||
			call.version != "pt" || call.qua != "qua" || (call.kind == "energy" && call.ver != "sdk") {
			t.Errorf("provider call %d has wrong parameters: %+v", i, call)
		}
	}
	if got := h.signer.calls[len(h.signer.calls)-1].command; got != commandWtLogin {
		t.Fatalf("sign command = %q", got)
	}
	if got := fmt.Sprint(h.signer.calls[0].data, h.signer.calls[1].data); got != "810_9810_9" {
		t.Fatalf("energy/debug data = %s", got)
	}
}
