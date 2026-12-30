package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/store"
)

func handleListFiscalDocuments(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	page := 1
	if q := r.URL.Query().Get("page"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			page = n
		}
	}
	pageSize := 10
	if q := r.URL.Query().Get("page_size"); q != "" {
		if n, err := strconv.Atoi(q); err == nil {
			pageSize = n
		}
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from != "" && !validDateYMD(from) {
		writeErr(w, http.StatusBadRequest, "invalid_from", "from must be YYYY-MM-DD")
		return
	}
	if to != "" && !validDateYMD(to) {
		writeErr(w, http.StatusBadRequest, "invalid_to", "to must be YYYY-MM-DD")
		return
	}
	docTypeRaw := strings.TrimSpace(r.URL.Query().Get("document_type"))
	var docType string
	if docTypeRaw != "" {
		parsed, err := domain.ParseInvoiceListDocumentType(docTypeRaw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_document_type", err.Error())
			return
		}
		docType = string(parsed)
	}
	result, err := deps.Fiscal.ListInvoices(store.InvoiceListQuery{
		Page:         page,
		PageSize:     pageSize,
		From:         from,
		To:           to,
		Q:            strings.TrimSpace(r.URL.Query().Get("q")),
		DocumentType: docType,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	invoices := result.Items
	if invoices == nil {
		invoices = []store.InvoiceListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invoices":        invoices,
		"page":            result.Page,
		"page_size":       result.PageSize,
		"total":           result.Total,
		"gross_total_sum": result.GrossTotalSum,
		"from":            from,
		"to":              to,
		"q":               strings.TrimSpace(r.URL.Query().Get("q")),
		"document_type":   docType,
	})
}

// handleListLinkableDeliveryNotes serves the GRs an FT may link (delivery_note_ids candidates).
func handleListLinkableDeliveryNotes(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	items, err := deps.Fiscal.ListLinkableDeliveryNotes(r.URL.Query().Get("customer_nif"))
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"delivery_notes": items})
}

