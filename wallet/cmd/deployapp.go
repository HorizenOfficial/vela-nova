package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"

	velacommon "github.com/HorizenOfficial/vela-common-go/common"
	runtimeapp "github.com/HorizenOfficial/vela-nova/payment-app/app"
	"github.com/HorizenOfficial/vela-nova/wallet/app"
	"github.com/HorizenOfficial/vela/pkg/blockchain"
	"github.com/HorizenOfficial/vela/pkg/common"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type DeployAppCommand struct {
	*app.ChainCommand
	maxFeeValue   string
	wasmPath      string
	confFile      string // path to wallet.conf for persisting ApplicationID
	allowedTokens []string
	deployPayload string      // raw JSON constructor params; mutually exclusive with allowedTokens
	triggerFlag   *pflag.Flag // distinguish an omitted --trigger from an explicitly empty address
	out           io.Writer   // command output; os.Stdout by default
}

func NewDeployAppCommand(config *app.Config, blockchainClient blockchain.Client, confFile string) *DeployAppCommand {
	return &DeployAppCommand{
		ChainCommand: app.NewChainCommand(config, blockchainClient),
		confFile:     confFile,
		out:          os.Stdout,
	}
}

type allowedTokensFlag struct{ pflag.Value }

func (f allowedTokensFlag) Set(value string) error {
	// StringSlice drops an empty occurrence, even between two valid flags.
	if value == "" {
		return errors.New("empty token list")
	}
	return f.Value.Set(value)
}

func (c *DeployAppCommand) Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deployapp",
		Short: `Uploads a wasm artifact and triggers app deployment`,
		Long:  `Uploads a wasm artifact to the authority service and submits a deploy request with an artifact descriptor payload.`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("deployapp takes no positional arguments. Pass --allowed-tokens as a comma-separated list without spaces")
			}
			return nil
		},
		RunE: runWalletCommand(c.Exec),
	}
	cmd.Flags().StringVarP(&c.maxFeeValue, "max-value-fee", "f", "100 wei", "Maximum fee value reserved for this request (e.g., 0.1 ETH)")
	cmd.Flags().StringVar(&c.wasmPath, "wasm", "", "Path to wasm module file to upload and deploy")
	cmd.Flags().StringSliceVar(&c.allowedTokens, "allowed-tokens", nil,
		"Comma-separated ERC-20 symbols or hex addresses to allowlist at deploy (ETH is always allowed). "+
			"Symbols are resolved via the wallet.conf token registry.")
	tokens := cmd.Flags().Lookup("allowed-tokens")
	tokens.Value = allowedTokensFlag{tokens.Value}
	cmd.Flags().StringVar(&c.deployPayload, "deploy-payload", "",
		"Arbitrary JSON string sent as the deploy payload (constructor params) to the app. "+
			"Only checked to be valid JSON. Cannot be combined with --allowed-tokens.")
	cmd.Flags().String("trigger", "",
		"Address of a trigger contract to register for the deployed app. "+
			"Must be an existing contract on the chain.")
	c.triggerFlag = cmd.Flags().Lookup("trigger")
	cmd.MarkFlagsMutuallyExclusive("allowed-tokens", "deploy-payload")
	_ = cmd.MarkFlagRequired("wasm")
	return cmd
}

