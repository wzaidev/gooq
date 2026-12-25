package tlv

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// AndroidTlvParams contains all app, device, ticket, random and clock inputs
// used by AndroidTlv.kt. Nil Rand and Now select crypto/rand and time.Now.
type AndroidTlvParams struct {
	UIN              int64
	Password         string
	AppID            int32
	SubAppID         int32
	AppClientVersion int32
	SSOVersion       int32
	MainSigMap       uint32
	MiscBitMap       uint32
	SubSigMap        uint32
	SDKVersion       string
	OS               string
	PackageName      string
	PTVersion        string
	APKSignatureMD5  []byte
	GUID             []byte
	DeviceName       string
	AndroidID        string
	QIMEI            string
	A1               []byte
	A1Key            []byte
	NoPicSig         []byte
	TGTGTKey         []byte
	Rand             io.Reader
	Now              func() int64
	Encrypt          EncryptFunc
}

func (p AndroidTlvParams) encrypt() EncryptFunc {
	if p.Encrypt != nil {
		return p.Encrypt
	}
	return tea.Encrypt
}

// AndroidTlv builds the Android wtlogin TLV set from AndroidTlv.kt.
type AndroidTlv struct {
	TlvBuilder
	params AndroidTlvParams
}

func NewAndroidTlv(params AndroidTlvParams) *AndroidTlv {
	return &AndroidTlv{params: params}
}

func (b *AndroidTlv) randomBytes(n int) ([]byte, error) {
	r := b.params.Rand
	if r == nil {
		r = rand.Reader
	}
	out := make([]byte, n)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, fmt.Errorf("tlv: random input: %w", err)
	}
	return out, nil
}

func (b *AndroidTlv) randomInt32() (int32, error) {
	raw, err := b.randomBytes(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(raw)), nil
}

func (b *AndroidTlv) epochSeconds() int64 {
	if b.params.Now != nil {
		return b.params.Now()
	}
	return time.Now().Unix()
}

func (b *AndroidTlv) Tlv1() {
	b.writeTlv(0x1, func(w *binaryio.Writer) error {
		random, err := b.randomInt32()
		if err != nil {
			return err
		}
		w.U16(0x0001)
		w.I32(random)
		w.U32(uint32(b.params.UIN))
		w.U32(uint32(b.epochSeconds()))
		w.U32(0) // dummy IP address
		w.U16(0)
		return nil
	})
}

func (b *AndroidTlv) Tlv8() {
	b.writeTlv(0x8, func(w *binaryio.Writer) error {
		w.U16(0)
		w.I32(2052) // locale_id
		w.U16(0)
		return nil
	})
}

func (b *AndroidTlv) Tlv18() {
	b.writeTlv(0x18, func(w *binaryio.Writer) error {
		w.U16(0x0001)
		w.U32(0x00000600)
		w.I32(b.params.AppID)
		w.I32(b.params.AppClientVersion)
		w.U32(uint32(b.params.UIN))
		w.U16(0)
		w.U16(0)
		return nil
	})
}

// Tlv100 uses params.MainSigMap unless one override is supplied.
func (b *AndroidTlv) Tlv100(mainSigMap ...uint32) {
	if len(mainSigMap) > 1 {
		b.err = fmt.Errorf("tlv: Tlv100 accepts at most one mainSigMap")
		return
	}
	value := b.params.MainSigMap
	if len(mainSigMap) == 1 {
		value = mainSigMap[0]
	}
	b.writeTlv(0x100, func(w *binaryio.Writer) error {
		w.U16(1) // db buf ver
		w.I32(b.params.SSOVersion)
		w.I32(b.params.AppID)
		w.I32(b.params.SubAppID)
		w.I32(b.params.AppClientVersion)
		w.U32(value)
		return nil
	})
}

func (b *AndroidTlv) Tlv104(verificationToken []byte) { b.Add(0x104, verificationToken) }

