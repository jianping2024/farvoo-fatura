package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/at"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/service"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

// atSite answers with fail while it is set and keeps every document it was sent.
type atSite struct {
	fail error
	sent []at.TransportDocument
}

func (a *atSite) RegisterDocument(_ context.Context, doc at.TransportDocument) (*at.TransportResult, error) {
	a.sent = append(a.sent, doc)
	if a.fail != nil {
		return nil, a.fail
	}
	return atTakes(doc, "7788"+doc.ATCUD[strings.LastIndex(doc.ATCUD, "-")+1:])
}

func (a *atSite) statuses() string {
	var out []string
	for _, d := range a.sent {
		out = append(out, d.MovementStatus)
	}
	return strings.Join(out, " ")
}

var (
	atDown = &at.TransportError{Kind: at.ErrTransportUnavailable, Message: "dial tcp: no route to host"}
	atHas  = &at.TransportError{Kind: at.ErrTransportRejected, Code: "-3", Message: "-3 Já foi inserido", Hint: at.HintNumberTaken}
	atNo   = &at.TransportError{Kind: at.ErrTransportRejected, Code: "-1", Message: "-1 O NIF do destinatário não é válido"}
)

type movements struct {
	*testing.T
	svc *service.FiscalService
	db  *store.DB
	at  *atSite
}

func newMovements(t *testing.T, fail error) *movements {
	t.Helper()
	svc, db, _ := transportFixture(t)
	if err := db.UpsertActiveSeries("store-demo-001", "GT", "GT2026T02", "AAJFJB8H9C", 2026); err != nil {
		t.Fatal(err)
	}
	m := &movements{t, svc, db, &atSite{fail: fail}}
	svc.SetTransportClient(m.at)
	return m
}

func (m *movements) issue(docType, id string) *domain.IssueResult {
	m.Helper()
	gr := grRequest(id)
	var res *domain.IssueResult
	var err error
	if docType == "GR" {
		res, err = m.svc.IssueDeliveryNote(context.Background(), gr)
	} else {
		res, err = m.svc.IssueTransportNote(context.Background(), domain.TransportNoteRequest{
			StoreID: gr.StoreID, RequestID: id, OperatorID: gr.OperatorID,
			FiscalTerminalID: gr.FiscalTerminalID, FiscalTerminalLabel: gr.FiscalTerminalLabel, Snapshot: gr.Snapshot,
			MovementPurpose: domain.MovementPurposeCustomer, MovementStartAt: gr.MovementStartAt, RecipientIsVATPayer: true,
		})
	}
	if err != nil {
		m.Fatal(err)
	}
	return res
}

func (m *movements) annul(docType, docID, requestID string, notAtAT bool) (*domain.IssueResult, error) {
	if docType == "GR" {
		return m.svc.AnnulDeliveryNote(context.Background(), domain.AnnulDeliveryNoteRequest{
			RequestID: requestID, DocumentID: docID, OperatorID: "op-demo-cashier", Reason: "Engano", NotAtAT: notAtAT})
	}
	return m.svc.AnnulTransportNote(context.Background(), domain.AnnulTransportNoteRequest{
		RequestID: requestID, DocumentID: docID, OperatorID: "op-demo-cashier", Reason: "Engano", NotAtAT: notAtAT})
}

func (m *movements) round() { m.svc.ReportOpenMovements(context.Background()) }

// is checks document status, what is open at AT, the stored code and the state of the original on paper.
func (m *movements) is(what, docID, want string) {
	m.Helper()
	d, err := m.svc.GetInvoiceDetail(docID)
	if err != nil {
		m.Fatal(err)
	}
	job := queryText(m.T, m.db, `SELECT job_status || '/' || IFNULL(json_extract(payload_json, '$.transport.at_doc_code_id'), '') FROM local_print_jobs WHERE invoice_id = ?`, docID)
	mustEqual(m.T, what, strings.Join([]string{string(d.DocumentStatus), "at:" + d.ATStatus, "code:" + d.ATDocCodeID, "print:" + job}, " "), want)
}

func (m *movements) start(docID, at string) {
	m.Helper()
	if _, err := m.db.SQL.Exec(`UPDATE invoices SET movement_start_at = ? WHERE id = ?`, at, docID); err != nil {
		m.Fatal(err)
	}
}

const longAgo = "2026-01-02T10:00:00"

func eachTransportType(t *testing.T, fail error, run func(m *movements, docType string)) {
	for _, docType := range []string{"GR", "GT"} {
		t.Run(docType, func(t *testing.T) { run(newMovements(t, fail), docType) })
	}
}

