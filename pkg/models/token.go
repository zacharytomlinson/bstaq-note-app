package models

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

type Token [32]byte

func NewToken() Token {
	var s Token
	rand.Read(s[:])
	return s
}

func (s Token) Digest() Digest { return sha256.Sum256(s[:]) }
func (s Token) Encode() string { return base64.RawURLEncoding.EncodeToString(s[:]) }
func DecodeToken(s string) (Token, bool) {
	var value Token
	if len(s) != base64.RawURLEncoding.EncodedLen(len(value)) {
		return value, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(value[:], []byte(s))
	return value, err == nil && n == len(value)
}

type Digest [sha256.Size]byte
