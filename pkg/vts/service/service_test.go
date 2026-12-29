// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/veraison/corim/comid"
	"github.com/veraison/ear"
	"github.com/veraison/services/pkg/endorsement"
	"github.com/veraison/services/pkg/fault"
	"github.com/veraison/services/pkg/log"
	"github.com/veraison/services/pkg/plugin"
	"github.com/veraison/services/pkg/plugin/builtin"
	"github.com/veraison/services/pkg/scheme"
)

const testMediaType = "application/test"

type testScheme struct {
	trustAnchorIDs []*comid.Environment
}

func (o *testScheme) GetTrustAnchorIDs(*scheme.Evidence) ([]*comid.Environment, error) {
	return o.trustAnchorIDs, nil
}

func (*testScheme) ExtractClaims(*scheme.Evidence, []*comid.KeyTriple) (map[string]any, error) {
	return nil, fault.BadEvidence("reached scheme")
}

func (*testScheme) AppraiseClaims(map[string]any, []*comid.ValueTriple) (*ear.AttestationResult, error) {
	return nil, nil
}

type emptyStore struct {
	endorsement.IHandler
}

func (emptyStore) Init(*plugin.Parameters) error      { return nil }
func (emptyStore) GetName() string                    { return "empty" }
func (emptyStore) Can(...endorsement.Capability) bool { return true }

func (emptyStore) GetKeyTriples(*comid.Environment, string, bool) ([]*comid.KeyTriple, error) {
	return nil, fault.ErrNotFound
}

type jsonSigner struct {
	IEarSigner
}

func (jsonSigner) Sign(result ear.AttestationResult) ([]byte, error) {
	return json.Marshal(result)
}

func TestTrustedService_GetAttestation_noTrustAnchor(t *testing.T) {
	impl := &testScheme{}
	builtin.MustRegister(scheme.PluginType, scheme.MustNewSchemeImplementationWrapper(
		scheme.Descriptor{
			Name:               "TEST",
			CorimProfiles:      []string{"tag:example.com,2026:test"},
			EvidenceMediaTypes: []string{testMediaType},
		}, impl))
	builtin.MustRegister(endorsement.StorePluginType, emptyStore{})

	logger := log.Named("test")
	loader := builtin.NewPluginLoader(logger)
	manager, err := scheme.CreateManager(loader, nil, logger)
	require.NoError(t, err)
	store, err := endorsement.NewStore(
		&endorsement.StoreConfig{ActivePlugins: []string{"empty"}}, loader, logger,
	)
	require.NoError(t, err)
	service := NewService(store, manager, nil, jsonSigner{}, nil, logger)

	for problem, trustAnchorIDs := range map[string][]*comid.Environment{
		"no trust anchor for evidence": {{}},
		"bad evidence: reached scheme": nil,
	} {
		impl.trustAnchorIDs = trustAnchorIDs
		result, err := service.GetAttestation(context.Background(), &scheme.Evidence{
			MediaType: testMediaType,
			Nonce:     make([]byte, 32),
		})
		require.NoError(t, err)
		assert.Contains(t, string(result), problem)
	}
}
