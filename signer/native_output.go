package signer

const nativeOutputSize = 0x300

// decodeNativeOutput extracts token, extra and sign from the fixed 0x300-byte
// native output buffer. Length bytes live at the end of each 0x100-byte region.
func decodeNativeOutput(output []byte) (Signature, error) {
	if len(output) < nativeOutputSize {
		return Signature{}, ErrSignatureUnavailable
	}
	tokenLen := int(output[0xff])
	extraLen := int(output[0x1ff])
	signLen := int(output[0x2ff])
	if signLen == 0 {
		return Signature{}, ErrSignatureUnavailable
	}
	data := make([]byte, tokenLen+extraLen+signLen)
	signature := Signature{}
	offset := 0
	if tokenLen != 0 {
		copy(data[offset:], output[0:tokenLen])
		signature.Token = data[offset : offset+tokenLen]
		offset += tokenLen
	}
	if extraLen != 0 {
		copy(data[offset:], output[0x100:0x100+extraLen])
		signature.Extra = data[offset : offset+extraLen]
		offset += extraLen
	}
	copy(data[offset:], output[0x200:0x200+signLen])
	signature.Sign = data[offset : offset+signLen]
	return signature, nil
}
