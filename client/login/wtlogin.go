package login

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
)

const (
	CommandTransEmp         = "wtlogin.trans_emp"
	CommandWtLogin          = "wtlogin.login"
	CommandKeyExchange      = "trpc.login.ecdh.EcdhService.SsoKeyExchange"
	CommandEasyLogin        = "trpc.login.ecdh.EcdhService.SsoNTLoginEasyLogin"
	CommandUnusualEasyLogin = "trpc.login.ecdh.EcdhService.SsoNTLoginEasyLoginUnusualDevice"
)

var loginMetadata = service.Metadata{
	RequestType:        system.RequestD2Auth,
	EncryptType:        system.EncryptWithEmptyKey,
	SsoReservedMsgType: 32,
}

type FetchQRCodeRequest struct {
	UnusualSig []byte
}

// WtLoginService binds one long-lived ECDH key pair to a single Acidify service
// object. Codec is exposed for deterministic protocol tests; production callers
// should leave its real TEA implementation unchanged.
type WtLoginService[T, R any] struct {
	Codec *tlv.WtLogin

	command   string
	appInfo   common.AppInfo
	session   *common.SessionStore
	now       func() time.Time
	buildBody func(common.AppInfo, *common.SessionStore, T, time.Time) ([]byte, error)
	parseBody func(common.AppInfo, *common.SessionStore, []byte) (R, error)
}

func (s *WtLoginService[T, R]) Command() string            { return s.command }
func (s *WtLoginService[T, R]) Metadata() service.Metadata { return loginMetadata }

// Clear permanently invalidates the service-owned ECDH codec. Create a new
// service for a later login; SessionStore.Clear alone does not clear codecs.
func (s *WtLoginService[T, R]) Clear() {
	if s != nil && s.Codec != nil {
		s.Codec.Clear()
	}
}

func (s *WtLoginService[T, R]) Build(payload T) ([]byte, error) {
	if s == nil || s.Codec == nil || s.session == nil || s.buildBody == nil {
		return nil, errors.New("login: incomplete WtLogin service")
	}
	snapshot := s.session.Clone()
	body, err := s.buildBody(s.appInfo, snapshot, payload, s.now())
	if err != nil {
		return nil, err
	}
	return s.Codec.Build(tlv.WtLoginPacketParams{
		UIN: snapshot.UIN, AppClientVersion: s.appInfo.AppClientVersion, Body: body,
	})
}

func (s *WtLoginService[T, R]) Parse(payload []byte) (R, error) {
	var zero R
	if s == nil || s.Codec == nil || s.session == nil || s.parseBody == nil {
		return zero, errors.New("login: incomplete WtLogin service")
	}
	decrypted, err := s.Codec.Parse(payload)
	if err != nil {
		return zero, err
	}
	return s.parseBody(s.appInfo, s.session.Clone(), decrypted)
}

func newWtLoginService[T, R any](
	subCommand int16,
	command string,
	appInfo common.AppInfo,
	session *common.SessionStore,
	build func(common.AppInfo, *common.SessionStore, T, time.Time) ([]byte, error),
	parse func(common.AppInfo, *common.SessionStore, []byte) (R, error),
) (*WtLoginService[T, R], error) {
	if session == nil {
		return nil, errors.New("login: nil session store")
	}
	codec, err := tlv.NewWtLogin(subCommand)
	if err != nil {
		return nil, err
	}
	return &WtLoginService[T, R]{
		Codec: codec, command: command, appInfo: appInfo, session: session,
		now: time.Now, buildBody: build, parseBody: parse,
	}, nil
}

func qrCodeParams(appInfo common.AppInfo, session *common.SessionStore) tlv.TlvQRCodeParams {
	return tlv.TlvQRCodeParams{
		AppID: appInfo.AppID, SubAppID: appInfo.SubAppID, MainSigMap: appInfo.MainSigMap,
		SSOVersion: appInfo.SSOVersion, OS: appInfo.OS, PackageName: appInfo.PackageName,
		PTVersion: appInfo.PTVersion, GUID: session.GUID, DeviceName: session.DeviceName,
	}
}

