package tlv

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/crypto/tea"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const (
	WtLoginCommand         int16 = 2064
	WtLoginTransEmpCommand int16 = 2066
	TransEmpFetchQRCode    int16 = 0x31
	TransEmpQueryQRCode    int16 = 0x12
	LoginPC                int16 = 0x09
	LoginAndroidTgtgt      int16 = 0x09
	LoginCaptchaTicket     int16 = 0x02
	LoginFetchSMSCode      int16 = 0x08
	LoginSubmitSMSCode     int16 = 0x07
)

var (
	ErrInvalidHeader     = errors.New("Invalid Header")
	ErrPacketEndNotFound = errors.New("Packet end not found")
)

var wtLoginServerPublicKey = mustDecodeHex("04928D8850673088B343264E0C6BACB8496D697799F37211DEB25BB73906CB089FEA9639B4E0260498B51A992D50813DA8")

func mustDecodeHex(value string) []byte {
	decoded, err := hex.DecodeString(value)
	if err != nil {
		panic(err)
	}
	return decoded
}

// WtLogin holds the long-lived secp192k1 key pair used by one Acidify WtLogin
// service instance. The same instance must be used to build and parse.
type WtLogin struct {
	mu         sync.RWMutex
	subCommand int16
	keyPair    *ecdh.Provider
	sharedKey  []byte
	cleared    bool
	Encrypt    EncryptFunc
	Decrypt    DecryptFunc
}

func NewWtLogin(subCommand int16) (*WtLogin, error) {
	keyPair, err := ecdh.GenerateKeyPair(ecdh.Secp192K1)
	if err != nil {
		return nil, err
	}
	login, err := NewWtLoginWithKeyPair(subCommand, keyPair)
	if err != nil {
		keyPair.Clear()
		return nil, err
	}
	return login, nil
}

// NewWtLoginWithKeyPair transfers keyPair ownership to the returned codec on
// success. Clear invalidates both the codec and that provider.
func NewWtLoginWithKeyPair(subCommand int16, keyPair *ecdh.Provider) (*WtLogin, error) {
	if keyPair == nil {
		return nil, errors.New("tlv: nil wtlogin key pair")
	}
	if keyPair.Curve() != ecdh.Secp192K1 {
		return nil, errors.New("tlv: wtlogin requires secp192k1")
	}
	sharedKey, err := keyPair.KeyExchange(wtLoginServerPublicKey, true)
	if err != nil {
		return nil, err
	}
	return &WtLogin{subCommand: subCommand, keyPair: keyPair, sharedKey: sharedKey}, nil
}

// Clear overwrites the codec-owned shared key and clears its private key pair.
// Subsequent Build and Parse calls fail with ecdh.ErrProviderCleared. Clear is
// idempotent and waits for in-flight codec operations.
func (w *WtLogin) Clear() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.cleared {
		wipeBytes(w.sharedKey)
		w.sharedKey = nil
		w.keyPair.Clear()
		w.cleared = true
	}
	w.mu.Unlock()
}

func (w *WtLogin) encrypt() EncryptFunc {
	if w.Encrypt != nil {
		return w.Encrypt
	}
	return tea.Encrypt
}

func (w *WtLogin) decrypt() DecryptFunc {
	if w.Decrypt != nil {
		return w.Decrypt
	}
	return tea.Decrypt
}

// WtLoginPacketParams contains the request fields outside the encrypted body.
// Random, when non-nil, must contain exactly the 16-byte encrypt-head random.
type WtLoginPacketParams struct {
	UIN              int64
	AppClientVersion int32
	Body             []byte
	Random           []byte
}

