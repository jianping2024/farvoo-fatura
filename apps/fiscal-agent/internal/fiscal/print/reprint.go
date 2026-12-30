package print

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// ClonePayloadForReprint is the ONLY reprint snapshot builder (clone ORIGINAL payload, patch purpose).
func ClonePayloadForReprint(originalJSON []byte) (payloadJSON []byte, payloadHash string, err error) {
	var p Payload
	if err := json.Unmarshal(originalJSON, &p); err != nil {
		return nil, "", fmt.Errorf("print: reprint unmarshal: %w", err)
	}
	p.PrintPurpose = string(domain.PrintReprint)
	return sealPayload(&p)
}

// WithATDocCode puts the code AT gave on the copy that waited for it.
func WithATDocCode(heldJSON []byte, code string) (payloadJSON []byte, payloadHash string, err error) {
	var p Payload
	if err := json.Unmarshal(heldJSON, &p); err != nil {
		return nil, "", fmt.Errorf("print: held payload: %w", err)
	}
	p.Transport.ATDocCodeID = code
	return sealPayload(&p)
}

func sealPayload(p *Payload) (payloadJSON []byte, payloadHash string, err error) {
	p.PayloadHash = ""
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	p.PayloadHash = hex.EncodeToString(sum[:])
	if raw, err = json.Marshal(p); err != nil {
		return nil, "", err
	}
	return raw, p.PayloadHash, nil
}
