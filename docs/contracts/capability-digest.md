# CapabilityDigest

> **Status:** CI-verified candidate primitive; internal source review recorded; independent security review pending  
> **Canonical source:** `contracts/huff/CapabilityDigest.huff`  
> **Design decision:** Proposed in ADR-0006; schema semantics remain open  
> **Last updated:** 2026-12-05

## Why this contract exists

Before SolverNet can verify signatures, consume nonces, revoke grants, or accept computation results, every component needs to agree on exactly which capability statement is being discussed. If two components encode the same logical statement differently, or omit chain or application context, signatures and state references can attach to the wrong thing.

CapabilityDigest computes one EIP-712 digest for one fixed schema. It does not decide whether the capability is valid, whether its issuer is trusted, or whether an evaluator obeyed it.

The trust boundary is deliberately modest: the caller supplies nine ABI words; the contract validates structural canonicality and hashes them under the current chain and contract address. Consumers remain responsible for signature verification and all stateful policy.

## The design story

The first project model tried to combine issuer, subject, application namespace, operation, data and policy commitments, expiry, nonce, delegation, revocation, and output policy. That was too much for a first contract. A typed-data hash is not an authorization protocol.

The capability-enforcement research established that a signed policy document does not constrain a malicious evaluator. The ERC-8525 review also highlighted the danger of state labels implying stronger facts than the system actually verifies. The first EVM component therefore makes no enforcement or execution claim.

EIP-712 gives the statement a typed, domain-separated digest. Its domain binds chain ID and verifying-contract address at runtime. The struct includes an opaque `applicationDomain` namespace commitment plus commitments for operation, data, and policy. Consumers must compare `applicationDomain` with their own expected namespace; the digest primitive does not authenticate that mapping. For the Private Collateral Verification proposal, that expected namespace must be derived with the configured chain trust-profile hash as well as application ID and namespace version. This is necessary because the current EIP-712 domain binds chain ID and verifying-contract address, but not the fork-aware chain trust profile. CapabilityDigest itself still treats `applicationDomain` as opaque and does not enforce the derivation; the downstream consumer must pin and compare the expected value.

The implementation rejects:
- a non-exact calldata length;
- a wrong selector;
- addresses with nonzero upper 96 bits;
- uint48 values with nonzero upper 208 bits;
- a validity interval whose start is later than its expiry.

It touches no storage and makes no external calls.

## Current implementation

### Interface

`hashCapability(address,address,bytes32,bytes32,bytes32,bytes32,uint48,uint48,uint256)`

The nine fields, in order, are issuer, subject, applicationDomain, operationHash, dataCommitment, policyCommitment, validAfter, expiry, and nonce.

The accepted calldata length is exactly 292 bytes (`0x124`): four selector bytes plus nine 32-byte ABI words.

### Execution path

1. Dispatch on the canonical function selector.
2. Require exact calldata length.
3. Copy the nine argument words into scratch memory.
4. Reject non-canonical address and uint48 words.
5. Reject `validAfter > expiry`.
6. Hash the ten-word EIP-712 struct preimage.
7. Hash the five-word domain preimage using live `CHAINID` and `ADDRESS`.
8. Hash exactly 66 bytes: `0x1901 || domainSeparator || structHash`.
9. Return one 32-byte digest.

The scratch-memory layout and stack discipline are documented in the Huff source header. No storage, logs, external calls, delegatecalls, or Solidity-managed allocation are used.

### Semantics not established here

- The contract does not compare either timestamp with `block.timestamp`.
- Equality of `validAfter` and `expiry` is structurally accepted; whether the eventual authorization window is closed or half-open remains a protocol decision.
- `nonce` is only committed. It is not consumed or checked for uniqueness.
- `applicationDomain`, `operationHash`, `dataCommitment`, and `policyCommitment` are opaque bytes32 values to this contract. Candidate preimages and derivations are now specified and cross-checked in `docs/research/PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md`, but that profile remains proposed and unaccepted.
- A caller can ask for a digest over any field values that pass structural validation. This is intentional and is not an authorization gate.

## Adversarial inspiration

