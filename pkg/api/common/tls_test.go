// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package common

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func generateTestServerCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()

	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	require.NoError(t, err)

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	require.NoError(t, err)

	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(certPEM))

	return tlsCert, pool
}

func TestDefaultCurvePreferences(t *testing.T) {
	serverPrefs := DefaultServerHybridCurvePreferences()
	assert.Equal(t, []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}, serverPrefs)

	clientPrefs := DefaultClientHybridCurvePreferences()
	assert.Equal(t, []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
		tls.CurveP384,
	}, clientPrefs)

	// Verify callers receive fresh slices and cannot mutate defaults.
	serverPrefs[0] = tls.CurveP256
	assert.Equal(t, tls.SecP384r1MLKEM1024, DefaultServerHybridCurvePreferences()[0])
	clientPrefs[0] = tls.CurveP256
	assert.Equal(t, tls.SecP384r1MLKEM1024, DefaultClientHybridCurvePreferences()[0])
}

func TestNewTLSServer_DefaultEnforcesHybridTLS13(t *testing.T) {
	cert, pool := generateTestServerCert(t)

	httpSrv := NewTLSServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), false)
	httpSrv.TLSConfig.Certificates = []tls.Certificate{cert}

	ts := httptest.NewUnstartedServer(httpSrv.Handler)
	ts.TLS = httpSrv.TLSConfig
	ts.StartTLS()
	defer ts.Close()

	// Hybrid-capable client succeeds and negotiates an RFC 10024 hybrid group.
	hybridClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: NewClientTLSConfig(pool),
		},
	}
	resp, err := hybridClient.Get(ts.URL)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.NotNil(t, resp.TLS)
	assert.Equal(t, uint16(tls.VersionTLS13), resp.TLS.Version)
	assert.Equal(t, tls.X25519MLKEM768, resp.TLS.CurveID)

	// CNSA 2.0 / SecP384r1MLKEM1024-only client also succeeds cleanly.
	p384HybridClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:          pool,
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
			},
		},
	}
	resp2, err := p384HybridClient.Get(ts.URL)
	require.NoError(t, err)
	defer func() { _ = resp2.Body.Close() }()
	require.NotNil(t, resp2.TLS)
	assert.Equal(t, uint16(tls.VersionTLS13), resp2.TLS.Version)
	assert.Equal(t, tls.SecP384r1MLKEM1024, resp2.TLS.CurveID)

	// Classical-only TLS 1.3 client is rejected by the default hybrid-only server.
	classicalTLS13Client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:          pool,
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.CurveP384, tls.X25519},
			},
		},
	}
	_, err = classicalTLS13Client.Get(ts.URL)
	require.Error(t, err)

	// Legacy TLS 1.2 client is rejected by the default hybrid-only server.
	tls12Client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:          pool,
				MinVersion:       tls.VersionTLS12,
				MaxVersion:       tls.VersionTLS12,
				CurvePreferences: []tls.CurveID{tls.CurveP384},
			},
		},
	}
	_, err = tls12Client.Get(ts.URL)
	require.Error(t, err)
}

func TestNewTLSServer_AllowClassicalFallback(t *testing.T) {
	cert, pool := generateTestServerCert(t)

	httpSrv := NewTLSServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), true)
	httpSrv.TLSConfig.Certificates = []tls.Certificate{cert}

	ts := httptest.NewUnstartedServer(httpSrv.Handler)
	ts.TLS = httpSrv.TLSConfig
	ts.StartTLS()
	defer ts.Close()

	// Hybrid client still negotiates an RFC 10024 hybrid group (not classical).
	hybridClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: NewClientTLSConfig(pool),
		},
	}
	resp, err := hybridClient.Get(ts.URL)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.NotNil(t, resp.TLS)
	assert.Equal(t, tls.X25519MLKEM768, resp.TLS.CurveID)

	// Classical client succeeds when opt-in fallback is enabled.
	classicalClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:          pool,
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.CurveP384},
			},
		},
	}
	resp, err = classicalClient.Get(ts.URL)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.NotNil(t, resp.TLS)
	assert.Equal(t, tls.CurveP384, resp.TLS.CurveID)
}

func TestCreateConfig_TLSAllowClassicalFallback(t *testing.T) {
	vtsViper := viper.New()

	frontendDefault := viper.New()
	frontendDefault.Set("protocol", "http")
	cfg, err := CreateConfig(frontendDefault, vtsViper, 8080)
	require.NoError(t, err)
	assert.False(t, cfg.TLSAllowClassicalFallback)

	frontendFallback := viper.New()
	frontendFallback.Set("protocol", "http")
	frontendFallback.Set("tls-allow-classical-fallback", true)
	cfg, err = CreateConfig(frontendFallback, vtsViper, 8080)
	require.NoError(t, err)
	assert.True(t, cfg.TLSAllowClassicalFallback)
}
