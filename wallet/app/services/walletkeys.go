package services

import (
	"fmt"

	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
)

// GenerateKeys returns the P521 and secp256k1 private keys in hex.
// It returns two empty strings if either key cannot be generated.
//
// Deprecated: use GenerateKeysWithError to handle generation failures.
func GenerateKeys() (string, string) {
	p521, secp, err := GenerateKeysWithError()
	if err != nil {
		return "", ""
	}
	return p521, secp
}

// GenerateKeysWithError returns both private keys in hex or two empty strings and an error.
func GenerateKeysWithError() (string, string, error) {
	return generateKeys(crypto.GeneratePrivateKeySecp256k1, crypto.GeneratePrivateKeyP521)
}

func generateKeys(
	newSecp func() (*cryptotypes.PrivateKeySecp256k1, error),
	newP521 func() (*cryptotypes.PrivateKeyP521, error),
) (string, string, error) {
	secp, err := newSecp()
	if err != nil {
		return "", "", fmt.Errorf("generating secp256k1 key: %w", err)
	}
	p521, err := newP521()
	if err != nil {
		return "", "", fmt.Errorf("generating P521 key: %w", err)
	}
	return crypto.ExportPrivateKeyP521ToHex(p521), crypto.ExportPrivateKeySecp256k1ToHex(secp), nil
}
