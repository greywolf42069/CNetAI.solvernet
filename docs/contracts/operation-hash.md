# OperationHash

> **Status:** Candidate Huff primitive; implements a proposed profile, not an accepted protocol specification  
> **Canonical source:** `contracts/huff/OperationHash.huff`  
> **Reference:** `test/reference/operation-hash-reference.mjs`  
> **Last updated:** 2026-12-06

## Why this contract exists

A capability should identify a specific operation, not merely an application or an informal function name. The operation identity needs to bind the application namespace, immutable operation ID, input schema, output schema, and declared execution profile.

This primitive implements the proposed fixed-width typed preimage:

```
Operation(
    bytes32 applicationDomain,
    bytes32 operationId,
    bytes32 inputSchemaHash,
    bytes32 outputSchemaHash,
    bytes32 executionProfileHash
)
```

The returned value is `keccak256(abi.encode(typeHash, ...five fields))`. The implementation is native Huff and keeps the existing CapabilityDigest ABI untouched.

## What it does not prove

An operation hash is an identifier, not an execution proof. It does not prove that:
- the named input or output schema is safe or correctly implemented;
- the execution profile is truthful or enforceable;
- an evaluator ran the operation;
- an evaluator refrained from additional computations;
- the output obeys the declared disclosure policy.

Those properties require separate authorization, execution, proof, and disclosure mechanisms. This contract performs no storage writes, external calls, or authorization decisions.

## Candidate preimage and ABI

Type string:

```
Operation(bytes32 applicationDomain,bytes32 operationId,bytes32 inputSchemaHash,bytes32 outputSchemaHash,bytes32 executionProfileHash)
```

Type hash:

`0xbc6606c5c73e5114d4a28006b22f72c7f7b767ca59e7172a1aacea5c2cfa27af`

The calldata is exactly 164 bytes: a four-byte selector followed by five static ABI words. The preimage is six 32-byte words (192 bytes), beginning with the type hash. Every argument is bytes32, so there are no narrower integer or address canonicality checks.

The synthetic private-collateral profile vector derives:

`0x685341e3b79564b7d311ac42b17ed68aa693bcef62454d70b3b7d1a9080939c6`

## Security invariants

| ID | Invariant | Enforcement | Falsifying test |
|---|---|---|---|
| OP-INV-001 | Only the declared selector is accepted | MAIN dispatch | Unknown selector |
| OP-INV-002 | Exactly five ABI words follow the selector | Exact calldata-size check | Short and trailing calldata |
| OP-INV-003 | All five fields are included in the typed preimage | Fixed six-word preimage | Native full-vector and reference mutation checks |
| OP-INV-004 | The candidate encoding is deterministic | Type hash + ABI-word encoding | Synthetic profile vector |

## Adversarial inspiration

The operation identity addresses confused-deputy and cross-interface substitution risks: a valid authorization for one schema or output mode must not silently become authorization for another. The test mutates each of the five preimage fields independently and requires a different result. This is a design-derived property, not a claim that the hash alone enforces evaluator behavior.

## Huff implementation notes

- Exact calldata length: `0xa4` bytes.
- Memory `0x00..0x1f`: operation type hash.
- Memory `0x20..0xbf`: five argument words copied in calldata order.
- Hash length: `0xc0` bytes.
- No storage, logs, loops, external calls, or delegatecalls.
- Zero fields are hashed rather than semantically rejected; registration and profile-validity policy belong to a downstream consumer.

## Open questions

- The Private Collateral Commitment Profile V1 remains proposed, not accepted.
- Operation-ID uniqueness and immutable registration are not implemented.
- Schema and execution-profile registries are not implemented.
- No independent security review has been performed.

## Testing and provenance

The native Huff suite covers the pinned synthetic vector, unknown selector, short calldata, and trailing calldata. The ethers 6.17.0 reference independently derives the type hash and operation hash, then mutates each of the five fields independently.

Hosted Huff CI run [47590930593](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590930593) passed on source revision `47f2c6dce99af748242ebacae13bc3430589efd9`. Baseline and relaxed-jump builds/tests and the ethers reference passed. The shared runtime opcode audit found no storage, log, or external-interaction opcodes in the decoded runtime of this primitive or the other three reviewed primitives; runtime sizes and SHA-256 hashes were recorded in the workflow evidence artifact. The native suite contains four tests; the reference checks the type hash, canonical vector, and five one-field mutations. The internal source review is recorded in `docs/research/OPERATION-HASH-HUFF-INTERNAL-REVIEW-0001.md`. Independent security review remains outstanding.

## Decision log

| Date | Change | Evidence |
|---|---|---|
| 2026-12-06 | Added a separate candidate operation-identity derivation primitive | Proposed profile V1 and existing opaque operationHash field |
