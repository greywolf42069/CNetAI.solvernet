# Private Collateral Verification — adversarial design review 0001

- Status: Design review; recommendations pending acceptance
- Date: 2026-12-05
- Reviewed artifact: `PRIVATE-COLLATERAL-CLAIM-SCHEMA-V1-DESIGN-0001.md`
- Scope: Claim identity, commitment/predicate binding, Ethereum state provenance, finality, and token implementation assumptions
- No implementation, proof circuit, or security audit is claimed

## 1. Executive decision

The original six-field claim was a good starting model for a private balance predicate, but the review requires the seven-field, fork-aware revision and it is **not ready to freeze**.

The review identifies five required design changes and one strict scope reduction:

1. Add a trusted network identity beyond `chainId`. A chain ID is a replay-protection domain, not a globally unique chain identity. Bind a versioned chain trust-profile hash whose descriptor commits to genesis, a fork-discriminating checkpoint, and the consensus/finality verification profile.
2. Make chain identity, asset, account, and block context explicit public statement inputs (or otherwise prove their equality to public authorized context). They cannot remain unconstrained private witness fields.
3. Keep the policy-threshold authorization relation separate and mandatory. A proof of `balance >= threshold` does not prove the threshold was authorized.
4. Specify a two-stage state-provenance relation: authenticate the block header/finality first, then verify account and storage proofs against its execution state root.
5. Restrict the first provenance profile to a deliberately supported set of non-proxy, non-rebasing, conventional ERC-20 implementations with independently established storage layouts. Proxy support is a later profile, not an assumption.

The claim-predicate prototype may proceed after schema correction. It must be labeled as a predicate over a committed claim, never as verified collateral. Full collateral verification is not achieved until the provenance and policy relations are both present and bound to the same statement.

## 2. Findings

### CR-001 — Chain ID is not a sufficient global network identity

**Severity:** High design risk

The claim currently carries `chainId`, and the proof is expected to bind it to the capability's EIP-712 domain. This prevents many accidental cross-chain replays, but it does not uniquely identify a network across private chains, test environments, forks, or networks that intentionally reuse a chain ID. Further, the current EIP-712 domain has no chain-trust-profile field, so merely adding chain trust-profile hash to a public proof input does not bind the issuer's capability signature to that network.

**Required change:** Add `chainTrustProfileHash: bytes32` to the claim. Do not use a genesis hash alone. Two chains can share a genesis and later diverge; Ethereum's EIP-2124 explicitly describes the ETH/ETC case and also states that its compact fork ID does not fully disambiguate every possible three-way split. Its four-byte CRC32 fork hash is a networking compatibility hint, not a cryptographic trust anchor.

The trust-profile descriptor should be versioned and bind at least:
- a unique immutable profile ID and profile version;
- chain ID and chain trust-profile hash;
- a fork-discriminating, independently authenticated checkpoint number and block hash chosen after any known divergence that the verifier intends to distinguish;
- the consensus/header authentication profile;
- the finality policy and trust-root/bootstrap checkpoint;
- the verifier implementation/profile version or a hash identifying its normative rules.

Candidate descriptor type string:

`ChainTrustProfile(bytes32 profileId,uint32 profileVersion,uint256 chainId,bytes32 genesisHash,uint64 anchorBlockNumber,bytes32 anchorBlockHash,bytes32 consensusProfileHash,bytes32 finalityPolicyHash)`

Candidate identity:

`chainTrustProfileHash = keccak256(abi.encode(CHAIN_TRUST_PROFILE_TYPEHASH, profileId, profileVersion, chainId, genesisHash, anchorBlockNumber, anchorBlockHash, consensusProfileHash, finalityPolicyHash))`

The descriptor is a trust configuration, not a proof that the chain will never split again. The verifier pins the expected profile hash and independently verifies the checkpoint and subsequent finality. Conflicting finalized histories or a safety failure must halt acceptance pending explicit trust-profile recovery/versioning. A new trust root, finality policy, or checkpoint requires a new profile version/hash; no silent mutation is allowed. Merely proving a claimant-supplied profile hash is not sufficient.