// Without a connection the document is saved, holds its paper back and does not stop the next one; both
// reach AT later with the number, ATCUD and day they were signed with.
func TestTransport_OfflineIsReportedLater(t *testing.T) {
	eachTransportType(t, atDown, func(m *movements, docType string) {
		one, two := m.issue(docType, "one"), m.issue(docType, "two")
		mustEqual(m.T, "open", one.ATStatus+" "+two.ATStatus, "pending pending")
		if !strings.HasSuffix(one.InvoiceNo, "/1") || !strings.HasSuffix(two.InvoiceNo, "/2") {
			m.Fatalf("numbers %s %s", one.InvoiceNo, two.InvoiceNo)
		}
		m.is("offline", one.DocumentID, "N at:pending code: print:HELD/")
		if _, _, _, err := m.db.ClaimNextPrintJob(); !errors.Is(err, store.ErrNotFound) {
			m.Fatalf("printed without AT's code: %v", err)
		}
		_, err := m.svc.ReprintDocument(context.Background(), one.DocumentID, "op-demo-cashier", "")
		wantCode(m.T, err, service.ErrCodeReprintNotAllowed)
		if again, err := m.svc.RetryMovement(context.Background(), "", one.DocumentID); err != nil || again.ATStatus != domain.ATStatusPending {
			m.Fatalf("%+v %v", again, err)
		}
		m.is("still offline", one.DocumentID, "N at:pending code: print:HELD/")

		m.at.fail, m.at.sent = nil, nil
		m.round()
		m.is("first", one.DocumentID, "N at: code:77881 print:PENDING/77881")
		m.is("second", two.DocumentID, "N at: code:77882 print:PENDING/77882")
		for i, res := range []*domain.IssueResult{one, two} {
			d := m.at.sent[i]
			if d.DocumentNumber != res.InvoiceNo || d.ATCUD != res.ATCUD || d.MovementStatus != "N" ||
				d.MovementDate != queryText(m.T, m.db, `SELECT invoice_date FROM invoices WHERE id = ?`, res.DocumentID) {
				m.Fatalf("sent %+v for %+v", d, res)
			}
		}
		m.round()
		mustEqual(m.T, "sent once more", m.at.statuses(), "N N")
		if _, err := m.svc.ReprintDocument(context.Background(), one.DocumentID, "op-demo-cashier", ""); err != nil {
			m.Fatal(err)
		}
	})
}

