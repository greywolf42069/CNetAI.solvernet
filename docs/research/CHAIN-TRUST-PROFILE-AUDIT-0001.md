# Chain trust profile independent audit 0001

- Status: Design review; revised descriptor proposed, not frozen
- Date: 2026-12-05
- Scope: Audit of ChainTrustProfile v1 candidate and first trust-bootstrap model
- Supersedes: The descriptor and bootstrap field list in CHAIN-TRUST-PROFILE-DESIGN-0001.md where they conflict with this review
- No production chain, checkpoint, verifier, or trust authority is selected

## 1. Executive result

The original candidate descriptor is not sufficient to identify or bootstrap an Ethereum proof-of-stake light client. It commits to an execution genesis hash and an execution-layer anchor, but omits the consensus-layer identity and the actual weak-subjectivity bootstrap object.

Ethereum PoS light-client initialization requires out-of-band consensus configuration, including the fork schedule and genesis state parameters, plus a trusted beacon block root. A checkpoint is a social/bootstrap trust input. It is not equivalent to an execution block hash, and an untrusted RPC response cannot authenticate it.

The original descriptor also conflates normative consensus rules and fork schedule, the verifier implementation/build that executes them, and the policy that decides what finality and freshness are acceptable. Those are separate commitments and must remain separately reviewable.

Recommendation:
1. Use trusted-header fixtures only for the first ordinary MPT correctness prototype.
2. Keep fixtures explicitly non-production and balance-revealing.
3. Design the production Ethereum path around a verified consensus light client, with an explicit weak-subjectivity checkpoint and SSZ proof from the beacon block to its execution payload header.
4. Keep a separately governed attestation model as an explicit alternative, not an implicit fallback.
5. Do not freeze a production profile or publish chain constants until the bootstrap authority, checkpoint, verifier implementation, fork schedule, and freshness policy are independently reviewed.

## 2. Audit findings

### CR-TP-001 — Execution anchor is not a consensus light-client bootstrap

**Severity:** Critical

The original descriptor has anchorBlockNumber and anchorBlockHash, but Ethereum PoS light-client bootstrap is based on a trusted beacon block root and consensus configuration. The execution block anchor must be proven to correspond to an execution payload committed by an authenticated beacon block. Merely placing both values in one descriptor does not prove that relationship.

**Required correction:** Distinguish the beacon bootstrap checkpoint from the execution-layer anchor. The verifier must validate the light-client bootstrap and updates, then verify the fork-correct SSZ inclusion path that binds the execution payload header to the authenticated beacon block. It must then bind the payload's execution block hash and state root to the execution header used by the MPT verifier.

### CR-TP-002 — Consensus genesis identity is missing

**Severity:** Critical

An execution genesis hash does not identify the Ethereum consensus genesis configuration. The consensus light-client configuration includes the beacon genesis validators root and genesis time. Omitting these means the descriptor does not fully bind the consensus network identity.

**Required correction:** Include beaconGenesisValidatorsRoot and beaconGenesisTime, in addition to the execution genesis hash and EVM chain ID.

### CR-TP-003 — Fork schedule is not explicit

**Severity:** Critical

The light-client protocol is fork-sensitive. Beacon state generalized indices and execution-payload inclusion branches can change across consensus forks. The specification requires the light client to be configured with the fork schedule. A generic consensus profile hash is not an adequate operational substitute unless the exact fork schedule and its canonical encoding are separately defined and retrievable.

**Required correction:** Commit to a canonical forkScheduleHash and a consensusSpecHash. The profile's machine-readable descriptor must identify the exact network fork schedule and consensus-spec revision used by the verifier. Fork transitions must be handled by the configured verifier; unknown forks fail closed.

### CR-TP-004 — Specification identity and implementation identity are conflated

**Severity:** High

A hash of consensus rules is not a hash of the executable verifier. Conversely, a binary hash alone does not tell reviewers which protocol rules it claims to implement.

**Required correction:** Separate:
- consensusSpecHash: exact consensus-spec source/revision and relevant preset/configuration;
- forkScheduleHash: canonical network fork schedule;
- verifierBuildHash: reproducible build identity for the actual verifier artifact and build inputs.

The build manifest must define exactly what bytes are hashed. A source commit alone is not a reproducible binary identity. Until reproducible build procedure exists, the verifier build commitment remains an open, unverified field rather than a fabricated constant.

### CR-TP-005 — Bootstrap checkpoint and execution anchor need a proved relationship

**Severity:** Critical