The public proof statement must bind:
- chain ID;
- chain trust-profile identity;
- capability EIP-712 chain context;
- the selected header/finality source profile.

**Additional signature-replay requirement:** The chain trust-profile identity must be bound into the capability digest itself, not merely supplied as a public proof input. CapabilityDigest's current EIP-712 domain includes `chainId` and `verifyingContract`, but not chain trust-profile identity. For the current nine-field struct, the proposed no-ABI-change route is to derive the expected `applicationDomain` as `keccak256(abi.encode(APP_DOMAIN_TYPEHASH, applicationId, namespaceVersion, chainTrustProfileHash))`, then require the consumer to compare the capability's applicationDomain against that configured expected value. The candidate type string is `ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)`. Extending the EIP-712 domain with a genesis salt is an alternative, but would be a separate digest-schema revision. A claim's public chain trust-profile hash alone does not prevent signature replay unless the consumer pins the expected applicationDomain and authenticates the profile's trust anchor.

A verifier must reject a mismatch between the capability's authorized network, the configured chain identity, and the claim. If a deployment intentionally authorizes multiple networks, that must be an explicit multi-domain authorization rule, not an implicit acceptance of arbitrary `chainId` values.

This is a schema revision: the proposed payload becomes seven words / 224 bytes with the chainTrustProfileHash as its second field. The exact field order should be frozen only after the owner accepts this correction.

### CR-002 — Public context must not be hidden in an unconstrained witness

**Severity:** High design risk

The original six-field draft said the witness contains every claim field and that public context values are bound into the proof. It does not yet enumerate a complete public/private partition.

A prover could otherwise prove a true predicate about a different account, asset, chain, or block than the verifier intended.

**Required change:** For the first predicate interface, make the following public statement inputs:
- chain identity (chain ID plus pinned chainTrustProfileHash);
- block number and block hash;
- token contract address;
- account address;
- schema hash;
- data commitment;
- minimum balance;
- application domain and operation hash;
- capability digest / identifier;
- policy commitment or a policy proof reference;
- proof-profile identifier.

The balance and blinding factor remain private. The proof must constrain the private payload fields to equal the corresponding public context inputs. This means the claim's account, asset, chain, and block are not hidden in this first design. The balance is the principal private field.

Do not promise privacy for fields that appear in calldata, proof public inputs, public events, or a public verifier's accepted-result record. A later design may hide selected context values, but it must then prove equality to authorized commitments and analyze metadata leakage.

### CR-003 — A threshold predicate is not policy authorization

**Severity:** Critical semantic boundary

A proof of `balance >= minimumBalance` establishes only that relation for the supplied threshold. It does not establish that the issuer authorized that threshold, that the policy permits this operation, or that the verifier should release the result.

**Required change:** Before end-to-end collateral verification is claimed, define the policy object and its relation to the capability's `policyCommitment`. The proof flow must establish one of:
- an authorized policy opening whose exact canonical bytes include the threshold and permitted predicate; or
- a separate proof that the public threshold and predicate identifier satisfy the committed policy.

The policy relation must also bind application, operation, subject, asset/account scope, validity interval, and output/disclosure rule as applicable. Do not infer these semantics from the policy hash alone.

Until that exists, `minimumBalance` is a public prototype parameter, not an authorized policy parameter. No result may be described as “capability-authorized collateral verification.”

### CR-004 — Authenticated state provenance requires two nested proofs and a trust anchor

**Severity:** Critical semantic boundary

Ethereum execution state is committed by a state trie root in the execution block header. The state trie maps the hash of an address to an RLP-encoded account containing nonce, balance, storage root, and code hash. A contract's storage is committed by its own storage trie. A storage proof is therefore rooted in the storage root obtained from the authenticated account proof; it is not independently rooted in the block header.

The intended verification chain is:

