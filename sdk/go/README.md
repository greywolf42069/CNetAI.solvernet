# SolverNet Go SDK (prototype)

This module is intentionally independent from 'prototypes/mpt-go'. The MPT adapter currently has a comparatively large dependency graph; the chain SDK must not inherit it.

## Current scope

The first prototype implements a deterministic, domain-separated canonical-record encoding and an in-memory append validator. It binds chain identity, height, parent hash, protocol epoch, execution-profile digest, transaction commitment, state commitment, evidence digest, and an explicit transition commitment.

It currently does **not** implement:
- consensus or finality;
- durable storage or crash recovery;
- transaction execution or a VM;
- peer networking or synchronization;
- authenticated state proofs;
- a canonical SOLVER ledger, token, bridge, or asset custody;
- production migration verification.

A non-zero transition digest is only a commitment to a separately defined transition manifest. It is not proof that a migration is correct. Likewise, a record hash is not proof of consensus acceptance or data availability.

## Run tests

```sh
cd sdk/go
go test ./...
go test -race ./...
go vet ./...
```

The module currently uses only the Go standard library. Dependency and resource budgets will be measured in CI rather than asserted without evidence.

## Next implementation gates

1. Add a canonical epoch-transition manifest with old/new profile and state commitments, migration artifact digest, and independent validation evidence.
2. Add durable append-only storage with atomic head updates and crash-recovery tests.
3. Add deterministic replay fixtures across supported Go versions and architectures.
4. Add a minimal local-chain CLI only after the history/state boundary is reviewed.
5. Keep consensus, networking, and SOLVER asset settlement as separately reviewed modules.
