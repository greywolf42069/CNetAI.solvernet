import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import path from 'node:path'
import { MerklePatriciaTrie, verifyMPTWithMerkleProof } from '@ethereumjs/mpt'
import { encode } from '@ethereumjs/rlp'
import { keccak_256 } from '@noble/hashes/sha3.js'

const fixturesDir = fileURLToPath(new URL('../../fixtures/mpt/', import.meta.url))

function decodeHex(value, label) {
  assert.equal(typeof value, 'string', label + ' must be a string')
  assert.match(value, /^0x(?:[0-9a-f]{2})*$/, label + ' must be canonical lowercase hex')
  return Uint8Array.from(Buffer.from(value.slice(2), 'hex'))
}

function sameBytes(actual, expected, label) {
  assert.notEqual(actual, null, label + ' unexpectedly proved absence')
  assert.deepEqual(Buffer.from(actual), Buffer.from(expected), label + ' differs')
}

async function verifyFixture(fileName) {
  const fixture = JSON.parse(await readFile(path.join(fixturesDir, fileName), 'utf8'))
  const trie = new MerklePatriciaTrie({ useKeyHashing: false })

  const stateRoot = decodeHex(fixture.executionHeader.stateRoot, 'stateRoot')
  const tokenAccountKey = decodeHex(fixture.derived.accountTrieKey, 'accountTrieKey')
  const accountProof = fixture.accountProof.map((node, i) => decodeHex(node, 'accountProof[' + i + ']'))

  const accountValue = await verifyMPTWithMerkleProof(
    trie,
    stateRoot,
    tokenAccountKey,
    accountProof,
  )
  sameBytes(accountValue, decodeHex(fixture.derived.accountRlp, 'accountRlp'), 'account proof')

  const storageRoot = decodeHex(fixture.derived.storageRoot, 'storageRoot')
  const storageKey = decodeHex(fixture.derived.storageTrieKey, 'storageTrieKey')
  const storageProof = fixture.storageProof.map((node, i) => decodeHex(node, 'storageProof[' + i + ']'))
  let storageValue
  const storageRootHex = fixture.derived.storageRoot
  const canonicalEmptyRoot = '0x56e81f171bcc55a6ff8345e692c0f86e5b48e01b996cadc001622fb5e363b421'
  if (fixture.claimMode === 'state-exclusion-only' && storageRootHex === canonicalEmptyRoot && storageProof.length === 0) {
    // EthereumJS v10.1.3's proof helper treats this exact empty-root/empty-proof
    // case as a missing-node error. Pin that behavior and test the canonical
    // empty trie directly; SolverNet's Go adapter has its own narrow spec case.
    await assert.rejects(
      verifyMPTWithMerkleProof(trie, storageRoot, storageKey, storageProof),
      /Invalid proof provided/,
      'EthereumJS empty-root proof-helper limitation changed; review this adapter',
    )
    const emptyTrie = new MerklePatriciaTrie({ root: storageRoot, useKeyHashing: false })
    storageValue = await emptyTrie.get(storageKey, false)
    assert.equal(storageValue, null, 'canonical empty trie must prove absence')
    console.log('ethereumjs_empty_root_compat=PASS')
  } else {
    storageValue = await verifyMPTWithMerkleProof(trie, storageRoot, storageKey, storageProof)
  }

  if (fixture.claimMode === 'balance-inclusion') {
    sameBytes(
      storageValue,
      decodeHex(fixture.derived.storageScalarRlp, 'storageScalarRlp'),
      'storage inclusion proof',
    )
  } else if (fixture.claimMode === 'state-exclusion-only') {
    assert.equal(storageValue, null, 'storage exclusion proof unexpectedly included a value')
  } else {
    throw new Error('unsupported fixture claimMode: ' + fixture.claimMode)
  }

  // Independent negative control: a changed root must not verify against the original proof.
  const wrongRoot = Uint8Array.from(stateRoot)
  wrongRoot[0] ^= 0x01
  await assert.rejects(
    verifyMPTWithMerkleProof(trie, wrongRoot, tokenAccountKey, accountProof),
    undefined,
    'mutated state root should be rejected',
  )

  // Independent negative control: corrupting the root proof node must be rejected.
  if (accountProof.length > 0) {
    const corruptedProof = accountProof.map((node) => Uint8Array.from(node))
    corruptedProof[0][corruptedProof[0].length - 1] ^= 0x01
    await assert.rejects(
      verifyMPTWithMerkleProof(trie, stateRoot, tokenAccountKey, corruptedProof),
      undefined,
      'mutated account proof node should be rejected',
    )
  }

  console.log('ethereumjs_mpt_oracle=PASS fixture=' + fixture.fixtureId)
}

