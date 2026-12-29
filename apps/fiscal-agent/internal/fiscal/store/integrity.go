package store

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/compliance"
)

// What is wrong with the documents of a series.
const (
	ProblemNumbering = "numbering" // a number is missing or used twice
	ProblemChain     = "chain"     // a document does not follow the signature of the one before
	ProblemSignature = "signature" // the signature does not fit the document
	ProblemTip       = "tip"       // the series disagrees with its last document
)

// SeriesIntegrityRow is one series vs invoices expectation.
type SeriesIntegrityRow struct {
	SeriesID       string `json:"series_id"`
	SeriesCode     string `json:"series_code"`
	DocumentType   string `json:"document_type"`
	Status         string `json:"status"`
	LastNumber     int64  `json:"last_number"`
	LastHash       string `json:"last_hash"`
	ExpectedNumber int64  `json:"expected_number"`
	ExpectedHash   string `json:"expected_hash"`
	OK             bool   `json:"ok"`
	Problem        string `json:"problem,omitempty"`   // the first one found
	FirstBad       int64  `json:"first_bad,omitempty"` // its document number
	Bad            int    `json:"bad,omitempty"`       // how many documents
	Blocked        bool   `json:"blocked,omitempty"`
	Healed         bool   `json:"healed,omitempty"`

	scan *documentScan
}

// SeriesIntegrityReport is the verify result.
type SeriesIntegrityReport struct {
	OK      bool                 `json:"ok"`
	Checked int                  `json:"checked"`
	Failed  int                  `json:"failed"`
	Blocked int                  `json:"blocked"`
	Healed  int                  `json:"healed"`
	Series  []SeriesIntegrityRow `json:"series"`
}

// VerifySeriesIntegrityOptions controls side effects after compare.
type VerifySeriesIntegrityOptions struct {
	BlockOnFail bool // ACTIVE + mismatch → FAILED
	HealOnPass  bool // FAILED + match + validation_code → ACTIVE
	OperatorID  string

	marks map[string]int64 // by series id: also return the digest up to this number
	// Damage in old documents found by the first check ever is put on record and shown, but does not stop
	// a store that has been issuing on top of it.
	firstCheck bool
}

// VerifySeriesIntegrity is the ONLY check of the stored documents: every number, every signature and the
// link to the one before, and the last number and hash each series continues from.
func (d *DB) VerifySeriesIntegrity(opts VerifySeriesIntegrityOptions) (*SeriesIntegrityReport, error) {
	list, err := d.allSeries()
	if err != nil {
		return nil, err
	}
	keys, err := d.publicKeys()
	if err != nil {
		return nil, err
	}
	rep := &SeriesIntegrityReport{OK: true}
	for _, s := range list {
		scan, err := d.scanDocuments(s.ID, scanFrom{}, opts.marks[s.ID], keys)
		if err != nil {
			return nil, err
		}
		r := SeriesIntegrityRow{
			SeriesID: s.ID, SeriesCode: s.Code, DocumentType: s.DocumentType,
			Status: s.Status, LastNumber: s.LastNumber, LastHash: s.lastHash,
			ExpectedNumber: scan.end.number, ExpectedHash: scan.end.hash,
			Problem: scan.problem, FirstBad: scan.firstBad, Bad: scan.bad, scan: scan,
		}
		tipOK := r.LastNumber == r.ExpectedNumber && r.LastHash == r.ExpectedHash
		if !tipOK && r.Problem == "" {
			r.Problem = ProblemTip
		}
		r.OK = r.Problem == ""
		if !r.OK {
			rep.OK = false
			rep.Failed++
			if opts.BlockOnFail && r.Status == seriesActive {
				known := false
				if tipOK {
					if known, err = d.hasIntegrityEvent(r.brokenEvent().ID); err != nil {
						return nil, err
					}
				}
				if !known && !(tipOK && opts.firstCheck) {
					if err := d.setSeriesStatus(r.SeriesID, seriesFailed); err != nil {
						return nil, err
					}
					r.Status = seriesFailed
					r.Blocked = true
					rep.Blocked++
					detail, _ := json.Marshal(map[string]any{
						"series_code": r.SeriesCode, "last_number": r.LastNumber, "expected_number": r.ExpectedNumber,
						"last_hash_len": len(r.LastHash), "expected_hash_len": len(r.ExpectedHash),
						"problem": r.Problem, "first_bad": r.FirstBad,
					})
					_ = d.InsertAuditLog(opts.OperatorID, "series_integrity_failed", "series", r.SeriesID, string(detail))
				}
			}
			if opts.BlockOnFail {
				if err := d.addIntegrityEvents(r.brokenEvent()); err != nil {
					return nil, err
				}
			}
		} else if opts.HealOnPass && r.Status == seriesFailed && strings.TrimSpace(s.ValidationCode) != "" {
			if err := d.setSeriesStatus(r.SeriesID, seriesActive); err != nil {
				return nil, err
			}
			r.Status = seriesActive
			r.Healed = true
			rep.Healed++
			_ = d.InsertAuditLog(opts.OperatorID, "series_integrity_healed", "series", r.SeriesID,
				fmt.Sprintf(`{"series_code":%q}`, r.SeriesCode))
		}
		rep.Checked++
		rep.Series = append(rep.Series, r)
	}
	return rep, nil
}

