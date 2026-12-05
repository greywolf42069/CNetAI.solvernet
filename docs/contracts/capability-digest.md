# CapabilityDigest

> **Status:** Candidate source; earlier schema revision compiled and tested. The current `applicationDomain` schema revision has corrected vectors but is awaiting a fresh CI run; independent review pending  
> **Canonical source:** `contracts/huff/CapabilityDigest.huff`  
> **Design decision:** Proposed in ADR-0006  
> **Last updated:** 2026-12-05

## Why this contract exists

Before SolverNet can verify signatures, consume nonces, revoke grants, or accept computation results, every component needs to agree on exactly which capability statement is being discussed. If two components encode the same logical statement differently, or accidentally omit the chain or contract context, signatures and state references can attach to the wrong thing.

CapabilityDigest is intentionally smaller than a registry. It computes one EIP-712 digest for one fixed schema. It does not decide whether the capability is valid, whether its issuer is trusted, or whether an evaluator obeyed it.

The trust boundary is deliberately modest: the caller supplies nine ABI words; the contract validates address/uint48 canonicality and hashes them under the current chain and contract address. Consumers remain responsible for signature verification and all stateful policy.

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

### Compiled bytecode review

Huff Neo 1.7.1 compiled the candidate for an explicit Cancun test/build baseline. The unrelaxed generated runtime is 372 bytes. A manual opcode disassembly confirmed the intended dispatcher and validation branches, nine argument-word loads, three Keccak operations (struct, domain, final EIP-712 envelope), and a 32-byte return. No storage opcodes or external-call opcodes appear in the runtime. The final hash covers exactly 66 bytes: the two-byte `0x1901` prefix followed by the domain and struct hashes. A second native test file runs at an alternate test-contract address and confirms that changing `ADDRESS` changes the digest.

A second build with Huff Neo's `--relax-jumps` option reduced creation bytecode from 382 to 375 bytes and runtime from 372 to 365 bytes (7 bytes, 1.88% runtime reduction). Both build variants passed all 19 base tests and the alternate-address domain test; the native runner reported the same 3,456 gas for the positive digest vector in both variants. This is a deployment-code-size improvement, not a runtime-gas improvement. The relaxed variant is the preferred candidate build profile; the unrelaxed artifact remains the comparison baseline.

This is a manual review, not an independent bytecode audit or formal verification. Cancun is a reproducible compiler/test baseline, not a deployment-chain decision.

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

The external interface is one view function with nine static ABI arguments. The dispatcher accepts only its selector and exact calldata length.

After copying the argument words into scratch memory, the code validates address and uint48 canonicality and checks the interval ordering. It then constructs the ten-word EIP-712 struct preimage and hashes it.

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

The accepted call is exactly 292 bytes (`0x124`): 4-byte selector plus nine 32-byte ABI words. Addresses are canonical 160-bit values; `validAfter` and `expiry` are canonical 48-bit values. The interval is inclusive at the equality boundary for purposes of structural ordering; this function does not compare either value with `block.timestamp`.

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
| CD-INV-007 | All nine capability fields affect the struct hash | struct preimage | One-field-at-a-time mutation tests |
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
| Huff Neo 1.7.1 compilation | Passed | `7402f4e5b8aae12396327f0bd0bc709ffa28d9bf` | GitHub Actions run 47551078253; explicit Cancun baseline |
| `MATCHES_EIP712_REFERENCE_VECTOR` | Passed | Same | Fixed chain-1 vector; 3,456 gas reported by native runner |
| `CHAIN_ID_IS_BOUND_IN_DOMAIN` | Passed | Same | Same struct, chain ID 2, distinct expected digest |
| `UNKNOWN_SELECTOR_REVERTS` | Passed | Same | Empty revert |
| `NONCANONICAL_ISSUER_REVERTS` | Passed | Same | Dirty upper address bits rejected |
| `NONCANONICAL_SUBJECT_REVERTS` | Passed | Same | Dirty upper address bits rejected |
| `NONCANONICAL_VALID_AFTER_REVERTS` | Passed | Same | Dirty upper uint48 bits rejected |
| `NONCANONICAL_EXPIRY_REVERTS` | Passed | Same | Dirty upper uint48 bits rejected |
| `REVERSED_VALIDITY_INTERVAL_REVERTS` | Passed | Same | validAfter greater than expiry rejected |
| `SHORT_CALLDATA_REVERTS` | Passed | Same | Truncated static ABI rejected |
| `TRAILING_CALLDATA_REVERTS` | Passed | Same | Extra ABI word rejected |
| `EQUAL_VALIDITY_BOUNDARIES_ARE_ACCEPTED` | Passed | Same | Equality boundary accepted |
| `ISSUER_MUTATION_CHANGES_DIGEST` | Previously passed on the prior schema | Earlier source commit | One-field mutation vector; current schema rerun pending |
| `SUBJECT_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `OPERATION_HASH_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `DATA_COMMITMENT_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `POLICY_COMMITMENT_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `VALID_AFTER_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `EXPIRY_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `NONCE_MUTATION_CHANGES_DIGEST` | Passed | Same | One-field mutation vector |
| `VERIFYING_CONTRACT_IS_BOUND` | Previously passed on the prior schema | Earlier source commit | Separate test file, alternate `--target-address`; current schema rerun pending |
| Manual runtime disassembly | Completed | Same | 372-byte runtime; no storage or external-call opcodes observed |
| Independent maintained-library cross-check | Earlier schema only | `12b5ee92e8dab0c595626b5c8a6037eeb05255b6` | ethers 6.17.0; that run predates `applicationDomain` and does not validate the current schema |
| Independent security review | Not started | — | No production security claim |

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