The beacon weak-subjectivity checkpoint is a beacon block root/slot. The execution anchor is an execution block number/hash. They are not interchangeable. A profile must specify how the authenticated beacon header's execution payload is bound to the execution header and how the selected execution anchor is reached/validated.

**Required correction:** Include both:
- bootstrapBeaconSlot and bootstrapBeaconBlockRoot;
- executionAnchorBlockNumber and executionAnchorBlockHash.

The verifier must validate the beacon bootstrap against the pinned consensus configuration, follow valid light-client updates, authenticate finalized beacon headers, and verify the fork-specific execution-payload inclusion proof. The execution anchor is accepted only when the authenticated payload/header relation proves it.

The exact relation between the bootstrap checkpoint and the selected execution anchor must be explicit. If the anchor is older than the bootstrap checkpoint, the implementation needs a separate authenticated historical-header proof or a different checkpoint choice; it must not silently infer ancestry.

### CR-TP-006 — Finality, freshness, and weak-subjectivity policy are different concepts

**Severity:** High

A finalized light-client update, the age of the trusted weak-subjectivity checkpoint, and the maximum age allowed for a collateral proof are distinct policies. Bundling all into one prose hash without a canonical descriptor obscures what can be checked and when.

**Required correction:** finalityPolicyHash must commit to a machine-readable policy with separately specified:
- accepted finalized-header condition;
- maximum collateral-header age;
- maximum light-client update staleness;
- weak-subjectivity checkpoint age/refresh policy;
- clock-skew bounds;
- conflicting-finality behavior;
- trust-root rotation and recovery procedure.

A light-client update being valid does not by itself mean the collateral proof is fresh enough for the application's risk policy.

### CR-TP-007 — Consensus light-client signatures do not replace execution state proof

**Severity:** High

The consensus light client authenticates consensus headers and finality under its trust assumptions. The collateral relation still needs to prove that the exact execution payload/header state root is the one used for account and storage trie verification. It also does not independently re-execute all execution transactions.

**Required correction:** Keep the stages distinct:
1. consensus light-client authentication/finality;
2. SSZ inclusion of the execution payload header under the authenticated beacon block;
3. execution header field and hash validation;
4. account MPT proof against the execution state root;
5. storage MPT proof against the authenticated account storage root;
6. token layout and balance equality relation.

Do not describe consensus authentication alone as proof of the token balance.

## 3. Revised candidate descriptor

This is a proposed replacement for the earlier eight-field descriptor. It is not frozen.

Canonical typed descriptor:

    ChainTrustProfile(
      bytes32 profileId,
      uint32 profileVersion,
      uint256 chainId,
      bytes32 executionGenesisHash,
      bytes32 beaconGenesisValidatorsRoot,
      uint64 beaconGenesisTime,
      bytes32 consensusSpecHash,
      bytes32 forkScheduleHash,
      uint64 bootstrapBeaconSlot,
      bytes32 bootstrapBeaconBlockRoot,
      uint64 executionAnchorBlockNumber,
      bytes32 executionAnchorBlockHash,
      bytes32 verifierBuildHash,
      bytes32 finalityPolicyHash
    )

Candidate derivation:

    chainTrustProfileHash = keccak256(abi.encode(
      CHAIN_TRUST_PROFILE_TYPEHASH,
      profileId,
      profileVersion,
      chainId,
      executionGenesisHash,
      beaconGenesisValidatorsRoot,
      beaconGenesisTime,
      consensusSpecHash,
      forkScheduleHash,
      bootstrapBeaconSlot,
      bootstrapBeaconBlockRoot,
      executionAnchorBlockNumber,
      executionAnchorBlockHash,
      verifierBuildHash,
      finalityPolicyHash
    ))

The typehash plus fourteen static ABI words is exactly 480 bytes. Use abi.encode; never abi.encodePacked.

### Field requirements

- profileId: random opaque bytes32 identifier, never reused.
- profileVersion: nonzero uint32; increment for any changed trust assumption, checkpoint, fork schedule, consensus spec, verifier build, or finality policy.
- chainId: nonzero EVM chain ID.
- executionGenesisHash: execution-layer genesis block hash.
- beaconGenesisValidatorsRoot: consensus genesis validator-set identity used by the light-client configuration.
- beaconGenesisTime: consensus genesis time.
- consensusSpecHash: hash of the exact consensus-spec revision, preset, and relevant configuration under a documented canonical manifest.
- forkScheduleHash: hash of the canonical, ordered fork schedule including fork versions and activation epochs/slots.
- bootstrapBeaconSlot: slot of the trusted weak-subjectivity beacon checkpoint.
- bootstrapBeaconBlockRoot: trusted beacon block root for bootstrap.
- executionAnchorBlockNumber: selected execution-layer anchor height.
- executionAnchorBlockHash: selected execution-layer anchor hash, which must be authenticated through the beacon execution-payload relation or a separately specified historical proof.
- verifierBuildHash: hash of the exact verifier build artifact plus a pinned build manifest; not merely a source commit.
- finalityPolicyHash: hash of the canonical policy described in CR-TP-006.

