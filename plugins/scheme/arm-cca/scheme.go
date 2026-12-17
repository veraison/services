// Copyright 2023-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package arm_cca

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/veraison/ccatoken"
	"github.com/veraison/ccatoken/platform"
	"github.com/veraison/ccatoken/realm"
	"github.com/veraison/corim/comid"
	cca "github.com/veraison/corim/profiles/arm-cca"
	"github.com/veraison/ear"
	"github.com/veraison/eat"
	"github.com/veraison/psatoken"
	"github.com/veraison/services/pkg/fault"
	"github.com/veraison/services/pkg/log"
	"github.com/veraison/services/pkg/scheme"
	"github.com/veraison/services/pkg/util"
	"go.uber.org/zap"
)

const NUM_REMS = 4
const (
	CCA_PLATFORM_CONFIG               = "cca_platform_cofig"
	CCA_PLATFORM_MANUFACTURING_CONFIG = "cca_platform_manufacturing_config"
	REALM_MANAGEMENT_SECURITY_DOMAIN  = 1
)

var Descriptor = scheme.Descriptor{
	Name:         "ARM_CCA",
	VersionMajor: 1,
	VersionMinor: 0,
	CorimProfiles: []string{
		cca.PlatformProfileURI,
		cca.RealmProfileURI,
	},
	EvidenceMediaTypes: []string{
		`application/eat-collection; profile="http://arm.com/CCA-SSD/1.0.0"`,
	},
}

type Implementation struct {
	logger *zap.SugaredLogger
}

func NewImplementation() *Implementation {
	return &Implementation{
		logger: log.Named(Descriptor.Name),
	}
}

func (o *Implementation) GetTrustAnchorIDs(
	evidence *scheme.Evidence,
) ([]*comid.Environment, error) {
	ccaToken, err := ccatoken.DecodeAndValidateEvidenceFromCBOR(evidence.Data)
	if err != nil {
		return nil, fault.BadEvidence(err)
	}

	implIDbytes, err := ccaToken.PlatformClaims.GetImplID()
	if err != nil {
		return nil, err
	}

	instIDbytes, err := ccaToken.PlatformClaims.GetInstID()
	if err != nil {
		return nil, err
	}

	classID, err := comid.NewBytesClassID(implIDbytes)
	if err != nil {
		return nil, err
	}

	instanceID, err := comid.NewUEIDInstance(instIDbytes)
	if err != nil {
		return nil, err
	}

	return []*comid.Environment{
		{
			Class:    &comid.Class{ClassID: classID},
			Instance: instanceID,
		},
	}, nil
}

func (o *Implementation) GetReferenceValueIDs(
	trustAnchors []*comid.KeyTriple,
	claims map[string]any,
) ([]*comid.Environment, error) {
	numTAs := len(trustAnchors)
	if numTAs != 1 {
		return nil, fmt.Errorf("expected exactly 1 trust anchor; got %d", numTAs)
	}

	realmEntry, ok := claims["realm"]
	if !ok {
		return nil, errors.New(`no "realm" entry in claims`)
	}

	realmClaims, err := convertToRealmClaims(realmEntry)
	if err != nil {
		return nil, err
	}

	rimValue, err := realmClaims.GetInitialMeasurement()
	if err != nil {
		return nil, err
	}

	return []*comid.Environment{
		{
			Class: trustAnchors[0].Environment.Class,
		},
		{
			Class: &comid.Class{
				ClassID: comid.MustNewBytesClassID(rimValue),
			},
		},
	}, nil
}

func (o *Implementation) ValidateComid(c *comid.Comid) error {
	return nil
}

