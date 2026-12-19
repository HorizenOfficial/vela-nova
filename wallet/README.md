# Vela Nova Wallet

This is a command line wallet for the Vela Nova Wallet.

## Dependencies

This module depends on the `vela` repository.

## Building

Execute the following command to produce an executable:

```
go build -o novaw
```


## Usage instructions:

Launch the built executable  with the *help* option to obtain an help of all the commands available:

```
./novaw help
```

If you are starting a new wallet the first steps will be:

1. Generate new private keys with the command:

```
novaw generatekeys
```

2. Create a wallet.conf file by using the wallet.conf.template provided and inserting the keys produced in step 1

3. You are now ready for all the other actions: your keys will be automatically loaded at every execution.

**[Do not share the keys with anyone!]**

To fetch a deanonymization report from the authority service, configure `rpcUrl` (used to auto-detect chain ID) and `AuthorityServiceURL` in `wallet.conf` and run:

```
novaw downloadreport --report-id <hexReportId>
```

To deploy/update the WASM application artifact, configure these `wallet.conf` settings:

- `keySecp256k1`, `rpcUrl`, `ProcessorAddress`, `TeeAuthenticatorAddress` — chain connection and signing key. The wallet connects with them before uploading the WASM, so wrong values fail before anything is uploaded.
- `AuthorityServiceURL` — where the WASM is uploaded.
- `SubgraphURL`, `BlockchainPollingInterval`, `BlockchainPollingTimeout` — used to wait for the deploy confirmation.

Then run:

```
novaw deployapp --wasm /path/to/app.wasm --max-value-fee "100 wei"
```

This command uploads the WASM to authorityservice (`/deploy/upload`) and submits a deploy descriptor payload (`mode=artifact_ref`) on-chain.

Optional deploy parameters (mutually exclusive):

- `--allowed-tokens MOCK,0x...` — ERC-20 symbols/addresses to allowlist; translated into the deploy payload `{"allowedTokens":[...]}`.
- `--deploy-payload '<json>'` — arbitrary JSON sent verbatim as the deploy payload (constructor params). The only client-side check is that it is valid JSON.

To register a trigger contract for the new app, add `--trigger <address>` (combinable with either option above):

```
novaw deployapp --wasm /path/to/app.wasm --trigger 0x...
```

The deploy is then submitted with `submitDeployRequestWithTrigger`. Before uploading the WASM, the wallet checks that the address holds contract code and fails if it is an EOA, an empty account, or the zero address. The contract also rejects a trigger that is already registered to another app (`TriggerAlreadyRegistered`). It uses the same `wallet.conf` chain settings as a plain deploy.

Operational requirement: the wallet deploy sender must be allowed on-chain by `ProcessorEndpoint` (`DEPLOYER_ROLE`).
