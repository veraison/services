// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package common

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/viper"
	"github.com/veraison/services/pkg/config"
	"github.com/veraison/services/pkg/util"
	"github.com/veraison/services/pkg/vts"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	DefaultProtocol        = "https"
	DefaultMaxPayloadSize  = "1MB"
	DefaultDiscoveryMaxAge = "1m"
)

// RawFrontendConfig holds the settings common to all the frontend services.
// Services with settings that are their own embed it (with `mapstructure:",squash"`)
// in a separate struct, so that those settings are accepted only by that
// service, while unknown settings are still rejected everywhere else.
type RawFrontendConfig struct {
	ListenAddr                string   `mapstructure:"listen-addr" valid:"dialstring"`
	Protocol                  string   `mapstructure:"protocol" valid:"in(http|https)"`
	Cert                      string   `mapstructure:"cert" config:"zerodefault"`
	CertKey                   string   `mapstructure:"cert-key" config:"zerodefault"`
	TLSAllowClassicalFallback bool     `mapstructure:"tls-allow-classical-fallback" config:"zerodefault"`
	TLSCurvePreferences       []string `mapstructure:"tls-curve-preferences" config:"zerodefault"`
	DiscoveryMaxAge           string   `mapstructure:"discovery-max-age" config:"zerodefault"`
	MaxPayloadSize            string   `mapstructure:"max-payload-size"`
}

type rawVtsConfig struct {
	ServerAddress string   `mapstructure:"server-addr" valid:"dialstring"`
	UseTLS        bool     `mapstructure:"tls" config:"zerodefault"`
	TLSCACerts    []string `mapstructure:"tls-ca-certs" config:"zerodefault"`
}

type Config struct {
	ListenAddr                string                           `json:"listen-addr"`
	Protocol                  string                           `json:"protocol"`
	MaxPayloadSize            int64                            `json:"max-payload-size"`
	DiscoveryMaxAge           time.Duration                    `json:"discovery-max-age"`
	VTSAddress                string                           `json:"vts-address"`
	Cert                      string                           `json:"cert"`
	CertKey                   string                           `json:"cert-key"`
	TLSAllowClassicalFallback bool                             `json:"tls-allow-classical-fallback"`
	TLSCurvePreferences       []tls.CurveID                    `json:"tls-curve-preferences,omitempty"`
	TLSCACerts                []string                         `json:"tls-ca-certs"`
	TLSCreds                  credentials.TransportCredentials `json:"-"`
}

func (o *Config) String() string {
	encoded, _ := json.Marshal(o)
	return string(encoded)
}

func (o Config) VTS() *vts.ClientConfig {
	return &vts.ClientConfig{
		ServerAddress: o.VTSAddress,
		TLSCreds:      o.TLSCreds,
	}
}

// DefaultRawFrontendConfig returns the frontend settings with the default
// values.
func DefaultRawFrontendConfig(defaultPort int) RawFrontendConfig {
	return RawFrontendConfig{
		ListenAddr:      fmt.Sprintf("localhost:%d", defaultPort),
		Protocol:        DefaultProtocol,
		DiscoveryMaxAge: DefaultDiscoveryMaxAge,
		MaxPayloadSize:  DefaultMaxPayloadSize,
	}
}

// CreateConfig loads the frontend and VTS settings from the specified
// sub-configs. Unknown frontend settings are rejected. This is for services
// that have no service-specific settings.
func CreateConfig(frontendViper, vtsViper *viper.Viper, defaultPort int) (*Config, error) {
	rawFrontendCfg := DefaultRawFrontendConfig(defaultPort)

	if err := config.NewLoader(&rawFrontendCfg).LoadFromViper(frontendViper); err != nil {
		return nil, fmt.Errorf("could not load frontend config: %w", err)
	}

	return NewConfig(&rawFrontendCfg, vtsViper)
}

// NewConfig validates any loaded frontend settings, loads the VTS settings from
// vtsViper, and combines them into a Config.
func NewConfig(rawFrontendCfg *RawFrontendConfig, vtsViper *viper.Viper) (*Config, error) {
	rawVtsCfg, err := readRawVtsConfig(vtsViper)
	if err != nil {
		return nil, err
	}

	maxPayloadSize, err := config.ParseBytesSize(rawFrontendCfg.MaxPayloadSize)
	if err != nil {
		return nil, fmt.Errorf("could not parse max-payload-size: %w", err)
	}

	discoverMaxAge, err := time.ParseDuration(rawFrontendCfg.DiscoveryMaxAge)
	if err != nil {
		return nil, fmt.Errorf("could not parse discovery-max-age: %w", err)
	}

	curvePreferences, err := ParseCurvePreferences(rawFrontendCfg.TLSCurvePreferences)
	if err != nil {
		return nil, fmt.Errorf("could not parse tls-curve-preferences: %w", err)
	}

	if (rawFrontendCfg.Protocol == "https" || rawVtsCfg.UseTLS) &&
		(rawFrontendCfg.Cert == "" || rawFrontendCfg.CertKey == "") {
		return nil, errors.New(`both cert and cert-key must be specified when protocol is "https" ` +
			`or TLS is enabled for VTS`)
	}

	var creds credentials.TransportCredentials
	if rawVtsCfg.UseTLS {
		creds, err = util.LoadTLSCreds(
			rawFrontendCfg.Cert,
			rawFrontendCfg.CertKey,
			rawVtsCfg.TLSCACerts,
		)
		if err != nil {
			return nil, err
		}
	} else {
		creds = insecure.NewCredentials()
	}

	return &Config{
		ListenAddr:                rawFrontendCfg.ListenAddr,
		Protocol:                  rawFrontendCfg.Protocol,
		MaxPayloadSize:            maxPayloadSize,
		DiscoveryMaxAge:           discoverMaxAge,
		VTSAddress:                rawVtsCfg.ServerAddress,
		Cert:                      rawFrontendCfg.Cert,
		CertKey:                   rawFrontendCfg.CertKey,
		TLSAllowClassicalFallback: rawFrontendCfg.TLSAllowClassicalFallback,
		TLSCurvePreferences:       curvePreferences,
		TLSCACerts:                rawVtsCfg.TLSCACerts,
		TLSCreds:                  creds,
	}, nil
}

func readRawVtsConfig(v *viper.Viper) (*rawVtsConfig, error) {
	cfg := &rawVtsConfig{
		ServerAddress: vts.DefaultServerAddr,
	}

	loader := config.NewNonExclusiveLoader(cfg)
	if err := loader.LoadFromViper(v); err != nil {
		return nil, fmt.Errorf("could not load vTS config: %w", err)
	}

	return cfg, nil
}
