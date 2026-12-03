# Experimental ML-DSA artifact signing

The `mender_mldsa` build tag enables file-based ML-DSA-44, ML-DSA-65
and ML-DSA-87 signing and verification in `mender-artifact` when built
with Go 1.27 or later. Builds without the tag retain the existing
RSA and ECDSA support. The algorithm is selected by the key type.

This is an interoperability preview for the artifact tool, not a device
rollout feature. It does not add ML-DSA support to the Mender device
client, PKCS#11, or remote signing backends. Do not distribute
ML-DSA-signed artifacts to a fleet whose clients cannot verify them.
The artifact contains one signature: this is not dual signing.

## Local interoperability check

Use OpenSSL 3.5 or later to generate a test key. Go's PKCS#8 parser
requires the seed-only private-key encoding for ML-DSA.

```sh
go build -tags mender_mldsa -o mender-artifact .
openssl genpkey -algorithm ML-DSA-65 \
    -provparam ml-dsa.output_formats=seed-only -out private.pem
openssl pkey -in private.pem -pubout -out public.pem
./mender-artifact write rootfs-image --compatible-types example-device \
    -n example-update -f rootfs-image.ext4 -k private.pem -o signed.mender
./mender-artifact validate signed.mender -k public.pem
```

Pure ML-DSA signs the exact bytes of `manifest`, with an empty context
and no external prehash. `manifest.sig` stores the signature in standard
base64, as before. To verify the same manifest independently:

```sh
tar -xOf signed.mender manifest > manifest
tar -xOf signed.mender manifest.sig | base64 -d > signature.bin
openssl pkeyutl -verify -pubin -inkey public.pem -rawin \
    -in manifest -sigfile signature.bin
```
