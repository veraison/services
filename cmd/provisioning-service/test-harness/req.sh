#!/bin/bash
# Copyright 2022-2026 Contributors to the Veraison project.
# SPDX-License-Identifier: Apache-2.0

set -o pipefail
set -eux

T=${T?must be set in the environment to one of psa, tpm-enacttrust.}

THIS_DIR=$( cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )
SCHEME_DIR="$THIS_DIR/../../../plugins/scheme"

if [ "${T}" == "psa" ]
then
	CORIM_FILE="$SCHEME_DIR/psa-iot/test/corim/corim-psa-valid.cbor"
	CONTENT_TYPE='Content-Type: application/rim+cbor; profile="tag:arm.com,2025:psa#1.0.0"'
elif [ "${T}" == "tpm-enacttrust" ];
then
	CORIM_FILE="$SCHEME_DIR/tpm-enacttrust/test/corim/corim-enacttrust-valid.cbor"
	CONTENT_TYPE='Content-Type: application/rim+cbor; profile="https://enacttrust.com/veraison/1.0.0"'
else
	echo "unknown type ${T}"
	exit 1
fi

curl --include \
	--insecure \
	--data-binary "@${CORIM_FILE}" \
	--header "${CONTENT_TYPE}" \
	--header "Accept: application/vnd.veraison.provisioning-session+json" \
	--request POST \
	https://localhost:9443/endorsement-provisioning/v1/submit
