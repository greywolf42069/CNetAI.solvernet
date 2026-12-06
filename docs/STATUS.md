# Project status

Last updated: 2026-12-06

This file tracks verified state, not aspiration. A proposal is not an implementation, and an implementation is not a security claim.

## Repository baseline

| Item | Status | Evidence |
|---|---|---|
| Repository | Public; foundation documentation and candidate implementation committed | GitHub repository metadata (`private: false`) and commit history |
| Default branch | `main` | GitHub repository metadata |
| Initial charter | Committed | Initial repository commit |
| Source imported from CNetAI.heavy | No | No source migration performed |
| License selected | No | Pending provenance and policy review |

## Workstream gates

| Workstream | State | Exit condition |
|---|---|---|
| Product and threat model | In progress | Assets, adversaries, trust assumptions, leakage, and non-goals reviewed |
| Privacy-preserving networking | Architecture/research baseline committed; implementation not started | Per-traffic-class identities, overlay isolation, host-level egress enforcement, Dandelion adversary evaluation, and packet-level leak tests reviewed |
| Cryptographic standards review | Initial PQC research baseline committed; suite selection not started | ML-KEM, ML-DSA, SLH-DSA, FN-DSA status, AEAD, crypto agility, and EVM verification boundaries evaluated against current standards |
| FHE backend evaluation | Not started | Reproducible benchmark and security/maturity assessment |
| Functional/capability enforcement research | Initial threat/property baseline committed; enforcement model not selected | Workload-specific enforcement matrix, collusion threshold, output leakage controls, and independently reviewed evidence model |
| ERC-8525 standards review | Specification review and first-pass reference-code review committed; full audit not performed | Complete state-machine/backend audit, adversarial tests, authorizer trust review, key-share robustness, and conformance boundaries |
| ZK proof system evaluation | Not started | Soundness, setup, verifier cost, proof size, and circuit constraints measured |
| Threshold model | Not started | Explicit corruption threshold and liveness assumptions |
| EVM interface | CapabilityDigest plus three separate candidate Huff preimage primitives (`ApplicationDomain`, `OperationHash`, `ExecutionProfileHash`) compile and pass native baseline/relaxed tests under Huff Neo 1.7.1; candidate suite CI run `47590930593` at source `47f2c6dce99af748242ebacae13bc3430589efd9` passed. ApplicationDomain: 5 native tests; OperationHash: 4; ExecutionProfileHash: 10 (including unsupported-enum and malformed-width rejections); CapabilityDigest: 22 base tests plus 1 alternate-domain test. Independent ethers references pass. A PUSH-aware runtime disassembler also confirmed no storage, log, or external-interaction opcodes in baseline and relaxed runtime bytecode for all four primitives; byte lengths and SHA-256 hashes are preserved in CI artifacts. All preimage primitives remain candidates; profile not accepted, no stateful authorization, and no independent security review. | Accept/revise candidate profile; broaden field-mutation and width-boundary tests; measure runtime gas and bytecode; independent source/bytecode review; only then decide signer/nonce/replay interfaces |
| Resource economy | Initial design hypotheses committed; no market or token design selected | Buyer-funded jobs, workload-specific pricing, verifiable acceptance, provider quality controls, and measured unit economics |
| Decentralized inference | Future candidate workload; research only | Pinned-model pilot with measured cost, latency, validation overhead, and genuine buyer demand |
| Private collateral PoC | Not implemented; claim schema, chain-trust review, adversarial review, and MPT prototype specification committed | Authenticated execution header, independently verified token layout, privacy-preserving state relation, and end-to-end adversarial acceptance tests pass |
| MPT state-proof prototype | Initial Go adapter implemented around Geth v1.17.11; both synthetic fixtures pass account-first/storage verification with token contract and mapping-owner addresses kept distinct; strict fixture parsing, schema validation, race tests, and CI fuzz smoke pass. Not production-ready. | Strict request parser/schema validation, independent Alloy differential corpus, dependency/license/vulnerability review, measured real-proof resource limits, authenticated real-chain fixture, and privacy-preserving state proof |
| Source migration | Blocked pending audit | Component-level provenance, license, secret, and artifact review |
| Production readiness | Not started | Independent security review and explicit release authorization |

## Accepted working decisions