1. Authenticate the chain identity and the selected block header.
2. Establish that the header is canonical and sufficiently finalized under a named consensus/finality policy.
3. Extract the execution `stateRoot` from that authenticated header.
4. Verify the token contract account proof against that state root.
5. Decode the authenticated account value and obtain its `storageRoot` and `codeHash`.
6. Verify the requested storage proof against that storage root.
7. Decode the authenticated storage value using the selected token layout profile.
8. Constrain the decoded value to equal the private claim's `balance`.
9. Constrain the account, asset, block, and chain context to equal the public statement and capability authorization.

An untrusted RPC provider may supply headers, account proofs, storage proofs, and claimed values. None is trusted merely because it came from `eth_getProof`; the verifier must cryptographically validate the proof chain against a trusted header/state root.

The execution API documents `eth_getProof` as returning account and storage Merkle proofs. EIP-1186 describes the same accountProof/storageProof relationship, but its standards-track status is Stagnant; use the current Execution APIs specification as the operational interface reference and treat provider compatibility as an implementation concern.

The proof profile must pin the trie/hash/encoding rules. Ethereum's execution state structures can evolve; a future state commitment or proof-format migration must use a new versioned provenance profile, not be silently accepted by the v1 verifier.

### CR-005 — Finality is a separate authenticated input, not a property of blockHash

**Severity:** Critical semantic boundary

A block hash identifies a header. It does not prove that the header is canonical, finalized, or accepted by the intended chain.

The provenance profile must identify:
- the consensus/header authentication mechanism;
- the trusted bootstrap checkpoint or trust root;
- the finality rule and minimum accepted status;
- how the execution payload header and its state root are authenticated;
- reorganization and conflicting-header behavior;
- maximum age / freshness requirements;
- emergency handling for weak-subjectivity or trust-root rotation where relevant.

For an Ethereum proof-of-stake deployment, do not treat an execution-layer RPC tag or provider's word “finalized” as cryptographic proof. A light-client or other independently verified consensus path must establish the relevant finalized beacon-chain commitment and its binding to the execution payload/header. A separately governed attestation system is a possible alternative, but it is a different trust model and must be named as such.

A first prototype may use a clearly labeled trusted-header fixture to test the state-proof relation. That is test scaffolding, not production finality.

### CR-006 — ERC-20 ABI does not specify a balance storage layout

**Severity:** High design risk

The ERC-20 interface defines externally observable token behavior; it does not prescribe a universal storage slot or mapping representation for `balanceOf`. A generic formula such as `keccak256(abi.encode(account, slot))` is valid only after a particular implementation's storage layout has been established.

For a verified Solidity declaration `mapping(address => uint256) balances` whose declared mapping slot is `p`, the mapping entry slot is:

`balanceSlot = keccak256(abi.encode(account, uint256(p)))`

This is the Solidity mapping layout calculation; it is **not yet** the storage-trie path. The execution storage trie then authenticates the value under the key derived from `keccak256(bytes32(balanceSlot))` according to the Ethereum trie rules. The proof implementation must keep these two hashes distinct and test the exact byte order/word padding. The compiler's storage layout, inheritance order, custom layout base, and deployed code identity must establish `p`; the ERC-20 ABI cannot supply it.

**Required scope reduction for the first provenance profile:**
- non-proxy token contracts only;
- fixed runtime code hash at the proven block;
- independently reviewed implementation and compiler/storage-layout evidence;
- explicitly pinned balance mapping slot and exact slot-key derivation;
- conventional, non-rebasing, non-reflection balance semantics;
- no delegatecall-based or externalized balance accounting;
- fail closed on code-hash mismatch, unknown implementation, or ambiguous layout.

This is a support profile, not a claim that all ERC-20 tokens are compatible. A token's runtime code hash is authenticated through the account proof, but code hash alone does not reveal or prove its intended storage layout. The support registry must bind code hash to a reviewed layout profile.

Proxy support is deferred. EIP-1967 standardizes common implementation, beacon, and admin slots, but not every proxy pattern uses those slots. Beacon resolution and implementation state must also be authenticated at the same block. Upgrade events are useful monitoring signals, not substitutes for state proofs. Do not accept a proxy merely because one expected slot is populated.

