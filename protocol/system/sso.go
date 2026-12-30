// Package system contains NT SSO packet schemas, codecs and transport sessions.
package system

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/tea"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

var SecureInfo = acidifyschemas.SystemSsoSecureInfoSchema
var ReservedFields = acidifyschemas.SystemSsoReservedFieldsSchema

// Secure builds a secure signing payload. SsoSecureInfo's three byte arrays are
// non-null in the source schema, so preserve explicit empty values even when a
// backend represents them with nil slices (as the native backend does).
func Secure(sign, token, extra []byte) wire.Message {
	return wire.Message{
		"sign": nonNilSecureBytes(sign), "token": nonNilSecureBytes(token), "extra": nonNilSecureBytes(extra),
	}
}

func nonNilSecureBytes(value []byte) []byte {
	if value == nil {
		return []byte{}
	}
	return value
}

type RequestType uint8

const (
	RequestD2Auth RequestType = iota // protocol 12
	RequestSimple                    // protocol 13
)

type EncryptType byte

const (
	EncryptNone         EncryptType = 0
	EncryptWithD2Key    EncryptType = 1
	EncryptWithEmptyKey EncryptType = 2
)

// MaxInflatedPayload bounds a compressed SSO response payload after zlib
// inflation. This prevents decompression bombs from forcing unbounded memory
// allocation or CPU work in the transport decode path.
const MaxInflatedPayload = 32 << 20

var (
	ErrUnknownProtocol = errors.New("sso: unrecognized protocol")
	ErrUnknownAuthFlag = errors.New("sso: unrecognized auth flag")
	ErrInvalidFrame    = errors.New("sso: invalid frame")
	ErrPayloadTooLarge = errors.New("sso: inflated payload too large")
)

// PacketParameters contains the connection-bound identity and ticket material.
// Trace is normally empty and generated for each request; a fixed value can be
// supplied for deterministic protocol tests.
type PacketParameters struct {
	Uin            int64
	Uid            string
	SubAppId       int32
	CurrentVersion string
	D2             []byte
	D2Key          []byte
	A2             []byte
	Guid           []byte
	NtCoreVersion  *int32
	Trace          string
}

type PacketRequest struct {
	Command            string
	Sequence           int32
	Payload            []byte
	SsoReservedMsgType int32
	RequestType        RequestType
	EncryptType        EncryptType
	SsoSecureInfo      wire.Message
}

type SsoResponse struct {
	RetCode  int32
	Command  string
	Response []byte
	Sequence int32
	Extra    *string
}

// Encode builds a complete uint32-length-inclusive SSO frame.
func Encode(parameters PacketParameters, request PacketRequest) ([]byte, error) {
	var out binaryio.Writer
	err := out.Barrier(binaryio.U32Include, 0, func(w *binaryio.Writer) error {
		switch request.RequestType {
		case RequestD2Auth:
			return buildProtocol12(w, parameters, request)
		case RequestSimple:
			return buildProtocol13(w, parameters, request)
		default:
			return fmt.Errorf("sso: unrecognized request type %d", request.RequestType)
		}
	})
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), out.Bytes()...), nil
}

