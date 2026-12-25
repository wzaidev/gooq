// Package hash implements Acidify's MD5, SHA-1, SHA-256, and HMAC helpers
// using Go's standard cryptographic primitives.
package hash

import (
	"crypto/hmac"
	stdmd5 "crypto/md5"
	stdsha1 "crypto/sha1"
	stdsha256 "crypto/sha256"
)

const (
	MD5BlockSize     = 64
	MD5DigestSize    = 16
	SHA1BlockSize    = 64
	SHA1DigestSize   = 20
	SHA256BlockSize  = 64
	SHA256DigestSize = 32
)

// MD5 returns the 16-byte MD5 digest of data.
func MD5(data []byte) []byte {
	digest := stdmd5.Sum(data)
	return digest[:]
}

// MD5String returns the MD5 digest of the UTF-8 encoding of text.
func MD5String(text string) []byte { return MD5([]byte(text)) }

// SHA1 returns the 20-byte SHA-1 digest of data.
func SHA1(data []byte) []byte {
	digest := stdsha1.Sum(data)
	return digest[:]
}

// SHA1String returns the SHA-1 digest of the UTF-8 encoding of text.
func SHA1String(text string) []byte { return SHA1([]byte(text)) }

// SHA256 returns the 32-byte SHA-256 digest of data.
func SHA256(data []byte) []byte {
	digest := stdsha256.Sum256(data)
	return digest[:]
}

// SHA256String returns the SHA-256 digest of the UTF-8 encoding of text.
func SHA256String(text string) []byte { return SHA256([]byte(text)) }

// HMACMD5 returns HMAC-MD5(key, data), including hashing keys longer than 64 bytes.
func HMACMD5(key, data []byte) []byte {
	mac := hmac.New(stdmd5.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}

// HMACSHA1 returns HMAC-SHA1(key, data), including hashing keys longer than 64 bytes.
func HMACSHA1(key, data []byte) []byte {
	mac := hmac.New(stdsha1.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}

// HMACSHA256 returns HMAC-SHA256(key, data), including hashing keys longer than 64 bytes.
func HMACSHA256(key, data []byte) []byte {
	mac := hmac.New(stdsha256.New, key)
	_, _ = mac.Write(data)
	return mac.Sum(nil)
}
