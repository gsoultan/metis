package selfupgrade

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"

	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	protorekor "github.com/sigstore/protobuf-specs/gen/pb-go/rekor/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
)

// legacyBundleMediaType is the oldest Sigstore bundle version, the one whose
// log entries carry only Rekor's signed promise of inclusion and no proof:
// exactly what a legacy cosign bundle holds.
const legacyBundleMediaType = "application/vnd.dev.sigstore.bundle+json;version=0.1"

// The one Rekor entry type cosign sign-blob writes.
const (
	hashedRekordKind   = "hashedrekord"
	hashedRekordSHA256 = "sha256"
)

// isLegacyCosignBundle tells a legacy cosign bundle from a Sigstore one by the
// field only the legacy format has.
func isLegacyCosignBundle(raw []byte) bool {
	var probe struct {
		Base64Signature *string `json:"base64Signature"`
	}
	return json.Unmarshal(raw, &probe) == nil && probe.Base64Signature != nil
}

// parseLegacyCosignBundle restates a legacy cosign bundle as a version 0.1
// Sigstore bundle. Nothing is trusted by restating it: the verifier still
// checks Rekor's signed entry timestamp against Rekor's key, the certificate
// against Fulcio and its transparency log, the signature against the
// certificate, and that the log entry's signature, key and digest are the
// bundle's own. It is what `cosign verify-blob` checks for the same file.
func parseLegacyCosignBundle(raw []byte) (*bundle.Bundle, error) {
	var legacy legacyCosignBundle
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return nil, err
	}
	if legacy.RekorBundle == nil {
		return nil, errors.New("it has no transparency log entry")
	}
	signature, err := base64.StdEncoding.DecodeString(legacy.Base64Signature)
	if err != nil || len(signature) == 0 {
		return nil, errors.New("its signature is not base64")
	}
	certificate, err := legacyCertificate(legacy.Cert)
	if err != nil {
		return nil, err
	}
	entry, digest, err := legacyTlogEntry(legacy)
	if err != nil {
		return nil, err
	}
	return bundle.NewBundle(&protobundle.Bundle{
		MediaType: legacyBundleMediaType,
		VerificationMaterial: &protobundle.VerificationMaterial{
			Content: &protobundle.VerificationMaterial_X509CertificateChain{
				X509CertificateChain: &protocommon.X509CertificateChain{
					Certificates: []*protocommon.X509Certificate{{RawBytes: certificate}},
				},
			},
			TlogEntries: []*protorekor.TransparencyLogEntry{entry},
		},
		Content: &protobundle.Bundle_MessageSignature{
			MessageSignature: &protocommon.MessageSignature{
				MessageDigest: &protocommon.HashOutput{Algorithm: protocommon.HashAlgorithm_SHA2_256, Digest: digest},
				Signature:     signature,
			},
		},
	})
}

// legacyCertificate is the DER of the base64 PEM certificate cosign writes.
func legacyCertificate(encoded string) ([]byte, error) {
	pemBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("its certificate is not base64")
	}
	block, rest := pem.Decode(pemBytes)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("its certificate is not one PEM certificate")
	}
	return block.Bytes, nil
}

// legacyTlogEntry is the Rekor entry, and the artifact digest it logged.
func legacyTlogEntry(legacy legacyCosignBundle) (*protorekor.TransparencyLogEntry, []byte, error) {
	payload := legacy.RekorBundle.Payload
	body, err := base64.StdEncoding.DecodeString(payload.Body)
	if err != nil {
		return nil, nil, errors.New("its log entry is not base64")
	}
	var parsed rekorEntryBody
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil, fmt.Errorf("its log entry is not JSON: %w", err)
	}
	if parsed.Kind != hashedRekordKind || parsed.Spec.Data.Hash.Algorithm != hashedRekordSHA256 {
		return nil, nil, fmt.Errorf("its log entry is a %s, not a SHA-256 %s", parsed.Kind, hashedRekordKind)
	}
	digest, err := hex.DecodeString(parsed.Spec.Data.Hash.Value)
	if err != nil {
		return nil, nil, errors.New("its log entry's digest is not hex")
	}
	logID, err := hex.DecodeString(payload.LogID)
	if err != nil {
		return nil, nil, errors.New("its log ID is not hex")
	}
	return &protorekor.TransparencyLogEntry{
		LogIndex:          payload.LogIndex,
		LogId:             &protocommon.LogId{KeyId: logID},
		KindVersion:       &protorekor.KindVersion{Kind: parsed.Kind, Version: parsed.APIVersion},
		IntegratedTime:    payload.IntegratedTime,
		InclusionPromise:  &protorekor.InclusionPromise{SignedEntryTimestamp: legacy.RekorBundle.SignedEntryTimestamp},
		CanonicalizedBody: body,
	}, digest, nil
}
