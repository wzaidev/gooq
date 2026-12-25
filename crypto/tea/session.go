package tea

// sessionEncrypt is a literal port of TeaSession.encrypt8Bytes. Separate
// fields deliberately mirror the Kotlin reference instead of standard CBC.
type sessionEncrypt struct {
	plain, prePlain, out []byte
	key                  []byte
	pos, preCrypt, crypt int
	header               bool
}

func (s *sessionEncrypt) block() {
	for s.pos = 0; s.pos < 8; s.pos++ {
		if s.header {
			s.plain[s.pos] ^= s.prePlain[s.pos]
		} else {
			s.plain[s.pos] ^= s.out[s.preCrypt+s.pos]
		}
	}
	cipherBlock := append([]byte(nil), s.plain...)
	encipher(cipherBlock, s.key)
	copy(s.out[s.crypt:], cipherBlock)
	for s.pos = 0; s.pos < 8; s.pos++ {
		s.out[s.crypt+s.pos] ^= s.prePlain[s.pos]
	}
	copy(s.prePlain, s.plain)
	s.preCrypt = s.crypt
	s.crypt += 8
	s.pos = 0
	s.header = false
}

func encryptSession(data, key, noise []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, ErrInvalidKey
	}
	s := &sessionEncrypt{plain: make([]byte, 8), prePlain: make([]byte, 8), key: key, pos: 1, header: true}
	remaining := len(data)
	inputPos := 0
	pad := (remaining + 10) % 8
	if pad != 0 {
		pad = 8 - pad
	}
	s.pos = pad
	s.out = make([]byte, pad+remaining+10)
	s.plain[0] = (noise[0] & 248) | byte(pad)
	for i := 1; i <= pad; i++ {
		s.plain[i] = noise[i]
	}
	s.pos = pad + 1
	for padding := 1; padding <= 2; {
		if s.pos < 8 {
			s.plain[s.pos] = noise[pad+padding]
			s.pos++
			padding++
		}
		if s.pos == 8 {
			s.block()
		}
	}
	for remaining > 0 {
		if s.pos < 8 {
			s.plain[s.pos] = data[inputPos]
			s.pos++
			inputPos++
			remaining--
		}
		if s.pos == 8 {
			s.block()
		}
	}
	for padding := 1; padding <= 7; {
		if s.pos < 8 {
			s.plain[s.pos] = 0
			s.pos++
			padding++
		}
		if s.pos == 8 {
			s.block()
		}
	}
	return s.out, nil
}

// sessionDecrypt mirrors the reference's bArr3/prePlain/preCrypt indexes.
type sessionDecrypt struct {
	data, key, prePlain, out           []byte
	pos, preCrypt, crypt, contextStart int
}

func (s *sessionDecrypt) block() {
	for s.pos = 0; s.pos < 8; s.pos++ {
		if s.contextStart+s.pos >= len(s.data) {
			return
		}
		s.prePlain[s.pos] ^= s.data[s.crypt+s.pos]
	}
	decipher(s.prePlain, s.key)
	s.contextStart += 8
	s.crypt += 8
	s.pos = 0
}
func decryptSession(data, key []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, ErrInvalidKey
	}
	if len(data)%8 != 0 || len(data) < 16 {
		return nil, ErrDecrypt
	}
	s := &sessionDecrypt{data: data, key: key, prePlain: append([]byte(nil), data[:8]...), crypt: 8, contextStart: 8}
	decipher(s.prePlain, key)
	pad := int(s.prePlain[0] & 7)
	s.pos = pad + 1
	remaining := len(data) - pad - 10
	if remaining < 0 {
		return nil, ErrDecrypt
	}
	s.out = make([]byte, remaining)
	source := make([]byte, 8)
	outPos := 0
	for padding := 1; padding <= 2; {
		if s.pos < 8 {
			s.pos++
			padding++
		}
		if s.pos == 8 {
			s.block()
			source = data
		}
	}
	for remaining != 0 {
		if s.pos < 8 {
			s.out[outPos] = source[s.preCrypt+s.pos] ^ s.prePlain[s.pos]
			outPos++
			remaining--
			s.pos++
		}
		if s.pos == 8 {
			s.preCrypt = s.crypt - 8
			s.block()
			source = data
		}
	}
	for padding := 1; padding < 8; {
		if s.pos < 8 {
			if source[s.preCrypt+s.pos]^s.prePlain[s.pos] != 0 {
				return nil, ErrDecrypt
			}
			s.pos++
		}
		if s.pos == 8 {
			s.preCrypt = s.crypt
			s.block()
			source = data
		}
		padding++
	}
	return s.out, nil
}
