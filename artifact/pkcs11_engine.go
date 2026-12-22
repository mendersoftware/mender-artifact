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

// This is a minimal cgo binding to the system libcrypto. It replaces the
// mendersoftware/openssl fork for the only thing mender-artifact ever used it
// for: loading a private key from a PKCS#11 token through the OpenSSL "pkcs11"
// engine and signing/verifying with it.
//
// The OpenSSL functions are called directly from Go (C.ENGINE_by_id, ...); the
// C block below contains only the headers and the link directive. Nothing here
// implements cryptography: the engine forwards the private-key operation to the
// token (the key never leaves the hardware), OpenSSL only computes the SHA-256
// digest. The engine configuration (which PKCS#11 module to load, the PIN, ...)
// is read from the OpenSSL configuration file exactly as before, so existing
// OPENSSL_CONF setups keep working unchanged.

/*
// The ENGINE API is deprecated in OpenSSL 3 and removed in OpenSSL 4. Suppress
// the deprecation warnings for now; when the build host moves to OpenSSL 4 this
// file must switch to the provider / OSSL_STORE API (see the migration note).
#define OPENSSL_SUPPRESS_DEPRECATED

#cgo LDFLAGS: -lcrypto

#include <stdlib.h>
#include <openssl/crypto.h>
#include <openssl/engine.h>
#include <openssl/evp.h>
#include <openssl/err.h>
*/
import "C"

import (
	"fmt"
	"runtime"
	"unsafe"

	"github.com/pkg/errors"
)

// enginePKCS11Key is a handle to a private key living on a PKCS#11 token,
// reached through the OpenSSL "pkcs11" engine. It owns the underlying C
// resources and frees them via a finalizer (or an explicit Close).
type enginePKCS11Key struct {
	engine *C.ENGINE
	key    *C.EVP_PKEY
}

// loadEnginePKCS11Key loads the engine identified by engineID and resolves the
// private key addressed by the given PKCS#11 URI.
func loadEnginePKCS11Key(engineID, uri string) (*enginePKCS11Key, error) {
	// Parse the OpenSSL configuration (honouring OPENSSL_CONF) before looking
	// the engine up, so the engine's dynamic path, MODULE_PATH and any
	// configured PIN are applied exactly as with the previous implementation.
	C.OPENSSL_init_crypto(C.uint64_t(C.OPENSSL_INIT_LOAD_CONFIG), nil)

	cEngineID := C.CString(engineID)
	defer C.free(unsafe.Pointer(cEngineID))

	engine := C.ENGINE_by_id(cEngineID)
	if engine == nil {
		return nil, opensslError(fmt.Sprintf("could not load PKCS#11 engine %q", engineID))
	}
	if C.ENGINE_init(engine) == 0 {
		C.ENGINE_free(engine)
		return nil, opensslError(fmt.Sprintf("could not initialize PKCS#11 engine %q", engineID))
	}

	cURI := C.CString(uri)
	defer C.free(unsafe.Pointer(cURI))

	// ui_method and callback_data are NULL: the PIN comes from the URI
	// (pin-value=...) or the engine configuration, as before.
	key := C.ENGINE_load_private_key(engine, cURI, nil, nil)
	if key == nil {
		C.ENGINE_finish(engine)
		C.ENGINE_free(engine)
		return nil, opensslError("could not load key from PKCS#11 engine")
	}

	k := &enginePKCS11Key{engine: engine, key: key}
	runtime.SetFinalizer(k, (*enginePKCS11Key).Close)
	return k, nil
}

// Close releases the C resources held by the key. It is safe to call more than
// once and is also registered as a finalizer.
func (k *enginePKCS11Key) Close() {
	if k.key == nil && k.engine == nil {
		return
	}
	if k.key != nil {
		C.EVP_PKEY_free(k.key)
		k.key = nil
	}
	if k.engine != nil {
		C.ENGINE_finish(k.engine)
		C.ENGINE_free(k.engine)
		k.engine = nil
	}
	runtime.SetFinalizer(k, nil)
}

// sign returns the raw (not yet base64-encoded) signature over message. For an
// RSA key this is PKCS#1 v1.5; for an EC key this is ECDSA. OpenSSL computes the
// SHA-256 digest; the signature itself is produced on the token.
func (k *enginePKCS11Key) sign(message []byte) ([]byte, error) {
	ctx := C.EVP_MD_CTX_new()
	if ctx == nil {
		return nil, opensslError("could not allocate digest context")
	}
	defer C.EVP_MD_CTX_free(ctx)

	if C.EVP_DigestSignInit(ctx, nil, C.EVP_sha256(), nil, k.key) != 1 {
		return nil, opensslError("could not initialize signing")
	}
	// EVP_DigestSignUpdate is a macro over EVP_DigestUpdate, which cgo cannot
	// call; use the underlying function directly.
	if len(message) > 0 {
		if C.EVP_DigestUpdate(ctx, unsafe.Pointer(&message[0]), C.size_t(len(message))) != 1 {
			return nil, opensslError("could not hash message")
		}
	}

	// First call with a NULL buffer returns the maximum signature length.
	var sigLen C.size_t
	if C.EVP_DigestSignFinal(ctx, nil, &sigLen) != 1 {
		return nil, opensslError("could not determine signature length")
	}
	sig := make([]byte, sigLen)
	if C.EVP_DigestSignFinal(ctx, (*C.uchar)(unsafe.Pointer(&sig[0])), &sigLen) != 1 {
		return nil, opensslError("could not sign message")
	}

	runtime.KeepAlive(k)
	return sig[:sigLen], nil
}

// verify checks a raw (already base64-decoded) signature over message, using
// the public half carried by the key handle. This runs entirely in OpenSSL.
func (k *enginePKCS11Key) verify(message, sig []byte) error {
	ctx := C.EVP_MD_CTX_new()
	if ctx == nil {
		return opensslError("could not allocate digest context")
	}
	defer C.EVP_MD_CTX_free(ctx)

	if C.EVP_DigestVerifyInit(ctx, nil, C.EVP_sha256(), nil, k.key) != 1 {
		return opensslError("could not initialize verification")
	}
	if len(message) > 0 {
		if C.EVP_DigestUpdate(ctx, unsafe.Pointer(&message[0]), C.size_t(len(message))) != 1 {
			return opensslError("could not hash message")
		}
	}

	var sigPtr *C.uchar
	if len(sig) > 0 {
		sigPtr = (*C.uchar)(unsafe.Pointer(&sig[0]))
	}
	if C.EVP_DigestVerifyFinal(ctx, sigPtr, C.size_t(len(sig))) != 1 {
		return opensslError("signature verification failed")
	}

	runtime.KeepAlive(k)
	return nil
}

// opensslError wraps the top OpenSSL error (if any) with context.
func opensslError(context string) error {
	e := C.ERR_get_error()
	if e == 0 {
		return errors.New(context)
	}
	buf := make([]byte, 256)
	C.ERR_error_string_n(e, (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)))
	return errors.Errorf("%s: %s", context, C.GoString((*C.char)(unsafe.Pointer(&buf[0]))))
}
