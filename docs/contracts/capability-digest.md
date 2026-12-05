# CapabilityDigest

> **Status:** Candidate source authored; compiler and tests not yet run  
> **Canonical source:** `contracts/huff/CapabilityDigest.huff`  
> **Design decision:** Proposed in ADR-0006  
> **Last updated:** 2026-12-05

## Why this contract exists

Before SolverNet can verify signatures, consume nonces, revoke grants, or accept computation results, every component needs to agree on exactly which capability statement is being discussed. If two components encode the same logical statement differently, or accidentally omit the chain or contract context, signatures and state references can attach to the wrong thing.

CapabilityDigest is intentionally smaller than a registry. It computes one EIP-712 digest for one fixed schema. It does not decide whether the capability is valid, whether its issuer is trusted, or whether an evaluator obeyed it.

The trust boundary is deliberately modest: the caller supplies eight ABI words; the contract validates their canonical representation and hashes them under the current chain and contract address. Consumers remain responsible for signature verification and all stateful policy.

## The design story

### Where we started

The initial project model called for issuer, subject, operation, data and policy commitments, domain separation, expiry, nonce, delegation, revocation, and output policy. That is too much to collapse into a first contract. In particular, a typed-data hash is not a complete authorization protocol.

### What changed our minds

The capability-enforcement research established that a signed policy document does not constrain a malicious evaluator. The ERC-8525 review also highlighted the danger of state labels or attestations implying stronger facts than the system actually verifies. The first EVM component therefore makes no enforcement or execution claim.

### Why this design

EIP-712 gives the statement a typed, domain-separated digest. The domain binds chain ID and verifying-contract address at runtime. The struct has fixed-width ABI types and uses commitments for operation, data, and policy rather than embedding dynamic byte strings.

The implementation rejects:
- a non-exact calldata length;
- a wrong selector;
- addresses with nonzero upper 96 bits;
- uint48 values with nonzero upper 208 bits;
- a validity interval whose start is later than its expiry.

No storage is touched. The contract is stateless and has no external calls.

## Adversarial inspiration

| Inspiration / source | Failure pattern | Lesson applied here | Derived property or test |
|---|---|---|---|
| EIP-712 typed structured data | Signatures can be interpreted outside their intended chain or verifying contract if domain context is omitted | Bind chain ID and verifying contract in the digest domain | Cross-chain and cross-contract digest divergence |
| ABI decoder differentials (general class) | Components may disagree about accepted non-canonical words or trailing calldata | Enforce exact calldata length and canonical address/uint48 words | Dirty-high-bit and trailing-data rejection |
| Replay failures in signed-message systems (general class) | A valid statement may be replayed in a different scope or state context | Include a nonce in the committed struct and domain-separate the digest | Field mutation changes digest; consumer replay tests remain required |

These are failure classes motivating defensive properties, not claims that this candidate contract is vulnerable or that hashing alone prevents replay.

## Threat model

- **Assets:** Unambiguous capability identity; correct chain/contract binding; deterministic interpretation of the fixed fields.
- **Trusted components / assumptions:** EVM execution semantics; correct Huff compiler output; callers and downstream verifiers use the same schema and domain.
- **Attacker capabilities:** Arbitrary callers; malformed calldata; chosen field values; attempts to reuse a digest across chains/contracts; attempts to exploit encoding ambiguity.
- **Collusion assumptions:** None. This contract has no quorum or key-share logic.
- **Explicit non-goals:** Signature verification, signer authentication, nonce consumption, revocation, delegation, evaluator restrictions, confidentiality, output-leakage prevention, proof verification, and result acceptance.

A caller can request a digest for any field values that pass structural validation. That is intentional. This contract is not an authorization gate.

## How it works

The external interface is one view function with eight static ABI arguments. The dispatcher accepts only its selector and exact calldata length.

After copying the argument words into scratch memory, the code validates address and uint48 canonicality and checks the interval ordering. It then constructs the nine-word EIP-712 struct preimage and hashes it.

Next it constructs the five-word EIP-712 domain preimage using the live `CHAINID` and `ADDRESS` opcodes. Finally, it hashes the exact 66-byte EIP-191/EIP-712 envelope and returns the 32-byte digest.

No storage, logs, external calls, delegatecalls, or dynamic memory allocation are used.

### Entry points and callers

- `hashCapability(...)`: intended for wallet, relayer, or application code that needs the canonical capability digest.
- No privileged caller exists.
- Unknown selectors revert.

### State transitions

None. The contract is stateless.

### Storage and memory

