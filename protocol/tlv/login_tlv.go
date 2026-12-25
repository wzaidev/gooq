package tlv

import binaryio "github.com/wzaidev/gooq/binary"

// BuildPCLoginTLV reproduces WtLogin.PCLogin.buildLoginTlv in source order.
func BuildPCLoginTLV(params TlvParams) ([]byte, error) {
	b := NewTlv(params)
	b.Tlv106A2()
	b.Tlv144()
	b.Tlv116()
	b.Tlv142()
	b.Tlv145()
	b.Tlv18()
	b.Tlv141()
	b.Tlv177()
	b.Tlv191()
	b.Tlv100()
	b.Tlv107()
	b.Tlv318()
	b.Tlv16a()
	b.Tlv166()
	b.Tlv521()
	return b.Build()
}

// AndroidTgtgtParams supplies the three request-specific values used by
// WtLogin.AndroidLogin.Tgtgt. NativeGetTestData is the TLV548 value; generating
// its proof of work remains an explicit caller operation.
type AndroidTgtgtParams struct {
	TLV               AndroidTlvParams
	Energy            []byte
	DebugXwid         []byte
	NativeGetTestData []byte
}

func BuildAndroidTgtgtTLV(params AndroidTgtgtParams) ([]byte, error) {
	b := NewAndroidTlv(params.TLV)
	b.Tlv18()
	b.Tlv1()
	b.Tlv106Pwd()
	b.Tlv116()
	b.Tlv100()
	b.Tlv107()
	b.Tlv142()
	b.Tlv144Report()
	b.Tlv145()
	b.Tlv147()
	b.Tlv154()
	b.Tlv141()
	b.Tlv8()
	b.Tlv511()
	b.Tlv187()
	b.Tlv188()
	b.Tlv191(0x82)
	b.Tlv177()
	b.Tlv516()
	b.Tlv521()
	b.Tlv525()
	b.Tlv544(params.Energy)
	b.Tlv545()
	b.Tlv548(params.NativeGetTestData)
	b.Tlv553(params.DebugXwid)
	return b.Build()
}

// AndroidCaptchaTicketParams models nullable TLV104/TLV547 state with nil for
// absent and a non-nil empty slice for a present empty value.
type AndroidCaptchaTicketParams struct {
	TLV               AndroidTlvParams
	Energy            []byte
	DebugXwid         []byte
	Ticket            string
	VerificationToken []byte
	ClientPow         []byte
}

func BuildAndroidCaptchaTicketTLV(params AndroidCaptchaTicketParams) ([]byte, error) {
	b := NewAndroidTlv(params.TLV)
	b.Tlv193([]byte(params.Ticket))
	b.Tlv8()
	if params.VerificationToken != nil {
		b.Tlv104(params.VerificationToken)
	}
	b.Tlv116()
	if params.ClientPow != nil {
		b.Tlv547(params.ClientPow)
	}
	b.Tlv544(params.Energy)
	b.Tlv553(params.DebugXwid)
	b.Tlv542()
	return b.Build()
}

type AndroidFetchSMSCodeParams struct {
	TLV               AndroidTlvParams
	DebugXwid         []byte
	VerificationToken []byte
	Session           []byte
}

func BuildAndroidFetchSMSCodeTLV(params AndroidFetchSMSCodeParams) ([]byte, error) {
	b := NewAndroidTlv(params.TLV)
	b.Tlv8()
	if params.VerificationToken != nil {
		b.Tlv104(params.VerificationToken)
	}
	b.Tlv116()
	if params.Session != nil {
		b.Tlv174(params.Session)
	}
	b.Tlv17a()
	b.Tlv197()
	b.Tlv553(params.DebugXwid)
	return b.Build()
}

type AndroidSubmitSMSCodeParams struct {
	TLV               AndroidTlvParams
	Energy            []byte
	DebugXwid         []byte
	SMSCode           string
	VerificationToken []byte
	Session           []byte
}

func BuildAndroidSubmitSMSCodeTLV(params AndroidSubmitSMSCodeParams) ([]byte, error) {
	b := NewAndroidTlv(params.TLV)
	b.Tlv8()
	if params.VerificationToken != nil {
		b.Tlv104(params.VerificationToken)
	}
	b.Tlv116()
	if params.Session != nil {
		b.Tlv174(params.Session)
	}
	b.Tlv17c(params.SMSCode)
	b.Tlv401()
	b.Tlv198()
	b.Tlv544(params.Energy)
	b.Tlv553(params.DebugXwid)
	return b.Build()
}

// BuildLoginPayload adds the internal wtlogin command before a counted TLV pack.
func BuildLoginPayload(internalCommand int16, tlvPack []byte) []byte {
	var w binaryio.Writer
	w.U16(uint16(internalCommand))
	_, _ = w.Write(tlvPack)
	return w.Bytes()
}
