// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
// Copyright <TODO> Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package <TODO>

import (
	"errors"

	"github.com/veraison/corim/comid"
	"github.com/veraison/ear"
	"github.com/veraison/services/pkg/log"
	"github.com/veraison/services/pkg/scheme"
	"github.com/veraison/services/pkg/util"
	"go.uber.org/zap"
)

var Descriptor = handler.SchemeDescriptor{
	Name: "<TODO>",
	VersionMajor: 1,
	VersionMinor: 0,
	CorimProfiles: []string{
		ProfileString,
	},
	EvidenceMediaTypes: []string{
		"<TODO>",
	},
}

type Implementation struct{
	logger *zap.SugaredLogger
}

func NewImplementation() *Implementation {
	return &Implementation{
		logger: log.Named(Descriptor.Name),
	}
}

// TODO: remove this method if the scheme does not use provisioned trust anchors.
func (o *Implementation) GetTrustAnchorIDs(
	evidence *scheme.Evidence,
) ([]*comid.Environment, error) {
	// An empty slice indicates that no trust anchors are needed.
	return nil, errors.New("not implemented") // TODO
}

func (o *Implementation) GetReferenceValueIDs(
	trustAnchors []*comid.KeyTriple,
	claims map[string]any,
) ([]*comid.Environment, error) {
	return nil, nil // TODO
}

func (o *Implementation) ValidateComid(c *comid.Comid) error {
	return nil // TODO
}

func (o *Implementation) ExtractClaims(
	evidence *appraisal.Evidence,
	trustAnchors []*comid.KeyTriple,
) (map[string]any, error) {
	return nil, nil // TODO
}

func (o *Implementation) ValidateEvidenceIntegrity(
	evidence *scheme.Evidence,
	trustAnchors []*comid.KeyTriple,
	endorsements []*comid.ValueTriple,
) error {
	return nil // TODO
}

func (o *Implementation) AppraiseClaims(
	claims map[string]any,
	endorsements []*comid.ValueTriple,
) (*ear.AttestationResult, error) {
	result := util.CreateAttestationResult(Descriptor.Name)
	appraisal := result.Submods[Descriptor.Name]
	// TODO
	return result, nil
}
