// Copyright 2026 Northern.tech AS
//
//    Licensed under the Apache License, Version 2.0 (the "License");
//    you may not use this file except in compliance with the License.
//    You may obtain a copy of the License at
//
//        http://www.apache.org/licenses/LICENSE-2.0
//
//    Unless required by applicable law or agreed to in writing, software
//    distributed under the License is distributed on an "AS IS" BASIS,
//    WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//    See the License for the specific language governing permissions and
//    limitations under the License.

//go:build !nopkcs11
// +build !nopkcs11

package artifact

import (
	"encoding/base64"
	"strings"

	"github.com/pkg/errors"
)

const (
	pkcs11URIPrefix = "pkcs11:"
	pkcsEngineID    = "pkcs11"
)

// PKCS11Signer signs and verifies artifacts with a private key held on a
// PKCS#11 token, reached through the OpenSSL "pkcs11" engine via a thin cgo
// binding to the system libcrypto (see pkcs11_engine.go).
type PKCS11Signer struct {
	key *enginePKCS11Key
}

func NewPKCS11Signer(pkcsKey string) (*PKCS11Signer, error) {
	if len(pkcsKey) == 0 {
		return nil, errors.New("PKCS#11 signer: missing key")
	}
	if !strings.HasPrefix(pkcsKey, pkcs11URIPrefix) {
		return nil, errors.New("PKCS#11 signer: PKCS#11 URI prefix not found")
	}

	key, err := loadEnginePKCS11Key(pkcsEngineID, pkcsKey)
	if err != nil {
		return nil, errors.Wrap(err, "PKCS#11: failed to load private key")
	}

	return &PKCS11Signer{key: key}, nil
}

func (s *PKCS11Signer) Sign(message []byte) ([]byte, error) {
	sig, err := s.key.sign(message)
	if err != nil {
		return nil, errors.Wrap(err, "PKCS#11 signer: error signing image")
	}

	enc := make([]byte, base64.StdEncoding.EncodedLen(len(sig)))
	base64.StdEncoding.Encode(enc, sig)
	return enc, nil
}

func (s *PKCS11Signer) Verify(message, sig []byte) error {
	dec := make([]byte, base64.StdEncoding.DecodedLen(len(sig)))
	decLen, err := base64.StdEncoding.Decode(dec, sig)
	if err != nil {
		return errors.Wrap(err, "signer: error decoding signature")
	}

	return errors.Wrap(
		s.key.verify(message, dec[:decLen]),
		"failed to verify PKCS#11 signature",
	)
}
