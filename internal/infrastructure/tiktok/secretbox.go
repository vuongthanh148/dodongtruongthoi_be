package tiktok

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// Box seals small secrets (the TikTok access token) for storage in the
// database. The key is derived from the app secret, so a database dump alone
// does not reveal the token; rotating the app secret means re-authorizing.
type Box struct{ aead cipher.AEAD }

func NewBox(appSecret string) (*Box, error) {
	if appSecret == "" {
		return nil, errors.New("app secret required to encrypt the token")
	}
	key := sha256.Sum256([]byte("dodong/tiktok-token/v1|" + appSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

func (b *Box) Seal(plain string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (b *Box) Open(sealed string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", errors.New("stored token unreadable")
	}
	nonce, body := raw[:b.aead.NonceSize()], raw[b.aead.NonceSize():]
	plain, err := b.aead.Open(nil, nonce, body, nil)
	if err != nil {
		return "", errors.New("stored token unreadable (app secret changed?)")
	}
	return string(plain), nil
}
