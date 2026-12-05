// Package credential implements the service token format shared with signing tools.
package credential

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"

	"github.com/api-go/crypto"
	"github.com/api-go/encoding"
	"github.com/api-go/rand"
	"github.com/api-go/safe"
)

const rootLabel = "api-go/service/root/v1:"
const tokenLabel = "api-go/service/token/v1:"
const rootPrefix = "service-root-v1."
const callerPrefix = "service-token-v1."

// NewRoot generates a random encrypted root for AccessTokenRoot.
func NewRoot(aes *crypto.Symmetric) (string, error) {
	if aes == nil {
		return "", errors.New("configuration AES is unavailable")
	}
	secret := rand.Bytes(32)
	defer safe.ZeroMemory(secret)
	payload := append([]byte(rootLabel), secret...)
	defer safe.ZeroMemory(payload)
	ciphertext, err := aes.EncryptBytes(payload)
	if err != nil {
		return "", errors.New("cannot encrypt service root")
	}
	return rootPrefix + encoding.URLBase64(ciphertext), nil
}

// OpenCaller opens a versioned token and reports whether the value is versioned.
func OpenCaller(aes *crypto.Symmetric, value string) (token []byte, versioned bool, err error) {
	if len(value) >= len(rootPrefix) && value[:len(rootPrefix)] == rootPrefix {
		return nil, true, errors.New("service root cannot be used as a caller token")
	}
	if len(value) < len(callerPrefix) || value[:len(callerPrefix)] != callerPrefix {
		return nil, false, nil
	}
	if aes == nil {
		return nil, true, errors.New("configuration AES is unavailable")
	}
	ciphertext, err := encoding.UnURLBase64(value[len(callerPrefix):])
	if err != nil {
		return nil, true, errors.New("invalid caller token encoding")
	}
	payload, err := aes.DecryptBytes(ciphertext)
	defer safe.ZeroMemory(payload)
	wire, ok := bytes.CutPrefix(payload, []byte(tokenLabel))
	if err != nil || !ok || len(wire) != 64 {
		return nil, true, errors.New("invalid encrypted caller token")
	}
	return bytes.Clone(wire), true, nil
}

// IsRootPayload identifies a decrypted service root.
func IsRootPayload(value []byte) bool { return bytes.HasPrefix(value, []byte(rootLabel)) }

// Issue opens a service root and encrypts the derived wire token for the caller.
func Issue(source, destination *crypto.Symmetric, encryptedRoot, caller, target string) (string, error) {
	token, err := Derive(source, encryptedRoot, caller, target)
	if err != nil {
		return "", err
	}
	defer safe.ZeroMemory(token)
	if destination == nil {
		return "", errors.New("caller AES is unavailable")
	}
	payload := append([]byte(tokenLabel), token...)
	defer safe.ZeroMemory(payload)
	encrypted, err := destination.EncryptBytes(payload)
	if err != nil {
		return "", errors.New("cannot encrypt caller token")
	}
	return callerPrefix + encoding.URLBase64(encrypted), nil
}

func Derive(aes *crypto.Symmetric, root, caller, target string) ([]byte, error) {
	if aes == nil || caller == "" || target == "" {
		return nil, errors.New("access token requires configuration AES, caller and target")
	}
	if len(root) < len(rootPrefix) || root[:len(rootPrefix)] != rootPrefix {
		return nil, errors.New("invalid service root format")
	}
	ciphertext, err := encoding.UnURLBase64(root[len(rootPrefix):])
	if err != nil {
		return nil, errors.New("invalid access token root encoding")
	}
	secret, err := aes.DecryptBytes(ciphertext)
	defer safe.ZeroMemory(secret)
	if err != nil || !IsRootPayload(secret) || len(secret) != len(rootLabel)+32 {
		return nil, errors.New("access token root must decrypt to at least 32 bytes")
	}
	mac := hmac.New(sha256.New, secret[len(rootLabel):])
	mac.Write([]byte("api-go/service/access-token/v1"))
	for _, name := range []string{caller, target} {
		mac.Write(binary.BigEndian.AppendUint64(nil, uint64(len(name))))
		mac.Write([]byte(name))
	}
	sum := mac.Sum(nil)
	defer safe.ZeroMemory(sum)
	token := make([]byte, hex.EncodedLen(len(sum)))
	hex.Encode(token, sum)
	return token, nil
}