func (o *Implementation) ExtractClaims(
	evidence *scheme.Evidence,
	trustAnchors []*comid.KeyTriple,
) (map[string]any, error) {
	ccaToken, err := ccatoken.DecodeAndValidateEvidenceFromCBOR(evidence.Data)
	if err != nil {
		return nil, fault.BadEvidence(err)
	}

	platformClaims, err := util.ToMapViaJSON(ccaToken.PlatformClaims)
	if err != nil {
		return nil, fault.BadEvidence(err)
	}

	realmClaims, err := util.ToMapViaJSON(ccaToken.RealmClaims)
	if err != nil {
		return nil, fault.BadEvidence(err)
	}

	claims := map[string]any{
		"platform": platformClaims,
		"realm":    realmClaims,
	}

	return claims, nil
}

func (o *Implementation) ValidateEvidenceIntegrity(
	evidence *scheme.Evidence,
	trustAnchors []*comid.KeyTriple,
	endorsements []*comid.ValueTriple,
) error {
	pk, err := util.ExtractPublicKeyFromTrustAnchors(trustAnchors)
	if err != nil {
		return fmt.Errorf("could not get public key from trust anchors: %w", err)
	}

	ccaToken, err := ccatoken.DecodeAndValidateEvidenceFromCBOR(evidence.Data)
	if err != nil {
		return fault.BadEvidence(err)
	}

	realmChallenge, err := ccaToken.RealmClaims.GetChallenge()
	if err != nil {
		return fault.BadEvidence(err)
	}

	// If the provided challenge was less than 64 bytes long, the RMM will
	// zero-pad pad it when generating the attestation token, so do the
	// same to the session nonce.
	sessionNonce := make([]byte, 64)
	copy(sessionNonce, evidence.Nonce)

	if !bytes.Equal(realmChallenge, sessionNonce) {
		return fault.BadEvidence(
			"freshness: realm challenge (%s) does not match session nonce (%s)",
			hex.EncodeToString(realmChallenge),
			hex.EncodeToString(evidence.Nonce),
		)
	}

	if err = ccaToken.Verify(pk); err != nil {
		return fault.BadEvidence(err)
	}
	o.logger.Info("Token signature verified.")

	return nil
}

func (o *Implementation) AppraiseClaims(
	claims map[string]any,
	endorsements []*comid.ValueTriple,
) (*ear.AttestationResult, error) {
	result := util.CreateAttestationResult("CCA_SSD_PLATFORM")

	platformEntry, ok := claims["platform"]
	if !ok {
		return result, errors.New(`no "platform" entry in claims`)
	}

	err := AppraisePlatform(
		o.logger,
		result.Submods["CCA_SSD_PLATFORM"].Appraisal(),
		platformEntry,
		endorsements,
	)
	if err != nil {
		return result, err
	}

	realmEntry, ok := claims["realm"]
	if !ok {
		return result, errors.New(`no "realm" entry in claims`)
	}

	appraisal := ear.NewAppraisal()
	err = AppraiseRealm(o.logger, appraisal, realmEntry, endorsements)
	if err != nil {
		return result, err
	}
	result.Submods.AddAppraisal("CCA_REALM", appraisal)

	return result, nil
}

