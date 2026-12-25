package androidlogin

import (
	"context"
	"errors"
	"fmt"

	binaryio "github.com/wzaidev/gooq/binary"
	"github.com/wzaidev/gooq/crypto/pow"
	"github.com/wzaidev/gooq/crypto/tea"
	"github.com/wzaidev/gooq/event"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

// CaptchaTicketFunc supplies the ticket for the captcha URL returned in TLV192.
type CaptchaTicketFunc func(context.Context, string) (string, error)

// SMSCodeFunc supplies an SMS code. Returning an empty string deliberately
// restarts Tgtgt instead of submitting an empty code, as in Acidify.
type SMSCodeFunc func(context.Context, string, string, string) (string, error)

// PasswordLogin performs Tgtgt and Acidify's captcha/device-lock branches. It
// commits tickets only after state zero and a valid encrypted TLV119, publishes
// OnSessionUpdated, and then attempts AndroidInfoSync through Transport.
func (c *Client) PasswordLogin(ctx context.Context, onCaptcha CaptchaTicketFunc, onSMS SMSCodeFunc, options ...LoginOptions) error {
	if c == nil {
		return errors.New("androidlogin: nil client")
	}
	config, err := oneLoginOptions(options)
	if err != nil {
		return err
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	return c.passwordLogin(ctx, onCaptcha, onSMS, config.PreloadContacts)
}

func (c *Client) passwordLogin(ctx context.Context, onCaptcha CaptchaTicketFunc, onSMS SMSCodeFunc, preloadContacts bool) error {
	if ctx == nil {
		return errors.New("androidlogin: nil password-login context")
	}
	result, err := c.tgtgt(ctx)
	if err != nil {
		return err
	}

	handleSMS := func(info SMSInfo) (Response, error) {
		if onSMS == nil {
			return Response{}, errors.New("androidlogin: SMS code is required but no callback was supplied")
		}
		code, err := onSMS(ctx, info.CountryCode, info.Phone, info.URL)
		if err != nil {
			return Response{}, err
		}
		if code != "" {
			return c.submitSMSCode(ctx, code)
		}
		return c.tgtgt(ctx)
	}

	if result.State == 2 {
		if value, ok := result.TLV[0x104]; ok {
			c.setTLV104(value)
		}
		if challenge, ok := result.TLV[0x546]; ok {
			solution, err := pow.GenerateTLV547Context(ctx, challenge)
			if err != nil {
				return err
			}
			c.setTLV547(solution)
		}
		captchaURL, ok := result.TLV[0x192]
		if !ok {
			return errors.New("androidlogin: captcha state is missing TLV192 URL")
		}
		if onCaptcha == nil {
			return errors.New("androidlogin: captcha ticket is required but no callback was supplied")
		}
		ticket, err := onCaptcha(ctx, string(captchaURL))
		if err != nil {
			return err
		}
		result, err = c.submitCaptchaTicket(ctx, ticket)
		if err != nil {
			return err
		}
		if result.State == 160 {
			if value, ok := result.TLV[0x104]; ok {
				c.setTLV104(value)
			}
			info, err := ReadSMSInfo(result)
			if err != nil {
				return err
			}
			result, err = handleSMS(info)
			if err != nil {
				return err
			}
		}
	}

	if result.State == 239 {
		if value, ok := result.TLV[0x104]; ok {
			c.setTLV104(value)
		}
		if value, ok := result.TLV[0x174]; ok {
			c.setTLV174(value)
		}
		info, err := ReadSMSInfo(result)
		if err != nil {
			return err
		}
		result, err = c.fetchSMSCode(ctx)
		if err != nil {
			return err
		}
		if result.State == 160 {
			if value, ok := result.TLV[0x104]; ok {
				c.setTLV104(value)
			}
			// Acidify intentionally uses the SMS details from the original 239
			// response, not those returned by FetchSMSCode.
			result, err = handleSMS(info)
			if err != nil {
				return err
			}
		}
	}

	if result.State != 0 {
		return &WtLoginError{Code: int32(result.State)}
	}
	if err := c.commitPasswordTickets(result); err != nil {
		return err
	}
	c.sessionUpdated()
	return c.onlineInternal(ctx, preloadContacts)
}

// Login uses a non-empty A2 session first. Any non-cancellation online failure
// clears the Android session and falls back to PasswordLogin. Unlike PC login,
// Acidify's Android branch does not automatically run NTLogin renewal here.
func (c *Client) Login(ctx context.Context, onCaptcha CaptchaTicketFunc, onSMS SMSCodeFunc, options ...LoginOptions) error {
	if c == nil {
		return errors.New("androidlogin: nil client")
	}
	if ctx == nil {
		return errors.New("androidlogin: nil login context")
	}
	config, err := oneLoginOptions(options)
	if err != nil {
		return err
	}
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	c.sessionMu.RLock()
	hasA2 := len(c.Session.WLoginSigs.A2) != 0
	c.sessionMu.RUnlock()
	if !hasA2 {
		return c.passwordLogin(ctx, onCaptcha, onSMS, config.PreloadContacts)
	}
	if err := c.onlineInternal(ctx, config.PreloadContacts); err == nil {
		return nil
	} else {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		clearErr := c.clearSession()
		if clearErr != nil {
			return fmt.Errorf("androidlogin: clear session after online failure: %w", clearErr)
		}
		return c.passwordLogin(ctx, onCaptcha, onSMS, config.PreloadContacts)
	}
}

func (c *Client) setTLV104(value []byte) {
	c.sessionMu.Lock()
	c.Session.State.TLV104 = cloneBytes(value)
	c.sessionMu.Unlock()
}

func (c *Client) setTLV547(value []byte) {
	c.sessionMu.Lock()
	c.Session.State.TLV547 = cloneBytes(value)
	c.sessionMu.Unlock()
}

func (c *Client) setTLV174(value []byte) {
	c.sessionMu.Lock()
	c.Session.State.TLV174 = cloneBytes(value)
	c.sessionMu.Unlock()
}

func (c *Client) clearSession() error {
	c.sessionMu.Lock()
	err := c.Session.Clear()
	c.sessionMu.Unlock()
	if err != nil {
		return err
	}
	if c.Tickets != nil {
		c.Tickets.Clear()
	}
	return nil
}

func (c *Client) sessionUpdated() {
	// A request that started after the initial Clear but during authentication
	// may have cached the selectively retained old SKey. New credentials are now
	// committed; invalidate that generation before observers and postOnline run.
	if c.Tickets != nil {
		c.Tickets.Clear()
	}
	c.sessionMu.RLock()
	snapshot := c.Session.Clone()
	c.sessionMu.RUnlock()
	c.emitEvent(event.AndroidSessionStoreUpdatedEvent{SessionStore: snapshot})
	if c.onUpdate != nil {
		c.onUpdate(snapshot)
	}
}

func (c *Client) commitPasswordTickets(response Response) error {
	encrypted, ok := response.TLV[0x119]
	if !ok {
		return errors.New("androidlogin: successful response is missing TLV119")
	}
	c.sessionMu.RLock()
	tgtgtKey := cloneBytes(c.Session.WLoginSigs.TGTGTKey)
	c.sessionMu.RUnlock()
	defer wipeBytes(tgtgtKey)
	decrypted, err := tea.Decrypt(encrypted, tgtgtKey)
	if err != nil {
		return fmt.Errorf("androidlogin: decrypt TLV119: %w", err)
	}
	defer wipeBytes(decrypted)
	internal, err := tlv.Parse(decrypted)
	if err != nil {
		return fmt.Errorf("androidlogin: parse TLV119: %w", err)
	}

	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	sigs := &c.Session.WLoginSigs
	assign := func(tag uint16, target *[]byte) {
		if value, ok := internal[tag]; ok {
			replaceSecretBytes(target, value)
		}
	}
	// Acidify commits each field as it is decoded. If a later PSKey or UID
	// parse fails, these earlier assignments deliberately remain visible.
	assign(0x103, &sigs.STWeb)
	assign(0x143, &sigs.D2)
	assign(0x108, &sigs.KSID)
	assign(0x10a, &sigs.A2)
	assign(0x10c, &sigs.A1Key)
	assign(0x10d, &sigs.A2Key)
	assign(0x10e, &sigs.STKey)
	assign(0x114, &sigs.ST)
	assign(0x120, &sigs.SKey)
	assign(0x133, &sigs.WTSessionTicket)
	assign(0x134, &sigs.WTSessionTicketKey)
	assign(0x305, &sigs.D2Key)
	assign(0x106, &sigs.A1)
	assign(0x16a, &sigs.NoPicSig)
	assign(0x16d, &sigs.SuperKey)

	if value, ok := internal[0x512]; ok {
		psKey, err := parsePSKey(value)
		sigs.PSKey = psKey
		if err != nil {
			return err
		}
	}
	if value, ok := internal[0x543]; ok {
		uid, err := parseThirdPartyUID(value)
		if err != nil {
			return err
		}
		c.Session.UID = uid
	}
	return nil
}

func parsePSKey(payload []byte) (map[string]string, error) {
	reader := binaryio.NewReader(payload)
	count := int(reader.U16())
	keys := make(map[string]string, count)
	for i := 0; i < count; i++ {
		domain := reader.PrefixedString(binaryio.U16)
		key := reader.PrefixedString(binaryio.U16)
		_ = reader.PrefixedString(binaryio.U16) // pt4Token is deliberately not persisted by Acidify.
		if err := reader.Err(); err != nil {
			return keys, fmt.Errorf("androidlogin: decode TLV512 entry %d: %w", i, err)
		}
		keys[domain] = key
	}
	if err := reader.Err(); err != nil {
		return keys, fmt.Errorf("androidlogin: decode TLV512: %w", err)
	}
	return keys, nil
}

func parseThirdPartyUID(payload []byte) (string, error) {
	body, err := wire.Unmarshal(acidifyschemas.SystemAndroidThirdPartyLoginResponseSchema, payload)
	if err != nil {
		return "", fmt.Errorf("androidlogin: decode TLV543: %w", err)
	}
	// commonInfo and rspNT are non-nullable protobuf messages with Kotlin
	// defaults; an empty TLV543 consequently carries the default empty UID.
	commonInfo, _ := body["commonInfo"].(wire.Message)
	rspNT, _ := commonInfo["rspNT"].(wire.Message)
	uid, _ := rspNT["uid"].(string)
	return uid, nil
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value...)
}

func replaceSecretBytes(target *[]byte, value []byte) {
	replacement := cloneBytes(value)
	wipeBytes(*target)
	*target = replacement
}

func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
