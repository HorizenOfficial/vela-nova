package cmd

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetAddressCmd(t *testing.T) {
	// Redirect stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	var key, _ = crypto.GeneratePrivateKeySecp256k1()
	expectedAddress := key.PublicKey().Address()

	// Execute the command
	cmd := NewGetAddressCommand(&app.Config{
		KeySecp: key,
	}).Command()
	cmd.SetArgs([]string{})
	runErr := cmd.Execute()

	// Restore stdout
	w.Close()
	os.Stdout = old
	require.NoError(t, runErr)

	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	assert.Contains(t, output, expectedAddress)
}
