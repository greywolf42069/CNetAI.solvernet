import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AbiCoder, getBytes, keccak256, toBeHex, zeroPadValue } from "ethers";

// Independent canonical-byte reference for CollateralBalanceClaimV1.
// The ethers ABI encoder and the manual 32-byte word encoder are separate
// implementations. This is synthetic test data, not a real-chain claim.

const types = [
  "uint256",
  "bytes32",
  "uint64",
  "bytes32",
  "address",
  "address",
  "uint256"
];

const vector = JSON.parse(
  readFileSync(new URL("../fixtures/collateral/collateral-balance-claim-v1.json", import.meta.url), "utf8")
);
assert.equal(vector.schema, "CollateralBalanceClaimV1");
assert.equal(vector.provenance, "synthetic-test-vector; not a real-chain claim");

const claim = {
  chainId: BigInt(vector.fields.chainId),
  chainTrustProfileHash: vector.fields.chainTrustProfileHash,
  blockNumber: BigInt(vector.fields.blockNumber),
  blockHash: vector.fields.blockHash,
  asset: vector.fields.asset,
  account: vector.fields.account,
  balance: BigInt(vector.fields.balance)
};

const values = [
  claim.chainId,
  claim.chainTrustProfileHash,
  claim.blockNumber,
  claim.blockHash,
  claim.asset,
  claim.account,
  claim.balance
];

const abiBytes = AbiCoder.defaultAbiCoder().encode(types, values).toLowerCase();

function uintWord(value, bits) {
  const n = BigInt(value);
  assert(n >= 0n && n < (1n << BigInt(bits)), `uint${bits} out of range`);
  return zeroPadValue(toBeHex(n), 32).toLowerCase();
}

function bytes32Word(value) {
  assert.match(value, /^0x[0-9a-fA-F]{64}$/);
  return value.toLowerCase();
}

function addressWord(value) {
  assert.match(value, /^0x[0-9a-fA-F]{40}$/);
  return zeroPadValue(value, 32).toLowerCase();
}

const manualBytes = "0x" + [
  uintWord(claim.chainId, 256),
  bytes32Word(claim.chainTrustProfileHash),
  uintWord(claim.blockNumber, 64),
  bytes32Word(claim.blockHash),
  addressWord(claim.asset),
  addressWord(claim.account),
  uintWord(claim.balance, 256)
].map(word => word.slice(2)).join("");

assert.equal(abiBytes, manualBytes, "independent ABI encoders disagree");
assert.equal(getBytes(abiBytes).length, vector.canonicalPayloadLength, "payload must be exactly 224 bytes");
assert.equal(abiBytes, vector.canonicalPayloadBytes.toLowerCase(), "payload differs from pinned vector");

// Negative shape checks: no selector, dynamic offsets, truncation, or suffix.
assert.equal(abiBytes.length, 2 + 224 * 2);
assert.equal(abiBytes.slice(0, 66), "0x" + "0".repeat(63) + "1");
assert.throws(() => {
  const short = getBytes(abiBytes).slice(0, 223);
  assert.equal(short.length, 224);
});
assert.throws(() => uintWord(1n << 64n, 64));

const payloadHash = keccak256(abiBytes);
assert.equal(payloadHash, vector.payloadHash.toLowerCase(), "payload hash differs from pinned vector");

process.stdout.write("PASS CollateralBalanceClaimV1 ethers/manual ABI agreement\n");
process.stdout.write(`CANONICAL_PAYLOAD_BYTES=${abiBytes}\n`);
process.stdout.write(`CANONICAL_PAYLOAD_LENGTH=${getBytes(abiBytes).length}\n`);
process.stdout.write(`CANONICAL_PAYLOAD_KECCAK256=${payloadHash}\n`);
process.stdout.write("All CollateralBalanceClaimV1 encoding checks passed.\n");
