package common

import "unicode/utf16"

// Equal implements SessionStore's content-based Kotlin equals, including its
// transient key-exchange fields.
func (s *SessionStore) Equal(other *SessionStore) bool {
	if s == nil || other == nil {
		return s == nil && other == nil
	}
	left, right := s.Clone(), other.Clone()
	if left.UIN != right.UIN || left.UID != right.UID || left.DeviceName != right.DeviceName {
		return false
	}
	if !bytesEqual(left.A2, right.A2) || !bytesEqual(left.D2, right.D2) || !bytesEqual(left.D2Key, right.D2Key) ||
		!bytesEqual(left.TGTGT, right.TGTGT) || !bytesEqual(left.EncryptedA1, right.EncryptedA1) ||
		!bytesEqual(left.NoPicSig, right.NoPicSig) || !bytesEqual(left.QRSig, right.QRSig) ||
		!bytesEqual(left.GUID, right.GUID) ||
		!nullableBytesEqual(left.KeySig, right.KeySig) || !nullableBytesEqual(left.ExchangeKey, right.ExchangeKey) {
		return false
	}
	if !optionalInt64Equal(left.CredentialsUpdatedAtEpochSeconds, right.CredentialsUpdatedAtEpochSeconds) {
		return false
	}
	return optionalStringEqual(left.UnusualCookies, right.UnusualCookies)
}

// Hash implements the same 31-based field combination as SessionStore.hashCode.
func (s *SessionStore) Hash() int32 {
	if s == nil {
		return 0
	}
	s = s.Clone()
	result := kotlinLongHash(s.UIN)
	result = 31*result + kotlinStringHash(&s.UID)
	result = 31*result + kotlinBytesHash(s.A2)
	result = 31*result + kotlinBytesHash(s.D2)
	result = 31*result + kotlinBytesHash(s.D2Key)
	result = 31*result + kotlinBytesHash(s.TGTGT)
	result = 31*result + kotlinBytesHash(s.EncryptedA1)
	result = 31*result + kotlinBytesHash(s.NoPicSig)
	result = 31*result + kotlinBytesHash(s.QRSig)
	result = 31*result + kotlinBytesHash(s.GUID)
	result = 31*result + kotlinStringHash(&s.DeviceName)
	if s.CredentialsUpdatedAtEpochSeconds != nil {
		result = 31*result + kotlinLongHash(*s.CredentialsUpdatedAtEpochSeconds)
	} else {
		result = 31 * result
	}
	result = 31*result + kotlinNullableBytesHash(s.KeySig)
	result = 31*result + kotlinNullableBytesHash(s.ExchangeKey)
	result = 31*result + kotlinStringHash(s.UnusualCookies)
	return result
}

func bytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func nullableBytesEqual(left, right []byte) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return bytesEqual(left, right)
}

func optionalInt64Equal(left, right *int64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func optionalStringEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func kotlinLongHash(value int64) int32 {
	return int32(uint64(value) ^ (uint64(value) >> 32))
}

func kotlinStringHash(value *string) int32 {
	if value == nil {
		return 0
	}
	var result int32
	for _, codeUnit := range utf16.Encode([]rune(*value)) {
		result = 31*result + int32(codeUnit)
	}
	return result
}

func kotlinBytesHash(value []byte) int32 {
	result := int32(1)
	for _, b := range value {
		result = 31*result + int32(int8(b))
	}
	return result
}

func kotlinNullableBytesHash(value []byte) int32 {
	if value == nil {
		return 0
	}
	return kotlinBytesHash(value)
}
