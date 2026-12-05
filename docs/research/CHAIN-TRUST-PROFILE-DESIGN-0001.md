# Chain trust profile design 0001

> **Audit status (2026-12-05):** The original eight-field descriptor and bootstrap list below are superseded where they conflict with [CHAIN-TRUST-PROFILE-AUDIT-0001.md](CHAIN-TRUST-PROFILE-AUDIT-0001.md). In particular, an Ethereum PoS profile must separately bind the beacon bootstrap checkpoint, consensus genesis parameters, fork schedule, verifier build, and execution anchor. Do not implement or freeze the original descriptor as written.

- Status: Research proposal; not an accepted protocol specification
- Date: 2026-12-05
- Scope: Fork-aware network identity and authenticated execution-header/finality trust configuration
- Used by: Private Collateral Verification claim schema proposal
- No light client, header verifier, or on-chain registry is implemented

## 1. Purpose

A chainId is not a globally unique chain identity. A genesis hash is also insufficient by itself: chains can share a genesis and diverge later. The trust boundary therefore needs an immutable, versioned profile that identifies not just a chain configuration, but the verifier's explicit assumptions for authenticating headers and finality.

The profile hash is a public identifier for a trust configuration. It is not proof that the configuration is correct, that a checkpoint is authentic, or that a chain will never fork again. A verifier must pin the expected profile and independently execute the profile's verification rules.

## 2. Candidate descriptor

Candidate fixed-width type string:

ChainTrustProfile(bytes32 profileId,uint32 profileVersion,uint256 chainId,bytes32 genesisHash,uint64 anchorBlockNumber,bytes32 anchorBlockHash,bytes32 consensusProfileHash,bytes32 finalityPolicyHash)

Candidate derivation:

chainTrustProfileHash = keccak256(abi.encode(CHAIN_TRUST_PROFILE_TYPEHASH, profileId, profileVersion, chainId, genesisHash, anchorBlockNumber, anchorBlockHash, consensusProfileHash, finalityPolicyHash))

All fields are static ABI words. The canonical preimage is the type hash followed by eight ABI words, exactly 288 bytes. abi.encode is required; abi.encodePacked is prohibited.

### Field semantics

- profileId: opaque, randomly assigned bytes32 identifier. Never recycled.
- profileVersion: uint32 starting at 1. Increment whenever any trust assumption, anchor, consensus profile, or finality policy changes.
- chainId: EVM chain ID expected from the authenticated execution chain context.
- genesisHash: genesis block hash. Useful for identifying the initial chain configuration, but not sufficient to distinguish later forks.
- anchorBlockNumber: fixed uint64 execution block height selected as a fork-discriminating trust anchor.
- anchorBlockHash: expected hash at that height, independently established by the profile operator/governance process and authenticated by the selected consensus path.
- consensusProfileHash: commitment to the exact consensus/header-authentication rules and verifier version.
- finalityPolicyHash: commitment to the finality threshold, checkpoint semantics, conflict handling, freshness limits, and trust-root rotation rules.

The selected anchor must be after every known divergence the profile intends to distinguish. A profile whose anchor predates a fork cannot distinguish the resulting branches by that anchor. The verifier must not infer safety from a chain ID or genesis hash match.

## 3. Why EIP-2124 fork ID is not the trust profile

EIP-2124 is relevant evidence that genesis identity alone is insufficient: it describes two chains sharing a genesis but differing in fork history, including Ethereum and Ethereum Classic. It also explicitly says that its compact fork identifier does not solve every possible three-way fork.

Its FORK_HASH is a four-byte IEEE CRC32 checksum. It is designed for peer compatibility checks, not cryptographic authentication. It is not suitable as the trust anchor for capability authorization, state proofs, or signature domain separation.

SolverNet may use EIP-2124 fork IDs as a network discovery/compatibility hint, but must never treat a fork ID as proof of chain identity or finality.

Reference: https://eips.ethereum.org/EIPS/eip-2124

## 4. Trust bootstrap and verification

A configured profile must supply or commit to:

1. The profile descriptor and its hash.
2. A trusted bootstrap checkpoint or anchor, including the execution block number/hash and the consensus object that authenticates it.
3. The consensus/header verifier rules and version.
4. The finality rule and how finalized consensus data commits to the execution payload header.
5. The execution-header validation rules needed to extract the state root.
6. The policy for conflicting finalized histories, weak-subjectivity refresh, and trust-root rotation.

For a proof at execution block B, the verifier must establish:

- B.chainId is the configured chain ID;
- B descends from the authenticated anchor under the selected chain rules;
- the consensus/finality verifier authenticates the relevant header and its execution payload;
- the header's execution stateRoot is the root used for account/storage proof verification;
- the block satisfies the profile's finality and freshness requirements.

A provider's RPC response, including a block tagged finalized, is untrusted transport data unless independently verified against the profile. A trusted-header fixture is acceptable for isolated tests but must be labeled as a fixture, not production finality.