// Tlv106Pwd builds and encrypts the password A1 payload. With no argument it
// uses params.Password; one argument overrides it for this record.
func (b *AndroidTlv) Tlv106Pwd(password ...string) {
	if len(password) > 1 {
		b.err = fmt.Errorf("tlv: Tlv106Pwd accepts at most one password")
		return
	}
	pwd := b.params.Password
	if len(password) == 1 {
		pwd = password[0]
	}
	b.writeTlv(0x106, func(w *binaryio.Writer) error {
		passwordMD5 := md5.Sum([]byte(pwd))
		random, err := b.randomInt32()
		if err != nil {
			return err
		}

		var keyInput binaryio.Writer
		_, _ = keyInput.Write(passwordMD5[:])
		keyInput.I32(0) // empty four bytes
		keyInput.U32(uint32(b.params.UIN))
		key := md5.Sum(keyInput.Bytes())

		var plain binaryio.Writer
		plain.U16(4) // TGTGT version
		plain.I32(random)
		plain.I32(b.params.SSOVersion)
		plain.I32(b.params.AppID)
		plain.I32(b.params.AppClientVersion)
		plain.I64(b.params.UIN)
		plain.I32(int32(b.epochSeconds()))
		plain.I32(0) // dummy IP address
		plain.U8(1)
		_, _ = plain.Write(passwordMD5[:])
		_, _ = plain.Write(b.params.TGTGTKey)
		plain.I32(0) // unknown
		plain.U8(1)  // guidAvailable
		_, _ = plain.Write(b.params.GUID)
		plain.I32(b.params.SubAppID)
		plain.I32(1) // flag
		if err := writeString(&plain, fmt.Sprintf("%d", b.params.UIN), binaryio.U16); err != nil {
			return err
		}
		plain.U16(0)

		ciphertext, err := b.params.encrypt()(plain.Bytes(), key[:])
		if err != nil {
			return err
		}
		_, _ = w.Write(ciphertext)
		return nil
	})
}

func (b *AndroidTlv) Tlv106EncryptedA1() { b.Add(0x106, b.params.A1) }

func (b *AndroidTlv) Tlv107() {
	b.Add(0x107, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x01})
}

func (b *AndroidTlv) Tlv109() {
	digest := md5.Sum([]byte(b.params.AndroidID))
	b.Add(0x109, digest[:])
}

// Tlv112 writes qid without a length prefix, matching the source.
func (b *AndroidTlv) Tlv112(qid string) {
	b.writeTlv(0x112, func(w *binaryio.Writer) error {
		return writeString(w, qid, binaryio.None)
	})
}

func (b *AndroidTlv) Tlv116() {
	b.writeTlv(0x116, func(w *binaryio.Writer) error {
		w.U8(0) // version
		w.U32(b.params.MiscBitMap)
		w.U32(b.params.SubSigMap)
		w.U8(0) // length of subAppId
		return nil
	})
}

func (b *AndroidTlv) Tlv11b() { b.Add(0x11b, []byte{2}) }

func (b *AndroidTlv) Tlv124() {
	b.writeTlv(0x124, func(w *binaryio.Writer) error {
		if err := writeString(w, "android", binaryio.U16); err != nil {
			return err
		}
		if err := writeString(w, "13", binaryio.U16); err != nil {
			return err
		}
		w.U16(0x02)                                              // network type
		if err := writeString(w, "", binaryio.U16); err != nil { // sim info
			return err
		}
		return writeString(w, "wifi", binaryio.U32) // apn
	})
}

