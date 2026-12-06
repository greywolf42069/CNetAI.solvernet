import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AbiCoder, id, keccak256 } from "ethers";

const vector = JSON.parse(
  readFileSync(new URL("../fixtures/collateral/collateral-commitment-profile-v1.json", import.meta.url), "utf8")
);
const abi = AbiCoder.defaultAbiCoder();
const typeString =
  "ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)";
const typeHash = id(typeString);
assert.equal(typeHash, vector.typeHashes.applicationDomainTypeHash);

const derive = (applicationId, namespaceVersion, chainTrustProfileHash) =>
  keccak256(abi.encode(
    ["bytes32", "bytes32", "uint32", "bytes32"],
    [typeHash, applicationId, namespaceVersion, chainTrustProfileHash]
  ));

const { applicationId, namespaceVersion, chainTrustProfileHash } = vector.inputs;
const result = derive(applicationId, namespaceVersion, chainTrustProfileHash);
assert.equal(result, vector.derived.applicationDomain);

// Each domain input must affect the result. This is a reference-side
// mutation check; native Huff tests separately cover the canonical vector
// and malformed uint32/calldata boundaries.
assert.notEqual(
  derive("0x" + "a2".repeat(32), namespaceVersion, chainTrustProfileHash),
  result
);
assert.notEqual(
  derive(applicationId, namespaceVersion + 1, chainTrustProfileHash),
  result
);
assert.notEqual(
  derive(applicationId, namespaceVersion, "0x" + "12".repeat(32)),
  result
);

process.stdout.write(`ApplicationDomain candidate vector matches: ${result}\n`);
process.stdout.write("Three independent input mutations produce distinct commitments.\n");
