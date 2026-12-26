// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package sign

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"testing"

	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	sgsign "github.com/sigstore/sigstore-go/pkg/sign"
)

// TestKeyAlgorithm_MatchesSigstore holds the names for caller-held keys to the
// ones sigstore-go gives its own key pairs of the same type.
func TestKeyAlgorithm_MatchesSigstore(t *testing.T) {
	t.Parallel()
	ec, ecErr := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rs, rsErr := rsa.GenerateKey(rand.Reader, 2048)
	_, ed, edErr := ed25519.GenerateKey(rand.Reader)
	ml, mlErr := mldsa.GenerateKey(mldsa.MLDSA44())
	mlPair, pairErr := sgsign.NewMLDSAKeypair()
	for _, err := range []error{ecErr, rsErr, edErr, mlErr, pairErr} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		key  crypto.Signer
		want sgsign.Keypair
	}{
		"ecdsa":     {ec, ephemeralPair(t, protocommon.PublicKeyDetails_PKIX_ECDSA_P256_SHA_256)},
		"rsa":       {rs, ephemeralPair(t, protocommon.PublicKeyDetails_PKIX_RSA_PKCS1V15_2048_SHA256)},
		"ed25519":   {ed, ephemeralPair(t, protocommon.PublicKeyDetails_PKIX_ED25519)},
		"ml-dsa-44": {ml, mlPair},
	} {
		got, err := keypairFor(tc.key)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.GetKeyAlgorithm() != tc.want.GetKeyAlgorithm() {
			t.Errorf("%s: key algorithm = %q, sigstore-go says %q", name, got.GetKeyAlgorithm(), tc.want.GetKeyAlgorithm())
		}
	}
}

// TestKeyAlgorithm_LargerMLDSA covers the parameter sets sigstore-go makes no
// key pair for, and that such a key signs what its public key verifies.
func TestKeyAlgorithm_LargerMLDSA(t *testing.T) {
	t.Parallel()
	for want, params := range map[string]mldsa.Parameters{
		"ML-DSA-65": mldsa.MLDSA65(),
		"ML-DSA-87": mldsa.MLDSA87(),
	} {
		key, err := mldsa.GenerateKey(params)
		if err != nil {
			t.Fatal(err)
		}
		pair, err := keypairFor(key)
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if got := pair.GetKeyAlgorithm(); got != want {
			t.Errorf("key algorithm = %q, want %q", got, want)
		}
		sig, signed, err := pair.SignData(t.Context(), []byte("payload"))
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if err := mldsa.Verify(key.PublicKey(), signed, sig, nil); err != nil {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// ephemeralPair makes sigstore-go's own key pair for alg.
func ephemeralPair(t *testing.T, alg protocommon.PublicKeyDetails) sgsign.Keypair {
	t.Helper()
	pair, err := sgsign.NewEphemeralKeypair(&sgsign.EphemeralKeypairOptions{Algorithm: alg})
	if err != nil {
		t.Fatal(err)
	}
	return pair
}