The 480-byte length is a consequence of this candidate field list, not an invitation to freeze it. Zero-value and semantic validation rules, descriptor serialization, and independent vectors remain to be specified.

### Required cross-field checks

A verifier must reject unless:
- every required identifier/hash is nonzero;
- the configured chain ID and execution genesis match the descriptor;
- the configured beacon genesis validators root and genesis time match;
- the active fork schedule hash and consensus spec hash match the pinned profile;
- the bootstrap root/slot are exactly the configured weak-subjectivity checkpoint;
- the bootstrap checkpoint satisfies the configured weak-subjectivity age policy;
- the execution anchor is cryptographically linked to an authenticated execution payload/header;
- the verifier artifact matches verifierBuildHash;
- the finality and freshness rules are fully understood and enforced;
- the capability application domain and claim profile hash equal the verifier-pinned profile.

A descriptor hash is an identifier, not a proof. The verifier must execute all checks.

## 4. First trust model comparison

| Model | What it proves | Trust assumption | Appropriate use |
|---|---|---|---|
| Trusted-header fixture | MPT/account/storage logic against a supplied state root | Test author trusts fixture generation | First correctness prototype only |
| Ethereum PoS consensus light client | Beacon header/finality under sync-committee and weak-subjectivity assumptions; execution payload inclusion when separately verified | Correct client implementation, trusted recent checkpoint, consensus assumptions, fork configuration | Preferred production research path if Ethereum is selected |
| Governed header attestation | Header/state-root accepted by an authorized attestor quorum | Attestor membership, threshold, key custody, governance, collusion, availability | Explicitly trusted deployment model or fallback product profile, never mislabeled as trustless light-client verification |

### Recommendation

**Stage 0 — trusted fixture only.** Build deterministic fixtures and an ordinary MPT verifier. The verifier reveals the balance to its local process and is not an operator-private service. It does not establish production finality.

**Stage 1 — consensus light-client research.** Prototype the beacon light-client bootstrap/update state machine separately, with a fixed test network configuration and test checkpoint. Verify beacon finality updates and execution-payload inclusion. Do not couple this to the MPT implementation until each has independent tests.

**Stage 2 — end-to-end authenticated execution header.** Bind finalized beacon headers to execution payload headers, validate execution header fields/hash, and feed the authenticated state root to the MPT verifier. Test reorgs, stale updates, unknown forks, invalid branches, and conflicting finalized histories.

**Stage 3 — privacy-preserving state relation.** Only after ordinary MPT correctness is independently established, evaluate a ZK relation that keeps balance and proof nodes private. The consensus light-client trust path may remain outside the circuit initially only if the proof verifier receives a cryptographically authenticated, profile-bound state-root attestation from a separately reviewed component. If the proof itself must be self-contained, the circuit must also verify the relevant consensus evidence; that is a distinct and potentially much larger project.

A governed attestation is not a silent substitute if light-client implementation becomes difficult. It needs a different profile ID, explicit quorum and governance rules, and user-visible trust disclosure.

## 5. First target-chain decision

No production target is selected by this review.

Ethereum mainnet is a reasonable first production candidate because the intended claim is an EVM ERC-20 balance and Ethereum's consensus specifications define a light-client protocol. But choosing it requires selecting and pinning:
- a current weak-subjectivity checkpoint and its publication/verification process;
- exact consensus spec and fork schedule;
- an independently reviewed verifier implementation;
- reproducible build procedure;
- freshness bounds and checkpoint refresh policy;
- execution payload inclusion and historical anchor handling.

Sepolia or another test network may be used for implementation fixtures and integration tests, but testnet trust configuration is not evidence of mainnet readiness.

## 6. State-provenance relation boundary

The ordinary verifier prototype should expose a deliberately revealing API.

Inputs:
- authenticated-by-fixture execution header containing block number, block hash, and state root;
- token account proof nodes;
- storage proof nodes;
- token layout profile: runtime code hash, mapping slot, key derivation profile;
- claimed account, token address, and balance.

