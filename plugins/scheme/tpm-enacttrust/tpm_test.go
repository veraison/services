// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package tpm_enacttrust

import (
	"testing"

	"github.com/google/go-tpm/tpm2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/veraison/services/plugins/scheme/tpm-enacttrust/internal/tpmtest"
)

func marshalQuote(t *testing.T, magic tpm2.TPMGenerated, info tpm2.TPMSQuoteInfo) []byte {
	t.Helper()

	return tpm2.Marshal(tpm2.TPMSAttest{
		Magic:    magic,
		Type:     tpm2.TPMSTAttestQuote,
		Attested: tpm2.NewTPMUAttest(tpm2.TPMSTAttestQuote, &info),
	})
}

func TestQuote_round_trip(t *testing.T) {
	quote := Quote{Hash: tpm2.TPMAlgSHA256, PCRs: []int{0, 7, 8, 23}, Digest: make([]byte, 32)}
	attested, err := tpmtest.QuoteAttested(quote.Hash, quote.PCRs, quote.Digest)
	require.NoError(t, err)

	attest, err := DecodeAttest(tpm2.Marshal(tpm2.TPMSAttest{
		Magic:    tpm2.TPMGeneratedValue,
		Type:     tpm2.TPMSTAttestQuote,
		Attested: attested,
	}))
	require.NoError(t, err)

	decoded, err := ExtractQuote(attest)
	require.NoError(t, err)
	assert.Equal(t, quote, *decoded)
}

func TestExtractQuote_no_selection(t *testing.T) {
	digest := make([]byte, 32)
	attest, err := DecodeAttest(marshalQuote(t, tpm2.TPMGeneratedValue, tpm2.TPMSQuoteInfo{
		PCRDigest: tpm2.TPM2BDigest{Buffer: digest},
	}))
	require.NoError(t, err)

	quote, err := ExtractQuote(attest)
	require.NoError(t, err)
	assert.Equal(t, Quote{Digest: digest}, *quote)
}

func TestExtractQuote_multiple_banks(t *testing.T) {
	attest, err := DecodeAttest(marshalQuote(t, tpm2.TPMGeneratedValue, tpm2.TPMSQuoteInfo{
		PCRSelect: tpm2.TPMLPCRSelection{PCRSelections: make([]tpm2.TPMSPCRSelection, 2)},
	}))
	require.NoError(t, err)

	_, err = ExtractQuote(attest)
	assert.EqualError(t, err, "expected at most one PCR selection, found 2")
}

func TestDecodeAttest_bad_magic(t *testing.T) {
	_, err := DecodeAttest(marshalQuote(t, 0xdeadbeef, tpm2.TPMSQuoteInfo{}))
	assert.ErrorContains(t, err, "TPM_GENERATED value should be 0xff544347")
}

func TestDecodeAttest_not_canonical(t *testing.T) {
	valid := marshalQuote(t, tpm2.TPMGeneratedValue, tpm2.TPMSQuoteInfo{
		PCRDigest: tpm2.TPM2BDigest{Buffer: make([]byte, 32)},
	})

	testCases := []struct {
		title string
		data  []byte
	}{
		{"truncated digest size", valid[:len(valid)-33]},
		{"trailing bytes", append(valid, 0x00)},
	}
	for _, tc := range testCases {
		t.Run(tc.title, func(t *testing.T) {
			_, err := DecodeAttest(tc.data)
			assert.EqualError(t, err, "invalid marshalled TPMS_ATTEST")
		})
	}
}

func TestDecodeECDSASignature(t *testing.T) {
	valid := tpmtest.EncodeECDSASignature(tpm2.TPMAlgSHA256, []byte{1}, []byte{2})

	sig, err := DecodeECDSASignature(valid)
	require.NoError(t, err)
	assert.Equal(t, tpm2.TPMAlgSHA256, sig.Hash)
	assert.Equal(t, []byte{1}, sig.SignatureR.Buffer)
	assert.Equal(t, []byte{2}, sig.SignatureS.Buffer)

	rsa := tpm2.Marshal(tpm2.TPMTSignature{
		SigAlg: tpm2.TPMAlgRSASSA,
		Signature: tpm2.NewTPMUSignature(tpm2.TPMAlgRSASSA, &tpm2.TPMSSignatureRSA{
			Hash: tpm2.TPMAlgSHA256,
			Sig:  tpm2.TPM2BPublicKeyRSA{Buffer: []byte{1}},
		}),
	})

	testCases := []struct {
		title string
		data  []byte
		err   string
	}{
		{"empty", nil, "EOF"},
		{"not ECDSA", rsa, "invalid alg: 20 (must be 24 (ECDSA))"},
		{"missing S", valid[:7], "missing ECC signature component(s)"},
	}
	for _, tc := range testCases {
		t.Run(tc.title, func(t *testing.T) {
			_, err := DecodeECDSASignature(tc.data)
			assert.ErrorContains(t, err, tc.err)
		})
	}
}