### CR-007 — Block and storage proof correctness must include absence and canonical decoding cases

**Severity:** High implementation risk

The verifier must not only test valid inclusion proofs. It must reject:
- malformed RLP and non-canonical encodings;
- invalid Merkle Patricia Trie node shapes and child references;
- wrong nibble paths / key hashing;
- wrong state root or storage root;
- proofs for another address, slot, or block;
- inconsistent account fields;
- non-canonical integer/storage-value encodings;
- invalid exclusion proofs where an inclusion is required;
- truncated, overlong, duplicate, or irrelevant proof nodes if the verifier's profile disallows them;
- proof values that do not equal the private claim.

The implementation must follow the exact Ethereum trie proof rules, including proof of non-existence when absence is relevant. Do not implement a partial verifier that only works for a happy-path leaf.

## 3. Revised claim schema recommendation

The recommended schema is now:

| Order | Field | Type | Public in first predicate proof? |
|---:|---|---|---|
| 1 | `chainId` | `uint256` | Yes |
| 2 | `chainTrustProfileHash` | `bytes32` | Yes |
| 3 | `blockNumber` | `uint64` | Yes |
| 4 | `blockHash` | `bytes32` | Yes |
| 5 | `asset` | `address` | Yes |
| 6 | `account` | `address` | Yes |
| 7 | `balance` | `uint256` | No |

Canonical bytes: seven static ABI words, exactly 224 bytes:

`abi.encode(uint256,bytes32,uint64,bytes32,address,address,uint256)`

All original structural constraints remain, with `chainTrustProfileHash != bytes32(0)` added. This is a proposed correction, not yet an accepted schema. The schema ID/version and semantics hash must change relative to the six-field proposal.

The block number/hash pair must be checked against the authenticated header. The chain ID/chain trust-profile pair must be checked against the configured chain trust profile. None of these fields is trusted merely because it appears in the payload.

## 4. Recommended architecture and trust boundaries

Separate the complete flow into independently testable relations:

### A. Claim commitment

Checks that the private balance claim opens the published data commitment under the exact schema and blinding factor.

### B. Private predicate

Checks that the committed balance meets the threshold. For the first test harness, threshold is a public parameter. End-to-end use additionally requires relation C.

### C. Policy authorization

Checks that the operation and threshold are authorized by the committed policy for this subject/application/domain and that output disclosure is permitted.

### D. State provenance

Checks that the balance equals the authenticated token storage value at the selected finalized block under a supported token layout profile.

### E. Result acceptance and disclosure

Accepts only when A, C, and D are all bound to the same capability and context. B is part of the private predicate result. The output policy determines what is disclosed; do not assume that a valid proof automatically authorizes public disclosure.

A proof system can prove a computation over supplied witnesses. It cannot, by itself, force an evaluator to execute only the authorized computation, prevent the evaluator from running extra computations off-system, or prevent information leakage through repeated outputs.

## 5. Privacy assessment

The initial design should be described accurately as **balance-private, context-public**:

- Private: raw balance, blinding factor, and (in the ZK provenance design) account/storage proof nodes plus intermediate decoded state values.
- Public: chain, block, token, account, threshold, schema, operation/application context, commitment, proof metadata, and any public result.
- Potentially leaked: whether the threshold passed, timing, query frequency, proof size, transaction timing, and repeated-query patterns.

A public boolean result leaks at least one bit per query. Repeated adaptive thresholds can narrow the hidden balance. The policy layer must constrain query count, threshold adaptation, and result disclosure. Rate limiting is not merely an operational feature; it is part of the privacy model.

Do not claim that the balance itself is private if the result and repeated queries reveal it to arbitrary precision.


### CR-008 — Off-chain state-proof verification can destroy the promised balance privacy

**Severity:** Critical architecture risk

The current architecture describes the balance as private while separately requiring state provenance. Those statements are compatible only if the party checking state provenance does not receive the raw balance or a directly revealing storage proof.

