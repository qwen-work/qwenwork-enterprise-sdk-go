# QwenWork Enterprise go SDK

Native Admin and App clients for QwenWork Enterprise. The SDK covers all 341 public HTTP/SSE operations in the pinned TypeScript baseline. Managed Agents use `agents` / `sessions`; QwenWork-native sessions use `native.sessions`.

The backend owns authorization and agent execution. This SDK does not run an agent loop. Admin API keys and App access tokens are separate client credentials. Use HTTPS origins; loopback HTTP is permitted for local tests.

## Contract and generation

`openapi/baseline.json` records the TypeScript commit and upstream contract commit. `openapi/operations.json` preserves TypeScript operation metadata (retry, idempotency, pagination, media and protocol). `openapi/normalized.json` is the normalized schema projection, including the existing upstream DTO corrections. Raw upstream snapshots are retained separately.

```sh
python3 scripts/generate.py
python3 scripts/generate.py --check
python3 -m unittest discover -s tests -p 'test_contract.py'
```

Generation is offline and deterministic. Python 3.10+ is needed only for generation and common contract checks in the Go/Java repositories. Package consumers use their language's native runtime. There is no runtime dependency on TypeScript or on an adjacent checkout.

See [the language guide](docs/usage.md), [all operations](docs/operations.md), and [review/verification notes](docs/review.md). Public package names and remote repository URLs are proposed identifiers; this delivery does not publish packages or create remote GitHub repositories.

## Common behavior

- 30-second request timeout and at most two retries by default. Non-idempotent writes are not retried. Optional-idempotency writes retry only with a key. Transient statuses: 408, 429, 502, 503, 504; Retry-After is respected within the request budget.
- Bearer authorization, request ID and structured API errors. Redirects are returned without following them, preventing credential forwarding.
- Lazy page/cursor/offset iterators, including nested collection envelopes and continuation-loop detection.
- SSE is consumed incrementally. Native streams require `done`; Managed Agents allow clean EOF and use opaque batch checkpoints. Closing a stream closes the subscription, not the server-side task. Reconnection is caller-controlled.
- Upload uses create → HTTPS signed PUT without business credentials → complete. Upload failures retain stage and session ID.
- Request maps preserve absent fields versus explicit JSON null. Generated model setters preserve wire names and extensible response values. Complex schema unions remain dynamic values; consult the pinned schemas when narrowing them.

## Development and releases

Each repository owns its build, tests and version. Change contracts through an explicitly pinned baseline update, then regenerate and review the inventory and all generated diffs. Do not edit generated files manually. CI checks drift and native tests; it never publishes automatically. Version the Go module using `v0.1.0` tags at its repository root. Python and Java package versions are in `pyproject.toml` / `pom.xml`.

Live integration checks require explicitly supplied environment variables. No SDK reads `.env.local` at runtime. Never commit credentials or reports containing business data.

Licensed under Apache-2.0.
