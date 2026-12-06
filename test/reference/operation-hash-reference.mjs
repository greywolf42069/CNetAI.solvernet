import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AbiCoder, id, keccak256 } from "ethers";

const vector = JSON.parse(
  readFileSync(new URL("../fixtures/collateral/collateral-commitment-profile-v1.json", import.meta.url), "utf8")
);
const abi = AbiCoder.defaultAbiCoder();
const typeString =
  "Operation(bytes32 applicationDomain,bytes32 operationId,bytes32 inputSchemaHash,bytes32 outputSchemaHash,bytes32 executionProfileHash)";
const typeHash = id(typeString);
assert.equal(typeHash, vector.typeHashes.operationTypeHash);

const derive = (applicationDomain, operationId, inputSchemaHash, outputSchemaHash, executionProfileHash) =>
  keccak256(abi.encode(
    ["bytes32", "bytes32", "bytes32", "bytes32", "bytes32", "bytes32"],
    [typeHash, applicationDomain, operationId, inputSchemaHash, outputSchemaHash, executionProfileHash]
  ));

const values = [
  vector.derived.applicationDomain,
  vector.inputs.operationId,
  vector.typeHashes.claimSchemaHash,
  vector.typeHashes.outputSchemaHash,
  vector.derived.executionProfileHash
];
const result = derive(...values);
assert.equal(result, vector.derived.operationHash);

for (let i = 0; i < values.length; i++) {
  const changed = [...values];
  changed[i] = "0x" + (i + 1).toString(16).padStart(2, "0").repeat(32);
  assert.notEqual(derive(...changed), result, `field ${i} did not affect operationHash`);
}

process.stdout.write(`OperationHash candidate vector matches: ${result}\n`);
process.stdout.write("Five independent input mutations produce distinct commitments.\n");
