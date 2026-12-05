import assert from "node:assert/strict";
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

const claim = {
  chainId: 1n,
  chainTrustProfileHash: "0x" + "11".repeat(32),
  blockNumber: 20_000_000n,
  blockHash: "0x" + "22".repeat(32),
  asset: "0x3333333333333333333333333333333333333333",
  account: "0x4444444444444444444444444444444444444444",
  balance: 123456789n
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
assert.equal(getBytes(abiBytes).length, 224, "payload must be exactly 224 bytes");

// Negative shape checks: no selector, dynamic offsets, truncation, or suffix.
assert.equal(abiBytes.length, 2 + 224 * 2);
assert.equal(abiBytes.slice(0, 66), "0x" + "0".repeat(63) + "1");
assert.throws(() => {
  const short = getBytes(abiBytes).slice(0, 223);
  assert.equal(short.length, 224);
});
assert.throws(() => uintWord(1n << 64n, 64));

const payloadHash = keccak256(abiBytes);

process.stdout.write("PASS CollateralBalanceClaimV1 ethers/manual ABI agreement\n");
process.stdout.write(`CANONICAL_PAYLOAD_BYTES=${abiBytes}\n`);
process.stdout.write(`CANONICAL_PAYLOAD_LENGTH=${getBytes(abiBytes).length}\n`);
process.stdout.write(`CANONICAL_PAYLOAD_KECCAK256=${payloadHash}\n`);
process.stdout.write("All CollateralBalanceClaimV1 encoding checks passed.\n");