- Huff compiler: Huff Neo `hnc 1.7.1 (rev: 2fe1d0c9)`.
- Dependencies: None in the contract source.
- Baseline build command: `hnc contracts/huff/CapabilityDigest.huff --evm-version cancun --bytecode --bin-runtime --artifacts --output-directory artifacts`.
- Preferred candidate build: same command with `--relax-jumps --output-directory artifacts-relaxed`.
- Native test commands: `hnc --evm-version cancun test/CapabilityDigest.t.huff test`; `hnc --evm-version cancun test/CapabilityDigestDomain.t.huff test --target-address 0x1111222233334444555566667777888899990000`.
- Independent reference command: `npm ci --prefix test/reference --ignore-scripts --no-audit --no-fund`; `node test/reference/capability-digest-reference.mjs`. The exact ethers 6.17.0 dependency graph is pinned in `test/reference/package-lock.json`. The current reference now includes `applicationDomain` and 19 assertions; execution is pending.
- Earlier source/test commit tested: `344eb841e6abc50f020babd294ea86f1446a7cba` (prior schema without `applicationDomain`). The current schema/test/reference corrections postdate that run and must not inherit its pass status.
- Historical GitHub Actions runs 47551078253, 47551423349, 47551983395, and 47552298890 verified the earlier schema only. They are not evidence for the current `applicationDomain` schema. Current source/test/reference commits: `09f48abaf1e09fc1d52f0f1290194be88672f46a` and `12e4fc9c320a119ef50b6eef5727ad6ddf06a9fa`; no workflow run was observed for either at time of this update.
- Artifact JSON SHA-256: `80bd30e368ffd3a8330a42b88bbf70fa3e37e1268df2703b48ff414cb913ea28` (from the initial build run; same source bytecode).
- Final CI artifact: [run 47552298890 artifact 15945649610](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47552298890/artifacts/15945649610), 19,988 bytes; archive SHA-256 `97ec6138089a9a3e0e94a1867743678e46e40070f6da2f1c5fa0967e2fc8aeac`. Includes baseline and relaxed bytecode artifacts, compiler logs, both test profiles, committed ethers package lock, and dependency tree.
- Baseline creation bytecode: 382 bytes; SHA-256 `574b0443d7cc4da4814e26c68b4d027e687984405cb1ba10a8ddd1936731882a`.
- Baseline runtime bytecode: 372 bytes; SHA-256 `afe5c56d01fd24b6f06117e417d49a63fe2ef359c8a456bbdcac86d935e4e8ed`.
- Relaxed creation bytecode: 375 bytes; SHA-256 `d8265638a5e1d18df3d871bf42a368aea99796919083242aecbff9771c0a0b77`.
- Relaxed runtime bytecode: 365 bytes; SHA-256 `7b92b2104f376e8d9fc0acf8f4fe8d320d98618e43999e6775ee840376637a51`.
- Test gas: positive digest vector reports 3,456 gas in the Huff Neo native runner; this is a test-runner measurement, not a deployment benchmark.
- EVM target: Cancun is pinned as the current reproducible build/test baseline only; target chain/fork is not selected.
- Independent review status: Manual opcode disassembly and independent ethers 6.17.0 cross-check completed; independent security review remains pending.
- Known limitations: Schema remains proposed; no signature verification, state, replay prevention, delegation, revocation, evaluator enforcement, or disclosure control.