func buildTransEmp(appInfo common.AppInfo, subCommand int16, code2D []byte, now time.Time) ([]byte, error) {
	return tlv.BuildTransEmpPayload(tlv.TransEmpParams{
		SubCommand: subCommand, Timestamp: int32(now.Unix()), AppID: appInfo.AppID, TLVPack: code2D,
	})
}

func parseTransEmp(payload []byte) ([]byte, error) {
	response, err := tlv.ParseTransEmpPayload(payload)
	if err != nil {
		return nil, err
	}
	return response.Code2D, nil
}

func NewFetchQRCodeService(appInfo common.AppInfo, session *common.SessionStore) (*WtLoginService[FetchQRCodeRequest, FetchQRCodeResult], error) {
	return newWtLoginService(tlv.WtLoginTransEmpCommand, CommandTransEmp, appInfo, session,
		func(appInfo common.AppInfo, session *common.SessionStore, request FetchQRCodeRequest, now time.Time) ([]byte, error) {
			code2D, err := tlv.BuildFetchQRCodeCode2D(qrCodeParams(appInfo, session), request.UnusualSig)
			if err != nil {
				return nil, err
			}
			return buildTransEmp(appInfo, tlv.TransEmpFetchQRCode, code2D, now)
		},
		func(_ common.AppInfo, _ *common.SessionStore, payload []byte) (FetchQRCodeResult, error) {
			code2D, err := parseTransEmp(payload)
			if err != nil {
				return FetchQRCodeResult{}, err
			}
			return tlv.ParseFetchQRCodeCode2D(code2D)
		})
}

func NewQueryQRCodeStateService(appInfo common.AppInfo, session *common.SessionStore) (*WtLoginService[service.NoInput, QueryQRCodeStateResult], error) {
	return newWtLoginService(tlv.WtLoginTransEmpCommand, CommandTransEmp, appInfo, session,
		func(appInfo common.AppInfo, session *common.SessionStore, _ service.NoInput, now time.Time) ([]byte, error) {
			code2D, err := tlv.BuildQueryQRCodeStateCode2D(appInfo.AppID, session.QRSig)
			if err != nil {
				return nil, err
			}
			return buildTransEmp(appInfo, tlv.TransEmpQueryQRCode, code2D, now)
		},
		func(_ common.AppInfo, _ *common.SessionStore, payload []byte) (QueryQRCodeStateResult, error) {
			code2D, err := parseTransEmp(payload)
			if err != nil {
				return QueryQRCodeStateResult{}, err
			}
			return tlv.ParseQueryQRCodeStateCode2D(code2D)
		})
}

func tlvParams(appInfo common.AppInfo, session *common.SessionStore) tlv.TlvParams {
	return tlv.TlvParams{
		UIN: session.UIN, AppID: appInfo.AppID, SubAppID: appInfo.SubAppID,
		AppClientVersion: appInfo.AppClientVersion, MainSigMap: appInfo.MainSigMap,
		SubSigMap: appInfo.SubSigMap, OS: appInfo.OS, PackageName: appInfo.PackageName,
		PTVersion: appInfo.PTVersion, WtLoginSDK: appInfo.WTLoginSDK, GUID: session.GUID,
		DeviceName: session.DeviceName, TGTGT: session.TGTGT, EncryptedA1: session.EncryptedA1,
		NoPicSig: session.NoPicSig,
	}
}

func NewPCLoginService(appInfo common.AppInfo, session *common.SessionStore) (*WtLoginService[service.NoInput, PCLoginResult], error) {
	return newWtLoginService(tlv.WtLoginCommand, CommandWtLogin, appInfo, session,
		func(appInfo common.AppInfo, session *common.SessionStore, _ service.NoInput, _ time.Time) ([]byte, error) {
			pack, err := tlv.BuildPCLoginTLV(tlvParams(appInfo, session))
			if err != nil {
				return nil, err
			}
			return tlv.BuildLoginPayload(tlv.LoginPC, pack), nil
		},
		func(_ common.AppInfo, session *common.SessionStore, payload []byte) (PCLoginResult, error) {
			loginPayload, err := tlv.ParseLoginPayload(payload)
			if err != nil {
				return PCLoginResult{}, err
			}
			return tlv.ParsePCLoginTLV(loginPayload.State, loginPayload.TLV, session.TGTGT, nil)
		})
}