func validDateYMD(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func handleGetFiscalDocument(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	detail, err := deps.Fiscal.GetInvoiceDetail(r.PathValue("documentId"))
	if err != nil {
		writeCoded(w, err)
		return
	}
	out := map[string]any{
		"document_id":        detail.DocumentID,
		"invoice_no":         detail.InvoiceNo,
		"atcud":              detail.ATCUD,
		"document_type":      detail.DocumentType,
		"document_status":    detail.DocumentStatus,
		"print_status":       detail.PrintStatus,
		"print_job_id":       detail.PrintJobID,
		"gross_total":        detail.GrossTotal,
		"net_total":          detail.NetTotal,
		"tax_payable":        detail.TaxPayable,
		"source_sale_id":     detail.SourceSaleID,
		"table_display_name": detail.TableDisplayName,
		"payment_method":     detail.PaymentMethod,
		"invoice_date":       detail.InvoiceDate,
		"system_entry_date":  detail.SystemEntryDate,
		"previous_hash":      detail.PreviousHash,
		"customer_tax_id":    detail.CustomerTaxID,
		"customer_name":      detail.CustomerName,
		"issued_at":          detail.IssuedAt.UTC().Format(time.RFC3339),
		"hash":               detail.Hash,
	}
	if detail.RecoveredFrom != "" {
		out["recovered_from"] = detail.RecoveredFrom
		out["issued_at"], out["recovered_at"] = detail.InvoiceDate, out["issued_at"]
	}
	if store.IsCreditableOriginalDocumentType(detail.DocumentType) {
		if detail.CreditedGrossTotal != "" {
			out["credited_gross_total"] = detail.CreditedGrossTotal
			out["remaining_gross_total"] = detail.RemainingGrossTotal
		}
		if len(detail.Lines) > 0 {
			out["lines"] = detail.Lines
		}
		if detail.DebitedGrossTotal != "" {
			out["debited_gross_total"] = detail.DebitedGrossTotal
		}
		if len(detail.DebitLines) > 0 {
			out["debit_lines"] = detail.DebitLines
		}
	}
	if detail.OriginalInvoiceID != "" {
		out["original_invoice_id"] = detail.OriginalInvoiceID
		out["original_invoice_no"] = detail.OriginalInvoiceNo
		out["credit_reason"] = detail.CreditReason
	}
	if detail.RemainingReceivableTotal != "" {
		out["received_gross_total"] = detail.ReceivedGrossTotal
		out["settled_at_issue_total"] = detail.SettledAtIssueTotal
		out["remaining_receivable_total"] = detail.RemainingReceivableTotal
		out["receivable_documents"] = detail.ReceivableDocuments
	}
	if len(detail.PaidDocuments) > 0 {
		out["paid_documents"] = detail.PaidDocuments
	}
	if len(detail.SourceInvoiceNos) > 0 {
		out["source_invoice_nos"] = detail.SourceInvoiceNos
	}
	if detail.DocumentType == domain.DocumentPF || detail.DocumentType == domain.DocumentCM {
		out["source_system"] = detail.SourceSystem
		if detail.PreviousConsultaNo != "" {
			out["previous_consulta_invoice_no"] = detail.PreviousConsultaNo
		}
		out["work_status"] = detail.DocumentStatus
		if detail.ValidUntil != "" {
			out["valid_until"] = detail.ValidUntil
		}
		if detail.StatusReason != "" {
			out["status_reason"] = detail.StatusReason
		}
		if detail.StatusChangedAt != "" {
			out["status_changed_at"] = detail.StatusChangedAt
		}
		if len(detail.LinkedSaleInvoiceNos) > 0 {
			out["linked_sale_invoice_nos"] = detail.LinkedSaleInvoiceNos
		}
		if len(detail.Lines) > 0 {
			out["lines"] = detail.Lines
		}
	}
	if detail.InvoicedGrossTotal != "" { // PF, CM, GR
		out["invoiced_gross_total"] = detail.InvoicedGrossTotal
		out["remaining_to_invoice"] = detail.RemainingToInvoice
	}
	if detail.DocumentType == domain.DocumentGR || detail.DocumentType == domain.DocumentGT {
		out["movement_status"] = detail.DocumentStatus
		if detail.ShipFrom != nil {
			out["ship_from"] = detail.ShipFrom
		}
		if detail.ShipTo != nil {
			out["ship_to"] = detail.ShipTo
		}
		if detail.MovementStartAt != "" {
			out["movement_start_at"] = detail.MovementStartAt
		}
		if detail.ATDocCodeID != "" {
			out["at_doc_code_id"] = detail.ATDocCodeID
		}
		out["at_status"], out["at_message"] = detail.ATStatus, detail.ATMessage
		if detail.RecipientIsVATPayer != nil {
			out["recipient_is_vat_payer"] = *detail.RecipientIsVATPayer
		}
		if detail.MovementPurpose != "" {
			out["movement_purpose"] = detail.MovementPurpose
		}
		if detail.StatusReason != "" {
			out["status_reason"] = detail.StatusReason
		}
		if detail.StatusChangedAt != "" {
			out["status_changed_at"] = detail.StatusChangedAt
		}
		if len(detail.LinkedSaleInvoiceNos) > 0 {
			out["linked_sale_invoice_nos"] = detail.LinkedSaleInvoiceNos
		}
		if len(detail.Lines) > 0 {
			out["lines"] = detail.Lines
		}
	}
	if domain.IsAnnullableIssuedType(detail.DocumentType) {
		out["can_annul"] = detail.CanAnnul
		out["annul_blocked_by_note"] = detail.AnnulBlockedByNote
		if len(detail.AnnulBlockedByReceipts) > 0 {
			out["annul_blocked_by_receipts"] = detail.AnnulBlockedByReceipts
		}
		out["status_reason"] = detail.StatusReason
		out["status_changed_at"] = detail.StatusChangedAt
		out["replaces_invoice_no"] = detail.ReplacesInvoiceNo
		out["replaced_by_invoice_no"] = detail.ReplacedByNo
		out["supply_date"] = detail.SupplyDate
		if detail.CorrectsInvoiceNo != "" {
			out["corrects_invoice_no"] = detail.CorrectsInvoiceNo
		}
		if len(detail.LinkedSaleInvoiceNos) > 0 {
			out["linked_sale_invoice_nos"] = detail.LinkedSaleInvoiceNos
		}
		if len(detail.SourceDeliveryNotes) > 0 {
			out["source_delivery_notes"] = detail.SourceDeliveryNotes
		}
		out["saft_exported"] = detail.SAFTExported
	}
	if detail.Customer != nil {
		out["customer"] = detail.Customer
		out["buyer_details_missing"] = detail.BuyerDetailsMissing
		out["buyer_is_business"] = detail.BuyerIsBusiness
	}
	if len(detail.ItemLines) > 0 {
		out["item_lines"] = detail.ItemLines
	}
	if detail.CanIssueSaleFrom {
		out["can_issue_sale_from"] = true
	}
	writeJSON(w, http.StatusOK, out)
}

func handleReprint(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	documentID := r.PathValue("documentId")
	var body struct {
		OperatorID string `json:"operator_id"`
		StationID  string `json:"station_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	res, err := deps.Fiscal.ReprintDocument(r.Context(), documentID, body.OperatorID, body.StationID)
	if err != nil {
		writeCoded(w, err)
		return
	}
	job, _ := deps.Fiscal.GetPrintJob(res.PrintJobID)
	out := map[string]any{
		"document_id":   res.InvoiceID,
		"print_job_id":  res.PrintJobID,
		"print_status":  res.PrintStatus,
		"print_purpose": "REPRINT",
	}
	if job != nil {
		out["job_status"] = job.JobStatus
		out["print_purpose"] = job.PrintPurpose
	}
	writeJSON(w, http.StatusOK, out)
}

func handleCreditNote(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	documentID := r.PathValue("documentId")
	var body struct {
		RequestID  string                     `json:"request_id"`
		OperatorID string                     `json:"operator_id"`
		StationID  string                     `json:"station_id"`
		Reason     string                     `json:"reason"`
		CreditFull *bool                      `json:"credit_full"`
		Lines      []domain.CreditLineRequest `json:"lines"`
		Recovery   *domain.Recovery           `json:"recovery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	creditFull := false
	if body.CreditFull != nil {
		creditFull = *body.CreditFull
	}
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.IssueCreditNote(r.Context(), domain.CreditNoteRequest{
		StoreID:             deps.StoreID,
		RequestID:           body.RequestID,
		OriginalInvoiceID:   documentID,
		OperatorID:          body.OperatorID,
		StationID:           body.StationID,
		FiscalTerminalID:    termID,
		FiscalTerminalLabel: termLabel,
		Reason:              body.Reason,
		CreditFull:          creditFull,
		Lines:               body.Lines,
		Recovery:            body.Recovery,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
	})
}

func handleDebitNote(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	documentID := r.PathValue("documentId")
	var body struct {
		RequestID  string                     `json:"request_id"`
		OperatorID string                     `json:"operator_id"`
		StationID  string                     `json:"station_id"`
		Reason     string                     `json:"reason"`
		DebitFull  *bool                      `json:"debit_full"`
		Lines      []domain.CreditLineRequest `json:"lines"`
		OverOK     bool                       `json:"confirm_over_original"`
		Recovery   *domain.Recovery           `json:"recovery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	debitFull := false
	if body.DebitFull != nil {
		debitFull = *body.DebitFull
	}
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.IssueDebitNote(r.Context(), domain.DebitNoteRequest{
		StoreID:             deps.StoreID,
		RequestID:           body.RequestID,
		OriginalInvoiceID:   documentID,
		OperatorID:          body.OperatorID,
		StationID:           body.StationID,
		FiscalTerminalID:    termID,
		FiscalTerminalLabel: termLabel,
		Reason:              body.Reason,
		DebitFull:           debitFull,
		Lines:               body.Lines,
		ConfirmOverOriginal: body.OverOK,
		Recovery:            body.Recovery,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
	})
}

func handleReceipt(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	documentID := r.PathValue("documentId")
	var body struct {
		RequestID     string           `json:"request_id"`
		OperatorID    string           `json:"operator_id"`
		StationID     string           `json:"station_id"`
		Amount        string           `json:"amount"`
		ReceiveFull   *bool            `json:"receive_full"`
		PaymentMethod string           `json:"payment_method"`
		CashPart      string           `json:"cash_part"`
		Reason        string           `json:"reason"`
		Recovery      *domain.Recovery `json:"recovery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	receiveFull := false
	if body.ReceiveFull != nil {
		receiveFull = *body.ReceiveFull
	}
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.IssueReceipt(r.Context(), domain.ReceiptRequest{
		StoreID:             deps.StoreID,
		RequestID:           body.RequestID,
		OriginalInvoiceID:   documentID,
		OperatorID:          body.OperatorID,
		StationID:           body.StationID,
		FiscalTerminalID:    termID,
		FiscalTerminalLabel: termLabel,
		Amount:              body.Amount,
		ReceiveFull:         receiveFull,
		PaymentMethod:       body.PaymentMethod,
		CashPart:            body.CashPart,
		Reason:              body.Reason,
		Recovery:            body.Recovery,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
	})
}

// handleCorrectSale annuls an invoice with a wrong buyer and issues it again to the right one.
func handleCorrectSale(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		RequestID    string `json:"request_id"`
		StationID    string `json:"station_id"`
		Reason       string `json:"reason"`
		CustomerNIF  string `json:"customer_nif"`
		CustomerName string `json:"customer_name"`
		Address      string `json:"customer_address"`
		City         string `json:"customer_city"`
		PostalCode   string `json:"customer_postal_code"`
		Business     bool   `json:"recipient_is_vat_payer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.CorrectSale(r.Context(), domain.CorrectSaleRequest{
		AnnulRequest: domain.AnnulRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: r.PathValue("documentId"), OperatorID: id, Reason: body.Reason,
		},
		Buyer: domain.Buyer{NIF: body.CustomerNIF, Name: body.CustomerName,
			Address: domain.Address{Detail: body.Address, City: body.City, PostalCode: body.PostalCode}, Business: body.Business},
		StationID:        body.StationID,
		FiscalTerminalID: termID, FiscalTerminalLabel: termLabel,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
	})
}

func handleAnnulDocument(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	documentID := r.PathValue("documentId")
	var body struct {
		RequestID  string `json:"request_id"`
		OperatorID string `json:"operator_id"`
		Reason     string `json:"reason"`
		Recovered  bool   `json:"original_recovered"`
		NotAtAT    bool   `json:"not_at_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	// Dispatch by document_type: FT/FS/FR/NC/ND/RG → AnnulIssued; PF → AnnulProforma; CM → AnnulConsultaMesa; GR → AnnulDeliveryNote; GT → AnnulTransportNote.
	detail, err := deps.Fiscal.GetInvoiceDetail(documentID)
	if err != nil {
		writeCoded(w, err)
		return
	}
	var res *domain.IssueResult
	switch detail.DocumentType {
	case domain.DocumentFT, domain.DocumentFS, domain.DocumentFR, domain.DocumentNC, domain.DocumentND, domain.DocumentRG:
		res, err = deps.Fiscal.AnnulIssued(r.Context(), domain.AnnulRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: documentID,
			OperatorID: body.OperatorID, Reason: body.Reason, OriginalRecovered: body.Recovered,
		})
	case domain.DocumentGR:
		res, err = deps.Fiscal.AnnulDeliveryNote(r.Context(), domain.AnnulDeliveryNoteRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: documentID,
			OperatorID: body.OperatorID, Reason: body.Reason, NotAtAT: body.NotAtAT,
		})
	case domain.DocumentGT:
		res, err = deps.Fiscal.AnnulTransportNote(r.Context(), domain.AnnulTransportNoteRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: documentID,
			OperatorID: body.OperatorID, Reason: body.Reason, NotAtAT: body.NotAtAT,
		})
	case domain.DocumentCM:
		res, err = deps.Fiscal.AnnulConsultaMesa(r.Context(), domain.AnnulWorkingDocRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: documentID,
			OperatorID: body.OperatorID, Reason: body.Reason,
		})
	default:
		res, err = deps.Fiscal.AnnulProforma(r.Context(), domain.AnnulWorkingDocRequest{
			StoreID: deps.StoreID, RequestID: body.RequestID, DocumentID: documentID,
			OperatorID: body.OperatorID, Reason: body.Reason,
		})
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"atcud":           res.ATCUD,
		"document_type":   res.DocumentType,
		"document_status": res.DocumentStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
		"at_status":       res.ATStatus,
		"at_message":      res.ATMessage,
	})
}

