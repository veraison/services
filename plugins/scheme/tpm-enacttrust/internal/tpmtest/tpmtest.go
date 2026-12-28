// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

// Package tpmtest encodes the TPM structures needed to build test tokens.
package tpmtest

import (
	"fmt"

	"github.com/google/go-tpm/tpm2"
)

const maxPCRs = 24

func EncodeECDSASignature(hash tpm2.TPMIAlgHash, r, s []byte) []byte {
	return tpm2.Marshal(tpm2.TPMTSignature{
		SigAlg: tpm2.TPMAlgECDSA,
		Signature: tpm2.NewTPMUSignature(tpm2.TPMAlgECDSA, &tpm2.TPMSSignatureECC{
			Hash:       hash,
			SignatureR: tpm2.TPM2BECCParameter{Buffer: r},
			SignatureS: tpm2.TPM2BECCParameter{Buffer: s},
		}),
	})
}

func QuoteAttested(hash tpm2.TPMIAlgHash, pcrs []int, digest []byte) (tpm2.TPMUAttest, error) {
	selected := make([]uint, 0, len(pcrs))
	for _, pcr := range pcrs {
		if pcr < 0 || pcr >= maxPCRs {
			return tpm2.TPMUAttest{}, fmt.Errorf("PCR index %d is out of range", pcr)
		}
		selected = append(selected, uint(pcr))
	}

	return tpm2.NewTPMUAttest(tpm2.TPMSTAttestQuote, &tpm2.TPMSQuoteInfo{
		PCRSelect: tpm2.TPMLPCRSelection{
			PCRSelections: []tpm2.TPMSPCRSelection{{
				Hash:      hash,
				PCRSelect: tpm2.PCClientCompatible.PCRs(selected...),
			}},
		},
		PCRDigest: tpm2.TPM2BDigest{Buffer: digest},
	}), nil
}