// Services implements Operations with the existing dispatcher and protocol/tlv
// codecs. Each service owns the same key pair for its Build and Parse calls.
type Services struct {
	dispatcher       *service.Dispatcher
	fetchQRCode      *WtLoginService[FetchQRCodeRequest, FetchQRCodeResult]
	queryQRCode      *WtLoginService[service.NoInput, QueryQRCodeStateResult]
	pcLogin          *WtLoginService[service.NoInput, PCLoginResult]
	easyLogin        *service.FuncService[service.NoInput, NTLoginResult]
	unusualEasyLogin *service.FuncService[service.NoInput, NTLoginResult]
	keyExchange      *KeyExchangeService
}

// Clear permanently invalidates every long-lived login ECDH codec. It does not
// clear the SessionStore; callers should create new Services to log in again.
func (s *Services) Clear() {
	if s == nil {
		return
	}
	s.fetchQRCode.Clear()
	s.queryQRCode.Clear()
	s.pcLogin.Clear()
	s.keyExchange.Clear()
}

func NewServices(dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (*Services, error) {
	fetch, err := NewFetchQRCodeService(appInfo, session)
	if err != nil {
		return nil, err
	}
	query, err := NewQueryQRCodeStateService(appInfo, session)
	if err != nil {
		fetch.Clear()
		return nil, err
	}
	pc, err := NewPCLoginService(appInfo, session)
	if err != nil {
		fetch.Clear()
		query.Clear()
		return nil, err
	}
	exchange, err := NewKeyExchangeService(appInfo, session)
	if err != nil {
		fetch.Clear()
		query.Clear()
		pc.Clear()
		return nil, err
	}
	return &Services{
		dispatcher: dispatcher, fetchQRCode: fetch, queryQRCode: query, pcLogin: pc,
		easyLogin:        NewEasyLoginService(appInfo, session),
		unusualEasyLogin: NewUnusualEasyLoginService(appInfo, session), keyExchange: exchange,
	}, nil
}

func (s *Services) FetchQRCode(ctx context.Context, unusualSig []byte) (FetchQRCodeResult, error) {
	return service.Call(ctx, s.dispatcher, s.fetchQRCode, FetchQRCodeRequest{UnusualSig: unusualSig})
}

func (s *Services) QueryQRCodeState(ctx context.Context) (QueryQRCodeStateResult, error) {
	return service.CallNoInput(ctx, s.dispatcher, s.queryQRCode)
}

func (s *Services) PCLogin(ctx context.Context) (PCLoginResult, error) {
	return service.CallNoInput(ctx, s.dispatcher, s.pcLogin)
}

func (s *Services) EasyLogin(ctx context.Context) (NTLoginResult, error) {
	return service.CallNoInput(ctx, s.dispatcher, s.easyLogin)
}

func (s *Services) UnusualEasyLogin(ctx context.Context) (NTLoginResult, error) {
	return service.CallNoInput(ctx, s.dispatcher, s.unusualEasyLogin)
}

func (s *Services) KeyExchange(ctx context.Context) (KeyExchangeResult, error) {
	return service.CallNoInput(ctx, s.dispatcher, s.keyExchange)
}

func FetchQRCode(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore, unusualSig []byte) (FetchQRCodeResult, error) {
	svc, err := NewFetchQRCodeService(appInfo, session)
	if err != nil {
		return FetchQRCodeResult{}, err
	}
	return service.Call(ctx, dispatcher, svc, FetchQRCodeRequest{UnusualSig: unusualSig})
}

func QueryQRCodeState(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (QueryQRCodeStateResult, error) {
	svc, err := NewQueryQRCodeStateService(appInfo, session)
	if err != nil {
		return QueryQRCodeStateResult{}, err
	}
	return service.CallNoInput(ctx, dispatcher, svc)
}

func PCLogin(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (PCLoginResult, error) {
	svc, err := NewPCLoginService(appInfo, session)
	if err != nil {
		return PCLoginResult{}, err
	}
	return service.CallNoInput(ctx, dispatcher, svc)
}
