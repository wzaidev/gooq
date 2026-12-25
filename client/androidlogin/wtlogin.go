package androidlogin

import (
	"context"
	"errors"
	"fmt"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/ecdh"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/protocol/tlv"
)

// Response is the state and outer TLV pack returned by every Android login
// operation. A state of zero is successful; states 2, 160, and 239 drive the
// captcha/SMS branches in PasswordLogin.
type Response = tlv.AndroidLoginResponse

// SMSInfo is decoded from TLV178 and optional TLV204.
type SMSInfo struct {
	CountryCode string
	Phone       string
	URL         string
}

type androidLoginOperation struct {
	client          *Client
	internalCommand int16
	wt              *tlv.WtLogin
}

type androidLoginRequest struct {
	energy  []byte
	debug   []byte
	ticket  string
	smsCode string
}

func (c *Client) operation(internalCommand int16) (*androidLoginOperation, error) {
	c.codecMu.Lock()
	defer c.codecMu.Unlock()
	if c.codecsClosed {
		return nil, ecdh.ErrProviderCleared
	}
	op := c.operations[internalCommand]
	if op == nil {
		op = &androidLoginOperation{client: c, internalCommand: internalCommand}
		c.operations[internalCommand] = op
	}
	if op.wt == nil {
		wt, err := tlv.NewWtLogin(wtLoginCommand)
		if err != nil {
			return nil, err
		}
		op.wt = wt
	}
	return op, nil
}

func (op *androidLoginOperation) service() *service.FuncService[androidLoginRequest, Response] {
	svc := service.NewService(commandWtLogin, op.build, op.parse)
	svc.Meta.EncryptType = system.EncryptWithEmptyKey
	return svc
}

func (op *androidLoginOperation) loginState() (tlv104, tlv547, tlv174 []byte) {
	op.client.sessionMu.RLock()
	defer op.client.sessionMu.RUnlock()
	return cloneBytes(op.client.Session.State.TLV104), cloneBytes(op.client.Session.State.TLV547), cloneBytes(op.client.Session.State.TLV174)
}

func (op *androidLoginOperation) build(request androidLoginRequest) ([]byte, error) {
	builder := tlv.NewAndroidTlv(op.client.tlvParams())
	tlv104, tlv547, tlv174 := op.loginState()
	switch op.internalCommand {
	case tlv.LoginAndroidTgtgt:
		builder.Tlv18()
		builder.Tlv1()
		builder.Tlv106Pwd()
		builder.Tlv116()
		builder.Tlv100()
		builder.Tlv107()
		builder.Tlv142()
		builder.Tlv144Report()
		builder.Tlv145()
		builder.Tlv147()
		builder.Tlv154()
		builder.Tlv141()
		builder.Tlv8()
		builder.Tlv511()
		builder.Tlv187()
		builder.Tlv188()
		builder.Tlv191(0x82)
		builder.Tlv177()
		builder.Tlv516()
		builder.Tlv521()
		builder.Tlv525()
		builder.Tlv544(request.energy)
		builder.Tlv545()
		nativeTestData, err := op.client.pow548()
		if err != nil {
			return nil, err
		}
		builder.Tlv548(nativeTestData)
		builder.Tlv553(request.debug)
	case tlv.LoginCaptchaTicket:
		builder.Tlv193([]byte(request.ticket))
		builder.Tlv8()
		if tlv104 != nil {
			builder.Tlv104(tlv104)
		}
		builder.Tlv116()
		if tlv547 != nil {
			builder.Tlv547(tlv547)
		}
		builder.Tlv544(request.energy)
		builder.Tlv553(request.debug)
		builder.Tlv542()
	case tlv.LoginFetchSMSCode:
		builder.Tlv8()
		if tlv104 != nil {
			builder.Tlv104(tlv104)
		}
		builder.Tlv116()
		if tlv174 != nil {
			builder.Tlv174(tlv174)
		}
		builder.Tlv17a()
		builder.Tlv197()
		builder.Tlv553(request.debug)
	case tlv.LoginSubmitSMSCode:
		builder.Tlv8()
		if tlv104 != nil {
			builder.Tlv104(tlv104)
		}
		builder.Tlv116()
		if tlv174 != nil {
			builder.Tlv174(tlv174)
		}
		builder.Tlv17c(request.smsCode)
		builder.Tlv401()
		builder.Tlv198()
		builder.Tlv544(request.energy)
		builder.Tlv553(request.debug)
	default:
		return nil, fmt.Errorf("androidlogin: unsupported internal command 0x%x", op.internalCommand)
	}
	pack, err := builder.Build()
	if err != nil {
		return nil, err
	}
	var body binaryio.Writer
	body.U16(uint16(op.internalCommand))
	_, _ = body.Write(pack)
	outerRandom, err := op.client.randomBytes(16)
	if err != nil {
		return nil, fmt.Errorf("androidlogin: generate wtlogin random: %w", err)
	}
	op.client.sessionMu.RLock()
	uin := op.client.Session.UIN
	op.client.sessionMu.RUnlock()
	return op.wt.Build(tlv.WtLoginPacketParams{
		UIN: uin, AppClientVersion: op.client.AppInfo.AppClientVersion,
		Body: body.Bytes(), Random: outerRandom,
	})
}