// The order sent again (its answer was lost) is the same document and is reported again.
func TestTransport_IssueRetriedReportsAgain(t *testing.T) {
	m := newMovements(t, atDown)
	req := grRequest("again")
	first, err := m.svc.IssueDeliveryNote(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	m.at.fail = nil
	again, err := m.svc.IssueDeliveryNote(context.Background(), req)
	if err != nil || !again.IdempotentHit || again.DocumentID != first.DocumentID || again.ATStatus != "" {
		t.Fatalf("%+v %v", again, err)
	}
}

// AT already has the number: it is not sent again, and the code found on AT's site completes it.
func TestTransport_NumberTakenTakesTheCodeByHand(t *testing.T) {
	eachTransportType(t, atHas, func(m *movements, docType string) {
		m.at.fail = atDown
		res := m.issue(docType, "taken")
		m.at.fail, m.at.sent = atHas, nil
		res, err := m.svc.RetryMovement(context.Background(), "", res.DocumentID)
		if err != nil || res.ATStatus != domain.ATStatusNumberTaken {
			m.Fatalf("%+v %v", res, err)
		}
		m.round()
		mustEqual(m.T, "sent", m.at.statuses(), "N")
		for _, bad := range []string{"", " ", "12 34", "é1"} {
			_, err := m.svc.EnterMovementCode("", res.DocumentID, "op-demo-cashier", bad)
			wantCode(m.T, err, service.ErrCodeATDocCodeInvalid)
		}
		if _, err := m.svc.EnterMovementCode("", res.DocumentID, "op-demo-cashier", " 1108714649 "); err != nil {
			m.Fatal(err)
		}
		m.is("completed", res.DocumentID, "N at: code:1108714649 print:PENDING/1108714649")
		_, err = m.svc.EnterMovementCode("", res.DocumentID, "op-demo-cashier", "999")
		wantCode(m.T, err, service.ErrCodeMovementNotOpen)
		mustEqual(m.T, "audit", queryText(m.T, m.db, `SELECT operator_id FROM audit_log WHERE action = 'AT_CODE_ENTERED'`), "op-demo-cashier")
	})
}

// AT has the document but its code is not known here: it is not annulled, whatever the user says, until the
// code is entered.
func TestTransport_NumberTakenIsAnnulledWithItsCode(t *testing.T) {
	eachTransportType(t, atDown, func(m *movements, docType string) {
		res := m.issue(docType, "taken")
		m.at.fail = atHas
		_, err := m.annul(docType, res.DocumentID, "a-1", true)
		wantCode(m.T, err, service.ErrCodeATNumberTaken)
		m.start(res.DocumentID, longAgo)
		_, err = m.annul(docType, res.DocumentID, "a-2", true)
		wantCode(m.T, err, service.ErrCodeATNumberTaken)
		m.is("AT has it", res.DocumentID, "N at:number_taken code: print:HELD/")

		m.start(res.DocumentID, time.Now().Add(24*time.Hour).Format("2006-01-02T15:04:05"))
		m.at.fail, m.at.sent = nil, nil
		if _, err := m.svc.EnterMovementCode("", res.DocumentID, "op-demo-cashier", "77881"); err != nil {
			m.Fatal(err)
		}
		if _, err := m.annul(docType, res.DocumentID, "a-3", false); err != nil {
			m.Fatal(err)
		}
		m.is("annulled", res.DocumentID, "A at: code:77881 print:FAILED/77881")
		mustEqual(m.T, "sent", m.at.statuses()+" "+m.at.sent[0].ATDocCodeID, "A 77881")
	})
}

// Refused: AT does not have it, so it is annulled without asking AT, and never printed.
func TestTransport_RejectedIsAnnulledHere(t *testing.T) {
	eachTransportType(t, atNo, func(m *movements, docType string) {
		res := m.issue(docType, "refused")
		mustEqual(m.T, "answer", res.ATStatus+": "+res.ATMessage, "rejected: "+atNo.Message)
		m.round()
		m.start(res.DocumentID, longAgo) // no deadline for it
		if _, err := m.annul(docType, res.DocumentID, "a-1", false); err != nil {
			m.Fatal(err)
		}
		m.is("annulled", res.DocumentID, "A at: code: print:FAILED/")
		mustEqual(m.T, "sent", m.at.statuses(), "N")
		m.at.fail = nil
		if next := m.issue(docType, "corrected"); !strings.HasSuffix(next.InvoiceNo, "/2") || next.ATStatus != "" {
			m.Fatalf("%+v", next)
		}
	})
}

// Too late to report: nothing is sent by itself, and only AT or its site tells whether it has the document.
func TestTransport_StartPassedUnconfirmed(t *testing.T) {
	const open = "N at:start_past code: print:HELD/"
	eachTransportType(t, atDown, func(m *movements, docType string) {
		res := m.issue(docType, "late")
		m.start(res.DocumentID, longAgo)
		m.at.fail, m.at.sent = atNo, nil
		m.round()
		_, err := m.svc.RetryMovement(context.Background(), "", res.DocumentID)
		wantCode(m.T, err, service.ErrCodeMovementStartPast)
		mustEqual(m.T, "sent", m.at.statuses(), "")
		m.is("late", res.DocumentID, open)

		_, err = m.annul(docType, res.DocumentID, "a-1", false)
		wantCode(m.T, err, service.ErrCodeATAnnulUnclear)
		m.is("unclear", res.DocumentID, open)

		m.at.fail = &at.TransportError{Kind: at.ErrTransportRejected, Code: "-13", Message: "já decorreu", Hint: at.HintStartedAtAT}
		_, err = m.annul(docType, res.DocumentID, "a-2", true) // whatever the user says: AT has it
		wantCode(m.T, err, service.ErrCodeATNumberTaken)
		m.is("AT has it", res.DocumentID, "N at:number_taken code: print:HELD/")

		m.at.fail = atNo
		if _, err = m.annul(docType, res.DocumentID, "a-3", true); err != nil {
			m.Fatal(err)
		}
		m.is("looked up", res.DocumentID, "A at: code: print:FAILED/")
		mustEqual(m.T, "sent", m.at.statuses(), "A A A")
	})
}

// An annulment asked for without a connection is carried out later; until then the document stands, and it
// cannot be invoiced.
func TestTransport_AnnulledOffline(t *testing.T) {
	eachTransportType(t, nil, func(m *movements, docType string) {
		res := m.issue(docType, "sent")
		m.at.fail = atDown
		got, err := m.annul(docType, res.DocumentID, "a-1", false)
		if err != nil || got.ATStatus != domain.ATStatusAnnulPending || got.DocumentStatus != domain.WorkStatusNormal {
			m.Fatalf("%+v %v", got, err)
		}
		if list, err := m.db.ListLinkableDeliveryNotes("store-demo-001", "509442013"); err != nil || len(list) != 0 {
			m.Fatalf("offered for an invoice: %+v %v", list, err)
		}
		m.at.fail, m.at.sent = nil, nil
		m.round()
		m.is("annulled", res.DocumentID, "A at: code:77881 print:FAILED/77881")
		mustEqual(m.T, "sent", m.at.statuses(), "A")
		mustEqual(m.T, "who and why", queryText(m.T, m.db, `SELECT status_source_id || ' ' || status_reason FROM invoices WHERE id = ?`, res.DocumentID), "op-demo-cashier Engano")
		again, err := m.annul(docType, res.DocumentID, "a-1", false)
		if err != nil || !again.IdempotentHit {
			m.Fatalf("%+v %v", again, err)
		}
	})
}

// AT confirmed the document and its start passed before the annulment got through: it stays valid.
func TestTransport_AnnulledOfflineTooLate(t *testing.T) {
	m := newMovements(t, nil)
	res := m.issue("GR", "sent")
	m.at.fail = atDown
	if _, err := m.annul("GR", res.DocumentID, "a-1", false); err != nil {
		t.Fatal(err)
	}
	m.start(res.DocumentID, longAgo)
	m.at.fail, m.at.sent = nil, nil
	m.round()
	m.is("stands", res.DocumentID, "N at: code:77881 print:PENDING/77881")
	mustEqual(t, "sent", m.at.statuses(), "")
	d, err := m.svc.GetInvoiceDetail(res.DocumentID)
	if err != nil || d.ATMessage != service.ErrCodeMovementStartPast {
		t.Fatalf("%+v %v", d, err)
	}
}

// Neither the document nor its annulment had reached AT: it is reported first, then annulled, and no paper
// comes out in between.
func TestTransport_UnconfirmedAnnulledOffline(t *testing.T) {
	eachTransportType(t, atDown, func(m *movements, docType string) {
		res := m.issue(docType, "both")
		if _, err := m.annul(docType, res.DocumentID, "a-1", false); err != nil {
			m.Fatal(err)
		}
		m.is("waiting", res.DocumentID, "N at:annul_pending code: print:HELD/")
		m.at.fail, m.at.sent = nil, nil
		m.round()
		mustEqual(m.T, "sent", m.at.statuses(), "N A")
		m.is("annulled", res.DocumentID, "A at: code:77881 print:FAILED/77881")
	})
}

// AT takes nothing more for a closed series.
func TestTransport_SeriesWithOpenDocumentStaysOpen(t *testing.T) {
	m := newMovements(t, atDown)
	res := m.issue("GR", "open")
	if err := m.db.SetOperatorPIN("store-demo-001", "op-demo-cashier", demoPIN, false); err != nil {
		t.Fatal(err)
	}
	closing := func() error {
		_, err := m.svc.CloseSeries(context.Background(), service.SeriesCloseRequest{SeriesCode: "GR2026T02", OperatorID: "op-demo-cashier", PIN: demoPIN, Reason: "Fim"})
		return err
	}
	wantCode(t, closing(), refusal.SeriesOpenAtAT)
	m.at.fail = nil
	m.round()
	m.is("confirmed", res.DocumentID, "N at: code:77881 print:PENDING/77881")
	if err := closing(); err != nil {
		t.Fatal(err)
	}
}

// A code that arrives later is no alteration of an issued document.
func TestTransport_LateCodeIsNoAlteration(t *testing.T) {
	p := newPC(t, 1)
	if err := p.db.UpsertActiveSeries(demoStore, "GR", "GR2026T02", "AAJFJB8H8B", 2026); err != nil {
		t.Fatal(err)
	}
	site := &atSite{fail: atDown}
	p.svc.SetTransportClient(site)
	in := manualTransportInput("gr", "GR", "Maria Costa")
	res, err := p.svc.IssueManualDeliveryNote(context.Background(), in, "op-demo-cashier", "", domain.LoopbackFiscalTerminalID, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	p.stop()
	p.start()
	site.fail = nil
	p.svc.SetTransportClient(site)
	p.svc.ReportOpenMovements(context.Background())
	mustEqual(t, "code", queryText(t, p.db, `SELECT at_state || ' ' || at_transport_doc_code FROM invoices WHERE id = ?`, res.DocumentID), "CONFIRMED 77881")
	_ = p.db.Close() // power cut: the last checkpoint still has the document without its code
	p.start()
	mustEqual(t, "events", p.kinds(), "")
	p.issue(1)
}

// One document waiting for AT's answer does not keep others from being issued.
func TestTransport_SlowATDoesNotBlockOthers(t *testing.T) {
	m := newMovements(t, nil)
	waiting, release := make(chan struct{}), make(chan struct{})
	first := true
	slow := &captureTransport{}
	slow.before = func() {
		if first {
			first = false
			close(waiting)
			<-release
		}
	}
	m.svc.SetTransportClient(slow)
	done := make(chan error, 1)
	go func() {
		_, err := m.svc.IssueDeliveryNote(context.Background(), grRequest("slow"))
		done <- err
	}()
	<-waiting
	quick := make(chan error, 1)
	go func() {
		_, err := issueOrder(m.svc, manualTransportInput("quick", "GR", "Maria Costa"))
		quick <- err
	}()
	select {
	case err := <-quick:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the second document waited for the first")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