func (r *SeriesIntegrityRow) brokenEvent() IntegrityEvent {
	key := []any{r.SeriesID, r.Problem, r.FirstBad, r.Bad}
	if r.Problem == ProblemTip {
		key = append(key, r.LastNumber, r.ExpectedNumber)
	}
	return newIntegrityEvent(EventBroken, IntegrityDetail{Series: []EventSeries{{
		Code: r.SeriesCode, DocumentType: r.DocumentType, Kept: r.ExpectedNumber, Issued: r.LastNumber,
		Problem: r.Problem, FirstBad: r.FirstBad, Bad: r.Bad}}}, key...)
}

func (d *DB) allSeries() ([]Series, error) {
	rows, err := d.SQL.Query(seriesSelect + ` ORDER BY document_type, series_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Series
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) publicKeys() (map[int]*rsa.PublicKey, error) {
	rows, err := d.SQL.Query(`SELECT key_version, public_key_pem FROM signing_keys`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]*rsa.PublicKey{}
	for rows.Next() {
		var version int
		var text string
		if err := rows.Scan(&version, &text); err != nil {
			return nil, err
		}
		if block, _ := pem.Decode([]byte(text)); block != nil {
			if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
				if rk, ok := k.(*rsa.PublicKey); ok {
					out[version] = rk
				}
			}
		}
	}
	return out, rows.Err()
}

// scanFrom is a place in a series: everything up to number is covered by digest.
type scanFrom struct {
	number int64
	hash   string // signature of that document
	digest string // hex, chained over the documents up to it
}

type documentScan struct {
	end      scanFrom
	mark     scanFrom // the place asked for; number 0 when the series does not reach it
	annulled []int64
	problem  string
	firstBad int64
	bad      int
}

func (s *documentScan) report(problem string, number int64) {
	s.bad++
	if s.problem == "" || number < s.firstBad {
		s.problem, s.firstBad = problem, number
	}
}

// signedDocuments reads what must never change once a document is issued. What the program itself changes
// later is left out: status, print status and the totals of notes and receipts.
const signedDocuments = `SELECT i.sequence_number, i.invoice_no, i.invoice_date, i.system_entry_date, i.gross_total,
	i.previous_hash, i.hash, i.signing_key_version, i.document_status = 'A',
	json_array(i.id, i.document_type, i.atcud, i.qr_content, i.net_total, i.tax_payable, i.customer_id, i.source_id,
		i.software_certificate_number, i.supply_date, i.valid_until, i.movement_start_at, i.at_transport_doc_code,
		i.recipient_is_vat_payer, i.movement_purpose, i.ship_from_detail, i.ship_from_city, i.ship_from_postal_code,
		i.ship_from_country, i.ship_to_detail, i.ship_to_city, i.ship_to_postal_code, i.ship_to_country,
		i.replaces_invoice_id, i.previous_consulta_id, i.recovered_source, i.recovered_series, i.recovered_number),
	COALESCE((SELECT json_array(c.customer_tax_id, c.company_name, c.address_detail, c.city, c.postal_code, c.country,
		c.account_id, c.self_billing_indicator) FROM invoice_customer_snapshots c WHERE c.invoice_id = i.id), ''),
	(SELECT json_group_array(json_array(l.line_number, l.product_code, l.product_description, l.quantity, l.unit_of_measure,
		l.unit_price_gross, l.line_before_discount, l.discount_amount, l.unit_price_net, l.line_gross, l.line_net, l.line_tax,
		l.vat_rate, l.tax_type, l.tax_country_region, l.tax_code, l.tax_exemption_code, l.tax_exemption_reason, l.product_type,
		(SELECT json_array(r.original_invoice_no, r.original_line_number, r.reason) FROM invoice_line_references r WHERE r.credit_line_id = l.id)))
		FROM (SELECT * FROM invoice_lines WHERE invoice_id = i.id ORDER BY line_number) l),
	(SELECT json_group_array(json_array(p.method, p.amount, p.paid_at))
		FROM (SELECT * FROM invoice_payments WHERE invoice_id = i.id ORDER BY id) p),
	COALESCE(NULLIF((SELECT json_group_array(json_array(r.paid_invoice_no, r.amount))
		FROM (SELECT * FROM invoice_receipt_references WHERE receipt_invoice_id = i.id ORDER BY line_number) r), '[]'),
		(SELECT json_array(r.credited_invoice_id) FROM invoice_correction_references r WHERE r.sale_invoice_id = i.id), '')
	FROM invoices i WHERE i.series_id = ? AND i.sequence_number > ? ORDER BY i.sequence_number`

// scanDocuments walks a series in order after from. keys nil skips the signatures.
func (d *DB) scanDocuments(seriesID string, from scanFrom, mark int64, keys map[int]*rsa.PublicKey) (*documentScan, error) {
	res := &documentScan{end: from}
	if mark > 0 && mark == from.number {
		res.mark = from
	}
	sigs := newSignatureChecks(keys)
	defer sigs.wait()
	rows, err := d.SQL.Query(signedDocuments, seriesID, from.number)
	if err != nil {
		return nil, fmt.Errorf("store: read documents: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			number                           int64
			no, day, entry, gross, prev, sum string
			keyVersion                       int
			annulled                         bool
			head, customer, lines, pays, rcp sql.RawBytes
		)
		if err := rows.Scan(&number, &no, &day, &entry, &gross, &prev, &sum, &keyVersion, &annulled,
			&head, &customer, &lines, &pays, &rcp); err != nil {
			return nil, fmt.Errorf("store: read documents: %w", err)
		}
		switch {
		case number != res.end.number+1:
			res.report(ProblemNumbering, number)
		case prev != res.end.hash:
			res.report(ProblemChain, number)
		}
		sigs.add(number, keyVersion, compliance.BuildSignPayload(day, entry, no, gross, prev), sum)
		h := sha256.New()
		for _, part := range [][]byte{[]byte(res.end.digest), []byte(no), []byte(day), []byte(entry), []byte(gross), []byte(prev), []byte(sum),
			head, customer, lines, pays, rcp} {
			fmt.Fprintf(h, "%d:", len(part))
			h.Write(part)
		}
		res.end = scanFrom{number: number, hash: sum, digest: hex.EncodeToString(h.Sum(nil))}
		if number == mark {
			res.mark = res.end
		}
		if annulled {
			res.annulled = append(res.annulled, number)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read documents: %w", err)
	}
	for _, number := range sigs.wait() {
		res.report(ProblemSignature, number)
	}
	return res, nil
}

// signatureChecks verifies signatures on all processors while the documents are read.
type signatureChecks struct {
	keys map[int]*rsa.PublicKey
	jobs chan signatureJob
	wg   sync.WaitGroup
	once sync.Once
	mu   sync.Mutex
	bad  []int64
}

type signatureJob struct {
	number     int64
	keyVersion int
	payload    string
	signature  string
}

func newSignatureChecks(keys map[int]*rsa.PublicKey) *signatureChecks {
	c := &signatureChecks{keys: keys}
	if keys == nil {
		return c
	}
	c.jobs = make(chan signatureJob, 256)
	for range runtime.NumCPU() {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			for j := range c.jobs {
				if !signatureFits(c.keys[j.keyVersion], j.payload, j.signature) {
					c.mu.Lock()
					c.bad = append(c.bad, j.number)
					c.mu.Unlock()
				}
			}
		}()
	}
	return c
}

func (c *signatureChecks) add(number int64, keyVersion int, payload, signature string) {
	if c.jobs != nil {
		c.jobs <- signatureJob{number, keyVersion, payload, signature}
	}
}

// wait ends the checks and returns the numbers that failed.
func (c *signatureChecks) wait() []int64 {
	if c.jobs != nil {
		c.once.Do(func() { close(c.jobs) })
		c.wg.Wait()
	}
	return c.bad
}

func signatureFits(key *rsa.PublicKey, payload, signature string) bool {
	raw, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || key == nil {
		return false
	}
	sum := sha1.Sum([]byte(payload))
	return rsa.VerifyPKCS1v15(key, crypto.SHA1, sum[:], raw) == nil
}

func (d *DB) setSeriesStatus(seriesID, status string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.SQL.Exec(`UPDATE series SET status = ?, updated_at = ? WHERE id = ?`, status, now, seriesID)
	return err
}
