# ADR-0006: Domain-bound capability commitment schema

- Status: Proposed for implementation review
- Date: 2026-12-05
- Scope: First narrow Huff EVM primitive

## Context

SolverNet needs a stable byte-level identity for a capability before it can sensibly discuss signatures, replay state, revocation, delegation, or result acceptance. The first EVM primitive should do one job: produce an EIP-712 digest for a fixed capability statement under the current chain and verifying contract.

This digest is a commitment format. It is not an authorization decision and does not establish that an evaluator performed an allowed computation.

## Decision

The first candidate schema was revised before acceptance to include explicit application namespace separation. The current candidate schema is:

`Capability(address issuer,address subject,bytes32 applicationDomain,bytes32 operationHash,bytes32 dataCommitment,bytes32 policyCommitment,uint48 validAfter,uint48 expiry,uint256 nonce)`

EIP-712 domain:

`EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)`

- Domain name: `CNetAI SolverNet Capability`
- Domain version: `1`
- `chainId`: read at execution using `CHAINID`
- `verifyingContract`: `ADDRESS` of the executing contract
- Digest: `keccak256(0x1901 || domainSeparator || structHash)`

The function accepts the nine struct fields as standard ABI words. The candidate contract requires an exact calldata length, rejects non-canonical high bits in address and uint48 words, and rejects `validAfter > expiry`. It returns the EIP-712 digest and stores no state.

`applicationDomain` is a stable, opaque 32-byte namespace commitment for the consuming application. An integration must define one canonical derivation for its application identity and require the expected value when verifying a capability. The hash contract does not derive or authenticate this field.

The operation, data, and policy fields are commitments, not free-form strings. Their canonical preimage formats must be specified by the subsystem that creates them; this contract does not interpret them.

## Why this boundary

A stateless digest primitive gives downstream components a shared commitment without prematurely selecting:
- signature algorithms or signer recovery;
- nonce consumption or replay-state ownership;
- delegation and revocation state machines;
- evaluator trust or FHE/functional-encryption enforcement;
- output disclosure policy;
- proof verification or result acceptance.

Including chain ID and verifying-contract address in the EIP-712 domain prevents a digest from being transparently reused across chains or contract instances, assuming callers verify the intended domain. Including `applicationDomain` in the capability struct separates applications that share one verifier contract, assuming each consumer checks its expected application namespace.

## Explicit non-claims

This contract does not:
- verify that `issuer` authorized the capability;
- prove that `issuer` controls a particular key;
- consume `nonce` or prevent replay;
- prove that `subject` performed or was restricted to an operation;
- authenticate the supplied `applicationDomain` or prove that it names the intended application; the consumer must compare it with an expected namespace;
- make `operationHash`, `dataCommitment`, or `policyCommitment` meaningful without separately specified preimages;
- prevent off-chain evaluation or output leakage;
- implement revocation, delegation, expiry enforcement, or result acceptance.

A consumer must independently enforce those properties.

## Candidate type hashes

The following constants were computed with Ethereum Keccak-256 (legacy Keccak padding, not FIPS SHA3-256):

- Domain type hash: `0x8b73c3c69bb8fe3d512ecc4cf759cc79239f7b179b0ffacaa9a75d522b39400f`
- Name hash: `0xbe8e4237e24ddf8face505f3d7bcdc7b6ffa49b74b3953091bff12c3457fdcd0`
- Version hash: `0xc89efdaa54c0f20c7adf612882df0950f5a951637e0307cdcb4c672f298b8bc6`
- Capability type hash: `0xfc680be5131b6ab0d3bbad3504785a017a442d8707eb2173ae7b010e6f8a24d1`

These values were cross-checked in the pinned CI reference suite using ethers 6.17.0 at commit `9ce72699a6a0444f2e2ac50f32887e0b94242cfc`. This verifies typed-data arithmetic, not the semantic safety of the schema.

## Required falsification tests

1. Same fields, same chain and contract produce the same digest.
2. Changing each individual field changes the digest.
3. Changing chain ID changes the digest.
4. Changing verifying-contract address changes the digest.
5. Reusing the same struct in a different contract instance does not produce the same digest.
6. Non-canonical address words revert.
7. Non-canonical uint48 words revert.
8. `validAfter > expiry` reverts; equality is accepted.
9. Short and trailing calldata revert.
10. An unknown selector reverts.
11. An independent EIP-712 reference implementation matches the Huff output.
12. Type-hash constants match independently computed Ethereum Keccak-256 vectors.

## Revisit conditions

Revisit the schema before downstream signature or state-machine work if:
- capability delegation requires an explicit parent identifier or delegation depth;
- the operation model needs a structured function identifier rather than a commitment;
- application namespace identity requires a typed address or structured app descriptor rather than the opaque bytes32 commitment;
- a time representation other than uint48 is required;
- a multi-chain capability intentionally needs a different domain model;
- the project chooses a different typed-data signing convention.

The current implementation and cross-language vectors are CI-verified, but no signature, registry, or enforcement contract should assume this schema is final until this ADR is accepted and the canonical preimage and time semantics are specified.
