#!/usr/bin/env bash
# Copyright 2026 Contributors to the Veraison project.
# SPDX-License-Identifier: Apache-2.0

cocli corim submit -i --corim-file corim-cca-platform-valid.cbor --api-server https://localhost:9443/endorsement-provisioning/v1/submit --media-type='application/rim+cbor; profile="tag:arm.com,2025:cca_platform#1.0.0"' --auth=none
cocli corim submit -i --corim-file corim-cca-realm-valid.cbor --api-server https://localhost:9443/endorsement-provisioning/v1/submit --media-type='application/rim+cbor; profile="tag:arm.com,2025:cca_realm#1.0.0"' --auth=none