- Huff toolchain research baseline committed in `docs/research/HUFF-TOOLCHAIN-EVALUATION-0001.md`. The project owner selected Huff Neo (hnc) 1.7.1 by ADR-0005, pinned to release commit 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a. This supersedes ADR-0004's legacy TypeScript huffc choice. Hosted Linux installation and current nine-field CapabilityDigest build/test are verified on Ubuntu 24.04 with Huff Neo 1.7.1. Apple Silicon artifact verification remains pending.

- Huff-first EVM implementation policy: canonical contracts are authored in Huff; Solidity is permitted for test/reference/tooling roles only unless an explicit exception is recorded. Each contract receives annotated source and a readable design journal. See `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md` and `docs/contracts/CONTRACT-JOURNAL-TEMPLATE.md`. This is a policy decision. `CapabilityDigest` and the three public preimage primitives compile with pinned Huff Neo and pass native tests plus independent ethers references. `ApplicationDomain`, `OperationHash`, and `ExecutionProfileHash` are candidate implementations only; the profile remains unaccepted. The first ExecutionProfileHash draft's incorrect uint8 width check was caught by native adversarial CI and corrected before the recorded green run. Private data/policy openings are explicitly excluded from public EVM calldata. None of these contracts is a production authorization contract or independently security-reviewed release.

- `docs/decisions/ADR-0006-capability-commitment-schema.md` — proposed v1 EIP-712 capability commitment schema and explicit non-claims. The current schema and cross-language vectors pass CI; ADR-0006 remains proposed pending canonical preimage, validity-window, and nonce-scope decisions.
- `docs/research/HUFF-NEXT-IMPLEMENTATION-GATE-0001.md` — records why a stateful registry is premature, the three public-field candidate Huff derivations now implemented, and the privacy boundary that keeps data/policy openings outside public EVM calldata. Candidate code does not equal profile acceptance.
- `docs/decisions/ADR-0001-project-boundaries.md` — project boundaries and cryptographic composition.
- `docs/decisions/ADR-0002-privacy-preserving-networking.md` — layered I2P/Tor networking, Dandelion-style propagation, and no silent direct-TCP downgrade.
- `docs/research/NETWORKING-RESEARCH-0001.md` — protocol guarantees, limitations, identity separation, stream isolation, egress enforcement, and research gates.
- `docs/research/CRYPTOGRAPHY-RESEARCH-0001.md` — PQC standards baseline, crypto agility, signature/KEM choices, AEAD, and EVM verification boundaries.
- `docs/research/CAPABILITY-ENFORCEMENT-AND-RESOURCE-ECONOMY-0001.md` — property separation, ERC-8525 draft review, candidate enforcement compositions, and buyer-funded resource-market hypotheses.
- `docs/research/ERC-8525-SPECIFICATION-REVIEW-0001.md` — specification-level review, release-quorum liveness questions, authorizer trust, evidence boundaries, and adversarial test requirements.
- `docs/research/ERC-8525-REFERENCE-IMPLEMENTATION-REVIEW-0001.md` — source-provenance record and bounded static review of the reference ledger/backend; identifies release-state semantics, 3-of-3 withholding risk, missing partial-decryption proofs, contribution-envelope binding requirements, and targeted adversarial tests.

