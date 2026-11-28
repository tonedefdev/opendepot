package schematic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// digestPrefix is the prefix of every digest that Digest returns.
const digestPrefix = "sha256:"

// Digest returns the sha256 digest of the canonical JSON of document, in the form sha256:<64 hex>. Canonical JSON
// sorts object keys and drops insignificant whitespace, so the digest does not depend on how the document is
// formatted. Number literals are kept as written, so 1 and 1.0 produce different digests.
func Digest(document json.RawMessage) (string, error) {
	canonical, err := canonicalJSON(document)
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(canonical)

	return digestPrefix + hex.EncodeToString(sum[:]), nil
}

// canonicalJSON returns the canonical encoding of the JSON value in data.
func canonicalJSON(data []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, newError(CodeInvalidDocument, "document is not valid JSON")
	}

	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, wrapError(CodeInvalidDocument, err)
	}

	return canonical, nil
}