func (b *AndroidTlv) Tlv128() {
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

func (b *AndroidTlv) Tlv141() {
	b.writeTlv(0x141, func(w *binaryio.Writer) error {
		w.U16(1)
		if err := writeString(w, "", binaryio.U16); err != nil {
			return err
		}
		if err := writeString(w, "", binaryio.U16); err != nil {
			return err
		}
		return writeString(w, "wifi", binaryio.U16)
	})
}

func (b *AndroidTlv) Tlv142() {
	b.writeTlv(0x142, func(w *binaryio.Writer) error {
		w.U16(0)
		return writeString(w, b.params.PackageName, binaryio.U16)
	})
}

// Tlv144Report encrypts tags 109, 52d, 124, 128 and 16e in source order.
// With no argument it uses TGTGTKey; true selects A1Key.
func (b *AndroidTlv) Tlv144Report(useA1Key ...bool) {
	if len(useA1Key) > 1 {
		b.err = fmt.Errorf("tlv: Tlv144Report accepts at most one key selector")
		return
	}
	useA1 := len(useA1Key) == 1 && useA1Key[0]
	b.writeTlv(0x144, func(w *binaryio.Writer) error {
		nested := NewAndroidTlv(b.params)
		nested.Tlv109()
		nested.Tlv52d()
		nested.Tlv124()
		nested.Tlv128()
		nested.Tlv16e()
		plain, err := nested.Build()
		if err != nil {
			return err
		}
		key := b.params.TGTGTKey
		if useA1 {
			key = b.params.A1Key
		}
		ciphertext, err := b.params.encrypt()(plain, key)
		if err != nil {
			return err
		}
		_, _ = w.Write(ciphertext)
		return nil
	})
}

func (b *AndroidTlv) Tlv145() { b.Add(0x145, b.params.GUID) }

func (b *AndroidTlv) Tlv147() {
	b.writeTlv(0x147, func(w *binaryio.Writer) error {
		w.I32(b.params.AppID)
		if err := writeString(w, b.params.PTVersion, binaryio.U16); err != nil {
			return err
		}
		return writeBytes(w, b.params.APKSignatureMD5, binaryio.U16)
	})
}

func (b *AndroidTlv) Tlv154() {
	b.writeTlv(0x154, func(w *binaryio.Writer) error {
		w.I32(0) // seq
		return nil
	})
}

func (b *AndroidTlv) Tlv166() { b.Add(0x166, []byte{5}) }

func (b *AndroidTlv) Tlv16a() { b.Add(0x16a, b.params.NoPicSig) }

func (b *AndroidTlv) Tlv16e() {
	b.writeTlv(0x16e, func(w *binaryio.Writer) error {
		return writeString(w, b.params.DeviceName, binaryio.None)
	})
}

func (b *AndroidTlv) Tlv174(session []byte) { b.Add(0x174, session) }

func (b *AndroidTlv) Tlv177() {
	b.writeTlv(0x177, func(w *binaryio.Writer) error {
		w.U8(1)
		w.I32(0) // sdk build time
		return writeString(w, b.params.SDKVersion, binaryio.U16)
	})
}

func (b *AndroidTlv) Tlv17a() {
	b.writeTlv(0x17a, func(w *binaryio.Writer) error {
		w.I32(9)
		return nil
	})
}

func (b *AndroidTlv) Tlv17c(code string) {
	b.writeTlv(0x17c, func(w *binaryio.Writer) error {
		return writeString(w, code, binaryio.U16)
	})
}

func (b *AndroidTlv) Tlv187() {
	digest := md5.Sum([]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00})
	b.Add(0x187, digest[:])
}

func (b *AndroidTlv) Tlv188() {
	digest := md5.Sum([]byte(b.params.AndroidID))
	b.Add(0x188, digest[:])
}

func (b *AndroidTlv) Tlv191(k ...byte) {
	if len(k) > 1 {
		b.err = fmt.Errorf("tlv: Tlv191 accepts at most one value")
		return
	}
	value := byte(0)
	if len(k) == 1 {
		value = k[0]
	}
	b.Add(0x191, []byte{value})
}

func (b *AndroidTlv) Tlv193(ticket []byte) { b.Add(0x193, ticket) }

func (b *AndroidTlv) Tlv197() { b.Add(0x197, []byte{0}) }

func (b *AndroidTlv) Tlv198() { b.Add(0x198, []byte{0}) }

func (b *AndroidTlv) Tlv318() { b.Add(0x318, nil) }

func (b *AndroidTlv) Tlv400() {
	b.writeTlv(0x400, func(w *binaryio.Writer) error {
		randomKey, err := b.randomBytes(16)
		if err != nil {
			return err
		}
		randSeed, err := b.randomBytes(8)
		if err != nil {
			return err
		}
		var plain binaryio.Writer
		plain.U16(1)
		plain.I64(b.params.UIN)
		_, _ = plain.Write(b.params.GUID)
		_, _ = plain.Write(randomKey)
		plain.I32(16)
		plain.I32(1)
		plain.U32(uint32(b.epochSeconds()))
		_, _ = plain.Write(randSeed)
		ciphertext, err := b.params.encrypt()(plain.Bytes(), b.params.GUID)
		if err != nil {
			return err
		}
		_, _ = w.Write(ciphertext)
		return nil
	})
}