| Failure class | Defensive lesson | Property or test |
|---|---|---|
| EIP-712 domain confusion | Bind chain and verifying contract | Chain/contract digest divergence |
| ABI decoder differentials | Reject non-canonical words and trailing bytes | Dirty-high-bit and exact-length rejection |
| Signed-message replay | Commit a nonce and domain context, while recognizing that hashing alone does not consume the nonce | Mutation tests; downstream replay tests remain required |
| Confused application namespace | Bind an application namespace in the struct and require consumers to compare it | Application-domain field mutation |

These are general failure classes, not claims that the candidate contract is exploitable or that hashing alone prevents replay.

## Threat model

- **Assets:** Unambiguous capability identity; correct chain/contract binding; deterministic interpretation of fixed-width fields.
- **Assumptions:** EVM execution semantics; correct Huff compiler output; callers and downstream verifiers use the same schema and domain.
- **Attacker capabilities:** Arbitrary callers, malformed calldata, chosen field values, cross-chain/contract replay attempts, and encoding ambiguity attempts.
- **Collusion assumptions:** None; this contract has no quorum or key-share logic.
- **Non-goals:** Signature verification, signer authentication, nonce consumption, revocation, delegation, evaluator restrictions, confidentiality, output-leakage prevention, proof verification, and result acceptance.

## Security invariants

| ID | Invariant | Enforcing code | Falsifying test |
|---|---|---|---|
| CD-INV-001 | Only the declared selector is accepted | `MAIN` | Unknown selector reverts |
| CD-INV-002 | Only exact ABI calldata length is accepted | `HASH_CAPABILITY` | Truncated and trailing calldata revert |
| CD-INV-003 | Address words are canonical 160-bit values | issuer/subject checks | Dirty high bits revert |
| CD-INV-004 | uint48 words are canonical | validAfter/expiry checks | Dirty high bits revert |
| CD-INV-005 | `validAfter` is not greater than `expiry` | interval check | Reversed interval reverts; equality accepted |
| CD-INV-006 | Digest is bound to chain ID and verifying contract | EIP-712 domain | Chain/contract differential tests |
| CD-INV-007 | All nine capability fields affect the struct hash | struct preimage | One-field-at-a-time mutation tests |
| CD-INV-008 | Final digest uses exact 66-byte EIP-712 envelope | final preimage | Independent reference-vector comparison |

## Alternatives and tradeoffs

- **Raw `keccak256(abi.encode(...))`:** simpler, but does not establish the EIP-712 typed-data convention expected by wallets and typed-data tooling.
- **Dynamic bytes for operation/policy:** deferred; canonical preimage rules and dynamic ABI handling would enlarge the first review surface.
- **Stateful registry:** deferred. Nonce consumption, revocation, and authorization require explicit state-machine decisions.
- **Signature verification in this contract:** deferred until signer model and algorithm selection are settled.

## Testing and review history

**CI status:** passed on the recorded source commit.

Current Huff source/tests and the complete ethers commitment/opening references were checked at commit `61e0c2acea932f561d6bea0636d39cc8e5b1a306`, workflow run [47586893951](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47586893951).

| Check | Result |
|---|---|
| Huff Neo 1.7.1 install on Ubuntu 24.04 x86-64 | Passed |
| Baseline compile, Cancun target | Passed |
| Relaxed-jump compile, Cancun target | Passed |
| Native base tests, baseline | 22/22 |
| Alternate verifying-contract test, baseline | 1/1 |
| Native base tests, relaxed jumps | 22/22 |
| Alternate verifying-contract test, relaxed jumps | 1/1 |
| Independent ethers 6.17.0 reference | 20/20 assertions |
| Canonical function selector | `0x3a507b61`, passed |
| Independent security review | Not performed |

The 20 EIP-712 reference assertions cover the selector, EIP-712 type/name/version hashes, domain separator, struct hash, final digest, chain-ID separation, alternate verifying-contract separation, equal-validity-boundary vector, one-field mutations for all nine struct fields, and the maximum canonical values for both uint48 validity fields, uint256 nonce, both addresses, and all four bytes32 fields.


### Private collateral composition vector

