# Copyright 2023-2026 Contributors to the Veraison project.
# SPDX-License-Identifier: Apache-2.0
import ast
import base64
import json
import os
import shutil
import tempfile
import uuid
from datetime import datetime, timezone

from util import update_json, run_command


GENDIR = '__generated__'


def generate_endorsements(test):
    os.makedirs(f'{GENDIR}/endorsements', exist_ok=True)

    scheme = test.test_vars['scheme']
    spec = test.test_vars['endorsements']

    if isinstance(spec, str):
        tag = spec
        spec = test.common_vars['endorsements'][spec]
    else:
        tag = spec[0]

    corim_template_name = 'corim-{}-{}.json'.format(scheme, spec[0])
    corim_template = f'data/endorsements/{corim_template_name}'
    comid_templates = ['data/endorsements/comid-{}-{}.json'.format(scheme, c)
                       for c in spec[1:]]
    output_path = f'{GENDIR}/endorsements/corim-{scheme}-{tag}.cbor'

    generate_corim(corim_template, comid_templates, output_path)

def generate_cca_end_to_end_endorsements(test):
    os.makedirs(f'{GENDIR}/endorsements', exist_ok=True)

    scheme = test.test_vars['scheme']
    spec = test.test_vars['endorsements']
    corim_type = test.test_vars.get('corim_type', 'unsigned')
    
    # first construct platform templates
    corim_template_name = 'corim-{}-platform-{}.json'.format(scheme, spec)
    corim_template = f'data/endorsements/{corim_template_name}'
    tag = ["refval", "ta"]
    comid_templates = ['data/endorsements/comid-{}-platform-{}.json'.format(scheme, c)
                       for c in tag[0:]]
    
    # Generate unsigned CoRIM
    unsigned_output_path = f'{GENDIR}/endorsements/corim-{scheme}-platform-{spec}.cbor'
    test.test_vars['platform-corim-id'] = generate_corim(corim_template, comid_templates, unsigned_output_path)
    
    # If signed CoRIM is requested, sign it
    if corim_type == 'signed':
        # sign the CoRIM
        signed_output_path = f'{GENDIR}/endorsements/corim-{scheme}-platform-{spec}.signed.cbor'
        sign_corim(unsigned_output_path, signed_output_path)
        # Use the signed CoRIM as the output
        shutil.copyfile(signed_output_path, unsigned_output_path)

    # next realm templates
    corim_template_name = 'corim-{}-realm-{}.json'.format(scheme, spec)
    corim_template = f'data/endorsements/{corim_template_name}'
    tag = ["refval"]
    comid_templates = ['data/endorsements/comid-{}-realm-{}.json'.format(scheme, c)
                       for c in tag[0:]]
    
    # Generate unsigned CoRIM
    unsigned_output_path = f'{GENDIR}/endorsements/corim-{scheme}-realm-{spec}.cbor'
    test.test_vars['realm-corim-id'] = generate_corim(corim_template, comid_templates, unsigned_output_path)

    if corim_type == 'signed':
        # sign the CoRIM
        signed_output_path = f'{GENDIR}/endorsements/corim-{scheme}-realm-{spec}.signed.cbor'
        sign_corim(unsigned_output_path, signed_output_path)
        # Use the signed CoRIM as the output
        shutil.copyfile(signed_output_path, unsigned_output_path)
    
    # For tests that need a single endorsement file (like freshness_check_fail),
    # create a combined file by copying the platform file
    platform_output_path = f'{GENDIR}/endorsements/corim-{scheme}-platform-{spec}.cbor'
    combined_output_path = f'{GENDIR}/endorsements/corim-{scheme}-{spec}.cbor'
    shutil.copyfile(platform_output_path, combined_output_path)



def generate_artefacts_from_response(response, scheme, evidence, signing, keys, expected):
    generate_evidence_from_response(response, scheme, evidence, signing, keys)
    generate_expected_result_from_response(response, scheme, expected)


def base64url_to_base64(value):
    # evcli claim JSON uses standard base64, while session nonces are base64url.
    translated = value.replace('-', '+').replace('_', '/')

    # Session nonces use unpadded base64url, while evcli claim JSON requires
    # padded standard base64.
    return translated + '=' * (-len(translated) % 4)


def generate_expected_result_from_response(response, scheme, expected):
    os.makedirs(f'{GENDIR}/expected', exist_ok=True)

    infile = f'data/results/{scheme}.{expected}.json'
    outfile = f'{GENDIR}/expected/{scheme}.{expected}.server-nonce.json'
    nonce = response.json()["nonce"]

    if scheme == 'psa' and nonce:
        update_json(
                infile,
                {"PSA_IOT": {'ear_attester_claims': {f'psa-nonce': nonce}}},
                outfile,
                )
    elif scheme == 'cca' and nonce:
        update_json(
                infile,
                {"CCA_REALM": {'ear_attester_claims': {f'cca-realm-challenge': nonce}}},
                outfile,
                )
    else:
        shutil.copyfile(infile, outfile)