func AppraisePlatform(
	logger *zap.SugaredLogger,
	appraisal *ear.Appraisal,
	entry any,
	endorsements []*comid.ValueTriple,
) error {
	claims, err := convertToPlatformClaims(entry)
	if err != nil {
		return fault.BadEvidence(err)
	}

	claimClientID, err := claims.GetClientID()
	if err == nil {
		if claimClientID != REALM_MANAGEMENT_SECURITY_DOMAIN {
			return fault.BadEvidence(
				"Expected %d, Got %d.",
				REALM_MANAGEMENT_SECURITY_DOMAIN,
				claimClientID,
			)
		}
	} else if !errors.Is(err, psatoken.ErrClaimNotInProfile) {
		return fault.BadEvidence(err)
	}

	// once the signature on the token is verified, we can claim the HW is
	// authentic
	appraisal.TrustVector.Hardware = ear.GenuineHardwareClaim

	rawLifeCycle, err := claims.GetSecurityLifeCycle()
	if err != nil {
		return fault.BadEvidence(err)
	}

	lifeCycle := platform.LifeCycleToState(rawLifeCycle)
	if lifeCycle == platform.StateSecured ||
		lifeCycle == platform.StateNonCCAPlatformDebug {
		appraisal.TrustVector.InstanceIdentity = ear.TrustworthyInstanceClaim
		appraisal.TrustVector.RuntimeOpaque = ear.ApprovedRuntimeClaim
		appraisal.TrustVector.StorageOpaque = ear.HwKeysEncryptedSecretsClaim
	} else {
		appraisal.TrustVector.InstanceIdentity = ear.UntrustworthyInstanceClaim
		appraisal.TrustVector.RuntimeOpaque = ear.VisibleMemoryRuntimeClaim
		appraisal.TrustVector.StorageOpaque = ear.UnencryptedSecretsClaim
	}

	platformMatched, swMatched, err := matchPlatformClaimsToReferenceValues(logger, claims, endorsements)
	if err != nil {
		return err
	}

	if platformMatched {
		appraisal.TrustVector.Configuration = ear.ApprovedConfigClaim

	} else {
		appraisal.TrustVector.Configuration = ear.UnsafeConfigClaim
	}

	if swMatched {
		appraisal.TrustVector.Executables = ear.ApprovedRuntimeClaim

	} else {
		appraisal.TrustVector.Executables = ear.UnrecognizedRuntimeClaim
	}

	claimsMap, err := util.ToMapViaJSON(claims)
	if err != nil {
		return err
	}

	appraisal.UpdateStatusFromTrustVector()
	appraisal.AttesterClaims, err = eat.IntOrStringMapFromAny(claimsMap)
	if err != nil {
		return err
	}

	return nil
}

type realmReference struct {
	PersonalizationValue   []byte
	InitialMeasurement     []byte
	ExtensibleMeasurements [][]byte
}

