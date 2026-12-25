package tlv

import (
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/crypto/aesgcm"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const NTLoginUnusualDevice uint64 = 140022011

var (
	ErrNTLoginSessionTicketNotInitialized = errors.New("NTLogin session ticket is not initialized")
	ErrNTLoginSessionKeyNotInitialized    = errors.New("NTLogin session key is not initialized")
	ErrA1NotInitialized                   = errors.New("A1 is not initialized")
)

// NTLoginParams contains all values NTLogin.kt reads from its client. IV is an
// optional explicit AES-GCM nonce; nil generates a fresh nonce.
type NTLoginParams struct {
	UIN           int64
	DeviceType    string
	DeviceName    string
	Platform      int32
	GUID          []byte
	Version       string
	AppID         int32
	AppName       string
	QUA           string
	Cookie        string
	SessionTicket []byte
	SessionKey    []byte
	IV            []byte
}

// BuildNTLoginCommon builds the plaintext common protobuf independently of the
// session envelope, which is useful to callers inspecting login requests.
func BuildNTLoginCommon(params NTLoginParams, body []byte) ([]byte, error) {
	return wire.Marshal(acidifyschemas.LoginNTLoginCommonSchema, wire.Message{
		"head": wire.Message{
			"userInfo": wire.Message{"account": fmt.Sprintf("%d", params.UIN)},
			"clientInfo": wire.Message{
				"deviceType": params.DeviceType,
				"deviceName": params.DeviceName,
				"platform":   params.Platform,
				"guid":       params.GUID,
			},
			"appInfo": wire.Message{
				"version": params.Version,
				"appId":   params.AppID,
				"appName": params.AppName,
				"qua":     params.QUA,
			},
			"cookie":  wire.Message{"cookieContent": params.Cookie},
			"sdkInfo": wire.Message{"version": uint32(1)},
		},
		"body": body,
	})
}

func BuildNTLogin(params NTLoginParams, body []byte) ([]byte, error) {
	if params.SessionTicket == nil {
		return nil, ErrNTLoginSessionTicketNotInitialized
	}
	if params.SessionKey == nil {
		return nil, ErrNTLoginSessionKeyNotInitialized
	}
	common, err := BuildNTLoginCommon(params, body)
	if err != nil {
		return nil, err
	}
	var encrypted []byte
	if params.IV == nil {
		encrypted, err = aesgcm.Encrypt(common, params.SessionKey)
	} else {
		encrypted, err = aesgcm.EncryptWithIV(common, params.SessionKey, params.IV)
	}
	if err != nil {
		return nil, err
	}
	return wire.Marshal(acidifyschemas.LoginNTLoginForwardRequestSchema, wire.Message{
		"sessionTicket": params.SessionTicket,
		"buffer":        encrypted,
		"type":          uint32(1),
		"secBuffer":     []byte{},
	})
}

func BuildNTEasyLoginBody(a1 []byte) ([]byte, error) {
	if len(a1) == 0 {
		return nil, ErrA1NotInitialized
	}
	return wire.Marshal(acidifyschemas.LoginNTLoginEasyLoginReqBodySchema, wire.Message{"a1": a1})
}

func BuildNTUnusualEasyLoginBody(a1 []byte) ([]byte, error) {
	if len(a1) == 0 {
		return nil, ErrA1NotInitialized
	}
	return wire.Marshal(acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceReqBodySchema, wire.Message{
		"a1":                           a1,
		"unusualDeviceCheckSucceedSig": []byte{},
	})
}

// ParsedNTLogin exposes the decoded common message and a non-empty refreshed
// cookie. Cookie is empty when the response did not refresh it.
type ParsedNTLogin struct {
	Common wire.Message
	Cookie string
}

func ParseNTLogin(payload, sessionKey []byte) (ParsedNTLogin, error) {
	if sessionKey == nil {
		return ParsedNTLogin{}, ErrNTLoginSessionKeyNotInitialized
	}
	forward, err := wire.Unmarshal(acidifyschemas.LoginNTLoginForwardRequestSchema, payload)
	if err != nil {
		return ParsedNTLogin{}, err
	}
	buffer, _ := forward["buffer"].([]byte)
	decrypted, err := aesgcm.Decrypt(buffer, sessionKey)
	if err != nil {
		return ParsedNTLogin{}, err
	}
	common, err := wire.Unmarshal(acidifyschemas.LoginNTLoginCommonSchema, decrypted)
	if err != nil {
		return ParsedNTLogin{}, err
	}
	result := ParsedNTLogin{Common: common}
	if head, ok := common["head"].(wire.Message); ok {
		if cookie, ok := head["cookie"].(wire.Message); ok {
			result.Cookie, _ = cookie["cookieContent"].(string)
		}
	}
	return result, nil
}

type NTLoginTickets struct {
	A1    []byte
	A2    []byte
	D2    []byte
	D2Key []byte
}

type NTLoginErrorInfo struct {
	ErrCode     uint64
	TipsTitle   string
	TipsContent string
}

type NTLoginResultKind uint8

const (
	NTLoginSuccess NTLoginResultKind = iota
	NTLoginUnusual
	NTLoginFailure
)

// NTLoginResult is a discriminated result. Success fills Tickets, unusual
// device fills UnusualSig, and failure fills Error.
type NTLoginResult struct {
	Kind       NTLoginResultKind
	Tickets    NTLoginTickets
	UnusualSig []byte
	Error      NTLoginErrorInfo
}

func ntLoginHeadAndBody(common wire.Message) (wire.Message, []byte) {
	head, _ := common["head"].(wire.Message)
	body, _ := common["body"].([]byte)
	return head, body
}

func ntLoginError(head wire.Message) NTLoginErrorInfo {
	info, _ := head["errorInfo"].(wire.Message)
	code, _ := info["errCode"].(uint64)
	title, _ := info["strTipsTitle"].(string)
	content, _ := info["strTipsContent"].(string)
	return NTLoginErrorInfo{ErrCode: code, TipsTitle: title, TipsContent: content}
}

func ntLoginTickets(message wire.Message) NTLoginTickets {
	tickets, _ := message["tickets"].(wire.Message)
	a1, _ := tickets["a1"].([]byte)
	a2, _ := tickets["a2"].([]byte)
	d2, _ := tickets["d2"].([]byte)
	d2Key, _ := tickets["d2Key"].([]byte)
	return NTLoginTickets{A1: a1, A2: a2, D2: d2, D2Key: d2Key}
}

func ParseNTEasyLogin(common wire.Message) (NTLoginResult, error) {
	head, body := ntLoginHeadAndBody(common)
	errorInfo := ntLoginError(head)
	if errorInfo.ErrCode == 0 {
		response, err := wire.Unmarshal(acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, body)
		if err != nil {
			return NTLoginResult{}, err
		}
		return NTLoginResult{Kind: NTLoginSuccess, Tickets: ntLoginTickets(response)}, nil
	}
	if errorInfo.ErrCode == NTLoginUnusualDevice {
		response, err := wire.Unmarshal(acidifyschemas.LoginNTLoginEasyLoginRspBodySchema, body)
		if err != nil {
			return NTLoginResult{}, err
		}
		secProtect, _ := response["secProtect"].(wire.Message)
		unusualSig, _ := secProtect["unusualDeviceCheckSig"].([]byte)
		if len(unusualSig) != 0 {
			return NTLoginResult{Kind: NTLoginUnusual, UnusualSig: unusualSig}, nil
		}
	}
	return NTLoginResult{Kind: NTLoginFailure, Error: errorInfo}, nil
}

func ParseNTUnusualEasyLogin(common wire.Message) (NTLoginResult, error) {
	head, body := ntLoginHeadAndBody(common)
	errorInfo := ntLoginError(head)
	if errorInfo.ErrCode != 0 {
		return NTLoginResult{Kind: NTLoginFailure, Error: errorInfo}, nil
	}
	response, err := wire.Unmarshal(acidifyschemas.LoginNTLoginEasyLoginUnusualDeviceRspBodySchema, body)
	if err != nil {
		return NTLoginResult{}, err
	}
	return NTLoginResult{Kind: NTLoginSuccess, Tickets: ntLoginTickets(response)}, nil
}
