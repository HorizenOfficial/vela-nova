package cmd

import (
	"context"
	"fmt"
	"math/big"

	"github.com/HorizenOfficial/vela/pkg/blockchain/contracts/processorendpoint"
	"github.com/HorizenOfficial/vela/pkg/common"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

// TriggerBackend is the chain access used by `deployapp --trigger`.
// blockchain.Client has no wrapper for submitDeployRequestWithTrigger, so the
// call is packed with the ProcessorEndpoint bindings and sent directly.
// *ethclient.Client and simulated.Client satisfy it.
//
// TODO: remove TriggerBackend, submitDeployRequestWithTrigger and
// unpackProcessorEndpointError once vela's blockchain.Client exposes
// SubmitDeployRequestWithTrigger; then use ChainCommand.BlockchainClient.
type TriggerBackend interface {
	bind.ContractBackend
	bind.DeployBackend
	ChainID(ctx context.Context) (*big.Int, error)
}

func parseTriggerAddress(value string) (ethCommon.Address, error) {
	if !ethCommon.IsHexAddress(value) {
		return ethCommon.Address{}, fmt.Errorf("--trigger: invalid address %q", value)
	}
	addr := ethCommon.HexToAddress(value)
	if addr == (ethCommon.Address{}) {
		return ethCommon.Address{}, fmt.Errorf("--trigger: zero address is not allowed")
	}
	return addr, nil
}

// requireContract fails if no code is deployed at addr (EOA or empty account).
func requireContract(ctx context.Context, backend bind.ContractCaller, addr ethCommon.Address) error {
	code, err := backend.CodeAt(ctx, addr, nil)
	if err != nil {
		return fmt.Errorf("--trigger: reading code at %s: %w", addr.Hex(), err)
	}
	if len(code) == 0 {
		return fmt.Errorf("--trigger: %s is not a contract (no code deployed)", addr.Hex())
	}
	return nil
}

// resolveTriggerBackend returns the injected backend, or dials Config.RpcUrl.
// The cleanup func is nil for the injected backend.
func (c *DeployAppCommand) resolveTriggerBackend(ctx context.Context) (TriggerBackend, func(), error) {
	if c.TriggerBackend != nil {
		return c.TriggerBackend, nil, nil
	}
	dialed, err := ethclient.DialContext(ctx, c.Config.RpcUrl)
	if err != nil {
		return nil, nil, err
	}
	return dialed, dialed.Close, nil
}

// submitDeployRequestWithTrigger sends ProcessorEndpoint.submitDeployRequestWithTrigger
// signed with the wallet key and returns the assigned application and request ids.
func (c *DeployAppCommand) submitDeployRequestWithTrigger(ctx context.Context, backend TriggerBackend, payload []byte, trigger ethCommon.Address, maxFeeValue *big.Int) (common.ApplicationIdType, common.RequestIdType, error) {
	processor := *c.Config.ProcessorEndpointAddress

	chainID, err := backend.ChainID(ctx)
	if err != nil {
		return 0, common.RequestIdType{}, fmt.Errorf("failed to retrieve chain ID: %w", err)
	}
	opts := bind.NewKeyedTransactor(c.Config.KeySecp.PrivateKey, chainID)
	opts.Context = ctx
	opts.Value = new(big.Int).Set(maxFeeValue)

	endpoint := processorendpoint.NewProcessorEndpoint()
	data := endpoint.PackSubmitDeployRequestWithTrigger(PROTOCOL_VERSION, payload, trigger)
	tx, err := bind.Transact(endpoint.Instance(backend, processor), opts, data)
	if err != nil {
		return 0, common.RequestIdType{}, fmt.Errorf("failed to submit transaction: %w", unpackProcessorEndpointError(endpoint, err))
	}

	receipt, err := bind.WaitMined(ctx, backend, tx.Hash())
	if err != nil {
		return 0, common.RequestIdType{}, fmt.Errorf("error waiting for tx inclusion: %w", err)
	}
	if receipt.Status != 1 {
		return 0, common.RequestIdType{}, fmt.Errorf("transaction %s failed", tx.Hash().Hex())
	}

	for _, vLog := range receipt.Logs {
		if vLog.Address != processor || len(vLog.Topics) == 0 {
			continue
		}
		if event, err := endpoint.UnpackDeployRequestSubmittedEvent(vLog); err == nil {
			return common.NewApplicationId(event.ApplicationId), event.RequestId, nil
		}
	}
	return 0, common.RequestIdType{}, fmt.Errorf("DeployRequestSubmitted event not found in tx %s", tx.Hash().Hex())
}

// unpackProcessorEndpointError mirrors BlockChainClient.UnpackProcessorEndpointError.
// TODO: drop with TriggerBackend (see above).
func unpackProcessorEndpointError(endpoint *processorendpoint.ProcessorEndpoint, chainErr error) error {
	raw, ok := ethclient.RevertErrorData(chainErr)
	if !ok || len(raw) < 4 {
		return fmt.Errorf("call returned error: %w", chainErr)
	}
	unpacked, err := endpoint.UnpackError(raw)
	if err != nil {
		return fmt.Errorf("call returned unknown error: %w", chainErr)
	}
	return fmt.Errorf("contract revert: %T", unpacked)
}