func (w *WtLogin) Build(params WtLoginPacketParams) ([]byte, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.cleared {
		return nil, ecdh.ErrProviderCleared
	}
	random := params.Random
	if random == nil {
		random = make([]byte, 16)
		if _, err := io.ReadFull(rand.Reader, random); err != nil {
			return nil, err
		}
	}
	if len(random) != 16 {
		return nil, fmt.Errorf("tlv: wtlogin random must be 16 bytes, got %d", len(random))
	}
	encrypted, err := w.encrypt()(params.Body, w.sharedKey)
	if err != nil {
		return nil, err
	}

	var packet binaryio.Writer
	packet.U8(2)
	err = packet.Barrier(binaryio.U16Include, 1, func(body *binaryio.Writer) error {
		body.U16(8001)
		body.U16(uint16(w.subCommand))
		body.U16(0) // sequence
		body.U32(uint32(params.UIN))
		body.U8(3)   // extVer
		body.U8(135) // cmdVer
		body.I32(0)  // unknown constant
		body.U8(19)  // pubId
		body.U16(0)  // insId
		body.U16(uint16(params.AppClientVersion))
		body.I32(0) // retryTime
		body.U8(1)
		body.U8(1)
		_, _ = body.Write(random)
		body.U16(0x102)
		if err := writeBytes(body, w.keyPair.PackPublic(true), binaryio.U16); err != nil {
			return err
		}
		_, _ = body.Write(encrypted)
		body.U8(3)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return packet.Bytes(), nil
}

// Parse decrypts a wtlogin service response and returns its inner payload.
func (w *WtLogin) Parse(payload []byte) ([]byte, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.cleared {
		return nil, ecdh.ErrProviderCleared
	}
	reader := binaryio.NewReader(payload)
	if reader.Byte() != 0x02 {
		if err := reader.Err(); err != nil {
			return nil, err
		}
		return nil, ErrInvalidHeader
	}
	reader.Skip(15) // response header; its layout differs from the request head
	if err := reader.Err(); err != nil {
		return nil, err
	}
	if reader.Remaining() < 1 {
		return nil, binaryio.ErrUnderflow
	}
	encrypted := reader.Bytes(reader.Remaining() - 1)
	decrypted, err := w.decrypt()(encrypted, w.sharedKey)
	if err != nil {
		return nil, err
	}
	if reader.Byte() != 0x03 {
		if err := reader.Err(); err != nil {
			return nil, err
		}
		return nil, ErrPacketEndNotFound
	}
	return decrypted, nil
}

// TransEmpParams describes the unencrypted trans_emp wrapper around a TLV pack.
type TransEmpParams struct {
	SubCommand int16
	Timestamp  int32
	AppID      int32
	TLVPack    []byte
}

func BuildTransEmpPayload(params TransEmpParams) ([]byte, error) {
	if len(params.TLVPack) > 1<<16-1-44 {
		return nil, errors.New("tlv: trans_emp body exceeds uint16 length")
	}
	var request binaryio.Writer
	request.I32(params.Timestamp)
	request.U8(0x02)
	request.U16(uint16(43 + len(params.TLVPack) + 1))
	request.U16(uint16(params.SubCommand))
	_, _ = request.Write(make([]byte, 21))
	request.U8(0x03)
	request.U16(0)    // close
	request.U16(0x32) // version code 50
	request.I32(0)    // trans_emp sequence
	request.I64(0)    // dummy uin
	_, _ = request.Write(params.TLVPack)
	request.U8(0x03)

	if request.Len() > 1<<16-1 {
		return nil, errors.New("tlv: trans_emp request exceeds uint16 length")
	}
	var packet binaryio.Writer
	packet.U8(0) // EM_ST / EM_ECDH_ST
	packet.U16(uint16(request.Len()))
	packet.I32(params.AppID)
	packet.I32(0x72)                                               // role
	if err := writeBytes(&packet, nil, binaryio.U16); err != nil { // uSt
		return nil, err
	}
	if err := writeBytes(&packet, nil, binaryio.U8); err != nil { // rollback
		return nil, err
	}
	_, _ = packet.Write(request.Bytes())
	return packet.Bytes(), nil
}

type TransEmpResponse struct {
	AppID  uint32
	Code2D []byte
}

func ParseTransEmpPayload(payload []byte) (TransEmpResponse, error) {
	reader := binaryio.NewReader(payload)
	reader.U32() // packetLength
	reader.Skip(4)
	reader.U16() // command
	reader.Skip(40)
	appID := reader.U32()
	if err := reader.Err(); err != nil {
		return TransEmpResponse{}, err
	}
	return TransEmpResponse{AppID: appID, Code2D: reader.Rest()}, reader.Err()
}

// BuildFetchQRCodeCode2D builds FetchQRCode.buildCode2DPayload. A nil unusualSig
// omits TLV11; a non-nil empty slice emits a present empty TLV11.
func BuildFetchQRCodeCode2D(params TlvQRCodeParams, unusualSig []byte) ([]byte, error) {
	tlvPack := NewTlvQRCode(params)
	if unusualSig != nil {
		tlvPack.Tlv11(unusualSig)
	}
	tlvPack.Tlv16()
	tlvPack.Tlv1b()
	tlvPack.Tlv1d()
	tlvPack.Tlv33()
	tlvPack.Tlv35()
	tlvPack.Tlv66()
	tlvPack.TlvD1()
	pack, err := tlvPack.Build()
	if err != nil {
		return nil, err
	}

	var w binaryio.Writer
	w.U16(0)
	w.U32(uint32(params.AppID))
	w.U64(0) // uin
	_, _ = w.Write(nil)
	w.U8(0)
	if err := writeBytes(&w, nil, binaryio.U16); err != nil {
		return nil, err
	}
	_, _ = w.Write(pack)
	return w.Bytes(), nil
}

func BuildQueryQRCodeStateCode2D(appID int32, qrSig []byte) ([]byte, error) {
	var w binaryio.Writer
	w.U16(0)
	w.U32(uint32(appID))
	if err := writeBytes(&w, qrSig, binaryio.U16); err != nil {
		return nil, err
	}
	w.U64(0) // uin
	w.U8(0)
	if err := writeBytes(&w, nil, binaryio.U16); err != nil {
		return nil, err
	}
	w.U16(0) // zero TLVs
	return w.Bytes(), nil
}

type FetchQRCodeResult struct {
	QRSig        []byte
	QRCodeURL    string
	QRCodeString string
	QRCodePNG    []byte
}

func ParseFetchQRCodeCode2D(code2D []byte) (FetchQRCodeResult, error) {
	reader := binaryio.NewReader(code2D)
	reader.Skip(1)
	sig := reader.PrefixedBytes(binaryio.U16)
	pack, err := reader.TLV()
	if err != nil {
		return FetchQRCodeResult{}, err
	}
	d1, err := requireTLV(pack, 0xd1)
	if err != nil {
		return FetchQRCodeResult{}, err
	}
	png, err := requireTLV(pack, 0x17)
	if err != nil {
		return FetchQRCodeResult{}, err
	}
	body, err := wire.Unmarshal(acidifyschemas.LoginTlvQRCodeBodyD1RespSchema, d1)
	if err != nil {
		return FetchQRCodeResult{}, err
	}
	url, _ := body["qrCodeUrl"].(string)
	qrString, _ := body["qrCodeString"].(string)
	return FetchQRCodeResult{QRSig: sig, QRCodeURL: url, QRCodeString: qrString, QRCodePNG: png}, nil
}

type QRCodeState int16

const (
	QRCodeUnknown                QRCodeState = -1
	QRCodeConfirmed              QRCodeState = 0
	QRCodeExpired                QRCodeState = 17
	QRCodeWaitingForScan         QRCodeState = 48
	QRCodeWaitingForConfirmation QRCodeState = 53
	QRCodeCancelled              QRCodeState = 54
)

func qrCodeState(value byte) QRCodeState {
	switch value {
	case 0:
		return QRCodeConfirmed
	case 17:
		return QRCodeExpired
	case 48:
		return QRCodeWaitingForScan
	case 53:
		return QRCodeWaitingForConfirmation
	case 54:
		return QRCodeCancelled
	default:
		return QRCodeUnknown
	}
}

type QueryQRCodeStateResult struct {
	State       QRCodeState
	UIN         int64
	TGTGT       []byte
	EncryptedA1 []byte
	NoPicSig    []byte
}

func ParseQueryQRCodeStateCode2D(code2D []byte) (QueryQRCodeStateResult, error) {
	reader := binaryio.NewReader(code2D)
	state := qrCodeState(reader.Byte())
	if err := reader.Err(); err != nil {
		return QueryQRCodeStateResult{}, err
	}
	if state != QRCodeConfirmed {
		return QueryQRCodeStateResult{State: state}, nil
	}
	reader.Skip(4)
	uin := reader.U32()
	reader.Skip(4)
	pack, err := reader.TLV()
	if err != nil {
		return QueryQRCodeStateResult{}, err
	}
	tgtgt, err := requireTLV(pack, 0x1e)
	if err != nil {
		return QueryQRCodeStateResult{}, err
	}
	a1, err := requireTLV(pack, 0x18)
	if err != nil {
		return QueryQRCodeStateResult{}, err
	}
	noPicSig, err := requireTLV(pack, 0x19)
	if err != nil {
		return QueryQRCodeStateResult{}, err
	}
	return QueryQRCodeStateResult{
		State: QRCodeConfirmed, UIN: int64(uin), TGTGT: tgtgt, EncryptedA1: a1, NoPicSig: noPicSig,
	}, nil
}

// LoginPayload is the command/state/TLV tuple inside a decrypted login response.
type LoginPayload struct {
	Command uint16
	State   byte
	TLV     map[uint16][]byte
}

func ParseLoginPayload(payload []byte) (LoginPayload, error) {
	reader := binaryio.NewReader(payload)
	command := reader.U16()
	state := reader.Byte()
	pack, err := reader.TLV()
	if err != nil {
		return LoginPayload{}, err
	}
	return LoginPayload{Command: command, State: state, TLV: pack}, nil
}

type PCLoginResult struct {
	D2Key       []byte
	UID         string
	A2          []byte
	D2          []byte
	EncryptedA1 []byte
}

func ParsePCLoginTLV(state byte, pack map[uint16][]byte, tgtgt []byte, decrypt DecryptFunc) (PCLoginResult, error) {
	if state != 0 {
		tlv146, err := requireTLV(pack, 0x146)
		if err != nil {
			return PCLoginResult{}, err
		}
		loginErr, err := parseWtLoginError(tlv146)
		if err != nil {
			return PCLoginResult{}, err
		}
		return PCLoginResult{}, loginErr
	}
	tlv119, err := requireTLV(pack, 0x119)
	if err != nil {
		return PCLoginResult{}, err
	}
	if decrypt == nil {
		decrypt = tea.Decrypt
	}
	decrypted, err := decrypt(tlv119, tgtgt)
	if err != nil {
		return PCLoginResult{}, err
	}
	internal, err := Parse(decrypted)
	if err != nil {
		return PCLoginResult{}, err
	}
	d2Key, err := requireTLV(internal, 0x305)
	if err != nil {
		return PCLoginResult{}, err
	}
	tlv543, err := requireTLV(internal, 0x543)
	if err != nil {
		return PCLoginResult{}, err
	}
	a2, err := requireTLV(internal, 0x10a)
	if err != nil {
		return PCLoginResult{}, err
	}
	d2, err := requireTLV(internal, 0x143)
	if err != nil {
		return PCLoginResult{}, err
	}
	a1, err := requireTLV(internal, 0x106)
	if err != nil {
		return PCLoginResult{}, err
	}
	body543, err := wire.Unmarshal(acidifyschemas.LoginTlvBody543Schema, tlv543)
	if err != nil {
		return PCLoginResult{}, err
	}
	// Every nested message in TlvBody543 has a Kotlin default. Empty or
	// partially absent layers therefore decode to the default empty UID.
	layer1, _ := body543["layer1"].(wire.Message)
	layer2, _ := layer1["layer2"].(wire.Message)
	uid, _ := layer2["uid"].(string)
	return PCLoginResult{D2Key: d2Key, UID: uid, A2: a2, D2: d2, EncryptedA1: a1}, nil
}

// WtLoginError preserves Acidify's WtLoginException fields and message.
type WtLoginError struct {
	Code int32
	Tag  string
	Msg  string
}

func (e *WtLoginError) Error() string {
	return fmt.Sprintf("WtLogin failed with code=%d (%s: %s)", e.Code, e.Tag, e.Msg)
}

func parseWtLoginError(payload []byte) (*WtLoginError, error) {
	reader := binaryio.NewReader(payload)
	code := reader.I32()
	tag := reader.PrefixedString(binaryio.U16)
	message := reader.PrefixedString(binaryio.U16)
	if err := reader.Err(); err != nil {
		return nil, err
	}
	return &WtLoginError{Code: code, Tag: tag, Msg: message}, nil
}

// UnstableNetworkError is the code=237 specialization of WtLoginError.
type UnstableNetworkError struct {
	WtLoginError
	ManualVerifyURL string
}

func (e *UnstableNetworkError) Unwrap() error { return &e.WtLoginError }

type AndroidLoginResponse struct {
	State byte
	TLV   map[uint16][]byte
}

func ParseAndroidLoginTLV(state byte, pack map[uint16][]byte) (AndroidLoginResponse, error) {
	response := AndroidLoginResponse{State: state, TLV: pack}
	tlv146, ok := pack[0x146]
	if !ok {
		return response, nil
	}
	loginErr, err := parseWtLoginError(tlv146)
	if err != nil {
		return AndroidLoginResponse{}, err
	}
	if loginErr.Code == 160 {
		return response, nil
	}
	if loginErr.Code == 237 {
		if tlv543, ok := pack[0x543]; ok {
			body, err := wire.Unmarshal(acidifyschemas.LoginAndroidTlvBody543Schema, tlv543)
			if err != nil {
				return AndroidLoginResponse{}, err
			}
			buttonInfo, ok := body["buttonInfo"].(wire.Message)
			if !ok {
				return AndroidLoginResponse{}, errors.New("tlv: TLV543 missing buttonInfo")
			}
			actions, _ := buttonInfo["actions"].([]wire.Message)
			for _, action := range actions {
				if url, ok := action["url"].(string); ok {
					return AndroidLoginResponse{}, &UnstableNetworkError{
						WtLoginError: *loginErr, ManualVerifyURL: url,
					}
				}
			}
			return AndroidLoginResponse{}, errors.New("tlv: TLV543 has no action URL")
		}
	}
	return AndroidLoginResponse{}, loginErr
}
