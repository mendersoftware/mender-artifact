//go:build go1.27 && mender_mldsa

// SPDX-License-Identifier: Apache-2.0

package artifact

import (
	"crypto"
	"crypto/mldsa"
	"crypto/x509"

	"github.com/pkg/errors"
)

type mldsaSignature struct{}

func (mldsaSignature) Sign(message []byte, key interface{}) ([]byte, error) {
	sk, ok := key.(*mldsa.PrivateKey)
	if !ok || sk == nil {
		return nil, errors.New("signer: invalid ML-DSA private key")
	}
	// Pure ML-DSA signs the manifest itself, not its SHA-256 digest.
	return sk.Sign(nil, message, crypto.Hash(0))
}

func (mldsaSignature) Verify(message, sig []byte, key interface{}) error {
	pk, ok := key.(*mldsa.PublicKey)
	if !ok || pk == nil {
		return errors.New("signer: invalid ML-DSA public key")
	}
	return mldsa.Verify(pk, message, sig, nil)
}

func mldsaSigningMethod(key interface{}) (*SigningMethod, error) {
	switch key := key.(type) {
	case *mldsa.PublicKey:
		return &SigningMethod{Key: key, Method: mldsaSignature{}}, nil
	case *mldsa.PrivateKey:
		pub, err := x509.MarshalPKIXPublicKey(key.Public())
		if err != nil {
			return nil, errors.Wrap(err, "signer: can not extract public ML-DSA key")
		}
		return &SigningMethod{Key: key, Public: pub, Method: mldsaSignature{}}, nil
	default:
		return nil, nil
	}
}