The native test `PRIVATE_COLLATERAL_PROFILE_BINDS_TO_CAPABILITY_DIGEST` now feeds the independently derived applicationDomain, operationHash, dataCommitment, and policyCommitment from the proposed Private Collateral Commitment Profile V1 into this Huff contract. It expects the final digest `0x5955b5880fd3877dbf10f5a461ea714601a3098f029536cb708cbef539e1f7e7`. It passes in both baseline and relaxed-jump builds. The companion ethers script verifies every intermediate value against `test/fixtures/collateral/collateral-commitment-profile-v1.json`; the Go/Geth suite independently recomputes the same vector. JavaScript and Go opening checks reject all seven claim-word mutations, wrong/zero factors, wrong schema hashes, wrong payload lengths, threshold/output-mode changes, and cross-factor reuse. This is synthetic composition evidence, not owner acceptance of the profile or a privacy proof.

### Additional width-boundary evidence

A full-width boundary vector was added after the initial review. It uses maximum canonical 160-bit addresses, maximum bytes32 values, `validAfter = expiry = 2^48 - 1`, and `nonce = 2^256 - 1`. The Huff native runner and ethers 6.17.0 independently agree on digest:

`0xcdd0f3d4ac4c4e86315323ec862ab1e2dd04c48ab9f58290d1f8a2076de7a150`

The new native test passes in both baseline and relaxed-jump builds. The native runner reports 4,487 gas for this maximum-width vector; this remains test-runner telemetry, not a deployment gas benchmark.

### Build measurements

| Artifact | Baseline | Relaxed jumps |
|---|---:|---:|
| Creation bytecode | 390 bytes | 383 bytes |
| Runtime bytecode | 380 bytes | 373 bytes |

Relaxed jumps reduce runtime size by seven bytes (1.84%). This is a code-size result, not evidence of lower execution gas. Earlier schema builds had different bytecode sizes; those measurements must not be carried forward to this source.

- Baseline runtime SHA-256: `9cb9170a9b08d570668e37321e990b27f0724432a2ee9e0ce256b19647354d8d`.
- Relaxed runtime SHA-256: `583f421115c432aa6adf8cb4f8429be81c75acaf9e1da0e8ab07f2fba2c2645b`.
- Baseline creation SHA-256: `3fa6a1247cd321dd226201519badb419ec33c13640a00e037dae5ddab45e7ed1`.
- Relaxed creation SHA-256: `1f295de8414b1a64feb750e12692a439167b59bf35d97985981b3871a1e92a87`.
- Artifact JSON SHA-256: `67f12f242baee7262be2e63cbe0379c013d53bf35484fd64747174e00913ddba`.

The native runner reports the positive digest vector's gas use, but that number is not a deployment benchmark. Runtime gas must be measured in a stated EVM execution environment before optimization claims are made.

### Build provenance and limits

- Compiler: Huff Neo `hnc 1.7.1 (rev: 2fe1d0c9)`.
- EVM baseline: Cancun, for reproducible compile/test only; no deployment chain has been selected.
- Contract source dependencies: none.
- Reference library: ethers 6.17.0, pinned by `test/reference/package-lock.json`.
- CI uses `cakevm/huff-neo-toolchain` pinned to commit `65b08ca4fdef76e097484d376b4621ae8cc77b21`.
- The workflow preserves compiler logs, artifacts, dependency lockfile, and dependency-tree provenance.
- No production security claim is made. The primitive still performs no signature verification, nonce consumption, replay prevention, delegation, revocation, evaluator enforcement, or disclosure control.

An internal source-level review is recorded in `docs/research/CAPABILITY-DIGEST-HUFF-INTERNAL-REVIEW-0001.md`. It traces calldata, canonicality, EIP-712 preimages, memory reuse, and current evidence. It found no source-level defect in the reviewed path, but is not an independent audit.

## Open design questions

1. Accept or revise the proposed canonical preimages and schema identity in `PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md`.
2. Should a delegation parent identifier be added before the schema is accepted?
3. Should `validAfter`/`expiry` use inclusive or half-open semantics?
4. What is the intended nonce scope and who owns consumption?
5. Which deployment fork and chain should be selected after gas and compatibility review?

## Decision log

| Date | Change | Evidence |
|---|---|---|
| 2026-12-05 | Initial stateless digest candidate | ADR-0006 |
| 2026-12-05 | Added application namespace and nine-field cross-language vectors | CI run 47556042871 at commit 9ce7269 |
| 2026-12-05 | Corrected journal to distinguish current CI evidence from earlier schema measurements | Source, job log, and artifact hashes above |\n| 2026-12-05 | Added max-width and full private-collateral composition vectors plus cross-language opening-mutation checks | Huff run 47586893951; Go run 47586921943 |
