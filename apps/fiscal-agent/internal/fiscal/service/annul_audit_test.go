package service_test

import (
	"context"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

// Annulling a PF, CM, GR or GT leaves one line in the operation log: who, which number, why.
// Asking again, as a retry or as a new request, adds none.
func TestAnnulledDocumentIsLoggedOnce(t *testing.T) {
	svc, db, _ := transportFixture(t)
	for _, typ := range []string{"PF", "CM", "GT"} {
		if err := db.UpsertActiveSeries("store-demo-001", typ, typ+"2026LOG01", typ+"VAL1234", 2026); err != nil {
			t.Fatal(err)
		}
	}
	ctx, gr := context.Background(), grRequest("log-1")
	cases := map[string]struct {
		issue func() (*domain.IssueResult, error)
		annul func(requestID, id string) (*domain.IssueResult, error)
	}{
		"PF": {func() (*domain.IssueResult, error) {
			return svc.IssueProforma(ctx, domain.ProformaRequest{RequestID: "pf", OperatorID: gr.OperatorID, StationID: "st-uat",
				FiscalTerminalID: gr.FiscalTerminalID, FiscalTerminalLabel: gr.FiscalTerminalLabel, Snapshot: gr.Snapshot})
		}, func(r, id string) (*domain.IssueResult, error) {
			return svc.AnnulProforma(ctx, domain.AnnulWorkingDocRequest{RequestID: r, DocumentID: id, OperatorID: gr.OperatorID, Reason: "Engano"})
		}},
		"CM": {func() (*domain.IssueResult, error) {
			return svc.IssueConsultaMesa(ctx, domain.ConsultaRequest{RequestID: "cm", OperatorID: gr.OperatorID, StationID: "st-uat",
				FiscalTerminalID: gr.FiscalTerminalID, FiscalTerminalLabel: gr.FiscalTerminalLabel, Snapshot: gr.Snapshot})
		}, func(r, id string) (*domain.IssueResult, error) {
			return svc.AnnulConsultaMesa(ctx, domain.AnnulWorkingDocRequest{RequestID: r, DocumentID: id, OperatorID: gr.OperatorID, Reason: "Engano"})
		}},
		"GR": {func() (*domain.IssueResult, error) {
			return svc.IssueDeliveryNote(ctx, gr)
		}, func(r, id string) (*domain.IssueResult, error) {
			return svc.AnnulDeliveryNote(ctx, domain.AnnulDeliveryNoteRequest{RequestID: r, DocumentID: id, OperatorID: gr.OperatorID, Reason: "Engano"})
		}},
		"GT": {func() (*domain.IssueResult, error) {
			return svc.IssueTransportNote(ctx, domain.TransportNoteRequest{RequestID: "gt", OperatorID: gr.OperatorID, FiscalTerminalID: gr.FiscalTerminalID, FiscalTerminalLabel: gr.FiscalTerminalLabel,
				Snapshot: gr.Snapshot, MovementPurpose: "customer", MovementStartAt: gr.MovementStartAt, RecipientIsVATPayer: true})
		}, func(r, id string) (*domain.IssueResult, error) {
			return svc.AnnulTransportNote(ctx, domain.AnnulTransportNoteRequest{RequestID: r, DocumentID: id, OperatorID: gr.OperatorID, Reason: "Engano"})
		}},
	}
	for typ, c := range cases {
		t.Run(typ, func(t *testing.T) {
			doc, err := c.issue()
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range []string{"annul-" + typ, "annul-" + typ, "again-" + typ} {
				if _, err := c.annul(r, doc.DocumentID); err != nil {
					t.Fatal(err)
				}
			}
			got := queryText(t, db, `SELECT count(*) || '|' || min(operator_id) || '|' || min(json_extract(detail_json, '$.invoice_no')) || '|' || min(json_extract(detail_json, '$.reason'))
				FROM audit_log WHERE action = 'DOCUMENT_ANNUL' AND entity_id = ?`, doc.DocumentID)
			mustEqual(t, "log", got, "1|"+gr.OperatorID+"|"+doc.InvoiceNo+"|Engano")
		})
	}
}
