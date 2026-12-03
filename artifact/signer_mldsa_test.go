//go:build go1.27 && mender_mldsa

// SPDX-License-Identifier: Apache-2.0

package artifact

import (
	"bytes"
	"crypto/mldsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPKISignerMLDSA(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params mldsa.Parameters
	}{
		{"ML-DSA-44", mldsa.MLDSA44()},
		{"ML-DSA-65", mldsa.MLDSA65()},
		{"ML-DSA-87", mldsa.MLDSA87()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, err := mldsa.GenerateKey(tc.params)
			require.NoError(t, err)
			privateDER, err := x509.MarshalPKCS8PrivateKey(key)
			require.NoError(t, err)
			publicDER, err := x509.MarshalPKIXPublicKey(key.Public())
			require.NoError(t, err)

			signer, err := NewPKISigner(pem.EncodeToMemory(&pem.Block{
				Type: "PRIVATE KEY", Bytes: privateDER,
			}))
			require.NoError(t, err)
			verifier, err := NewPKIVerifier(pem.EncodeToMemory(&pem.Block{
				Type: "PUBLIC KEY", Bytes: publicDER,
			}))
			require.NoError(t, err)
			message := []byte("test artifact manifest")
			signature, err := signer.Sign(message)
			require.NoError(t, err)
			require.NoError(t, signer.Verify(message, signature))
			require.NoError(t, verifier.Verify(message, signature))

			raw, err := base64.StdEncoding.DecodeString(string(signature))
			require.NoError(t, err)
			require.NoError(t, mldsa.Verify(key.PublicKey(), message, raw, nil))
			require.Error(t, verifier.Verify([]byte("different manifest"), signature))
			raw[0] ^= 1
			require.Error(t, verifier.Verify(message, []byte(base64.StdEncoding.EncodeToString(raw))))
			require.Error(t, verifier.Verify(message, bytes.Repeat([]byte("A"), 4)))
			require.Error(t, verifier.Verify(message, []byte("not base64!")))

			other, err := mldsa.GenerateKey(tc.params)
			require.NoError(t, err)
			otherDER, err := x509.MarshalPKIXPublicKey(other.Public())
			require.NoError(t, err)
			wrong, err := NewPKIVerifier(pem.EncodeToMemory(&pem.Block{
				Type: "PUBLIC KEY", Bytes: otherDER,
			}))
			require.NoError(t, err)
			require.Error(t, wrong.Verify(message, signature))
		})
	}
}
