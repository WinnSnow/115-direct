package wecom

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

func Signature(token, timestamp, nonce, encrypted string) string {
	parts := []string{token, timestamp, nonce, encrypted}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

// Encrypt encrypts plain XML/text using WeCom AES-256-CBC + PKCS7(32) framing.
func Encrypt(aesKey, corpID string, plain []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(aesKey) + "=")
	if err != nil || len(key) != 32 {
		return "", fmt.Errorf("invalid EncodingAESKey")
	}
	rand16 := make([]byte, 16)
	if _, err := rand.Read(rand16); err != nil {
		return "", err
	}
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(plain)))
	buf := make([]byte, 0, 20+len(plain)+len(corpID)+32)
	buf = append(buf, rand16...)
	buf = append(buf, lenBuf...)
	buf = append(buf, plain...)
	buf = append(buf, []byte(corpID)...)
	pad := 32 - (len(buf) % 32)
	if pad == 0 {
		pad = 32
	}
	buf = append(buf, bytes.Repeat([]byte{byte(pad)}, pad)...)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	encrypted := make([]byte, len(buf))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(encrypted, buf)
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func Decrypt(aesKey, expectedCorpID, encrypted string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(aesKey + "=")
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("invalid EncodingAESKey")
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil || len(raw)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("invalid encrypted payload")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key[:aes.BlockSize]).CryptBlocks(plain, raw)
	plain, err = unpad(plain)
	if err != nil || len(plain) < 20 {
		return nil, fmt.Errorf("invalid decrypted payload")
	}
	length := int(binary.BigEndian.Uint32(plain[16:20]))
	if length < 0 || 20+length > len(plain) {
		return nil, fmt.Errorf("invalid message length")
	}
	message, corpID := plain[20:20+length], string(plain[20+length:])
	if expectedCorpID != "" && corpID != expectedCorpID {
		return nil, fmt.Errorf("corp id mismatch")
	}
	return message, nil
}

func unpad(value []byte) ([]byte, error) {
	if len(value) == 0 {
		return nil, fmt.Errorf("empty padding")
	}
	n := int(value[len(value)-1])
	if n < 1 || n > 32 || n > len(value) {
		return nil, fmt.Errorf("bad padding")
	}
	if !bytes.Equal(value[len(value)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil, fmt.Errorf("bad padding")
	}
	return value[:len(value)-n], nil
}
