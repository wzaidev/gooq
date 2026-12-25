package tlv

import (
	binaryio "github.com/wzaidev/gooq/binary"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// TlvQRCodeParams contains the app/device fields used by QR-code login.
type TlvQRCodeParams struct {
	AppID       int32
	SubAppID    int32
	MainSigMap  int32
	SSOVersion  int32
	OS          string
	PackageName string
	PTVersion   string
	GUID        []byte
	DeviceName  string
}

// TlvQRCode builds the QR-code TLV set from TlvQRCode.kt.
type TlvQRCode struct {
	TlvBuilder
	params TlvQRCodeParams
}

func NewTlvQRCode(params TlvQRCodeParams) *TlvQRCode {
	return &TlvQRCode{params: params}
}

func (b *TlvQRCode) Tlv11(unusualSig []byte) { b.Add(0x11, unusualSig) }

func (b *TlvQRCode) Tlv16() {
	b.writeTlv(0x16, func(w *binaryio.Writer) error {
		w.U32(0)
		w.I32(b.params.AppID)
		w.I32(b.params.SubAppID)
		_, _ = w.Write(b.params.GUID)
		if err := writeString(w, b.params.PackageName, binaryio.U16); err != nil {
			return err
		}
		if err := writeString(w, b.params.PTVersion, binaryio.U16); err != nil {
			return err
		}
		return writeString(w, b.params.PackageName, binaryio.U16)
	})
}

func (b *TlvQRCode) Tlv1b() {
	b.writeTlv(0x1b, func(w *binaryio.Writer) error {
		w.U32(0)  // micro
		w.U32(0)  // version
		w.U32(3)  // size
		w.U32(4)  // margin
		w.U32(72) // dpi
		w.U32(2)  // eclevel
		w.U32(2)  // hint
		w.U16(0)  // unknown
		return nil
	})
}

func (b *TlvQRCode) Tlv1d() {
	b.writeTlv(0x1d, func(w *binaryio.Writer) error {
		w.U8(1)
		w.I32(b.params.MainSigMap) // misc bitmap
		w.U32(0)
		w.U8(0)
		return nil
	})
}

func (b *TlvQRCode) Tlv33() { b.Add(0x33, b.params.GUID) }

func (b *TlvQRCode) Tlv35() {
	b.writeTlv(0x35, func(w *binaryio.Writer) error {
		w.I32(b.params.SSOVersion)
		return nil
	})
}

func (b *TlvQRCode) Tlv66() {
	b.writeTlv(0x66, func(w *binaryio.Writer) error {
		w.I32(b.params.SSOVersion)
		return nil
	})
}

func (b *TlvQRCode) TlvD1() {
	b.writeTlv(0xd1, func(w *binaryio.Writer) error {
		body, err := wire.Marshal(acidifyschemas.LoginTlvQRCodeBodyD1ReqSchema, wire.Message{
			"system": wire.Message{
				"os":         b.params.OS,
				"deviceName": b.params.DeviceName,
			},
			"typeBuf": []byte{0x30, 0x01},
		})
		if err != nil {
			return err
		}
		_, _ = w.Write(body)
		return nil
	})
}