func (op *androidLoginOperation) parse(payload []byte) (Response, error) {
	decrypted, err := op.wt.Parse(payload)
	if err != nil {
		return Response{}, err
	}
	login, err := tlv.ParseLoginPayload(decrypted)
	if err != nil {
		return Response{}, err
	}
	return tlv.ParseAndroidLoginTLV(login.State, login.TLV)
}

func wtLoginSignData(internalCommand int16) string {
	return fmt.Sprintf("%x_%x", wtLoginCommand, internalCommand)
}

// Tgtgt starts Android password login (wtlogin.login internal command 0x09).
func (c *Client) Tgtgt(ctx context.Context) (Response, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.tgtgt(ctx)
}

func (c *Client) tgtgt(ctx context.Context) (Response, error) {
	if ctx == nil {
		return Response{}, errors.New("androidlogin: nil Tgtgt context")
	}
	data := wtLoginSignData(tlv.LoginAndroidTgtgt)
	energy, err := c.energy(ctx, data)
	if err != nil {
		return Response{}, err
	}
	debug, err := c.debugXwid(ctx, data)
	if err != nil {
		return Response{}, err
	}
	return c.callAndroidLogin(ctx, tlv.LoginAndroidTgtgt, androidLoginRequest{energy: energy, debug: debug})
}

// SubmitCaptchaTicket submits a captcha ticket using internal command 0x02.
// State TLV104/547 must have been saved from the preceding challenge;
// PasswordLogin does this automatically.
func (c *Client) SubmitCaptchaTicket(ctx context.Context, ticket string) (Response, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.submitCaptchaTicket(ctx, ticket)
}

func (c *Client) submitCaptchaTicket(ctx context.Context, ticket string) (Response, error) {
	if ctx == nil {
		return Response{}, errors.New("androidlogin: nil captcha context")
	}
	data := wtLoginSignData(tlv.LoginCaptchaTicket)
	energy, err := c.energy(ctx, data)
	if err != nil {
		return Response{}, err
	}
	debug, err := c.debugXwid(ctx, data)
	if err != nil {
		return Response{}, err
	}
	return c.callAndroidLogin(ctx, tlv.LoginCaptchaTicket, androidLoginRequest{energy: energy, debug: debug, ticket: ticket})
}

// FetchSMSCode requests a device-lock SMS code using internal command 0x08.
// Acidify does not request an energy value for this operation.
func (c *Client) FetchSMSCode(ctx context.Context) (Response, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.fetchSMSCode(ctx)
}

func (c *Client) fetchSMSCode(ctx context.Context) (Response, error) {
	if ctx == nil {
		return Response{}, errors.New("androidlogin: nil FetchSMSCode context")
	}
	debug, err := c.debugXwid(ctx, wtLoginSignData(tlv.LoginFetchSMSCode))
	if err != nil {
		return Response{}, err
	}
	return c.callAndroidLogin(ctx, tlv.LoginFetchSMSCode, androidLoginRequest{debug: debug})
}

// SubmitSMSCode submits an SMS code using internal command 0x07.
func (c *Client) SubmitSMSCode(ctx context.Context, smsCode string) (Response, error) {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.submitSMSCode(ctx, smsCode)
}

func (c *Client) submitSMSCode(ctx context.Context, smsCode string) (Response, error) {
	if ctx == nil {
		return Response{}, errors.New("androidlogin: nil SubmitSMSCode context")
	}
	data := wtLoginSignData(tlv.LoginSubmitSMSCode)
	energy, err := c.energy(ctx, data)
	if err != nil {
		return Response{}, err
	}
	debug, err := c.debugXwid(ctx, data)
	if err != nil {
		return Response{}, err
	}
	return c.callAndroidLogin(ctx, tlv.LoginSubmitSMSCode, androidLoginRequest{energy: energy, debug: debug, smsCode: smsCode})
}

func (c *Client) callAndroidLogin(ctx context.Context, internalCommand int16, request androidLoginRequest) (Response, error) {
	op, err := c.operation(internalCommand)
	if err != nil {
		return Response{}, err
	}
	return service.Call(ctx, c.Dispatcher, op.service(), request)
}

// ReadSMSInfo decodes the values passed to the SMS callback by Acidify.
func ReadSMSInfo(response Response) (SMSInfo, error) {
	tlv178, ok := response.TLV[0x178]
	if !ok {
		return SMSInfo{}, errors.New("androidlogin: missing TLV178 SMS information")
	}
	reader := binaryio.NewReader(tlv178)
	info := SMSInfo{
		CountryCode: reader.PrefixedString(binaryio.U16),
		Phone:       reader.PrefixedString(binaryio.U16),
		URL:         string(response.TLV[0x204]),
	}
	if err := reader.Err(); err != nil {
		return SMSInfo{}, fmt.Errorf("androidlogin: decode TLV178: %w", err)
	}
	return info, nil
}