def generate_evidence_from_test(test):
    scheme = test.test_vars['scheme']
    evidence = test.test_vars['evidence']
    nonce = test.common_vars[test.test_vars['nonce']]['value']
    signing = test.common_vars['keys'][test.test_vars['signing']]
    outname = f'{scheme}.{evidence}'

    return generate_evidence(scheme, evidence, nonce, signing, outname)


def generate_evidence_from_response(response, scheme, evidence, signing, keys):
    nonce = response.json()["nonce"]
    actual_signing = ast.literal_eval(keys)[signing]
    outname = f'{scheme}.{evidence}.server-nonce'

    return generate_evidence(scheme, evidence, nonce, actual_signing, outname)


def generate_evidence(scheme, evidence, nonce, signing, outname):
    os.makedirs(f'{GENDIR}/evidence', exist_ok=True)
    os.makedirs(f'{GENDIR}/claims', exist_ok=True)

    if scheme == 'psa' and nonce:
        claims_file = f'{GENDIR}/claims/{scheme}.{evidence}.json'
        translated_nonce = base64url_to_base64(nonce)
        update_json(
                f'data/claims/{scheme}.{evidence}.json',
                {f'{scheme}-nonce': translated_nonce},
                claims_file,
                )
    elif scheme == 'cca' and nonce:
        claims_file = f'{GENDIR}/claims/{scheme}.{evidence}.json'
        # convert nonce from base64url to base64
        translated_nonce = base64url_to_base64(nonce)
        update_json(
                f'data/claims/{scheme}.{evidence}.json',
                {'cca-realm-delegated-token': {f'cca-realm-challenge': translated_nonce}},
                claims_file,
                )
    else:
        claims_file = f'data/claims/{scheme}.{evidence}.json'

    if scheme == 'psa':
        iak = signing
        generate_psa_evidence_token(
                claims_file,
                f'data/keys/{iak}.jwk',
                f'{GENDIR}/evidence/{outname}.cbor',
                )
    elif scheme == 'cca':
        iak, rak = signing
        generate_cca_evidence_token(
                claims_file,
                f'data/keys/{iak}.jwk',
                f'data/keys/{rak}.jwk',
                f'{GENDIR}/evidence/{outname}.cbor',
                )
    elif scheme == 'enacttrust':
        key = signing
        badnode = True if 'badnode' in evidence else False
        generate_enacttrust_evidence_token(
                claims_file,
                f'data/keys/{key}.pem',
                f'{GENDIR}/evidence/{outname}.cbor',
                badnode,
                nonce,
                )
    else:
        raise ValueError(f'Unexpected scheme: {scheme}')


def generate_evidence_from_test_no_nonce(test):
    scheme = test.test_vars['scheme']
    evidence = test.test_vars['evidence']
    signing = test.common_vars['keys'][test.test_vars['signing']]
    outname = f'{scheme}.{evidence}'

    return generate_evidence_no_nonce(scheme, evidence, signing, outname)


def generate_evidence_no_nonce(scheme, evidence, signing, outname):
    os.makedirs(f'{GENDIR}/evidence', exist_ok=True)

    claims_file = f'data/claims/{scheme}.{evidence}.json'

    if scheme == 'psa':
        iak = signing
        generate_psa_evidence_token(
                claims_file,
                f'data/keys/{iak}.jwk',
                f'{GENDIR}/evidence/{outname}.cbor',
                )
    elif scheme == 'cca':
        iak, rak = signing
        generate_cca_evidence_token(
                claims_file,
                f'data/keys/{iak}.jwk',
                f'data/keys/{rak}.jwk',
                f'{GENDIR}/evidence/{outname}.cbor',
                )
    elif scheme == 'enacttrust':
        key = signing
        generate_enacttrust_evidence_token(
                claims_file,
                f'data/keys/{key}.pem',
                f'{GENDIR}/evidence/{outname}.cbor',
                )
    else:
        raise ValueError(f'Unexpected scheme: {scheme}')


def generate_corim(corim_template, comid_templates, output_path):
    output_dir = os.path.dirname(output_path)

    comid_create_cmd = ' '.join(
        [f'cocli comid create --output-dir={output_dir}'] +
        [f'--template={t}' for t in comid_templates]
    )
    run_command(comid_create_cmd, 'generate CoMID(s)')

    comid_files = [os.path.join(output_dir, '.'.join([os.path.splitext(name)[0], 'cbor']))
                   for name in map(os.path.basename, comid_templates)]

    corim_template, new_corim_id = substitute_random_corim_id(corim_template)

    corim_create_cmd = ' '.join(
            [f'cocli corim create --output {output_path} --template={corim_template}'] +
            [f'--comid={cf}' for cf in comid_files]
    )
    run_command(corim_create_cmd, 'generate CoRIM')

    return new_corim_id