// handleMovementAT continues a GR/GT that is open at AT: POST {} tries again, {"at_doc_code_id"} enters the
// code found on AT's site.
func handleMovementAT(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		Code *string `json:"at_doc_code_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	operatorID, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	var res *domain.IssueResult
	var err error
	if body.Code != nil {
		res, err = deps.Fiscal.EnterMovementCode(deps.StoreID, r.PathValue("documentId"), operatorID, *body.Code)
	} else {
		res, err = deps.Fiscal.RetryMovement(r.Context(), deps.StoreID, r.PathValue("documentId"))
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":     res.DocumentID,
		"invoice_no":      res.InvoiceNo,
		"document_status": res.DocumentStatus,
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"at_status":       res.ATStatus,
		"at_message":      res.ATMessage,
	})
}

// handleFiscalDocumentRevenueSummary is the ONLY GET handler for hub net revenue stats.
func handleFiscalDocumentRevenueSummary(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from != "" && !validDateYMD(from) {
		writeErr(w, http.StatusBadRequest, "invalid_from", "from must be YYYY-MM-DD")
		return
	}
	if to != "" && !validDateYMD(to) {
		writeErr(w, http.StatusBadRequest, "invalid_to", "to must be YYYY-MM-DD")
		return
	}
	termID := strings.TrimSpace(r.URL.Query().Get("fiscal_terminal_id"))
	result, err := deps.Fiscal.InvoiceRevenueSummary(store.InvoiceRevenueSummaryQuery{
		StoreID:          deps.StoreID,
		From:             from,
		To:               to,
		FiscalTerminalID: termID,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "summary_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invoice_count":      result.InvoiceCount,
		"gross_net_sum":      result.GrossNetSum,
		"cash_gross_sum":     result.CashGrossSum,
		"non_cash_gross_sum": result.NonCashGrossSum,
		"from":               from,
		"to":                 to,
		"fiscal_terminal_id": termID,
		"terminals":          result.Terminals,
	})
}
