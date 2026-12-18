# Changelog

## 0.4.0 (Unreleased)

### Features
* **Deploy with trigger** — `novaw deployapp --trigger <address>` registers a trigger contract for the new app via `ProcessorEndpoint.submitDeployRequestWithTrigger`. The wallet fails before uploading the WASM if the address has no contract code.

### Changes
* **Vela v0.4.0** — `vela` and `vela-common-go` bumped from v0.3.0 to v0.4.0 in both modules. Rebuild `payment_app.wasm` and `novaw`. Vela v0.4.0 changes the Manager DB format: it needs a new Vela deployment, and apps deployed on an earlier instance cannot be upgraded, so the payment app must be deployed again.
* **Deploy connects before uploading** — `novaw deployapp` now connects to the chain before uploading the WASM, also without `--trigger`. Wrong chain settings in `wallet.conf` fail before anything is uploaded.

## 0.3.0

### Features
* **Generic deploy payload** — `novaw deployapp --deploy-payload '<json>'` sends arbitrary JSON as the deploy payload. Mutually exclusive with `--allowed-tokens`.

### Changes
* **Vela v0.3.0** — `vela` and `vela-common-go` bumped from v0.2.0 to v0.3.0 in both modules. Rebuild `payment_app.wasm` and `novaw`.
* **Wasmtime v50** — `wasmtime-go` bumped to v50.0.0 (via `vela`).
* **`load_module` export removed (ABI)** — the WASM module no longer exports `load_module`. Use `deploy`.

