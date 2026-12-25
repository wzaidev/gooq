package login

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/tlv"
)

// KeyExchangeService owns the prime256v1 key pair used for one key-exchange
// service object, including both request construction and response decryption.
type KeyExchangeService struct {
	Codec *tlv.KeyExchange

	appInfo common.AppInfo
	session *common.SessionStore
	now     func() time.Time
}

func NewKeyExchangeService(appInfo common.AppInfo, session *common.SessionStore) (*KeyExchangeService, error) {
	if session == nil {
		return nil, errors.New("login: nil session store")
	}
	codec, err := tlv.NewKeyExchange()
	if err != nil {
		return nil, err
	}
	return &KeyExchangeService{Codec: codec, appInfo: appInfo, session: session, now: time.Now}, nil
}

func (s *KeyExchangeService) Command() string            { return CommandKeyExchange }
func (s *KeyExchangeService) Metadata() service.Metadata { return loginMetadata }

// Clear permanently invalidates the service-owned ECDH codec.
func (s *KeyExchangeService) Clear() {
	if s != nil && s.Codec != nil {
		s.Codec.Clear()
	}
}

func (s *KeyExchangeService) Build(service.NoInput) ([]byte, error) {
	if s == nil || s.Codec == nil || s.session == nil {
		return nil, errors.New("login: incomplete key-exchange service")
	}
	snapshot := s.session.Clone()
	return s.Codec.Build(tlv.KeyExchangeParams{
		UIN: snapshot.UIN, GUID: snapshot.GUID, Timestamp: uint32(s.now().Unix()),
	})
}

func (s *KeyExchangeService) Parse(payload []byte) (KeyExchangeResult, error) {
	if s == nil || s.Codec == nil {
		return KeyExchangeResult{}, errors.New("login: incomplete key-exchange service")
	}
	return s.Codec.Parse(payload)
}

func KeyExchange(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (KeyExchangeResult, error) {
	svc, err := NewKeyExchangeService(appInfo, session)
	if err != nil {
		return KeyExchangeResult{}, err
	}
	return service.CallNoInput(ctx, dispatcher, svc)
}