func buildProtocol12(w *binaryio.Writer, p PacketParameters, r PacketRequest) error {
	if err := validEncryptType(r.EncryptType); err != nil {
		return err
	}
	w.U32(12)
	w.U8(byte(r.EncryptType))
	if r.EncryptType == EncryptWithD2Key {
		if err := w.WriteBytes(p.D2, binaryio.U32Include); err != nil {
			return err
		}
	} else if err := w.WriteBytes(nil, binaryio.U32Include); err != nil {
		return err
	}
	w.U8(0)
	if err := w.WriteString(strconv.FormatInt(p.Uin, 10), binaryio.U32Include); err != nil {
		return err
	}
	plain, err := buildPlainSso(p, r, func(head *binaryio.Writer) error {
		head.I32(r.Sequence)
		head.I32(p.SubAppId)
		head.I32(2052)
		_, _ = head.Write([]byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
		if err := head.WriteBytes(p.A2, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteString(r.Command, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteBytes(nil, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteString(hex.EncodeToString(p.Guid), binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteBytes(nil, binaryio.U32Include); err != nil {
			return err
		}
		if err := head.WriteString(p.CurrentVersion, binaryio.U16Include); err != nil {
			return err
		}
		reserved, err := buildSsoReserved(p, r)
		if err != nil {
			return err
		}
		return head.WriteBytes(reserved, binaryio.U32Include)
	})
	if err != nil {
		return err
	}
	return writeEncrypted(w, plain, r.EncryptType, p.D2Key)
}

func buildProtocol13(w *binaryio.Writer, p PacketParameters, r PacketRequest) error {
	if err := validEncryptType(r.EncryptType); err != nil {
		return err
	}
	w.U32(13)
	w.U8(byte(r.EncryptType))
	w.I32(r.Sequence)
	w.U8(0)
	if err := w.WriteString(strconv.FormatInt(p.Uin, 10), binaryio.U32Include); err != nil {
		return err
	}
	plain, err := buildPlainSso(p, r, func(head *binaryio.Writer) error {
		if err := head.WriteString(r.Command, binaryio.U32Include); err != nil {
			return err
		}
		head.U32(4) // an empty uint32-length-inclusive byte array
		reserved, err := buildSsoReserved(p, r)
		if err != nil {
			return err
		}
		return head.WriteBytes(reserved, binaryio.U32Include)
	})
	if err != nil {
		return err
	}
	return writeEncrypted(w, plain, r.EncryptType, p.D2Key)
}

func buildPlainSso(p PacketParameters, r PacketRequest, buildHead func(*binaryio.Writer) error) ([]byte, error) {
	var plain binaryio.Writer
	if err := plain.Barrier(binaryio.U32Include, 0, buildHead); err != nil {
		return nil, err
	}
	if err := plain.WriteBytes(r.Payload, binaryio.U32Include); err != nil {
		return nil, err
	}
	return append([]byte(nil), plain.Bytes()...), nil
}

func buildSsoReserved(p PacketParameters, r PacketRequest) ([]byte, error) {
	trace := p.Trace
	if trace == "" {
		var err error
		trace, err = GenerateTrace()
		if err != nil {
			return nil, err
		}
	}
	m := wire.Message{
		"trace": trace, "uid": p.Uid, "msgType": r.SsoReservedMsgType,
	}
	if r.SsoSecureInfo != nil {
		m["secureInfo"] = r.SsoSecureInfo
	}
	if p.NtCoreVersion != nil {
		m["ntCoreVersion"] = *p.NtCoreVersion
	}
	reserved, err := wire.Marshal(ReservedFields, m)
	if err != nil {
		return nil, fmt.Errorf("sso: encode reserved fields: %w", err)
	}
	return reserved, nil
}

func validEncryptType(encryptType EncryptType) error {
	switch encryptType {
	case EncryptNone, EncryptWithD2Key, EncryptWithEmptyKey:
		return nil
	default:
		return fmt.Errorf("%w: %d", ErrUnknownAuthFlag, encryptType)
	}
}

func writeEncrypted(w *binaryio.Writer, plain []byte, encryptType EncryptType, d2Key []byte) error {
	switch encryptType {
	case EncryptNone:
		_, _ = w.Write(plain)
		return nil
	case EncryptWithD2Key:
		encrypted, err := tea.Encrypt(plain, d2Key)
		if err != nil {
			return err
		}
		_, _ = w.Write(encrypted)
		return nil
	case EncryptWithEmptyKey:
		encrypted, err := tea.Encrypt(plain, make([]byte, 16))
		if err != nil {
			return err
		}
		_, _ = w.Write(encrypted)
		return nil
	default:
		return fmt.Errorf("%w: %d", ErrUnknownAuthFlag, encryptType)
	}
}

// Decode decodes an SSO frame body (the four-byte transport length has already
// been removed). DecodeFrame accepts the complete transport frame instead.
func Decode(packet []byte, d2Key []byte) (SsoResponse, error) {
	var zero SsoResponse
	if len(packet) < 4 {
		return zero, fmt.Errorf("%w: missing protocol", ErrInvalidFrame)
	}
	raw := binaryio.NewReader(packet)
	protocol := raw.U32()
	if protocol != 12 && protocol != 13 {
		return zero, fmt.Errorf("%w: %d", ErrUnknownProtocol, protocol)
	}
	authFlag := raw.Byte()
	_ = raw.Byte()
	_ = raw.PrefixedString(binaryio.U32Include)
	if err := raw.Err(); err != nil {
		return zero, fmt.Errorf("sso: decode outer header: %w", err)
	}
	encrypted := raw.Rest()
	var decrypted []byte
	var err error
	switch EncryptType(authFlag) {
	case EncryptNone:
		decrypted = encrypted
	case EncryptWithD2Key:
		decrypted, err = tea.Decrypt(encrypted, d2Key)
	case EncryptWithEmptyKey:
		decrypted, err = tea.Decrypt(encrypted, make([]byte, 16))
	default:
		return zero, fmt.Errorf("%w: %d", ErrUnknownAuthFlag, authFlag)
	}
	if err != nil {
		return zero, fmt.Errorf("sso: decrypt response: %w", err)
	}
	return decodeDecrypted(decrypted)
}

func decodeDecrypted(decrypted []byte) (SsoResponse, error) {
	var zero SsoResponse
	if len(decrypted) < 4 {
		return zero, fmt.Errorf("%w: missing response head length", ErrInvalidFrame)
	}
	headLen := int(binaryio.NewReader(decrypted).U32())
	if headLen < 4 || headLen > len(decrypted) {
		return zero, fmt.Errorf("%w: response head length %d", ErrInvalidFrame, headLen)
	}
	head := binaryio.NewReader(decrypted[4:headLen])
	sequence := int32(head.U32())
	retCode := head.I32()
	extra := head.PrefixedString(binaryio.U32Include)
	command := head.PrefixedString(binaryio.U32Include)
	_ = head.PrefixedBytes(binaryio.U32Include) // messageCookie
	isCompressed := head.I32() == 1
	_ = head.PrefixedBytes(binaryio.U32) // reservedField
	if err := head.Err(); err != nil {
		return zero, fmt.Errorf("sso: decode response header: %w", err)
	}
	body := binaryio.NewReader(decrypted[headLen:])
	payload := body.PrefixedBytes(binaryio.U32Include)
	if err := body.Err(); err != nil {
		return zero, fmt.Errorf("sso: decode response payload: %w", err)
	}
	if body.Remaining() != 0 {
		return zero, fmt.Errorf("%w: %d trailing payload bytes", ErrInvalidFrame, body.Remaining())
	}
	if isCompressed {
		inflated, err := inflatePayload(payload)
		if err != nil {
			return zero, err
		}
		payload = inflated
	}
	response := SsoResponse{RetCode: retCode, Command: command, Response: payload, Sequence: sequence}
	if retCode != 0 {
		response.Extra = &extra
	}
	return response, nil
}

func inflatePayload(payload []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("sso: open compressed payload: %w", err)
	}
	limited := &io.LimitedReader{R: zr, N: int64(MaxInflatedPayload) + 1}
	inflated, readErr := io.ReadAll(limited)
	closeErr := zr.Close()
	if len(inflated) > MaxInflatedPayload {
		return nil, fmt.Errorf("%w: exceeds %d bytes", ErrPayloadTooLarge, MaxInflatedPayload)
	}
	if readErr != nil {
		return nil, fmt.Errorf("sso: decompress payload: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("sso: finish compressed payload: %w", closeErr)
	}
	return inflated, nil
}

// DecodeFrame validates the outer length and decodes a complete SSO frame.
func DecodeFrame(frame, d2Key []byte) (SsoResponse, error) {
	if len(frame) < 4 {
		return SsoResponse{}, fmt.Errorf("%w: short transport frame", ErrInvalidFrame)
	}
	declared := int(binaryio.NewReader(frame).U32())
	if declared != len(frame) || declared < 4 {
		return SsoResponse{}, fmt.Errorf("%w: declared length %d, actual %d", ErrInvalidFrame, declared, len(frame))
	}
	return Decode(frame[4:], d2Key)
}
