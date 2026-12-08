package selfupgrade

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/gsoultan/metis/internal/pkg/distribution"
)

// metis-server v0.2.8 was published with the legacy cosign bundle. These are
// its real checksums.txt and bundle, checked against a copy of Sigstore's
// public trusted root, so the test needs no network.
const (
	legacyReleaseTag       = "v0.2.8"
	legacyReleaseChecksums = "metis-server-v0.2.8.checksums.txt"
	legacyReleaseBundle    = "metis-server-v0.2.8.checksums.txt.sigstore.json"
	sigstoreTrustedRoot    = "sigstore-trusted-root.json"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Clean(filepath.Join("testdata", name)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func legacyReleaseVerifier(t *testing.T) SignatureVerifier {
	t.Helper()
	trusted, err := root.NewTrustedRootFromJSON(readTestdata(t, sigstoreTrustedRoot))
	if err != nil {
		t.Fatal(err)
	}
	server := distribution.Distribution{Name: "metis-server", Repository: "gsoultan/metis-server"}
	return SignatureVerifier{Trusted: trusted, WorkflowIdentityPrefix: server.WorkflowIdentityPrefix()}
}

// editLegacyBundle returns the v0.2.8 bundle with one change made to it.
func editLegacyBundle(t *testing.T, edit func(map[string]any)) []byte {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(readTestdata(t, legacyReleaseBundle), &fields); err != nil {
		t.Fatal(err)
	}
	edit(fields)
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVerifyChecksumsReadsALegacyCosignBundle(t *testing.T) {
	verifier := legacyReleaseVerifier(t)
	checksums := readTestdata(t, legacyReleaseChecksums)
	bundleJSON := readTestdata(t, legacyReleaseBundle)
	if err := verifier.VerifyChecksums(checksums, bundleJSON, legacyReleaseTag); err != nil {
		t.Fatalf("expected the published v0.2.8 release verified: %v", err)
	}
}

func TestVerifyChecksumsRefusesALegacyBundleThatDoesNotHold(t *testing.T) {
	verifier := legacyReleaseVerifier(t)
	checksums := readTestdata(t, legacyReleaseChecksums)
	otherSignature := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 70))

	tests := []struct {
		name      string
		checksums []byte
		bundle    []byte
		tag       string
	}{
		{"other bytes", append(bytes.Clone(checksums), '\n'), readTestdata(t, legacyReleaseBundle), legacyReleaseTag},
		{"another tag", checksums, readTestdata(t, legacyReleaseBundle), "v0.2.9"},
		{"a signature the log did not record", checksums, editLegacyBundle(t, func(f map[string]any) {
			f["base64Signature"] = otherSignature
		}), legacyReleaseTag},
		{"a log entry Rekor did not sign", checksums, editLegacyBundle(t, func(f map[string]any) {
			rekor := f["rekorBundle"].(map[string]any)
			rekor["Payload"].(map[string]any)["integratedTime"] = 1
		}), legacyReleaseTag},
		{"no log entry", checksums, editLegacyBundle(t, func(f map[string]any) {
			delete(f, "rekorBundle")
		}), legacyReleaseTag},
		{"no certificate", checksums, editLegacyBundle(t, func(f map[string]any) {
			f["cert"] = ""
		}), legacyReleaseTag},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifier.VerifyChecksums(tt.checksums, tt.bundle, tt.tag)
			if !errors.Is(err, ErrNotVerified) {
				t.Fatalf("expected ErrNotVerified, got %v", err)
			}
		})
	}
}