No storage slots are read or written. Scratch memory is reused as documented in the source header. The final hash preimage is exactly 66 bytes.

### Calldata and validation

The accepted call is exactly 260 bytes: 4-byte selector plus eight 32-byte ABI words. Addresses are canonical 160-bit values; `validAfter` and `expiry` are canonical 48-bit values. The interval is inclusive at the equality boundary for purposes of structural ordering; this function does not compare either value with `block.timestamp`.

### External calls and trust boundaries

There are no external calls. The chain and contract domain values come from EVM context. The caller still chooses every struct field.

### Huff macro map

- `MAIN()`: selector dispatch.
- `HASH_CAPABILITY()`: exact-length check, canonicality checks, struct hash, domain separator, final digest.
- `REVERT_EMPTY()`: shared fail-closed empty revert.

No macro currently hides a state mutation or external call.

## Security invariants

| ID | Invariant | Enforcing code | Falsifying test |
|---|---|---|---|
| CD-INV-001 | Only the declared selector is accepted | `MAIN` | Unknown selector reverts |
| CD-INV-002 | Only exact ABI calldata length is accepted | `HASH_CAPABILITY` | Truncated and trailing calldata revert |
| CD-INV-003 | Address words are canonical 160-bit values | issuer/subject checks | Dirty high bits revert |
| CD-INV-004 | uint48 words are canonical | validAfter/expiry checks | Dirty high bits revert |
| CD-INV-005 | validAfter is not greater than expiry | interval check | Reversed interval reverts; equality accepted |
| CD-INV-006 | Digest is bound to chain ID and verifying contract | EIP-712 domain construction | Chain/contract differential tests |
| CD-INV-007 | All eight capability fields affect the struct hash | struct preimage | One-field-at-a-time mutation tests |
| CD-INV-008 | Final digest uses exact EIP-712 66-byte envelope | final preimage | Independent reference-vector comparison |

## Alternatives and tradeoffs

- **Raw `keccak256(abi.encode(...))`:** simpler, but does not by itself establish the EIP-712 signing domain convention expected by wallets and typed-data tooling.
- **Dynamic bytes for operation/policy:** deferred because canonical preimage rules and dynamic ABI handling would enlarge the first review surface. The v1 schema commits to bytes32 values.
- **Stateful registry:** deferred. Nonce consumption, revocation, and authorization require explicit state-machine decisions and should not be smuggled into a hash primitive.
- **Signature verification in the same contract:** deferred until signer model and algorithm selection are settled.

Reconsider the fixed schema if delegation requires a parent capability ID, if operations need a structured identifier, or if multi-chain semantics change.

## Testing and review history

| Test / review | Status | Source commit | Evidence / result |
|---|---|---|---|
| Huff syntax/compiler check | Not run | — | hnc 1.7.1 binary not executable in current sandbox |
| Exact ABI length and selector cases | Designed, not run | — | See ADR-0006 test list |
| Canonical address/uint48 mutation tests | Designed, not run | — | See ADR-0006 test list |
| Field/domain differential tests | Designed, not run | — | Independent EIP-712 reference still to be added |
| Bytecode/disassembly review | Not run | — | Requires compiler output |
| Independent security review | Not started | — | No security claim |

## Open questions

1. Should the capability schema include a parent capability ID before delegation is designed?
2. Should the operation be a stable registry identifier, a selector-like identifier, or a commitment to a canonical operation descriptor?
3. What canonical preimage formats produce `operationHash`, `dataCommitment`, and `policyCommitment`?
4. Should `validAfter` and `expiry` be uint48 or uint64 after cross-language and product constraints are reviewed?
5. Which independent implementation will serve as the EIP-712 oracle in tests?
6. Which EVM fork should be pinned for the first deployment target? The candidate uses only long-standing opcodes, but build configuration must still be explicit.

## Decision log

| Date | Decision or change | Reason / evidence | Commit |
|---|---|---|---|
| 2026-12-05 | Initial journal and candidate source | Narrow stateless digest boundary; ADR-0006 | Pending |

## Build and provenance record

- Huff compiler: Huff Neo `hnc` 1.7.1 selected; execution not verified.
- Dependencies: None in the contract source.
- Build command/configuration: Not yet pinned for this contract.
- Source commit and working-tree state: Pending first implementation commit.
- Creation bytecode hash: Not produced.
- Runtime bytecode hash: Not produced.
- Test command and environment: Not run.
- Independent review status: Not started.
- Known limitations: Candidate source is uncompiled and untested; hash constants require independent executable cross-check; schema remains proposed.
