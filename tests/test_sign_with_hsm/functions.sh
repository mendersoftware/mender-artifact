#!/bin/bash
# Copyright 2022 Northern.tech AS
#
#    Licensed under the Apache License, Version 2.0 (the "License");
#    you may not use this file except in compliance with the License.
#    You may obtain a copy of the License at
#
#        http://www.apache.org/licenses/LICENSE-2.0
#
#    Unless required by applicable law or agreed to in writing, software
#    distributed under the License is distributed on an "AS IS" BASIS,
#    WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
#    See the License for the specific language governing permissions and
#    limitations under the License.
set -ex

function log() {
    echo "$(date) ${TEST_NAME:-"unknown"}/$$ $HOSTNAME $@"
}

function is_debian() {
    [[ "$(lsb_release -d 2> /dev/null)" =~ "Debian" ]] || [[ "$(cat /etc/issue 2> /dev/null)" =~ "Debian" ]]
}

function debian_setup() {
    local pin="${TEST_CONFIG[pin]}"
    local sopin="${TEST_CONFIG[sopin]}"

    log "running setup for debian"
    apt-get update
    apt-get install -qy softhsm2 softhsm2-common libsofthsm2 libengine-pkcs11-openssl opensc-pkcs11 opensc gnutls-bin openssl gawk
    echo "module: /usr/lib/softhsm/libsofthsm2.so" > /usr/share/p11-kit/modules/softhsm2.module
    mkdir -p /softhsm/tokens
    echo "directories.tokendir = /softhsm/tokens" > /softhsm/softhsm2.conf
    export SOFTHSM2_CONF=/softhsm/softhsm2.conf
    softhsm2-util --init-token --free --label unittoken1 --pin "$pin" --so-pin "$sopin"
    openssl genrsa -out "${TEST_CONFIG[privatekey_path]}" "${TEST_CONFIG[keylen]}"
    openssl rsa -in "${TEST_CONFIG[privatekey_path]}" -pubout > "${TEST_CONFIG[publickey_path]}"
    pkcs11-tool --module /usr/lib/softhsm/libsofthsm2.so --login --pin "$pin" --write-object "${TEST_CONFIG[privatekey_path]}" --type privkey --id 0909 --label privatekey
    p11tool --login --provider=/usr/lib/softhsm/libsofthsm2.so --set-pin="$pin" --list-all-privkeys
}

# RSA: sign on the token and verify both through the token (engine) and with the
# public key from a file. The signing key is discovered with p11tool.
function test_rsa() {
    local pin="${TEST_CONFIG[pin]}"
    local artifact="${TEST_CONFIG[artifact]}"
    local mender_artifact="${TEST_CONFIG[mender_artifact]}"

    p11tool \
        --login \
        --provider=/usr/lib/softhsm/libsofthsm2.so \
        --set-pin="$pin" \
        --list-all-privkeys | awk \
        -v pin="$pin" \
        -v menderartifact="${mender_artifact}" \
        -v artifact="$artifact" \
        '/URL/{ rc=system(menderartifact" sign --key-pkcs11 \""$NF";pin-value="pin"\" "artifact); exit(rc); }' && log PASSED
    # read and validate the artifact using PKCS#11
    p11tool \
        --login \
        --provider=/usr/lib/softhsm/libsofthsm2.so \
        --set-pin="$pin" \
        --list-all-privkeys | awk \
        -v pin="$pin" \
        -v menderartifact="${mender_artifact}" \
        -v artifact="$artifact" \
        '/URL/{ rc=system(menderartifact" validate --key-pkcs11 \""$NF";pin-value="pin"\" "artifact); exit(rc); }' && log PASSED
    p11tool \
        --login \
        --provider=/usr/lib/softhsm/libsofthsm2.so \
        --set-pin="$pin" \
        --list-all-privkeys | awk \
        -v pin="$pin" \
        -v menderartifact="${mender_artifact}" \
        -v artifact="$artifact" \
        '/URL/{ rc=system(menderartifact" read --key-pkcs11 \""$NF";pin-value="pin"\" "artifact); exit(rc); }' | grep -q "Signature: signed and verified correctly" && log PASSED
    # read and validate the artifact using the public key from a file
    "${mender_artifact}" validate --key "${TEST_CONFIG[publickey_path]}" "$artifact" && log PASSED
    "${mender_artifact}" read --key "${TEST_CONFIG[publickey_path]}" "$artifact" | grep -q "Signature: signed and verified correctly" && log PASSED
}

# ECDSA: generate the key ON the token (so the private key is never off-token and
# both the private and public objects live on the token) and verify through the
# engine only -- no public key file is extracted. The module path comes from the
# OpenSSL config (MODULE_PATH), as with the RSA checks.
#
# test_main runs test_rsa before test_ecdsa on purpose: the RSA discovery
# ("p11tool --list-all-privkeys | awk '/URL/{...}'") uses the first listed
# private key, so the EC key must not exist yet while that runs.
function test_ecdsa() {
    local pin="${TEST_CONFIG[pin]}"
    local artifact="${TEST_CONFIG[artifact]}"
    local mender_artifact="${TEST_CONFIG[mender_artifact]}"

    pkcs11-tool --module /usr/lib/softhsm/libsofthsm2.so --login --pin "$pin" \
        --keypairgen --key-type EC:prime256v1 --id 0808 --label eckey

    # --force because the RSA checks already signed this artifact; re-signing
    # replaces that signature with the EC one so the EC key verifies against its
    # own signature.
    local ec_uri="pkcs11:token=unittoken1;object=eckey;type=private;pin-value=$pin"
    "${mender_artifact}" sign --force --key-pkcs11 "$ec_uri" "$artifact" && log PASSED
    "${mender_artifact}" validate --key-pkcs11 "$ec_uri" "$artifact" && log PASSED
    "${mender_artifact}" read --key-pkcs11 "$ec_uri" "$artifact" | grep -q "Signature: signed and verified correctly" && log PASSED
}

function test_main() {
    [[ "$TEST_CONFIGURED" == "1" ]] || {
        log "test is not configured"
        return 1
    }

    local mender_artifact="${TEST_CONFIG[mender_artifact]}"
    local artifact="${TEST_CONFIG[artifact]}"

    export SOFTHSM2_CONF=/softhsm/softhsm2.conf

    # Build the unsigned artifact once; each key type signs it in place.
    "${mender_artifact}" \
        write \
        module-image \
        -T local-type \
        -n ci-tests-artifact-1 \
        -c ci-type-1 \
        -o "$artifact"

    # Engine config with MODULE_PATH, used by the RSA and ECDSA checks.
    cat << EOF > /etc/ssl/openssl.cnf
[openssl_init]
engines=engine_section

[engine_section]
pkcs11 = pkcs11_section

[pkcs11_section]
engine_id = pkcs11
MODULE_PATH = /usr/lib/softhsm/libsofthsm2.so
init = 0

EOF

    test_rsa
    test_ecdsa
}