await verifyFixture('synthetic-single-leaf-token-balance-42-v1.json')
await verifyFixture('synthetic-empty-storage-trie-exclusion-v1.json')

async function verifyNonEmptyExclusionVector() {
  const node = decodeHex(
    '0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a',
    'nonEmptyExclusionNode',
  )
  const root = keccak_256(node)
  const missingKey = new Uint8Array(32)
  missingKey[0] = 0xff
  const trie = new MerklePatriciaTrie({ useKeyHashing: false })
  const value = await verifyMPTWithMerkleProof(trie, root, missingKey, [node])
  assert.equal(value, null, 'non-empty trie exclusion should return null')
  console.log('ethereumjs_mpt_oracle=PASS non-empty-exclusion')
}

await verifyNonEmptyExclusionVector()

function compactPath(nibbles, leaf) {
  let remaining = Array.from(nibbles)
  const flag = leaf ? 2 : 0
  const encoded = []
  if (remaining.length % 2 === 1) {
    encoded.push(((flag + 1) << 4) | remaining[0])
    remaining = remaining.slice(1)
  } else {
    encoded.push(flag << 4)
  }
  for (let i = 0; i < remaining.length; i += 2) {
    encoded.push((remaining[i] << 4) | remaining[i + 1])
  }
  return Uint8Array.from(encoded)
}

async function verifyHashedBranchVector() {
  const key = new Uint8Array(32)
  const leafNode = encode([compactPath(new Uint8Array(63), true), Uint8Array.of(0x2a)])
  assert.ok(leafNode.length > 32, 'hashed child vector must use a hash reference')
  const childHash = keccak_256(leafNode)
  const branchFields = Array.from({ length: 17 }, () => new Uint8Array())
  branchFields[0] = childHash
  const rootNode = encode(branchFields)
  const root = keccak_256(rootNode)
  const trie = new MerklePatriciaTrie({ useKeyHashing: false })
  const value = await verifyMPTWithMerkleProof(trie, root, key, [rootNode, leafNode])
  assert.deepEqual(Buffer.from(value), Buffer.from([0x2a]), 'hashed branch value differs')
  console.log('ethereumjs_node_shape=PASS kind=hashed-branch root=0x' + Buffer.from(root).toString('hex'))
}

async function verifyEmbeddedExtensionVector() {
  const key = new Uint8Array(32)
  const leaf = [compactPath(new Uint8Array(), true), Uint8Array.of(0x2a)]
  const branchFields = Array.from({ length: 17 }, () => new Uint8Array())
  branchFields[0] = leaf
  const branchNode = encode(branchFields)
  assert.ok(branchNode.length < 32, 'embedded branch vector must fit inline')
  const rootNode = encode([compactPath(new Uint8Array(63), false), branchFields])
  const root = keccak_256(rootNode)
  const trie = new MerklePatriciaTrie({ useKeyHashing: false })
  const value = await verifyMPTWithMerkleProof(trie, root, key, [rootNode])
  assert.deepEqual(Buffer.from(value), Buffer.from([0x2a]), 'embedded extension value differs')
  console.log('ethereumjs_node_shape=PASS kind=embedded-extension root=0x' + Buffer.from(root).toString('hex'))
}

await verifyHashedBranchVector()
await verifyEmbeddedExtensionVector()
