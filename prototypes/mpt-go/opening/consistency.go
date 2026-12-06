package opening

import (
	"context"
	"crypto"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"
)

// RFC9162ConsistencyVerifier verifies RFC 9162 Merkle consistency proofs using
// the RFC 6962 SHA-256 tree-hash construction retained by CT v2. The empty-tree
// case is handled explicitly because the upstream verifier requires size1 > 0.
const maxConsistencyProofNodes = 65

type RFC9162ConsistencyVerifier struct{}

func (RFC9162ConsistencyVerifier) VerifyConsistency(ctx context.Context, oldSize, newSize uint64, oldRoot, newRoot [32]byte, consistencyProof [][]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if newSize < oldSize {
		return fmt.Errorf("opening: consistency tree shrank from %d to %d", oldSize, newSize)
	}
	hasher := rfc6962.New(crypto.SHA256)
	if oldSize > 0 && (oldRoot == ([32]byte{}) || newRoot == ([32]byte{})) {
		return errors.New("opening: zero root is invalid for a non-empty tree")
	}
	if oldSize == 0 {
		emptyRoot := sha256.Sum256(nil)
		if oldRoot != emptyRoot || len(consistencyProof) != 0 {
			return errors.New("opening: invalid empty-tree consistency proof")
		}
		if newSize == 0 && newRoot != emptyRoot {
			return errors.New("opening: invalid empty-tree root")
		}
		if newSize > 0 && newRoot == ([32]byte{}) {
			return errors.New("opening: invalid zero root for non-empty tree")
		}
		return nil
	}
	if len(consistencyProof) > maxConsistencyProofNodes {
		return fmt.Errorf("opening: consistency proof has %d nodes, maximum is %d", len(consistencyProof), maxConsistencyProofNodes)
	}
	for i, node := range consistencyProof {
		if len(node) != sha256.Size {
			return fmt.Errorf("opening: consistency proof node %d has %d bytes, want %d", i, len(node), sha256.Size)
		}
	}
	if err := proof.VerifyConsistency(hasher, oldSize, newSize, consistencyProof, oldRoot[:], newRoot[:]); err != nil {
		return fmt.Errorf("opening: RFC 9162 consistency proof: %w", err)
	}
	return nil
}
