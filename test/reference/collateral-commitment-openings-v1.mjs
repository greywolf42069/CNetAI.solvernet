import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AbiCoder, getBytes, keccak256 } from "ethers";

const vector = JSON.parse(
  readFileSync(new URL("../fixtures/collateral/collateral-commitment-profile-v1.json", import.meta.url), "utf8")
);
const abi = AbiCoder.defaultAbiCoder();

const claimTypes = [
  "uint256", "bytes32", "uint64", "bytes32", "address", "address", "uint256"
];
const policyTypes = ["uint256", "uint8"];

function typedHash(typeHash, types, values) {
  return keccak256(abi.encode(["bytes32", ...types], [typeHash, ...values]));
}

function verifyDataOpening({ commitment, schemaHash, payloadBytes, factor }) {
  try {
    if (getBytes(payloadBytes).length !== 224 || getBytes(factor).length !== 32) return false;
    const decoded = abi.decode(claimTypes, payloadBytes);
    const canonical = abi.encode(claimTypes, [...decoded]);
    if (canonical.toLowerCase() !== payloadBytes.toLowerCase()) return false;
    const payloadHash = keccak256(canonical);
    const recomputed = typedHash(
      vector.typeHashes.dataCommitmentTypeHash,
      ["bytes32", "bytes32", "bytes32"],
      [schemaHash, payloadHash, factor]
    );
    return recomputed.toLowerCase() === commitment.toLowerCase();
  } catch {
    return false;
  }
}

function verifyPolicyOpening({ commitment, schemaHash, payloadBytes, factor }) {
  try {
    if (getBytes(payloadBytes).length !== 64 || getBytes(factor).length !== 32) return false;
    const decoded = abi.decode(policyTypes, payloadBytes);
    const canonical = abi.encode(policyTypes, [...decoded]);
    if (canonical.toLowerCase() !== payloadBytes.toLowerCase()) return false;
    if (decoded[1] !== 1n) return false;
    const payloadHash = keccak256(canonical);
    const recomputed = typedHash(
      vector.typeHashes.policyCommitmentTypeHash,
      ["bytes32", "bytes32", "bytes32"],
      [schemaHash, payloadHash, factor]
    );
    return recomputed.toLowerCase() === commitment.toLowerCase();
  } catch {
    return false;
  }
}

const dataOpening = {
  commitment: vector.derived.dataCommitment,
  schemaHash: vector.typeHashes.claimSchemaHash,
  payloadBytes: vector.claim.canonicalPayloadBytes,
  factor: vector.inputs.dataBlindingFactor
};
const policyOpening = {
  commitment: vector.derived.policyCommitment,
  schemaHash: vector.typeHashes.policySchemaHash,
  payloadBytes: vector.derived.policyPayloadBytes,
  factor: vector.inputs.policyBlindingFactor
};

assert.notEqual(dataOpening.factor, policyOpening.factor, "data and policy factors must be independent");
assert.equal(verifyDataOpening(dataOpening), true, "valid data opening rejected");
assert.equal(verifyPolicyOpening(policyOpening), true, "valid policy opening rejected");

// Data-opening mutations.
const mutatedPayload = getBytes(dataOpening.payloadBytes);
mutatedPayload[mutatedPayload.length - 1] ^= 1;
assert.equal(verifyDataOpening({ ...dataOpening, payloadBytes: "0x" + Buffer.from(mutatedPayload).toString("hex") }), false);
assert.equal(verifyDataOpening({ ...dataOpening, factor: "0x" + "77".repeat(32) }), false);
assert.equal(verifyDataOpening({ ...dataOpening, schemaHash: "0x" + "88".repeat(32) }), false);
assert.equal(verifyDataOpening({ ...dataOpening, payloadBytes: "0x1234" }), false);
assert.equal(verifyDataOpening({ ...dataOpening, factor: "0x1234" }), false);

// Policy-opening mutations.
const changedPolicy = abi.encode(policyTypes, [BigInt(vector.inputs.minimumBalance) + 1n, 1]);
assert.equal(verifyPolicyOpening({ ...policyOpening, payloadBytes: changedPolicy }), false);
const wrongOutputMode = abi.encode(policyTypes, [BigInt(vector.inputs.minimumBalance), 2]);
assert.equal(verifyPolicyOpening({ ...policyOpening, payloadBytes: wrongOutputMode }), false);
assert.equal(verifyPolicyOpening({ ...policyOpening, factor: "0x" + "99".repeat(32) }), false);
assert.equal(verifyPolicyOpening({ ...policyOpening, schemaHash: "0x" + "aa".repeat(32) }), false);
assert.equal(verifyPolicyOpening({ ...policyOpening, payloadBytes: "0x1234" }), false);
assert.equal(verifyPolicyOpening({ ...policyOpening, factor: dataOpening.factor }), false);

process.stdout.write("PASS valid collateral data opening\n");
process.stdout.write("PASS valid collateral policy opening\n");
process.stdout.write("PASS data payload/factor/schema/length mutation rejection\n");
process.stdout.write("PASS policy threshold/output/factor/schema/length mutation rejection\n");
process.stdout.write("All candidate commitment opening checks passed.\n");