A conventional off-chain MPT verifier that receives the account proof, storage proof, and decoded storage value learns the balance. If the verifier is the service operator, the design is not operator-private even if the user also submits a ZK predicate proof. Encrypting the balance commitment does not change what the provenance verifier learns.

**Required architecture decision:** If the balance must remain hidden from the verifier/operator, the state-provenance relation must itself be proved inside the privacy-preserving proof, or be executed under a separately specified trust model such as a TEE or threshold-verification system. A TEE/threshold design changes the trust assumptions and must not be described as trustless ZK.

For a ZK state-provenance relation, the public inputs should include the authenticated execution state root (or a binding to the finalized header), chain trust-profile hash, token address, account address, mapping-layout profile, and relevant capability/policy context. The private witness may include:
- the raw balance;
- account-trie and storage-trie proof nodes;
- the authenticated account encoding and storage value encoding;
- the storage root and derived mapping slot where these are not public;
- the commitment blinding factor.

The relation must verify the account path and storage path, parse the RLP account/storage values canonically, and prove equality between the authenticated storage value and the private balance used by the predicate. The proof nodes should remain private witnesses by default; publishing them may expose trie-node contents beyond the target balance.

This is materially more expensive than proving a simple integer comparison. Ethereum's execution proof path uses Keccak-based trie keys, RLP node encodings, and nested state/storage tries. The actual proving backend must be benchmarked on the complete relation, not just a Keccak gadget or comparison circuit. A proof that only checks the balance commitment and threshold is not state provenance.

**Staged test boundary:** First build an ordinary, independently tested MPT account/storage proof verifier using trusted header fixtures. This validates the source relation and fixtures but explicitly reveals the balance to that local test verifier. Then implement a ZK/other privacy-preserving wrapper around the same verified relation. Do not call the first stage private collateral verification.

## 6. Required adversarial test plan

Before accepting the schema/provenance design, build test fixtures for:

1. Correct claim, commitment, predicate, policy, and authenticated storage proof.
2. Fabricated balance with valid commitment and predicate proof but no valid state proof — reject complete flow.
3. Valid state proof for a different account — reject.
4. Valid state proof for a different token — reject.
5. Valid state proof at a different block — reject.
6. Valid state proof on a different chain with reused chain ID — reject by chain trust-profile identity.
7. Valid storage proof under wrong state root — reject.
8. Valid storage proof under wrong storage root — reject.
9. Correct slot proof with altered private claim balance — reject.
10. Correct claim with wrong mapping slot profile — reject.
11. Correct token code hash but wrong/unreviewed layout profile — reject.
12. Proxy implementation upgrade between two blocks — resolve per-block identity or reject.
13. Beacon proxy and non-EIP-1967 proxy — reject until explicitly supported.
14. Reorged/unfinalized header — reject.
15. Header from an untrusted provider without authenticated finality — reject.
16. Malformed RLP/MPT node, invalid path, invalid exclusion proof, truncated proof — reject.
17. Policy threshold differs from public predicate threshold — reject.
18. Correct predicate under wrong capability, subject, application, operation, or policy — reject.
19. Repeated adaptive threshold queries that exceed policy budget — reject or disclose only according to an explicit policy.
20. Result disclosure when predicate passes but policy forbids disclosure — reject.
21. ZK state-provenance proof accepts a valid account/storage path against the authenticated state root and rejects every mutated node, path, root, or RLP value.
22. Public-input audit confirms the raw balance, account/storage proof nodes, and private opening factor are not exposed as public proof inputs.
23. The ordinary MPT verifier stage is explicitly classified as balance-revealing test infrastructure and is never reported as operator-private verification.

## 7. Decisions that should be frozen only after this review

