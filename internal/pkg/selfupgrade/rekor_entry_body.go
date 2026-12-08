package selfupgrade

// rekorEntryBody is the part of a hashedrekord entry the conversion reads.
// Its signature and key are compared with the bundle's by the verifier.
type rekorEntryBody struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Spec       struct {
		Data struct {
			Hash struct {
				Algorithm string `json:"algorithm"`
				Value     string `json:"value"`
			} `json:"hash"`
		} `json:"data"`
	} `json:"spec"`
}
