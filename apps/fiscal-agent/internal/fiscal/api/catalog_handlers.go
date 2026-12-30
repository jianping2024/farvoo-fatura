package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/catalog"
	"farvoo-fiscal-agent/internal/fiscal/domain"
	"farvoo-fiscal-agent/internal/fiscal/refusal"
	"farvoo-fiscal-agent/internal/fiscal/store"
	"farvoo-fiscal-agent/internal/fiscal/vatexemption"
)

func parseCatalogListQuery(r *http.Request) store.CatalogListQuery {
	page := 1
	if q := r.URL.Query().Get("page"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			page = n
		}
	}
	pageSize := 200
	if q := r.URL.Query().Get("page_size"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 {
			pageSize = n
		}
	}
	return store.CatalogListQuery{
		Page:     page,
		PageSize: pageSize,
		Q:        strings.TrimSpace(r.URL.Query().Get("q")),
	}
}

func handleListProducts(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	q := parseCatalogListQuery(r)
	result, err := deps.Fiscal.ListFiscalProductsPaged(q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	items := result.Items
	if items == nil {
		items = []store.FiscalProductRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"products":  items,
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.Total,
	})
}

// handleLookupProduct answers a scan: one product or product_not_found, never a list.
func handleLookupProduct(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	row, err := deps.Fiscal.LookupFiscalProduct(r.URL.Query().Get("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "product_not_found", "no active product with this barcode or code")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "lookup_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func handleUpsertProduct(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		ProductCode    string `json:"product_code"`
		DisplayName    string `json:"display_name"`
		SaftName       string `json:"saft_name"`
		UnitPriceGross string `json:"unit_price_gross"`
		VATRate        string `json:"vat_rate"`
		TaxCode        string `json:"tax_code"`

		TaxExemptionCode string `json:"tax_exemption_code"`
		ProductType      string `json:"product_type"`

		Create   bool                  `json:"create"`
		Barcodes *[]store.BarcodeInput `json:"barcodes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	row, err := deps.Fiscal.UpsertLocalProduct(store.LocalProductInput{
		ProductCode: body.ProductCode, DisplayName: body.DisplayName, SaftName: body.SaftName,
		UnitPriceGross: body.UnitPriceGross, VATRate: body.VATRate, TaxCode: body.TaxCode, TaxExemptionCode: body.TaxExemptionCode,
		ProductType: body.ProductType, Create: body.Create, Barcodes: body.Barcodes,
	})
	if err != nil {
		if errors.Is(err, store.ErrProductExists) {
			writeErr(w, http.StatusConflict, "product_exists", err.Error())
			return
		}
		var be *domain.BarcodeError
		if errors.As(err, &be) {
			status := http.StatusBadRequest
			if be.Reason == domain.BarcodeReasonInUse {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{
				"error": be.Reason, "message": be.Error(), "barcode": be.Barcode,
				"product_code": be.ProductCode, "product_name": be.ProductName,
			})
			return
		}
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// handleSetProductTaxExemption sets why a dish sent by the restaurant at 0% carries no IVA; everything
// else about such a product is edited in the restaurant system.
func handleSetProductTaxExemption(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		ProductCode      string `json:"product_code"`
		TaxExemptionCode string `json:"tax_exemption_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	row, err := deps.Fiscal.DB().SetProductTaxExemption(body.ProductCode, body.TaxExemptionCode)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusBadRequest, refusal.ProductUnavailable, "product not found")
		return
	}
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// handleListVATExemptions serves the official table for the 0% pickers.
func handleListVATExemptions(w http.ResponseWriter, _ *http.Request, _ HandlerDeps) {
	writeJSON(w, http.StatusOK, map[string]any{"exemptions": vatexemption.All()})
}

func handleListCustomers(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	q := parseCatalogListQuery(r)
	result, err := deps.Fiscal.ListCustomersPaged(q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	items := result.Items
	if items == nil {
		items = []store.CustomerRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"customers": items,
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.Total,
	})
}

func handleUpsertCustomer(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		CustomerTaxID string `json:"customer_tax_id"`
		CompanyName   string `json:"company_name"`
		AddressDetail string `json:"address_detail"`
		City          string `json:"city"`
		PostalCode    string `json:"postal_code"`
		Country       *string `json:"country"`
		Email         *string `json:"email"`
		Create        bool    `json:"create"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	row, err := deps.Fiscal.UpsertLocalCustomer(store.LocalCustomerInput{
		CustomerTaxID: body.CustomerTaxID, CompanyName: body.CompanyName,
		AddressDetail: body.AddressDetail, City: body.City, PostalCode: body.PostalCode, Country: body.Country,
		Email: body.Email, Create: body.Create,
	})
	if err != nil {
		writeCoded(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func handleIssueManualFT(w http.ResponseWriter, r *http.Request, deps HandlerDeps) {
	if deps.Fiscal == nil {
		writeErr(w, http.StatusServiceUnavailable, "fiscal_unavailable", "fiscal service not configured")
		return
	}
	var body struct {
		RequestID           string                    `json:"request_id"`
		OperatorID          string                    `json:"operator_id"`
		StationID           string                    `json:"station_id"`
		DocumentType        string                    `json:"document_type"`
		CustomerNIF         string                    `json:"customer_nif"`
		CustomerName        string                    `json:"customer_name"`
		CustomerAddress     string                    `json:"customer_address"`
		CustomerCity        string                    `json:"customer_city"`
		CustomerPostalCode  string                    `json:"customer_postal_code"`
		PaymentMethod       string                    `json:"payment_method"`
		Tendered            string                    `json:"tendered"`
		CashPart            string                    `json:"cash_part"`
		TableDisplayName    string                    `json:"table_display_name"`
		ExpectedTotal       string                    `json:"expected_total"`
		Lines               []catalog.ManualLineInput `json:"lines"`
		ProformaID          string                    `json:"proforma_id"`
		DeliveryNoteIDs     []string                  `json:"delivery_note_ids"`
		ConfirmReinvoice    bool                      `json:"confirm_reinvoice"`
		ConfirmInvoiceAgain bool                      `json:"confirm_invoice_again"`
		ConfirmQuantity     []int                     `json:"confirm_quantity_lines"`
		ConfirmZeroTotal    bool                      `json:"confirm_zero_total"`
		SupplyDate          string                    `json:"supply_date"`
		CorrectsInvoiceID   string                    `json:"corrects_invoice_id"`
		ConsultaIDs         []string                  `json:"consulta_ids"`
		ValidUntil          string                    `json:"valid_until"`
		ShipFrom            domain.Address            `json:"ship_from"`
		ShipTo              domain.Address            `json:"ship_to"`
		LegacyShipFrom      string                    `json:"ship_from_address"` // pre-structured clients; rejected
		LegacyShipTo        string                    `json:"ship_to_address"`
		MovementStartAt     string                    `json:"movement_start_at"`
		RecipientIsVATPayer *bool                     `json:"recipient_is_vat_payer"`
		MovementPurpose     string                    `json:"movement_purpose"`
		Recovery            *domain.Recovery          `json:"recovery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.LegacyShipFrom != "" || body.LegacyShipTo != "" {
		writeErr(w, http.StatusBadRequest, refusal.RequestIncomplete,
			"ship_from_address/ship_to_address are no longer accepted; send ship_from/ship_to {address_detail, postal_code, city}")
		return
	}
	id, ok := RequireOperatorID(w, r)
	if !ok {
		return
	}
	body.OperatorID = id
	termID, termLabel, err := resolveIssueFiscalTerminal(r, deps)
	if err != nil {
		writeIssueTerminalErr(w, err)
		return
	}
	res, err := deps.Fiscal.IssueManualFT(r.Context(), catalog.ManualIssueInput{
		RequestID: body.RequestID, DocumentType: body.DocumentType,
		CustomerNIF: body.CustomerNIF, CustomerName: body.CustomerName,
		CustomerAddress: body.CustomerAddress, CustomerCity: body.CustomerCity,
		CustomerPostalCode: body.CustomerPostalCode,
		PaymentMethod:      body.PaymentMethod, Tendered: body.Tendered, CashPart: body.CashPart,
		TableDisplayName: body.TableDisplayName, ExpectedTotal: body.ExpectedTotal, Lines: body.Lines,
		ProformaID: body.ProformaID, DeliveryNoteIDs: body.DeliveryNoteIDs, ConfirmReinvoice: body.ConfirmReinvoice, ConsultaIDs: body.ConsultaIDs,
		SupplyDate: body.SupplyDate, CorrectsInvoiceID: body.CorrectsInvoiceID, ConfirmInvoiceAgain: body.ConfirmInvoiceAgain,
		ConfirmQuantityLines: body.ConfirmQuantity, ConfirmZeroTotal: body.ConfirmZeroTotal,
		ValidUntil: body.ValidUntil,
		ShipFrom:   body.ShipFrom, ShipTo: body.ShipTo,
		MovementStartAt: body.MovementStartAt, RecipientIsVATPayer: body.RecipientIsVATPayer,
		MovementPurpose: body.MovementPurpose, Recovery: body.Recovery,
	}, body.OperatorID, body.StationID, termID, termLabel)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "idempotency_conflict", err.Error())
		return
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
		"print_job_id":    res.PrintJobID,
		"print_status":    res.PrintStatus,
		"issued_at":       res.IssuedAt.UTC().Format(time.RFC3339),
		"idempotent_hit":  res.IdempotentHit,
		"at_status":       res.ATStatus,
		"at_message":      res.ATMessage,

		"buyer_details_missing": res.BuyerDetailsMissing,
	})
}