| Decision | Recommendation |
|---|---|
| Chain identity | Chain ID plus versioned chain trust-profile hash, whose descriptor binds genesis, fork-discriminating checkpoint, consensus and finality rules |
| Claim fields | Seven static words / 224 bytes |
| First privacy boundary | Balance private; context public |
| First token support | Non-proxy, reviewed conventional ERC-20 implementations only |
| Storage proof | Account proof then storage proof against authenticated roots |
| Header trust | Independently authenticated header/finality; provider RPC is untrusted transport |
| Reorg behavior | Require profile-defined finalized status; reject unresolved conflicts |
| Policy threshold | Must be proven/checked against policy commitment before end-to-end authorization |
| Proof backend | Not selected; benchmark actual relation and end-to-end constraints |
| Trie/proof format | Versioned profile; no silent assumptions about future state commitment changes |

## 8. External technical references

- Ethereum Execution APIs, `eth_getProof`: https://ethereum.github.io/execution-apis/api/methods/eth_getProof/
- EIP-1186 (Stagnant), account and storage proof interface: https://eips.ethereum.org/EIPS/eip-1186
- Ethereum.org, Merkle Patricia Trie and state/storage trie structure: https://ethereum.org/developers/docs/data-structures-and-encoding/patricia-merkle-trie/
- Solidity documentation, storage layout for mappings and dynamic arrays: https://docs.solidity.org/en/latest/internals/layout_in_storage.html
- ERC-1967, proxy implementation/beacon/admin slots: https://eips.ethereum.org/EIPS/eip-1967
- ERC-20, token interface: https://eips.ethereum.org/EIPS/eip-20
- EIP-2124, fork identifier for chain compatibility (including same-genesis ETH/ETC and its stated multiway-fork limitation): https://eips.ethereum.org/EIPS/eip-2124

These references describe interfaces and protocol structures; they do not certify a particular token's storage layout, a provider's proof, a finality service, or this proposed design.

## 9. Status

This review changes the recommendation from the six-field draft to a seven-field, context-public claim with a versioned chain trust-profile identity, and narrows the first provenance support profile. It does not accept the schema, define final constants, choose a proving system, or authorize contract implementation.

Next work: independently review the seven-field schema and ChainTrustProfile descriptor together, settle the trust-profile bootstrap/finality model for the first target chain, and verify that the applicationDomain derivation is enforced at the authorization boundary. Only then freeze exact machine-readable descriptors and generate cross-language vectors.


### CR-009 — ChainTrustProfile v1 candidate omitted Ethereum PoS bootstrap identity

**Severity:** Critical

The earlier ChainTrustProfile descriptor bound an execution genesis hash and execution block anchor, but did not include the consensus genesis validators root, beacon genesis time, trusted weak-subjectivity beacon checkpoint, explicit fork schedule, or verifier build identity. That is not enough to define or reproduce an Ethereum PoS light-client bootstrap.

The consensus light-client process requires out-of-band configuration and a trusted beacon block root. The execution anchor must be cryptographically linked to the authenticated beacon execution payload; putting both identifiers in one descriptor does not establish that relationship.

**Required change:** Treat `CHAIN-TRUST-PROFILE-AUDIT-0001.md` as the current candidate. It proposes separate commitments for consensus genesis identity, fork schedule, consensus specification, beacon bootstrap checkpoint, execution anchor, verifier build, and finality policy. The fourteen-word candidate is not frozen and must receive independent review before constants or vectors are created.

**Trust-model boundary:** The first ordinary MPT prototype may use trusted-header fixtures only. Such a fixture validates account/storage proof logic but is not production finality and reveals the balance to the verifier. The preferred production research path, if Ethereum is selected, is a verified PoS light client with an explicit weak-subjectivity checkpoint and fork-correct SSZ inclusion of the execution payload header. A governed attestation remains a different, explicitly trusted alternative.

References:
- Ethereum consensus light-client specification: https://github.com/ethereum/consensus-specs/blob/master/specs/altair/light-client/light-client.md
- Ethereum weak-subjectivity specification: https://ethereum.github.io/consensus-specs/specs/phase0/weak-subjectivity/
- Ethereum.org light-client overview: https://ethereum.org/developers/docs/nodes-and-clients/light-clients/