def sign_corim(unsigned_corim_path, signed_corim_path):
    meta_file = f'{GENDIR}/meta.json'
    now = datetime.now(timezone.utc)
    meta_content = {
        "signer": {
            "name": "veraison-services-test"
        },
        "validity": {
            "not-before": now.isoformat(),
            "not-after": now.replace(year=now.year + 20).isoformat(),
        }
    }
    
    with open(meta_file, 'w') as f:
        json.dump(meta_content, f, indent=2)
    
    key_file = 'data/keys/certs/endEntity.jwk'
    cert_file = 'data/keys/certs/endEntity.der'
    int_cert_file = 'data/keys/certs/intermediateCA.der'
    
    # Sign the CoRIM using cocli
    sign_cmd = (
        f'cocli corim sign '
        f'--file={unsigned_corim_path} '
        f'--key={key_file} '
        f'--cert={cert_file} '
        f'--intermediates={int_cert_file} '
        f'--meta={meta_file} '
        f'--output={signed_corim_path}'
    )
    run_command(sign_cmd, 'sign CoRIM')


def generate_nvidia_evidence(test):
    os.makedirs(f'{GENDIR}/evidence', exist_ok=True)

    evidence = test.test_vars['evidence']
    sample = 'good' if evidence == 'badsig' else evidence
    with open(f'data/claims/nvidia.{sample}.json') as fh:
        report = json.load(fh)
    if evidence == 'badsig':
        raw = bytearray(base64.b64decode(report[0]['evidence']))
        raw[300] ^= 1
        report[0]['evidence'] = base64.b64encode(raw).decode()
    gpu_evidence = base64.urlsafe_b64encode(json.dumps(report).encode()).decode().rstrip('=')

    nonce = base64.urlsafe_b64encode(bytes.fromhex(report[0]['nonce'])).decode()

    cmw = json.dumps({
        'nv-gpu-evidence': [
            'application/vnd.veraison.nvidia-gpu-evidence+json',
            gpu_evidence,
        ],
    })
    token = {
        'eat_profile': 'tag:github.com,2024:veraison/ratsd',
        'eat_nonce': nonce.rstrip('='),
        'cmw': base64.b64encode(cmw.encode()).decode(),
    }
    with open(f'{GENDIR}/evidence/nvidia.{evidence}.json', 'w') as wfh:
        json.dump(token, wfh)

    return nonce


def generate_psa_evidence_token(claims_file, key_file, token_file):
    evcli_command = f"evcli psa create --allow-invalid --claims={claims_file} --key={key_file} --token={token_file}"
    run_command(evcli_command, 'generate PSA token')


def generate_cca_evidence_token(claims_file, iak_file, rak_file, token_file):
    evcli_command = f"evcli cca create --claims={claims_file} " + \
                    f"--iak={iak_file} --rak={rak_file} --token={token_file}"
    run_command(evcli_command, 'generate CCA token')


def generate_enacttrust_evidence_token(claims_file, key_file, token_file, badnode=False, nonce=None):
    bn_flag = '-bad-node' if badnode else ''
    # Bind the session nonce into TPMS_ATTEST.ExtraData so the scheme's freshness
    # check passes. Left out when no nonce is used.
    nonce_flag = f'-nonce {nonce}' if nonce else ''
    gentoken_command = f"gen-enacttrust-token {bn_flag} {nonce_flag} -key {key_file} -out {token_file} {claims_file}"
    run_command(gentoken_command, 'generate EnactTrust token')


def substitute_random_corim_id(path):
    with open(path, 'r') as fh:
        data = ''
        data = json.load(fh)

    if 'corim-id' not in data:
        raise ValueError(f'did not see corim-id in {path}')

    new_corim_id = str(uuid.uuid4())
    data['corim-id'] = new_corim_id

    with tempfile.NamedTemporaryFile(delete=False, mode='w') as tf:
        json.dump(data, tf)
        return tf.name, new_corim_id

# Generate endorsement lifecycle management (ELM) queries
def generate_endorsement_lifecycle_management_queries(test):
    os.makedirs(f'{GENDIR}/elm-queries', exist_ok=True)

    for query_type in ["rv", "ta", "rim"]:
        corim_arg = ''
        if query_type == "rim":
            corim_id = test.test_vars.get('platform-corim-id')
            if not corim_id:
                raise ValueError('did not see platform-corim-id in test.test_vars')
            corim_arg = f'C={corim_id}'

        gencmd = f"A={query_type} {corim_arg} O={GENDIR}/elm-queries/query-{query_type}.cbor bash gen-lifecycle-management-queries.sh"
        run_command(gencmd, f"generate ELM query for {query_type}")
