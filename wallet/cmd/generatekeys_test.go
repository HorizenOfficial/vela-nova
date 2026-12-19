package cmd

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/require"
)

func TestGenerateKeysCmd(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cmd := NewGenerateKeysCommand().Command()
	cmd.SetArgs([]string{})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	require.NoError(t, cmd.Execute())
	require.Zero(t, stderr.Len())

	// Keep private keys out of assertion failures.
	lines := strings.Split(stdout.String(), "\n")
	require.Equal(t, 5, len(lines))
	require.True(t, lines[0] == "P521:" && lines[2] == "secp:" && lines[4] == "")
	_, err := crypto.ImportPrivateKeyP521FromHex(lines[1])
	require.True(t, err == nil, "invalid P521 key")
	_, err = crypto.ImportPrivateKeySecp256k1FromHex(lines[3])
	require.True(t, err == nil, "invalid secp256k1 key")
}

func TestGenerateKeysCmdFailure(t *testing.T) {
	failure := errors.New("generator failed")
	cmd := newGenerateKeysCommand(func() (string, string, error) {
		return "", "partial", failure
	})
	var stdout, stderr bytes.Buffer
	cmd.SetArgs([]string{})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	require.ErrorIs(t, cmd.Execute(), failure)
	require.Zero(t, stdout.Len())
	require.Equal(t, "Error: generator failed\n", stderr.String())
}

func TestGenerateKeysCmdWriteError(t *testing.T) {
	failure := errors.New("output unavailable")
	r, w := io.Pipe()
	require.NoError(t, r.CloseWithError(failure))
	defer w.Close()

	cmd := newGenerateKeysCommand(func() (string, string, error) {
		return "first", "second", nil
	})
	cmd.SetArgs([]string{})
	cmd.SetOut(w)
	cmd.SetErr(io.Discard)
	require.ErrorIs(t, cmd.Execute(), failure)
}