// Exec runs the deploy flow outside of the Cobra wrapper. Exported so test
// drivers (wallet/testutil) can invoke it directly after setting flag-bound
// struct fields via cmd.Flags().Set(...).
func (c *DeployAppCommand) Exec(ctx context.Context) error {
	maxFeeValue, err := app.ParseEtherValue(c.maxFeeValue)
	if err != nil {
		return fmt.Errorf("invalid max fee amount: %w", err)
	}

	if strings.TrimSpace(c.wasmPath) == "" {
		return fmt.Errorf("--wasm is required")
	}

	if c.deployPayload != "" {
		if len(c.allowedTokens) > 0 {
			return fmt.Errorf("--deploy-payload cannot be used together with --allowed-tokens")
		}
		if !json.Valid([]byte(c.deployPayload)) {
			return fmt.Errorf("--deploy-payload is not valid JSON")
		}
	}

	withTrigger := c.triggerFlag != nil && c.triggerFlag.Changed
	var triggerAddr ethCommon.Address
	if withTrigger {
		if triggerAddr, err = parseTriggerAddress(c.triggerFlag.Value.String()); err != nil {
			return err
		}
	}

	serviceURL, err := c.resolveArtifactServiceURL()
	if err != nil {
		return err
	}

	ctorParams, err := c.constructorParams()
	if err != nil {
		return err
	}

	wasmBytes, err := os.ReadFile(c.wasmPath)
	if err != nil {
		return fmt.Errorf("failed to read wasm file %q: %w", c.wasmPath, err)
	}
	if len(wasmBytes) == 0 {
		return fmt.Errorf("wasm file %q is empty", c.wasmPath)
	}

	// Only a client created from wallet.conf uses its ProcessorAddress.
	if withTrigger && c.BlockchainClient == nil {
		processor := c.Config.ProcessorEndpointAddress
		if processor == nil || *processor == (ethCommon.Address{}) {
			return fmt.Errorf("missing required configuration: ProcessorAddress must be a non-zero address to deploy with a trigger")
		}
	}

	// Connect before the upload so bad chain settings or a bad trigger fail first.
	if err := c.InitChainClient(ctx); err != nil {
		return fmt.Errorf("error connecting to rpc node: %w", err)
	}
	defer c.CloseClient()
	if withTrigger {
		if err := requireContract(ctx, c.BlockchainClient, triggerAddr); err != nil {
			return err
		}
	}

	localSHABytes := sha256.Sum256(wasmBytes)
	localSHA := hex.EncodeToString(localSHABytes[:])
	expectedArtifactID := "sha256:" + localSHA

	uploadResp, err := uploadWASM(ctx, serviceURL, wasmBytes)
	if err != nil {
		return fmt.Errorf("failed to upload wasm artifact: %w", err)
	}
	if uploadResp.WasmSHA256 != localSHA {
		return fmt.Errorf("deploy upload hash mismatch: local=%s remote=%s", localSHA, uploadResp.WasmSHA256)
	}
	if uploadResp.ArtifactID != expectedArtifactID {
		return fmt.Errorf("deploy upload artifactId mismatch: expected=%s remote=%s", expectedArtifactID, uploadResp.ArtifactID)
	}

	deployPayload, err := json.Marshal(velacommon.DeployDescriptor{
		Mode:              velacommon.DeployModeArtifactRef,
		ArtifactID:        uploadResp.ArtifactID,
		WasmSHA256:        uploadResp.WasmSHA256,
		ConstructorParams: ctorParams,
	})
	if err != nil {
		return fmt.Errorf("failed to encode deploy descriptor payload: %w", err)
	}

	var (
		appID     common.ApplicationIdType
		requestID common.RequestIdType
	)
	if withTrigger {
		appID, requestID, _, err = c.BlockchainClient.SubmitDeployRequestWithTrigger(ctx, PROTOCOL_VERSION, deployPayload, triggerAddr, maxFeeValue)
	} else {
		appID, requestID, _, err = c.BlockchainClient.SubmitDeployRequest(ctx, PROTOCOL_VERSION, deployPayload, maxFeeValue)
	}
	if err != nil {
		return fmt.Errorf("error sending request to deploy app: %w", err)
	}

	fmt.Fprintf(c.out, "Deploy request submitted. Assigned ApplicationID: %d\n", appID)
	fmt.Fprintln(c.out, "Waiting for deploy confirmation from Vela")
	waitErr := c.WaitForDeployRequestCompleted(requestID, ctx)

	if waitErr != nil && !errors.Is(waitErr, app.ErrPollingTimeout) {
		// Explicit failure from the executor (e.g., invalid WASM, already deployed).
		// The application was NOT registered on-chain — do not persist the ApplicationID.
		return fmt.Errorf("deploy app failed: %w", waitErr)
	}

	// Persist the ApplicationID on success OR timeout.
	//
	// On timeout, the deploy may have succeeded on-chain but the subgraph confirmation
	// was not received in time. We save the ID so the user does not lose it.
	//
	// If the deploy actually failed on-chain despite the timeout (rare: requires the
	// subgraph to be down while the executor rejects the request), the user will see
	// an "invalid application ID" error on the next command. Recovery options:
	//   1. Re-run "deployapp" — it uploads the WASM again, gets a fresh appID, and
	//      overwrites the stale value in wallet.conf (old value is commented out).
	//   2. Manually check the subgraph or contract to verify registration, then
	//      edit wallet.conf if needed.
	if err := app.SaveApplicationID(c.confFile, appID); err != nil {
		return fmt.Errorf("failed to save ApplicationID to %s: %w", c.confFile, err)
	}
	fmt.Fprintf(c.out, "ApplicationID=%d saved to %s\n", appID, c.confFile)

	if waitErr != nil {
		// Timeout path — ID is saved but confirmation was not received.
		if withTrigger {
			return fmt.Errorf("deploy confirmation timed out (ApplicationID %d saved to %s; trigger %s stays registered only if the deploy succeeds): %w",
				appID, c.confFile, triggerAddr.Hex(), waitErr)
		}
		return fmt.Errorf("deploy confirmation timed out (ApplicationID %d saved to %s): %w", appID, c.confFile, waitErr)
	}

	fmt.Fprintf(c.out, "Deploy app completed successfully. ApplicationID: %d\n", appID)
	// The contract rolls the trigger back if the deploy fails, so report it only now.
	if withTrigger {
		fmt.Fprintf(c.out, "Trigger contract %s registered for ApplicationID %d\n", triggerAddr.Hex(), appID)
	}
	return nil
}

