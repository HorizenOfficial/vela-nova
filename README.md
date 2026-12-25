# Horizen Vela Nova - Private Transfer Application

Privacy-preserving token transfer application for the Horizen Vela platform. Includes a WASM runtime for confidential transactions inside the TEE and a client-side wallet CLI.

> [!WARNING]
> **Vela Nova is a demo reference implementation and is not production-ready.** It shows how to build an application on the Horizen Vela platform and is intended for evaluation and testing only.
>
> - Do not use it with real funds or sensitive data.
> - APIs, state formats and wallet commands may change without notice or backward compatibility.
> - The [LICENSE](LICENSE) (Business Source License 1.1) does not permit production use before the Change Date. For other licensing arrangements, contact The Horizen Foundation.
> - Anyone building on this code is responsible for their own security review, testing and regulatory compliance.
>
> The software is provided "as is", without warranty of any kind.

[runtime/](runtime/) <br/>
Application runtime for Horizen Vela

[wallet/](wallet) <br/>
Client-side wallet CLI

## Deanonymization Reports

The application supports deanonymization reports for regulatory compliance. An authorized auditor can request a report that is generated inside the TEE, encrypted, and stored in the Authority Service.

Use the same wallet and application for the request and download. Copy the full `Report id` printed by either request below, including the application ID prefix.

```bash
REPORT_ID='<applicationID>_<hex>'
novaw downloadreport --report-id "$REPORT_ID" --dest report.json
```

By default, `report.json` contains `applicationId`, `requestId`, `authority` and the decrypted `reportData`. Keep the file private. To save the encrypted report, add `--decrypt=false` and choose a separate destination.

The examples below show just `reportData`. Amounts and balances are hexadecimal strings in each asset's smallest unit. The zero address represents ETH (in wei). For ERC-20 tokens, the key is the token contract address.

### Report Types

#### Balances Snapshot (default)

```bash
novaw requestreport
```

This snapshot includes every account's current balances by asset and the application nonce. Here Alice deposited 3 ETH, sent Bob 1 ETH and withdrew 1 ETH. Each account has 1 ETH left.

```json
{
  "accounts": {
    "0x1111111111111111111111111111111111111111": {
      "address": "0x1111111111111111111111111111111111111111",
      "balances": { "0x0000000000000000000000000000000000000000": "0xde0b6b3a7640000" }
    },
    "0x2222222222222222222222222222222222222222": {
      "address": "0x2222222222222222222222222222222222222222",
      "balances": { "0x0000000000000000000000000000000000000000": "0xde0b6b3a7640000" }
    }
  },
  "nonce": 3
}
```

#### Transaction History

```bash
novaw requestreport --report-type tx_history --address 0x1111111111111111111111111111111111111111
```

Nova keeps the **last 50 transactions across the entire application**. It filters those records by sender or recipient, then applies any `--from-timestamp` and `--to-timestamp` bounds. Both bounds are inclusive Unix timestamps in seconds. The filters only affect `transactions`. The address's current `balances` can be nonzero even when no transactions match.

For Alice, the same three operations produce the following report.

```json
{
  "address": "0x1111111111111111111111111111111111111111",
  "balances": { "0x0000000000000000000000000000000000000000": "0xde0b6b3a7640000" },
  "transactions": [
    {
      "type": "deposit",
      "from": "0x1111111111111111111111111111111111111111",
      "to": "0x1111111111111111111111111111111111111111",
      "tokenAddress": "0x0000000000000000000000000000000000000000",
      "amount": "0x29a2241af62c0000",
      "nonce": 1,
      "timestamp": 1700000000
    },
    {
      "type": "transfer",
      "from": "0x1111111111111111111111111111111111111111",
      "to": "0x2222222222222222222222222222222222222222",
      "tokenAddress": "0x0000000000000000000000000000000000000000",
      "amount": "0xde0b6b3a7640000",
      "nonce": 2,
      "timestamp": 1700000010,
      "invoice_id": "INV-001"
    },
    {
      "type": "withdrawal",
      "from": "0x1111111111111111111111111111111111111111",
      "to": "0x1111111111111111111111111111111111111111",
      "tokenAddress": "0x0000000000000000000000000000000000000000",
      "amount": "0xde0b6b3a7640000",
      "nonce": 3,
      "timestamp": 1700000020
    }
  ]
}
```
