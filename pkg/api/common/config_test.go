// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package common

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testViper(settings map[string]any) *viper.Viper {
	v := viper.New()
	for k, val := range settings {
		v.Set(k, val)
	}
	return v
}

func Test_CreateConfig_defaults(t *testing.T) {
	cfg, err := CreateConfig(
		testViper(map[string]any{"protocol": "http"}),
		testViper(map[string]any{"server-addr": "localhost:50051"}),
		8443,
	)
	require.NoError(t, err)

	assert.Equal(t, "localhost:8443", cfg.ListenAddr)
	assert.Equal(t, "http", cfg.Protocol)
}

// Settings that belong to a specific service must be rejected by the others.
func Test_CreateConfig_rejects_unknown_setting(t *testing.T) {
	_, err := CreateConfig(
		testViper(map[string]any{"protocol": "http", "allow-client-nonce": true}),
		testViper(map[string]any{"server-addr": "localhost:50051"}),
		8443,
	)
	assert.ErrorContains(t, err, "allow-client-nonce")
}
