package selfupgrade

// legacyCosignBundle is what `cosign sign-blob --bundle` writes before cosign
// 3, or without --new-bundle-format: the signature, the Fulcio certificate as
// base64 PEM, and the Rekor entry with Rekor's signed entry timestamp.
type legacyCosignBundle struct {
	Base64Signature string `json:"base64Signature"`
	Cert            string `json:"cert"`
	RekorBundle     *struct {
		SignedEntryTimestamp []byte `json:"SignedEntryTimestamp"`
		Payload              struct {
			Body           string `json:"body"`
			IntegratedTime int64  `json:"integratedTime"`
			LogIndex       int64  `json:"logIndex"`
			LogID          string `json:"logID"`
		} `json:"Payload"`
	} `json:"rekorBundle"`
}