func AppraiseRealm(
	logger *zap.SugaredLogger,
	appraisal *ear.Appraisal,
	entry any,
	endorsements []*comid.ValueTriple,
) error {
	claims, err := convertToRealmClaims(entry)
	if err != nil {
		return fault.BadEvidence(err)
	}

	evidenceRIM, err := claims.GetInitialMeasurement()
	if err != nil {
		return fault.BadEvidence(err)
	}

	evidenceREMs, err := claims.GetExtensibleMeasurements()
	if err != nil {
		return fault.BadEvidence(err)
	}

	evidencePV, err := claims.GetPersonalizationValue()
	if err != nil {
		return fault.BadEvidence(err)
	}

	// If crypto verification (including chaining) completes correctly,
	// we can safely assume the Realm instance to be trustworthy
	appraisal.TrustVector.InstanceIdentity = ear.TrustworthyInstanceClaim
	appraisal.TrustVector.Executables = ear.UnrecognizedRuntimeClaim

	logger.Debug("collecting realm reference values...")
	referenceValues := make([]realmReference, 0, len(endorsements))
	for _, triple := range endorsements {
		refVal := realmReference{
			ExtensibleMeasurements: make([][]byte, NUM_REMS),
		}

		for i := range triple.Measurements.Values {
			measurement := &triple.Measurements.Values[i]
			mkey, err := readMeasurementKey(measurement)
			if err != nil {
				return err
			}

			switch mkey {
			case cca.CCARealmInitialMeasurementMkey:
				digest, err := readMeasurementDigestBytes(measurement)
				if err != nil {
					return fmt.Errorf("%s: %w", cca.CCARealmInitialMeasurementMkey, err)
				}
				refVal.InitialMeasurement = digest
			case cca.CCARealmExtendedMeasurement0Mkey:
				digest, err := readMeasurementDigestBytes(measurement)
				if err != nil {
					return fmt.Errorf("%s: %w", cca.CCARealmExtendedMeasurement0Mkey, err)
				}
				refVal.ExtensibleMeasurements[0] = digest
			case cca.CCARealmExtendedMeasurement1Mkey:
				digest, err := readMeasurementDigestBytes(measurement)
				if err != nil {
					return fmt.Errorf("%s: %w", cca.CCARealmExtendedMeasurement1Mkey, err)
				}
				refVal.ExtensibleMeasurements[1] = digest
			case cca.CCARealmExtendedMeasurement2Mkey:
				digest, err := readMeasurementDigestBytes(measurement)
				if err != nil {
					return fmt.Errorf("%s: %w", cca.CCARealmExtendedMeasurement2Mkey, err)
				}
				refVal.ExtensibleMeasurements[2] = digest
			case cca.CCARealmExtendedMeasurement3Mkey:
				digest, err := readMeasurementDigestBytes(measurement)
				if err != nil {
					return fmt.Errorf("%s: %w", cca.CCARealmExtendedMeasurement3Mkey, err)
				}
				refVal.ExtensibleMeasurements[3] = digest
			case cca.CCARealmPersonalizationMkey:
				if measurement.Val.RawValue == nil {
					return fmt.Errorf("raw-value not set for %s",
						cca.CCARealmPersonalizationMkey)
				}

				refVal.PersonalizationValue = measurement.Val.RawValue.Bytes()
			default:
				logger.Debugw("skipping non-realm measurement", "mkey", mkey)
			}

		}

		if refVal.InitialMeasurement != nil {
			referenceValues = append(referenceValues, refVal)
		}
	}
	logger.Debug("collected realm reference values", "values", referenceValues)

	for _, refVal := range referenceValues {
		if !bytes.Equal(refVal.InitialMeasurement, evidenceRIM) {
			// For this CCA Realm scheme, as RIM fetches all the Endorsements, for now
			// failure to match RIM means some serious issue with the Verifier
			appraisal.TrustVector.SetAll(ear.VerifierMalfunctionClaim)
			break
		}

		// Note: if an Endorser does not use RPV it indicates one Realm per RIM, which is a match
		if refVal.PersonalizationValue != nil && !bytes.Equal(refVal.PersonalizationValue, evidencePV) {
			appraisal.TrustVector.Executables = ear.ContraindicatedRuntimeClaim
			continue // continue looking for other RPVs matching the same RIM
		}

		appraisal.TrustVector.Executables = ear.ApprovedBootClaim
		logger.Debug("RIM & RPV matched")

		// Matching assumes:
		// - Neither list is nil or empty (refVal via NUM_REMS, evidence via ccatoken)
		// - Comparison is positional and if lists are not the same length matching fails
		// - an empty reference value entry matches any evidence entry
		// - non-empty entries require exact match
		if allMatch(refVal.ExtensibleMeasurements, evidenceREMs) {
			appraisal.TrustVector.Executables = ear.ApprovedRuntimeClaim
			logger.Debug("REMs matched")
		} else {
			logger.Debug("REMs failed to match")
		}

		break
	}

	claimsMap, err := util.ToMapViaJSON(claims)
	if err != nil {
		return err
	}

	appraisal.UpdateStatusFromTrustVector()
	appraisal.AttesterClaims, err = eat.IntOrStringMapFromAny(claimsMap)
	if err != nil {
		return err
	}

	return nil
}

func convertToRealmClaims(v any) (realm.IClaims, error) {
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	return realm.DecodeClaimsFromJSON(encoded)
}

func convertToPlatformClaims(v any) (platform.IClaims, error) {
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	return platform.DecodeClaimsFromJSON(encoded)
}

func readMeasurementKey(measurement *comid.Measurement) (string, error) {
	if measurement.Key == nil || !measurement.Key.IsSet() {
		return "", errors.New(" measurement missing mkey")
	}

	if measurement.Key.Type() != comid.StringType {
		return "", fmt.Errorf(
			"measurement mkey must be string, got %s",
			measurement.Key.Type(),
		)
	}

	return measurement.Key.Value.String(), nil
}