MPT research now has a Go adapter around Geth v1.17.11, exposed through an explicit MappingClaim input model. It verifies the token-contract state-trie account, checks its authenticated code hash against a caller-pinned expected value, derives the user's storage mapping entry, and enforces bounded proof admission, exact node consumption, typed inclusion/exclusion outcomes, and the narrow empty-trie compatibility case. Both synthetic fixtures and a shared non-empty exclusion vector pass hosted race-enabled Go tests and the independent EthereumJS MPT 10.1.3 oracle, including shared non-empty exclusion and hashed-branch/embedded-extension vectors with identical cross-language roots; the oracle's empty-root proof-helper limitation is explicitly pinned. 41 unit tests (including hashed-branch, embedded-extension, empty-root strictness, wrong token/mapping-owner rejection, nested error propagation, JSON depth, UTF-8, cross-language collateral ABI, full commitment-profile vectors, and blinded opening mutation cases), go vet, JSON Schema validation, and four independent fuzz targets pass (proof 72,218; strict JSON 75,069; hex 104,859; canonical uint 196,006 executions) under Go 1.27.4. Source and built-binary govulncheck v1.10.0 scans report no known vulnerabilities, and npm audit reports zero vulnerabilities for the test-only oracle dependency tree. Hosted CI measured 236 compiled Go packages, a 179-module graph, 19 indirect requirements, a 7,863,968-byte smoke executable, and a 9,579,064-byte test binary. The exact run and limitations are recorded in docs/research/MPT-GO-VERIFIER-PLAN-0001.md. The integration review caught and corrected an address-role confusion: the state-trie account proof uses the token contract address; the storage mapping preimage uses the user's address. Geth remains borrowed machinery, not a blanket audit guarantee. The internal adapter hardening review is recorded in docs/research/MPT-GO-ADAPTER-HARDENING-REVIEW-0001.md; independent security review remains open. The preliminary license report still needs a final Geth path-level resolution and a SolverNet repository license decision. The EthereumJS oracle currently covers only synthetic fixtures; expanded real-chain differential coverage, authenticated real-chain trust provenance, and privacy-preserving state proof remain incomplete.
Design rule: **bespoke policy, borrowed cryptographic machinery**. SolverNet owns claim/domain binding, ChainTrustProfile checks, strict input/resource policy, account-first orchestration, privacy/disclosure rules, and typed outcomes; Geth owns the established Ethereum trie and encoding machinery. Any custom trie implementation requires an explicit written exception and independent security review.

## Immediate next actions

1. Review and accept or revise `PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md` before treating the candidate public preimage contracts as canonical. The Huff sequencing rationale and implementation gate are in `HUFF-NEXT-IMPLEMENTATION-GATE-0001.md`. The complete synthetic vector binds claim schema, application domain, operation, data commitment, policy commitment, and CapabilityDigest across ethers, Geth, and native Huff; it is not yet an accepted protocol. Data/policy openings remain off-chain or private-proof inputs and must never be sent as public EVM calldata.
2. Opening-verification routines now recompute both commitments and reject all seven claim-word mutations, wrong/zero factors, wrong schema, wrong lengths, threshold substitution, output-mode substitution, and cross-factor reuse in JavaScript and Go. Next, define production CSPRNG and secure opening-storage boundaries separately from test fixtures.
3. Evaluate ZK backends against the actual relation: private balance, data opening, policy opening, public threshold, Boolean-only output, and eventually MPT state provenance. Measure constraints/cycles, prover time/memory, proof size, verifier gas, and privacy leakage before selecting one.
4. Select the first chain-trust bootstrap/finality model and define how authenticated headers and token code/layout profiles are pinned. No caller-supplied state root or trust-profile hash is authoritative.
5. Expand the EthereumJS oracle with malformed/noncanonical proof cases and independently sourced real-chain proofs. Current differential coverage includes two synthetic fixtures, non-empty exclusion, hashed branch, and embedded extension; keep Alloy as an optional third oracle.
6. Resolve the Geth license scanner discrepancy with path-level notices, choose the SolverNet repository license, and preserve the generated license inventory. Keep govulncheck source/binary scans pinned and rerun after dependency changes.
7. Expand adversarial MPT tests for wrong state roots/keys, account/storage mutations, omitted nodes, malformed/noncanonical RLP, duplicate/unused nodes, and bounded fuzzing.
8. Measure proof-node count/size distributions from independently sourced real-chain proofs before changing provisional limits (256 nodes, 4 KiB/node, 512 KiB aggregate).
9. Generate a real-chain fixture with independently authenticated execution header/state root, token runtime code hash, reviewed storage-layout evidence, and proof-node provenance. Keep it separate from synthetic fixtures.
10. Bind authenticated code hash and storage-layout profile to an approved registry and ChainTrustProfile; do not treat user-supplied fixture metadata as trust.
11. Implement the state-provenance relation inside the privacy-preserving proof, or explicitly select and threat-model a TEE/threshold model. An ordinary verifier that sees the balance is not operator-private.
12. Obtain independent source and bytecode review of CapabilityDigest. The internal source review is recorded; no independent audit is claimed.
13. Decide validity-window boundary semantics, nonce scope/ownership, and the signer/verifier model before stateful authorization work.
14. Accept or revise ADR-0006 before implementing signature verification, nonce consumption, delegation, or revocation.
15. Verify the Apple Silicon Huff Neo release artifact in a hosted arm64 build job when an appropriate runner is available.