## 5. Fork and finality failure behavior

The profile does not claim that future forks are impossible.

- A known historical divergence is distinguished by choosing an anchor after that divergence.
- A future non-contentious protocol upgrade is handled according to the profile's consensus rules and profile version policy.
- A future contentious split that produces conflicting finalized histories is a safety incident. The verifier must halt acceptance for the affected profile pending explicit recovery.
- A weak-subjectivity checkpoint refresh or consensus-verifier change creates a new profile version/hash unless the protocol explicitly defines a safe authenticated update mechanism.
- A stale or unsupported profile fails closed.
- No automatic fallback to another profile, chain ID, genesis, checkpoint, or finality mode is permitted.

The system must distinguish ordinary reorganization before finality from a finality safety failure. A proof over a non-finalized block may be mathematically valid against that block's state root but must not be accepted as finalized collateral.

## 6. Capability binding

The existing CapabilityDigest EIP-712 domain contains chainId and verifyingContract; it does not contain this trust-profile hash.

For the current nine-field capability struct, the proposed way to bind the profile without changing CapabilityDigest's ABI is to derive:

ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)

applicationDomain = keccak256(abi.encode(APP_DOMAIN_TYPEHASH, applicationId, namespaceVersion, chainTrustProfileHash))

The capability issuer signs the resulting applicationDomain as part of the existing struct. The consumer must independently derive and pin the expected applicationDomain from its configured application ID, namespace version, and chain trust-profile hash. It must reject a caller-supplied mismatch.

CapabilityDigest remains stateless and treats applicationDomain as opaque. It does not verify this derivation. A downstream authorization verifier must enforce it. Merely exposing chainTrustProfileHash as a public ZK input does not bind the issuer's signature to that profile.

Extending the EIP-712 domain with a salt is an alternative, but it changes the digest schema and requires a separate ABI/type-hash review. Do not mix both approaches without an explicit decision.

## 7. Claim binding

The collateral claim's second word is proposed to be chainTrustProfileHash, alongside the explicit chainId.

The proof must establish:
- claim chain ID equals the profile's chain ID;
- claim chainTrustProfileHash equals the verifier-pinned profile hash;
- capability applicationDomain equals the expected application domain derived with that same profile hash;
- authenticated block context belongs to the profile's verified chain and satisfies its finality policy.

The profile hash is public. It does not make the balance public; it identifies the trust configuration used to authenticate the balance's source.

## 8. Registry and lifecycle

The first implementation may use a local, immutable verifier configuration rather than an on-chain registry. A registry is a later distribution/governance mechanism, not a trust oracle by itself.

If a registry is introduced, it must:
- map profile hash to the exact descriptor and status;
- preserve historical descriptors for verification of old capabilities;
- make profile activation and retirement explicit;
- prevent profile hash reuse;
- record who may propose/approve a new profile;
- define emergency suspension and recovery without silent mutation;
- expose enough data for independent clients to reproduce the hash.

An old profile may remain valid for historical proofs while being disabled for new authorizations. Those are separate states.

## 9. Required adversarial tests

- Same chain ID, different genesis hash: distinct profile hashes.
- Same genesis hash, different fork checkpoint hash: distinct profile hashes.
- Same chain identity, different consensus profile: distinct profile hashes.
- Same chain identity, different finality policy: distinct profile hashes.
- Mutate every descriptor field independently; profile hash changes.
- Reject zero profile ID, zero profile version, zero genesis hash, zero anchor hash, and zero consensus/finality profile hashes.
- Reject a proof under an unpinned profile hash.
- Reject a profile whose checkpoint predates a known divergence the deployment claims to distinguish.
- EIP-2124 fork ID collision or same-genesis fork case does not alter trust-profile verification.
- A capability signed with one profile's applicationDomain is rejected under another profile.
- A public claim/proof profile mutation without matching capability applicationDomain is rejected.
- Conflicting finalized histories halt acceptance; they do not trigger automatic profile selection.
- Profile version rotation preserves historical verification while preventing new authorization under a retired profile.

## 10. Open decisions

1. Which EVM chain is the first deployment target?
2. Which consensus/header light-client or attestation model authenticates its execution headers?
3. Who governs the bootstrap anchor and emergency trust-root rotation?
4. What freshness bound applies to collateral proofs?
5. Is the first profile an Ethereum PoS light client, a governed attestation, or a test-only trusted-header fixture?
6. What exact verifier implementation/version hash is included in consensusProfileHash and how is its reproducible build established?

No answer is assumed. These decisions are required before production state-provenance implementation.

## 11. Status

This is a research proposal. No chain profile constants, profile hash, light client, consensus verifier, finality mechanism, registry, or on-chain enforcement is implemented. The profile must be independently reviewed before any constant or capability-domain binding is frozen.
