package tlv

import (
	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
)

// TlvParams contains every app and session input used by the PC Tlv builder.
// It deliberately mirrors the values read from AppInfo and SessionStore in
// Acidify without depending on a concrete client.
type TlvParams struct {
	UIN              int64
	AppID            int32
	SubAppID         int32
	AppClientVersion int32
	MainSigMap       int32
	SubSigMap        int32
	OS               string
	PackageName      string
	PTVersion        string
	WtLoginSDK       string
	GUID             []byte
	DeviceName       string
	TGTGT            []byte
	EncryptedA1      []byte
	NoPicSig         []byte
	Encrypt          EncryptFunc
}

func (p TlvParams) encrypt() EncryptFunc {
	if p.Encrypt != nil {
		return p.Encrypt
	}
	return tea.Encrypt
}

// Tlv builds the PC wtlogin TLV set from Tlv.kt.
type Tlv struct {
	TlvBuilder
	params TlvParams
}

func NewTlv(params TlvParams) *Tlv { return &Tlv{params: params} }

func (b *Tlv) Tlv18() {
	b.writeTlv(0x18, func(w *binaryio.Writer) error {
		w.U16(0) // ping ver
		w.U32(5)
		w.U32(0)
		w.U32(8001) // app client ver
		w.U32(uint32(b.params.UIN))
		w.U16(0)
		w.U16(0)
		return nil
	})
}

func (b *Tlv) Tlv100() {
	b.writeTlv(0x100, func(w *binaryio.Writer) error {
		w.U16(0) // db buf ver
		w.U32(5) // sso ver, do not exceed 7
		w.I32(b.params.AppID)
		w.I32(b.params.SubAppID)
		w.I32(b.params.AppClientVersion)
		w.I32(b.params.MainSigMap)
		return nil
	})
}

func (b *Tlv) Tlv106A2() { b.Add(0x106, b.params.EncryptedA1) }

func (b *Tlv) Tlv107() {
	b.Add(0x107, []byte{0x00, 0x01, 0x0d, 0x00, 0x00, 0x01})
}

func (b *Tlv) Tlv116() {
	b.writeTlv(0x116, func(w *binaryio.Writer) error {
		w.U8(0)
		w.U32(12058620)
		w.I32(b.params.SubSigMap)
		w.U8(0)
		return nil
	})
}

func (b *Tlv) Tlv124() { b.Add(0x124, make([]byte, 12)) }

func (b *Tlv) Tlv128() {
	b.writeTlv(0x128, func(w *binaryio.Writer) error {
		w.U16(0)
		w.U8(0)  // guid new
		w.U8(0)  // guid available
		w.U8(0)  // guid changed
		w.U32(0) // guid flag
		if err := writeString(w, b.params.OS, binaryio.U16); err != nil {
			return err
		}
		if err := writeBytes(w, b.params.GUID, binaryio.U16); err != nil {
			return err
		}
		return writeString(w, "", binaryio.U16) // brand
	})
}

func (b *Tlv) Tlv141() {
	b.writeTlv(0x141, func(w *binaryio.Writer) error {
		if err := writeString(w, "Unknown", binaryio.U32); err != nil {
			return err
		}
		w.U32(0)
		return nil
	})
}

func (b *Tlv) Tlv142() {
	b.writeTlv(0x142, func(w *binaryio.Writer) error {
		w.U16(0)
		return writeString(w, b.params.PackageName, binaryio.U16)
	})
}

func (b *Tlv) Tlv144() {
	b.writeTlv(0x144, func(w *binaryio.Writer) error {
		nested := NewTlv(b.params)
		nested.Tlv16e()
		nested.Tlv147()
		nested.Tlv128()
		nested.Tlv124()
		plain, err := nested.Build()
		if err != nil {
			return err
		}
		ciphertext, err := b.params.encrypt()(plain, b.params.TGTGT)
		if err != nil {
			return err
		}
		_, _ = w.Write(ciphertext)
		return nil
	})
}

func (b *Tlv) Tlv145() { b.Add(0x145, b.params.GUID) }

func (b *Tlv) Tlv147() {
	b.writeTlv(0x147, func(w *binaryio.Writer) error {
		w.I32(b.params.AppID)
		if err := writeString(w, b.params.PTVersion, binaryio.U16); err != nil {
			return err
		}
		return writeString(w, b.params.PackageName, binaryio.U16)
	})
}

func (b *Tlv) Tlv166() { b.Add(0x166, []byte{5}) }

func (b *Tlv) Tlv16a() { b.Add(0x16a, b.params.NoPicSig) }

func (b *Tlv) Tlv16e() {
	b.writeTlv(0x16e, func(w *binaryio.Writer) error {
		return writeString(w, b.params.DeviceName, binaryio.None)
	})
}

func (b *Tlv) Tlv177() {
	b.writeTlv(0x177, func(w *binaryio.Writer) error {
		w.U8(1)
		w.U32(0)
		return writeString(w, b.params.WtLoginSDK, binaryio.U16)
	})
}

func (b *Tlv) Tlv191() { b.Add(0x191, []byte{0}) }

func (b *Tlv) Tlv318() { b.Add(0x318, nil) }

func (b *Tlv) Tlv521() {
	b.writeTlv(0x521, func(w *binaryio.Writer) error {
		w.U32(0x13) // product type
		return writeString(w, "basicim", binaryio.U16)
	})
}
