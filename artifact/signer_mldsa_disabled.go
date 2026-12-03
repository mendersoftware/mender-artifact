//go:build !go1.27 || !mender_mldsa

// SPDX-License-Identifier: Apache-2.0

package artifact

func mldsaSigningMethod(_ interface{}) (*SigningMethod, error) {
	return nil, nil
}
