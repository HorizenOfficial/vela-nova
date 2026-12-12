package services

import (
	"errors"
	"testing"

	cryptotypes "github.com/HorizenOfficial/vela/pkg/common/crypto"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/require"
)

func TestGenerateKeysCompatibility(t *testing.T) {
	p521, secp := GenerateKeys()
	// Keep key material out of test output.
	_, err := crypto.ImportPrivateKeyP521FromHex(p521)
	require.True(t, err == nil, "invalid P521 key")
	_, err = crypto.ImportPrivateKeySecp256k1FromHex(secp)
	require.True(t, err == nil, "invalid secp256k1 key")
}

func TestGenerateKeysFailure(t *testing.T) {
	failure := errors.New("generator failed")

	t.Run("secp256k1", func(t *testing.T) {
		p521, secp, err := generateKeys(
			func() (*cryptotypes.PrivateKeySecp256k1, error) { return nil, failure },
			func() (*cryptotypes.PrivateKeyP521, error) {
				t.Fatal("P521 generator called after secp256k1 failure")
				return nil, nil
			},
		)
		require.ErrorIs(t, err, failure)
		require.ErrorContains(t, err, "secp256k1")
		require.Zero(t, len(p521)+len(secp))
	})

	t.Run("P521", func(t *testing.T) {
		p521, secp, err := generateKeys(
			crypto.GeneratePrivateKeySecp256k1,
			func() (*cryptotypes.PrivateKeyP521, error) { return nil, failure },
		)
		require.ErrorIs(t, err, failure)
		require.ErrorContains(t, err, "P521")
		require.Zero(t, len(p521)+len(secp))
	})
}