func readMeasurementDigest(measurement *comid.Measurement) (*comid.Digest, error) {
	if measurement.Val.Digests == nil {
		return nil, errors.New("no digests in reference value measurement")
	}

	numDigests := len(*measurement.Val.Digests)
	if numDigests != 1 {
		return nil, fmt.Errorf(
			"expected exactly 1 digest in measurement; found %d",
			numDigests,
		)
	}

	return &(*measurement.Val.Digests)[0], nil
}

func readMeasurementDigestBytes(measurement *comid.Measurement) ([]byte, error) {
	digest, err := readMeasurementDigest(measurement)
	if err != nil {
		return nil, err
	}

	return digest.Value, nil
}

type tbbRotPKClaim struct {
	lifeCycle string // this can be either "CM" or "DM"
	index     int
	keys      [][]byte
}

//nolint:gocyclo,cyclop // Attestation matching requires multiple independent checks.
func matchPlatformClaimsToReferenceValues(
	logger *zap.SugaredLogger,
	claims platform.IClaims,
	endorsements []*comid.ValueTriple,
) (platformMatched bool, swComponentsMatched bool, err error) {
	var referenceConfigValue []byte
	var referenceManufacturingConfigValue []byte
	var tbbRoTPKreference []tbbRotPKClaim
	var rotpkFound bool

	logger.Debug("building platform reference values map...")
	referenceValues := make(map[string][2]string)
	for _, triple := range endorsements {
		for i := range triple.Measurements.Values {
			measurement := &triple.Measurements.Values[i]
			mkey, err := readMeasurementKey(measurement)
			if err != nil {
				return false, false, err
			}

			// Check if this is a platform config measurement.
			switch mkey {
			case cca.CCAPlatformConfigMkey:
				if measurement.Val.RawValue == nil {
					return false, false,
						errors.New("no raw value in platform config measurement")
				}

				referenceConfigValue = measurement.Val.RawValue.Bytes()

				continue
			case cca.CCAPlatformManufacturingConfigKey:
				if measurement.Val.RawValue == nil {
					return false, false,
						errors.New("no raw value in platform manufacturing config measurement")
				}

				referenceManufacturingConfigValue = measurement.Val.RawValue.Bytes()

			case cca.CCASoftwareComponentMkey:
				digest, err := readMeasurementDigest(measurement)
				if err != nil {
					return false, false, err
				}

				zeroExtended, err := zeroExtend(digest)
				if err != nil {
					return false, false, err
				}

				encoded := base64.StdEncoding.EncodeToString(zeroExtended)
				// Extract label (mtype) and version from measurement value
				var label, version string

				if measurement.Val.Name != nil {
					label = *measurement.Val.Name
				}
				if measurement.Val.Ver != nil {
					version = measurement.Val.Ver.Version
				}

				referenceValues[encoded] = [2]string{label, version}
			default:
				// check if TBB RoTPK MKey
				if isTBBRoTPKMKey(mkey) {
					logger.Debug("tbb rotpk mkey found in CoMID...")
					tbb, err := extractTBBRoTPKReference(mkey, &measurement.Val)
					if err != nil {
						return false, false, err
					}
					tbbRoTPKreference = append(tbbRoTPKreference, *tbb)
					rotpkFound = true
					logger.Debug("tbb rotpk reference found")
					continue
				}
				logger.Debugw("skipping non-platform measurement", "mkey", mkey)
			}
		}
	}
	logger.Debugw("platform reference values", "map", referenceValues)

	configMatched, err := matchConfigurations(
		logger,
		CCA_PLATFORM_CONFIG,
		claims,
		referenceConfigValue)

	if err != nil {
		return false, false, err
	}

	// Default Match is always true for Optional Elements
	mfgConfigMatched := true
	if len(referenceManufacturingConfigValue) > 0 {
		// Endorser expects Manufacturing Config to be set in the Evidence
		mfgConfigMatched, err = matchConfigurations(
			logger,
			CCA_PLATFORM_MANUFACTURING_CONFIG,
			claims,
			referenceManufacturingConfigValue)
		if err != nil {
			return false, false, err
		}
	}

	rotpkKeysMatched := true
	// Check for TBB RoTPK Reference Values are present?
	if rotpkFound {
		// If Reference of RoTPK is present then Evidence MUST report it
		rotpks, err := claims.GetTBBRoTPK()
		if err != nil {
			return false, false, fault.BadEvidence(err)
		}

		err, rotpkKeysMatched = matchTBBRoTPKs(rotpks, &tbbRoTPKreference)
		if err != nil {
			return false, false, fault.BadEvidence(err)
		}

		if !rotpkKeysMatched {
			logger.Debug("platform tbb rotpk failed to match")
		} else {
			logger.Debug("platform tbb rotpk matched")
		}
	}

	if configMatched && mfgConfigMatched && rotpkKeysMatched {
		platformMatched = true
	}

	swComponents, err := claims.GetSoftwareComponents()
	if err != nil {
		return false, false, fault.BadEvidence(err)
	}

	for i, swComp := range swComponents {
		mval, err := swComp.GetMeasurementValue()
		if err != nil {
			return false, false, fault.BadEvidence(fmt.Errorf("S/W comp. %d value: %w", i, err))
		}
		mvalEncoded := base64.StdEncoding.EncodeToString(mval)

		mtype, err := swComp.GetMeasurementType()
		if err != nil {
			return false, false, fault.BadEvidence(fmt.Errorf("S/W comp. %d type: %w", i, err))
		}

		mversion, err := swComp.GetVersion()
		if err != nil && !errors.Is(err, psatoken.ErrOptionalFieldMissing) {
			return false, false, fault.BadEvidence(fmt.Errorf("S/W comp. %d version: %w", i, err))
		}

		rvInfo, matched := referenceValues[mvalEncoded]
		if !matched {
			logger.Debugf("S/W comp. %d measurement (%s) failed to match", i, mvalEncoded)
			return platformMatched, false, nil
		}
		logger.Debugf("S/W comp. %d measurement (%s) matched", i, mvalEncoded)
		refValLabel := rvInfo[0]
		refValVersion := rvInfo[1]

		typeMatched := refValLabel == "" || mtype == refValLabel
		versionMatched := refValVersion == "" || mversion == refValVersion
		logger.Debugf("S/W comp. %d type matched: %t (%s), version matched: %t (%s)",
			i, typeMatched, mtype, versionMatched, mversion)

		if !typeMatched || !versionMatched {
			return platformMatched, false, nil
		}
	}

	return platformMatched, true, nil
}