func (b *AndroidTlv) Tlv401() {
	b.writeTlv(0x401, func(w *binaryio.Writer) error {
		random, err := b.randomBytes(16)
		if err != nil {
			return err
		}
		_, _ = w.Write(random)
		return nil
	})
}

func (b *AndroidTlv) Tlv511() {
	domains := [...]string{
		"office.qq.com",
		"qun.qq.com",
		"gamecenter.qq.com",
		"docs.qq.com",
		"mail.qq.com",
		"tim.qq.com",
		"ti.qq.com",
		"vip.qq.com",
		"tenpay.com",
		"qqweb.qq.com",
		"qzone.qq.com",
		"mma.qq.com",
		"game.qq.com",
		"openmobile.qq.com",
		"connect.qq.com",
	}
	b.writeTlv(0x511, func(w *binaryio.Writer) error {
		w.U16(uint16(len(domains)))
		for _, domain := range domains {
			w.U8(1)
			if err := writeString(w, domain, binaryio.U16); err != nil {
				return err
			}
		}
		return nil
	})
}

func (b *AndroidTlv) Tlv516() {
	b.writeTlv(0x516, func(w *binaryio.Writer) error {
		w.I32(0)
		return nil
	})
}

func (b *AndroidTlv) Tlv521() {
	b.writeTlv(0x521, func(w *binaryio.Writer) error {
		w.I32(0)
		return writeString(w, "", binaryio.U16)
	})
}

func (b *AndroidTlv) Tlv525() {
	b.Add(0x525, []byte{0x00, 0x01, 0x05, 0x36, 0x00, 0x03, 0x02, 0x01, 0x00})
}

func (b *AndroidTlv) Tlv52d() {
	b.writeTlv(0x52d, func(w *binaryio.Writer) error {
		body, err := wire.Marshal(acidifyschemas.SystemAndroidDeviceReportSchema, wire.Message{
			"bootId":       "unknown",
			"procVersion":  "Linux version 4.19.157-perf-g92c089fc2d37 (builder@pangu-build-component-vendor-272092-qncbv-vttl3-61r9m) (clang version 10.0.7 for Android NDK, GNU ld (binutils-2.27-bd24d23f) 2.27.0.20170315) 1 SMP PREEMPT Wed Jun 5 13:27:08 UTC 2024",
			"codeName":     "REL",
			"bootloader":   "V816.0.6.0.TKHCNXM",
			"fingerprint":  "Redmi/alioth/alioth:13/TKQ1.221114.001/V816.0.6.0.TKHCNXM:user/release-keys",
			"androidId":    b.params.AndroidID,
			"baseBand":     "",
			"innerVersion": "V816.0.6.0.TKHCNXM",
		})
		if err != nil {
			return err
		}
		_, _ = w.Write(body)
		return nil
	})
}

func (b *AndroidTlv) Tlv542() {
	b.writeTlv(0x542, func(w *binaryio.Writer) error {
		body, err := wire.Marshal(acidifyschemas.LoginAndroidTlvBody542Schema, wire.Message{
			"field9": wire.Message{
				"field12": int32(1),
				"field15": int32(1),
			},
			"field17": int32(1),
		})
		if err != nil {
			return err
		}
		_, _ = w.Write(body)
		return nil
	})
}

func (b *AndroidTlv) Tlv544(energy []byte) { b.Add(0x544, energy) }

// Tlv545 writes QIMEI without a length prefix, matching the source.
func (b *AndroidTlv) Tlv545() {
	b.writeTlv(0x545, func(w *binaryio.Writer) error {
		return writeString(w, b.params.QIMEI, binaryio.None)
	})
}

func (b *AndroidTlv) Tlv547(clientPow []byte) { b.Add(0x547, clientPow) }

func (b *AndroidTlv) Tlv548(nativeGetTestData []byte) { b.Add(0x548, nativeGetTestData) }

func (b *AndroidTlv) Tlv553(fekitAttach []byte) { b.Add(0x553, fekitAttach) }
