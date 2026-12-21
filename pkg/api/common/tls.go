// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package common

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"time"
)

const defaultReadHeaderTimeout = 10 * time.Second

// DefaultServerHybridCurvePreferences returns the default TLS 1.3 key exchange
// curves for Veraison HTTPS servers: RFC 10024 post-quantum hybrid ML-KEM
// groups only (no classical-only groups).
func DefaultServerHybridCurvePreferences() []tls.CurveID {
	return []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
}

// DefaultClientHybridCurvePreferences returns the default TLS key exchange
// curves for Veraison HTTPS clients: RFC 10024 post-quantum hybrid ML-KEM
// groups enabled alongside classical ECDHE fallback groups for
// interoperability. In Go 1.27+, crypto/tls always prefers enabled hybrid
// groups over classical groups.
func DefaultClientHybridCurvePreferences() []tls.CurveID {
	return []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
		tls.CurveP384,
	}
}

// NewServerTLSConfig builds the TLS configuration for Veraison HTTPS frontend
// servers. By default (allowClassicalFallback == false), servers require TLS
// 1.3 with RFC 10024 hybrid post-quantum key exchange. Setting
// allowClassicalFallback to true enables classical ECDHE and TLS 1.2 fallback
// while still preferring hybrid key exchange.
func NewServerTLSConfig(allowClassicalFallback bool) *tls.Config {
	if allowClassicalFallback {
		return &tls.Config{
			MinVersion:       tls.VersionTLS12,
			CurvePreferences: DefaultClientHybridCurvePreferences(),
		}
	}

	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: DefaultServerHybridCurvePreferences(),
	}
}

// NewClientTLSConfig builds a client TLS configuration that prefers RFC 10024
// hybrid post-quantum key exchange while allowing classical fallback for
// interoperability.
func NewClientTLSConfig(rootCAs *x509.CertPool) *tls.Config {
	return &tls.Config{
		RootCAs:          rootCAs,
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: DefaultClientHybridCurvePreferences(),
	}
}

// NewTLSServer constructs an *http.Server configured with Veraison's default
// hybrid post-quantum TLS settings.
func NewTLSServer(
	listenAddr string,
	handler http.Handler,
	allowClassicalFallback bool,
) *http.Server {
	return &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		TLSConfig:         NewServerTLSConfig(allowClassicalFallback),
		ReadHeaderTimeout: defaultReadHeaderTimeout,
	}
}