func allMatch(lhs, rhs [][]byte) bool {
	if len(lhs) != len(rhs) {
		return false
	}

	for i, lhsV := range lhs {
		if len(lhsV) > 0 && !bytes.Equal(lhsV, rhs[i]) {
			return false
		}
	}

	return true
}

var rotpkRegexp = regexp.MustCompile(
	`^(cca\.rotpk)\.([CD]M)\.([0-5])$`)

func isTBBRoTPKMKey(key string) bool {
	return rotpkRegexp.MatchString(key)
}

//	extractTBBRoTPKReference extracts TBB RoTPK Reference Values from comid measurement values map
//
// and aligns it into tbbRotPKClaim, suitable for matching with the evidence claims
func extractTBBRoTPKReference(key string, m *comid.Mval) (*tbbRotPKClaim, error) {
	var tbb tbbRotPKClaim

	// Extract individual indexes
	matches := rotpkRegexp.FindStringSubmatch(key)
	if matches == nil {
		return nil, fmt.Errorf("invalid key: %s", key)
	}

	mode := matches[2]                     // "CM" or "DM"
	index, err := strconv.Atoi(matches[3]) // index
	if err != nil {
		return nil, fmt.Errorf("could not parse RoTPK index: %w", err)
	}

	tbb.index = index
	tbb.lifeCycle = strings.ToLower(mode)

	// Append Keys
	if err := appendRoTPKeys(m, &tbb); err != nil {
		return nil, err
	}

	return &tbb, nil
}

