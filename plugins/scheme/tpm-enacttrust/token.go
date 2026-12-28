// Copyright 2021-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package tpm_enacttrust

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/big"

	"github.com/google/go-tpm/tpm2"
	"github.com/google/uuid"
)

// Token is the container for the decoded EnactTrust token
type Token struct {
	// NodeId is the identifier of the attesting node.
	NodeId uuid.UUID
	// TPMS_ATTEST decoded from the token
	AttestationData *tpm2.TPMSAttest
	// Raw token bytes
	Raw []byte
	// TPMT_SIGNATURE decoded from the token
	Signature *tpm2.TPMSSignatureECC
}

func (t *Token) Decode(data []byte) error {
	var err error

	// The data structure is
	//	NODE_ID||SIZE||TPMS_ATTEST||TPMT_SIGNATURE
	// With  NODE_ID being 16 bytes, the SIZE 2 bytes, and the size of
	// TPMS_ATTEST is contained in the SIZE.
	// As such the size of the token must be at least 18 bytes to
	// accommodate the first two fixed-sized fields.
	if len(data) < 18 {
		return fmt.Errorf("token too small: found %d bytes, need at least 18", len(data))
	}

	t.NodeId, err = uuid.FromBytes(data[:16])
	if err != nil {
		return fmt.Errorf("could not decode node-id: %w", err)
	}

	size := binary.BigEndian.Uint16(data[16:18])
	if len(data) < int(18+size) {
		return fmt.Errorf("TPMS_ATTEST appears truncated; expected %d, but got %d bytes",
			size, len(data)-18)
	}

	t.Raw = data[18 : 18+size]
	t.AttestationData, err = DecodeAttest(t.Raw)
	if err != nil {
		return fmt.Errorf("could not decode TPMS_ATTEST: %w", err)
	}

	t.Signature, err = DecodeECDSASignature(data[18+size:])
	if err != nil {
		return fmt.Errorf("could not decode TPMT_SIGNATURE: %w", err)
	}

	if t.Signature.Hash != tpm2.TPMAlgSHA256 {
		return fmt.Errorf("unsupported hash alg: %d (only %d (SHA256) is supported)",
			t.Signature.Hash, tpm2.TPMAlgSHA256)
	}

	return nil
}

func (t Token) VerifySignature(key *ecdsa.PublicKey) error {
	digest := sha256.Sum256(t.Raw)

	r := new(big.Int).SetBytes(t.Signature.SignatureR.Buffer)
	s := new(big.Int).SetBytes(t.Signature.SignatureS.Buffer)
	if !ecdsa.Verify(key, digest[:], r, s) {
		return fmt.Errorf("failed to verify signature")
	}

	return nil
}
