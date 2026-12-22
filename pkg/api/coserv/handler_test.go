// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

package coserv

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/veraison/corim/comid"
	"github.com/veraison/corim/coserv"
	"github.com/veraison/go-cose"
	"github.com/veraison/services/pkg/vts"
	"go.uber.org/zap"
)

func createTestCoservWithExpiry(t *testing.T, expiry time.Time, signed bool) []byte {
	resultSet := coserv.NewResultSet().SetExpiry(expiry)
	require.NotNil(t, resultSet)
	envSelector := coserv.NewEnvironmentSelector().AddInstance(
		coserv.StatefulInstance{
			Instance: comid.MustNewBytesInstance([]byte{0xde, 0xad, 0xbe, 0xef}),
		},
	)
	require.NotNil(t, envSelector)
	query, err := coserv.NewEnvironmentQuery(
		coserv.ArtifactTypeReferenceValues,
		*envSelector,
		coserv.ResultTypeBoth,
	)
	require.NoError(t, err)
	tv, err := coserv.NewCoserv("https://profile.example", *query)
	require.NoError(t, err)

	err = tv.AddResults(*resultSet)
	require.NoError(t, err)

	if signed {
		// For testing purposes, we can use a randomly generated key to sign the message
		privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		signer, err := cose.NewSigner(cose.AlgorithmES256, privateKey)
		require.NoError(t, err)

		resultBytes, err := tv.Sign(signer)
		require.NoError(t, err)

		return resultBytes
	}

	resultBytes, err := cbor.Marshal(tv)
	require.NoError(t, err)

	return resultBytes
}

func testSetCacheHeaders_WithValidExpiry(t *testing.T, signed bool) {
	// Create a test result set with an expiry time 1 hour from now
	expiry := time.Now().Add(1 * time.Hour)
	tv := createTestCoservWithExpiry(t, expiry, signed)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/coserv/dGVzdAo", http.NoBody)

	setCacheHeaders(c, tv)

	cacheControl := w.Header().Get("Cache-Control")
	assert.NotEmpty(t, cacheControl)
	assert.Contains(t, cacheControl, "max-age=")

	var maxAge int64
	_, err := fmt.Sscanf(cacheControl, "max-age=%d", &maxAge)
	assert.NoError(t, err)
	// Allow some flexibility (within 10 seconds) to account for the time taken to execute the test
	assert.True(t, maxAge >= 3590 && maxAge <= 3610, "max-age should be approximately 3600 seconds")

	expiresHeader := w.Header().Get("Expires")
	assert.NotEmpty(t, expiresHeader)
	_, err = time.Parse(time.RFC1123, expiresHeader)
	assert.NoError(t, err, "Expires header should be in RFC1123 format")
}

func TestSetCacheHeaders_WithValidExpiryUnsigned(t *testing.T) {
	testSetCacheHeaders_WithValidExpiry(t, false)
}

func TestSetCacheHeaders_WithValidExpirySigned(t *testing.T) {
	testSetCacheHeaders_WithValidExpiry(t, true)
}

func testSetCacheHeaders_WithExpiredExpiry(t *testing.T, signed bool) {
	// Create a test result set with an expiry time in the past
	expiry := time.Now().Add(-1 * time.Hour)
	tv := createTestCoservWithExpiry(t, expiry, signed)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/coserv/dGVzdAo", http.NoBody)

	setCacheHeaders(c, tv)

	cacheControl := w.Header().Get("Cache-Control")
	assert.NotEmpty(t, cacheControl)
	assert.Contains(t, cacheControl, "max-age=0")
}

func TestSetCacheHeaders_WithExpiredExpiryUnsigned(t *testing.T) {
	testSetCacheHeaders_WithExpiredExpiry(t, false)
}

func TestSetCacheHeaders_WithExpiredExpirySigned(t *testing.T) {
	testSetCacheHeaders_WithExpiredExpiry(t, true)
}

func TestSetCacheHeaders_WithInvalidCBOR(t *testing.T) {
	// Pass invalid CBOR data
	invalidBytes := []byte{0xFF, 0xFF, 0xFF}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/coserv/dGVzdAo", http.NoBody)

	setCacheHeaders(c, invalidBytes)

	cacheControl := w.Header().Get("Cache-Control")
	assert.Empty(t, cacheControl)

	expiresHeader := w.Header().Get("Expires")
	assert.Empty(t, expiresHeader)
}

type fakeDistributor struct {
	calls     int
	mediaType string
}

func (o *fakeDistributor) ServerState() (*vts.State, error) { return &vts.State{}, nil }

func (o *fakeDistributor) GetEndorsements(_, _, mediaType string) ([]byte, error) {
	o.calls++
	o.mediaType = mediaType

	return nil, nil
}

func TestCoservRequest_negotiation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	query := base64.RawURLEncoding.EncodeToString(createTestCoservWithExpiry(t, time.Now().Add(time.Hour), false))

	tests := []struct {
		name          string
		accept        string
		expectedCode  int
		expectedCalls int
	}{
		// a profile that is not advertised is not an error: the query just
		// matches nothing
		{"no accept", "", http.StatusOK, 1},
		{"supported type", "application/coserv+cose", http.StatusOK, 1},
		{"unsupported type", "application/json", http.StatusNotAcceptable, 0},
		{"other profile in accept", `application/coserv+cbor; profile="https://other.example"`,
			http.StatusNotAcceptable, 0},
		{"same profile in accept", `application/coserv+cbor; profile="https://profile.example"`,
			http.StatusOK, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist := &fakeDistributor{}
			h := NewHandler(dist, zap.NewNop().Sugar(), time.Minute)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			c.Params = gin.Params{{Key: "query", Value: query}}

			if tt.accept != "" {
				c.Request.Header.Set("Accept", tt.accept)
			}

			h.CoservRequest(c)

			assert.Equal(t, tt.expectedCode, w.Code)
			assert.Equal(t, tt.expectedCalls, dist.calls)
		})
	}
}