func appendRoTPKeys(m *comid.Mval, tbb *tbbRotPKClaim) error {

	if m.CryptoKeys == nil {
		return fmt.Errorf("crypto-keys (code point 13) not set for RoTPK entry")
	}

	kp := new([][]byte)
	tbb.keys = *kp

	for _, key := range *m.CryptoKeys {
		tbb.keys = append(tbb.keys, key.Value.Bytes())
	}

	return nil
}

func matchTBBRoTPKs(pks platform.TBBRoTPKItems, tbbs *[]tbbRotPKClaim) (error, bool) {
	if len(pks) == 0 {
		return nil, false
	}

	var matched bool
	for _, pk := range pks {
		// All Keys MUST match
		matched = false
		index, err := pk.GetIndex()
		if err != nil {
			return err, false
		}

		name, err := pk.GetName()
		if err != nil {
			return err, false
		}
		name = strings.ToLower(name)
		evKey, err := pk.GetHash()
		if err != nil {
			return err, false
		}
		for _, tbb := range *tbbs {
			if tbb.index == int(index) && tbb.lifeCycle == name {
				if slices.ContainsFunc(tbb.keys, func(key []byte) bool {
					return bytes.Equal(key, evKey)
				}) {
					matched = true
					break
				}
			}

		}
	}
	return nil, matched
}

func matchConfigurations(logger *zap.SugaredLogger, configType string, claims platform.IClaims, rvConfig []byte) (bool, error) {
	switch configType {
	case CCA_PLATFORM_CONFIG:
		evidenceConfigValue, err := claims.GetConfig()
		if err != nil {
			return false, fault.BadEvidence(err)
		}
		if bytes.Equal(evidenceConfigValue, rvConfig) {
			logger.Debug("cca platform config matched")
			return true, nil
		}
	case CCA_PLATFORM_MANUFACTURING_CONFIG:
		evManufacturingConfigValue, err := claims.GetManufacturingConfig()
		if err != nil {
			return false, fault.BadEvidence(err)
		}
		if bytes.Equal(evManufacturingConfigValue, rvConfig) {
			logger.Debug("cca platform manufacturing config matched")
			return true, nil
		}
	default:
		return false, fmt.Errorf("invalid configType: %s", configType)
	}
	logger.Debug("configuration failed to match for, %s", configType)
	return false, nil
}

func zeroExtend(digest *comid.Digest) ([]byte, error) {
	if err := digest.Valid(); err != nil {
		return nil, err
	}

	var h hash.Hash
	switch digest.Algorithm.Int() {
	case comid.Sha256, comid.Sha256_128, comid.Sha256_120,
		comid.Sha256_96, comid.Sha256_64, comid.Sha256_32:
		h = sha256.New()
	case comid.Sha384:
		h = sha512.New384()
	case comid.Sha512:
		h = sha512.New()
	case comid.Sha3_224:
		h = sha3.New224()
	case comid.Sha3_256:
		h = sha3.New256()
	case comid.Sha3_384:
		h = sha3.New384()
	case comid.Sha3_512:
		h = sha3.New512()
	default:
		return nil, fmt.Errorf("unsupported digest algorithm: %s", digest.Algorithm.String())
	}

	size := len(digest.Value)
	zeros := make([]byte, size)

	h.Write(zeros)
	h.Write(digest.Value)

	return h.Sum(nil)[:size], nil
}