Checks:
1. Verify the execution header fixture identity and expected state root.
2. Derive the state trie key as Keccak-256 of the 20-byte token address.
3. Verify account inclusion under the execution state root.
4. Canonically decode the account RLP and extract storage root and code hash.
5. Require the code hash to match the reviewed token-layout profile.
6. Derive the Solidity mapping slot as Keccak-256 of the 32-byte ABI encoding of account and mapping slot index.
7. Derive the storage-trie key separately as Keccak-256 of the 32-byte mapping slot.
8. Verify storage inclusion under the account's storage root.
9. Canonically decode the storage value and require equality to the claimed balance.
10. Bind all context to the exact fixture/header and layout profile.

Do not collapse the Solidity mapping-slot hash and storage-trie key hash into one operation. Test each byte string independently.

This ordinary verifier is an oracle for correctness tests, not a privacy mechanism. Its output and logs must not be presented as proof that an operator cannot learn the balance.

The later ZK relation must prove the same checks with:
- public inputs: chain trust profile hash, authenticated state-root/header commitment, token, account, block context, layout profile commitment, claim commitment, threshold, and capability/policy bindings;
- private witness: balance, account/storage proof nodes, decoded account/storage values, mapping slot intermediates as appropriate, and commitment opening factor.

The proof must constrain every public field to the exact corresponding witness-derived value. It must not accept a public state root merely because a caller labels it finalized.

## 7. Required next implementation artifacts

Before writing production code:
1. A machine-readable test-fixture format for execution headers, account proofs, storage proofs, and token layout metadata.
2. A fixture provenance note explaining how each expected root/value was independently generated.
3. A language-neutral MPT verifier test corpus covering inclusion, exclusion, branch/extension/leaf nodes, embedded and hashed child references, malformed RLP, and non-canonical values.
4. An ordinary verifier specification with explicit byte-level key derivation.
5. A separate beacon light-client spike plan and state machine.
6. A benchmark plan for ordinary MPT verification and, later, the full ZK relation.
7. An independent review of both the revised trust profile and the state-proof relation.

No proof backend, language, production chain profile, or on-chain registry is selected here.

## 8. Adversarial acceptance criteria

- Wrong beacon genesis validators root or genesis time: reject.
- Wrong execution genesis hash or chain ID: reject.
- Wrong fork schedule or unknown fork: reject.
- Wrong consensus spec revision: reject.
- Wrong trusted beacon checkpoint root or slot: reject.
- Stale weak-subjectivity checkpoint: halt/re-bootstrap only under explicit policy.
- Invalid sync committee signature/participation: reject.
- Invalid finality branch or SSZ generalized-index path: reject.
- Execution payload inclusion branch mutation: reject.
- Execution block hash/state-root mismatch: reject.
- Execution anchor not linked to the authenticated beacon/execution history: reject.
- Stale finalized update or clock skew beyond policy: reject.
- Conflicting finalized histories: halt; never auto-select a provider.
- Wrong verifier artifact/build manifest: reject.
- MPT proof with mutated node, key, root, RLP, account, storage slot, or value: reject.
- Correct MPT proof under wrong token code/layout profile: reject.
- A trusted fixture must never satisfy a production profile check.

## 9. References

- Ethereum consensus light-client specification: https://github.com/ethereum/consensus-specs/blob/master/specs/altair/light-client/light-client.md
- Ethereum consensus light-client sync protocol: https://github.com/ethereum/consensus-specs/blob/master/specs/altair/light-client/sync-protocol.md
- Ethereum weak-subjectivity specification: https://ethereum.github.io/consensus-specs/specs/phase0/weak-subjectivity/
- Ethereum.org light-client overview: https://ethereum.org/developers/docs/nodes-and-clients/light-clients/
- Ethereum.org weak subjectivity: https://ethereum.org/developers/docs/consensus-mechanisms/pos/weak-subjectivity/
- Ethereum.org execution Merkle Patricia Trie: https://ethereum.org/developers/docs/data-structures-and-encoding/patricia-merkle-trie/

These references define protocol mechanisms and trust assumptions. They do not select a checkpoint, certify a particular implementation, or prove this proposed design correct.

## 10. Status

This review rejects the original eight-field descriptor as incomplete for an Ethereum PoS light-client bootstrap and proposes a fourteen-field replacement. The replacement is still a candidate: canonical manifests, cross-field validation, exact checkpoint handling, verifier build reproducibility, and independent review remain open.

No production chain profile, checkpoint, constants, consensus verifier, MPT implementation, ZK circuit, or deployment authorization has been created.