type deployUploadResponse struct {
	ArtifactID string `json:"artifactId"`
	WasmSHA256 string `json:"wasmSha256"`
}

func uploadWASM(ctx context.Context, baseURL string, wasm []byte) (*deployUploadResponse, error) {
	if len(wasm) == 0 {
		return nil, fmt.Errorf("wasm payload is empty")
	}

	baseURL = strings.TrimRight(baseURL, "/")

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fileWriter, err := writer.CreateFormFile("wasm", "app.wasm")
	if err != nil {
		return nil, fmt.Errorf("creating multipart payload: %w", err)
	}
	if _, err := fileWriter.Write(wasm); err != nil {
		return nil, fmt.Errorf("writing multipart payload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("closing multipart payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/deploy/upload", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upload wasm: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("deploy upload failed: %s", bytes.TrimSpace(body))
	}

	var out deployUploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decoding deploy upload response: %w", err)
	}
	return &out, nil
}

func (c *DeployAppCommand) resolveArtifactServiceURL() (string, error) {
	if c.Config != nil {
		if url := strings.TrimSpace(c.Config.AuthorityServiceURL); url != "" {
			return strings.TrimRight(url, "/"), nil
		}
	}

	return "", fmt.Errorf("authority service URL is required: set AuthorityServiceURL in wallet.conf")
}

func (c *DeployAppCommand) constructorParams() (velacommon.ConstructorParams, error) {
	if c.deployPayload != "" {
		return velacommon.ConstructorParams(c.deployPayload), nil
	}

	// Match the lowercase keys used by the guest and omit native ETH.
	var resolved []string
	seen := make(map[string]bool)
	for _, token := range c.allowedTokens {
		if strings.TrimSpace(token) == "" {
			return nil, fmt.Errorf("--allowed-tokens: empty token in list")
		}
		info, err := c.Config.Tokens.ResolveToken(token)
		if err != nil {
			return nil, fmt.Errorf("--allowed-tokens: %w", err)
		}
		if info.Address == ETH_TOKEN {
			continue
		}
		addr := strings.ToLower(info.Address.Hex())
		if !seen[addr] {
			seen[addr] = true
			resolved = append(resolved, addr)
		}
	}
	if len(resolved) == 0 {
		return nil, nil
	}
	params, err := json.Marshal(runtimeapp.DeployParams{AllowedTokens: resolved})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal constructor params: %w", err)
	}
	return params, nil
}
