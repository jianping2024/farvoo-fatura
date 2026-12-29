// Package techreport is the producer's technical report on altered data. DL 28/2019 art. 11.º 2 c) keeps a
// program from being used after such an alteration until its producer has reported on it, so the report is
// signed with a key only the producer has. The law does not name a form: this file is ours.
package techreport

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// producerKey is the public half of the report key. The private half is kept by the producer, outside
// the repository and outside every installed program.
const producerKey = "6r+N/80pOiA0WvRegALbKy8sPD/2FyxpsuXoNpFdx80="

// ProducerKey verifies reports. Tests replace it.
var ProducerKey = func() ed25519.PublicKey {
	k, err := base64.StdEncoding.DecodeString(producerKey)
	if err != nil || len(k) != ed25519.PublicKeySize {
		panic("techreport: producer key")
	}
	return k
}()

// Store says whose database this is about.
type Store struct {
	StoreID string `json:"store_id"`
	NIF     string `json:"nif"`
	Name    string `json:"name"`
}

// Finding is one thing the program found; ID is that of its record in the database.
type Finding struct {
	ID     string          `json:"id"`
	At     string          `json:"at"`
	Kind   string          `json:"kind"`
	Detail json.RawMessage `json:"detail"`
}

// Change is one field that is not what it was in the backup.
type Change struct {
	Document string `json:"document"`
	Field    string `json:"field"`
	Was      string `json:"was"`
	Now      string `json:"now"`
	Backup   string `json:"backup"` // where Was comes from
}

// AnomalyFormat marks the file a store sends to the producer.
const AnomalyFormat = "farvoo-anomaly-1"

// Anomaly is what a stopped program knows; the producer writes the report from it.
type Anomaly struct {
	Format         string    `json:"format"`
	CreatedAt      string    `json:"created_at"`
	ProgramVersion string    `json:"program_version"`
	Store          Store     `json:"store"`
	Findings       []Finding `json:"findings"`
	Changes        []Change  `json:"changes"`
	ChangesNote    string    `json:"changes_note,omitempty"` // when Changes is not everything
}

// Report identifies the anomaly and lets the program go on.
type Report struct {
	Number     string  `json:"number"`
	IssuedAt   string  `json:"issued_at"`
	Producer   string  `json:"producer"`
	Technician string  `json:"technician"`
	Cause      string  `json:"cause"`
	Conclusion string  `json:"conclusion"`
	Anomaly    Anomaly `json:"anomaly"`
}

// Covers tells whether the report is about this finding.
func (r *Report) Covers(id string) bool {
	for _, f := range r.Anomaly.Findings {
		if f.ID == id {
			return true
		}
	}
	return false
}

type signedFile struct {
	Report    json.RawMessage `json:"report"`
	Signature string          `json:"signature"`
}

// signedBytes is the report without white space, so that indenting the file does not break it.
func signedBytes(report []byte) ([]byte, error) {
	b := bytes.NewBufferString("farvoo technical report 1\n")
	err := json.Compact(b, report)
	return b.Bytes(), err
}

// Sign writes the report file.
func Sign(r *Report, key ed25519.PrivateKey) ([]byte, error) {
	for _, s := range []string{r.Number, r.Technician, r.Cause, r.Conclusion} {
		if strings.TrimSpace(s) == "" {
			return nil, errors.New("techreport: number, technician, cause and conclusion are required")
		}
	}
	if r.Anomaly.Format != AnomalyFormat || len(r.Anomaly.Findings) == 0 || r.Anomaly.Store.StoreID == "" {
		return nil, errors.New("techreport: this is not an anomaly file")
	}
	if r.IssuedAt == "" {
		r.IssuedAt = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	signed, err := signedBytes(raw)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(signedFile{raw, base64.StdEncoding.EncodeToString(ed25519.Sign(key, signed))}, "", "  ")
}

// ErrInvalid is a file that is not a report of the producer.
var ErrInvalid = errors.New("techreport: not a report signed by the producer")

// Open returns the report in file when its signature is the producer's.
func Open(file []byte) (*Report, error) {
	var f signedFile
	if json.Unmarshal(bytes.TrimPrefix(file, []byte("\xef\xbb\xbf")), &f) != nil {
		return nil, ErrInvalid
	}
	signed, err := signedBytes(f.Report)
	if err != nil {
		return nil, ErrInvalid
	}
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil || !ed25519.Verify(ProducerKey, signed, sig) {
		return nil, ErrInvalid
	}
	var r Report
	if json.Unmarshal(f.Report, &r) != nil {
		return nil, ErrInvalid
	}
	return &r, nil
}
