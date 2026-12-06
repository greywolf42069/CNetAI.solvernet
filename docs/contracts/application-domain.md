# ApplicationDomain

> **Status:** Candidate Huff primitive; implements a proposed profile, not an accepted protocol specification  
> **Canonical source:** `contracts/huff/ApplicationDomain.huff`  
> **Reference:** `test/reference/application-domain-reference.mjs`  
> **Last updated:** 2026-12-06

## Why this contract exists

A capability's application namespace must be deterministic across clients and must distinguish the same application identifier when either its namespace version or chain trust profile changes. Leaving `applicationDomain` as an unexplained caller-supplied `bytes32` makes every downstream consumer responsible for independently reproducing the same preimage rules.

This primitive implements one proposed derivation in native Huff:

```
keccak256(abi.encode(
    ApplicationDomain type hash,
    applicationId,
    namespaceVersion,
    chainTrustProfileHash
))
```

It does not authenticate any of those inputs. In particular, a caller can supply an arbitrary chain-trust hash; the component that consumes the result must compare it with a verifier-pinned profile. This contract is a deterministic hash function, not a trust oracle.

## Why it is separate from CapabilityDigest

CapabilityDigest hashes a complete capability statement under EIP-712 and binds it to the current chain ID and verifying-contract address. It intentionally treats `applicationDomain` as opaque.

ApplicationDomain derives that opaque field from its proposed canonical preimage. Keeping these responsibilities separate gives each primitive one narrow invariant and avoids silently changing the established nine-field CapabilityDigest ABI.

## Candidate preimage

The proposed type string is:

```
ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)
```

The type hash is:

`0x0d655936d5065656f20b1c192ddca5903652e405430aac4d8c641fce335f0e4b`

The ABI preimage is four 32-byte words (128 bytes). The namespace version is a canonical uint32, zero-extended in its ABI word. The contract rejects non-canonical high bits, truncated calldata, trailing calldata, and unknown selectors.

The current synthetic profile vector derives:

`0xbf77fa8f14ab708026c3d232a3ba26b49cc9f75d0f9376324afc9829ff73b368`

The vector's application ID and trust-profile hash are deterministic test constants. They are not production identifiers or evidence of a valid chain checkpoint.

## Adversarial model and invariants

| ID | Invariant | Enforcement | Falsifying test |
|---|---|---|---|
| AD-INV-001 | Only the declared selector is accepted | MAIN dispatch | Unknown selector |
| AD-INV-002 | Exactly three ABI words follow the selector | Exact calldata-size check | Short and trailing calldata |
| AD-INV-003 | namespaceVersion is canonical uint32 | High-bit check | Non-canonical uint32 |
| AD-INV-004 | All three fields affect the derived commitment | Fixed preimage | Independent reference mutation checks |
| AD-INV-005 | The derivation is byte-for-byte stable | Type hash + ABI-word encoding | Synthetic profile vector |

Zero values are currently hashed rather than rejected. This is deliberate for a pure derivation primitive: semantic rules such as nonzero application IDs, version registration, and trust-profile authenticity belong to a registry/consumer that can enforce them. The contract does not prove that a namespace version begins at one or that an application ID is unique.

## Huff implementation notes

- No storage, logs, external calls, or delegatecalls.
- No loops or dynamic memory.
- Memory `0x00..0x1f` holds the type hash.
- Memory `0x20..0x7f` holds the three copied ABI words.
- Exactly `0x80` bytes are hashed.
- The only ABI canonicality restriction is the uint32 width of `namespaceVersion`; both bytes32 values are full-width.

## Adversarial inspiration

The design follows the broader cross-domain replay and confused-namespace failure class: a valid identifier interpreted under the wrong application version or trust context can attach authorization to an unintended domain. The derived test property is that mutating any one of the three preimage fields changes the output. This is a design inference, not a claim that a specific historical exploit is identical to this component.

## What remains deliberately unresolved

- The Private Collateral Commitment Profile V1 is still proposed. The type string and hash are candidate constants pending explicit protocol acceptance.
- The trust-profile hash must be pinned and authenticated by a downstream verifier; this component does not do that.
- Application ID uniqueness, namespace-version lifecycle, migration, and deprecation are not implemented.
- No stateful capability authorization, signature verification, nonce consumption, revocation, or delegation is implemented.
- No independent security review has been performed.

## Testing and provenance

The native Huff test suite covers the pinned vector, non-canonical uint32 rejection, unknown selector, short calldata, and trailing calldata. Zero namespace versions are not rejected by this pure derivation primitive; they are hashed like any other canonical uint32, and protocol-level registration rules remain external. The ethers reference recomputes the same vector and mutates each of the three inputs independently.

Hosted Huff CI run [47590930593](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590930593) passed on source revision `47f2c6dce99af748242ebacae13bc3430589efd9`. Baseline and relaxed-jump builds/tests and the ethers reference passed. The shared runtime opcode audit found no storage, log, or external-interaction opcodes in the decoded runtime of CapabilityDigest and the three candidate preimage primitives; runtime sizes and SHA-256 hashes were recorded in the workflow evidence artifact. The native suite contains five tests; the reference checks the canonical vector and three one-field mutations. The internal source review is recorded in `docs/research/APPLICATION-DOMAIN-HUFF-INTERNAL-REVIEW-0001.md`. Independent security review remains outstanding.

## Decision log

| Date | Change | Evidence |
|---|---|---|
| 2026-12-06 | Added a separate candidate Huff derivation primitive rather than changing CapabilityDigest's ABI | Proposed profile V1 and existing opaque-field boundary |
