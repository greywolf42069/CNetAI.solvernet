import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AbiCoder, id, keccak256 } from "ethers";

const vector = JSON.parse(
  readFileSync(new URL("../fixtures/collateral/collateral-commitment-profile-v1.json", import.meta.url), "utf8")
);
const abi = AbiCoder.defaultAbiCoder();
const typeString = "CollateralThresholdExecutionV1(uint8 predicate,uint8 outputMode)";
const typeHash = id(typeString);
assert.equal(typeHash, vector.typeHashes.executionProfileTypeHash);

const derive = (predicate, outputMode) =>
  keccak256(abi.encode(["bytes32", "uint8", "uint8"], [typeHash, predicate, outputMode]));

const result = derive(vector.inputs.predicate, vector.inputs.outputMode);
assert.equal(result, vector.derived.executionProfileHash);
assert.notEqual(derive(2, vector.inputs.outputMode), result);
assert.notEqual(derive(vector.inputs.predicate, 2), result);

process.stdout.write(`ExecutionProfileHash candidate vector matches: ${result}\n`);
process.stdout.write("Predicate and output-mode mutations produce distinct commitments.\n");
