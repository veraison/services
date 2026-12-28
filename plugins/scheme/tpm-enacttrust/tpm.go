// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package tpm_enacttrust

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/google/go-tpm/tpm2"
)

type Quote struct {
	Hash   tpm2.TPMIAlgHash
	PCRs   []int
	Digest []byte
}

func DecodeAttest(data []byte) (*tpm2.TPMSAttest, error) {
	attest, err := tpm2.Unmarshal[tpm2.TPMSAttest](data)
	if err != nil {
		return nil, err
	}

	// Unmarshal does not verify the magic value
	if err := attest.Magic.Check(); err != nil {
		return nil, err
	}

	// Use round-trip to check if valid structure
	if !bytes.Equal(tpm2.Marshal(*attest), data) {
		return nil, errors.New("invalid marshalled TPMS_ATTEST")
	}

	return attest, nil
}

func DecodeECDSASignature(data []byte) (*tpm2.TPMSSignatureECC, error) {
	sig, err := tpm2.Unmarshal[tpm2.TPMTSignature](data)
	if err != nil {
		return nil, err
	}

	if sig.SigAlg != tpm2.TPMAlgECDSA {
		return nil, fmt.Errorf("invalid alg: %d (must be %d (ECDSA))",
			sig.SigAlg, tpm2.TPMAlgECDSA)
	}

	ecc, err := sig.Signature.ECDSA()
	if err != nil {
		return nil, err
	}

	// Unmarshal decodes truncated buffers as empty
	if len(ecc.SignatureR.Buffer) == 0 || len(ecc.SignatureS.Buffer) == 0 {
		return nil, errors.New("missing ECC signature component(s)")
	}

	return ecc, nil
}

func ExtractQuote(attest *tpm2.TPMSAttest) (*Quote, error) {
	info, err := attest.Attested.Quote()
	if err != nil {
		return nil, err
	}

	quote := &Quote{Digest: info.PCRDigest.Buffer}

	selections := info.PCRSelect.PCRSelections
	if len(selections) == 0 {
		return quote, nil
	}
	if len(selections) > 1 {
		return nil, fmt.Errorf("expected at most one PCR selection, found %d", len(selections))
	}

	quote.Hash = selections[0].Hash
	for i, mask := range selections[0].PCRSelect {
		for bit := range 8 {
			if mask&(1<<bit) != 0 {
				quote.PCRs = append(quote.PCRs, 8*i+bit)
			}
		}
	}

	return quote, nil
}
