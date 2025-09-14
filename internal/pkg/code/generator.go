package code

import (
	"crypto/rand"
	"encoding/base64"
)

const n = 16

func GenerateCode() (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
