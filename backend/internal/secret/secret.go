// Package secret encrypts the few secrets Oblak keeps in its database, such as
// Docker agent tokens (ADR-0009), so a copy of the database alone gives
// nobody access to a Docker host.
//
// It's AES-256-GCM with a random nonce per value. Stored values look like
// "enc:v1:<base64>"; values without that prefix were written before
// encryption existed and are read as they are.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// KeySize is the key length: 32 bytes, for AES-256.
const KeySize = 32

const prefix = "enc:v1:"

// ErrWrongKey means a value can't be decrypted: the key isn't the one it was
// encrypted with, or the value was changed.
var ErrWrongKey = errors.New("secret: can't decrypt a stored secret; is this the key the database was written with?")

// Box encrypts and decrypts values with one key.
type Box struct {
	aead cipher.AEAD
}

// New returns a Box for a KeySize-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secret: the key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts a value. The empty string stays empty, so "no token yet"
// still reads as no token.
func (b *Box) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a value written by Seal. A value without the prefix is
// returned unchanged: it predates encryption.
func (b *Box) Open(stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", ErrWrongKey
	}
	nonce, ct := raw[:b.aead.NonceSize()], raw[b.aead.NonceSize():]
	plain, err := b.aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", ErrWrongKey
	}
	return string(plain), nil
}

// IsSealed reports whether a stored value is encrypted.
func IsSealed(stored string) bool {
	return strings.HasPrefix(stored, prefix)
}

// LoadKey returns the key: from encoded (base64) if it isn't empty, else from
// the file at path, which is created with a new random key if it doesn't
// exist yet. created reports that.
func LoadKey(encoded, path string) (key []byte, created bool, err error) {
	if encoded != "" {
		key, err := decodeKey(encoded)
		if err != nil {
			return nil, false, fmt.Errorf("OBLAK_SECRET_KEY: %w", err)
		}
		return key, false, nil
	}

	data, err := os.ReadFile(path)
	if err == nil {
		key, err := decodeKey(string(data))
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", path, err)
		}
		return key, false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}

	key = make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, false, err
	}
	// O_EXCL: never overwrite a key another process just wrote.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("create the secret key file: %w", err)
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n"); err != nil {
		f.Close()
		return nil, false, err
	}
	if err := f.Close(); err != nil {
		return nil, false, err
	}
	return key, true, nil
}

func decodeKey(s string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(key) != KeySize {
		return nil, fmt.Errorf("must be %d bytes in base64 (make one with: openssl rand -base64 32)", KeySize)
	}
	return key, nil
}
