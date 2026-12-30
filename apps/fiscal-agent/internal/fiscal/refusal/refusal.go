// Package refusal names why input was refused. The code travels unchanged to the Admin page, which
// owns the wording (errors.<code>); Msg is English detail for logs and tests, never shown.
package refusal

import (
	"errors"
	"fmt"
)

const (
	RequestIncomplete      = "request_incomplete"
	LinesRequired          = "lines_required"
	CustomerNIFInvalid     = "customer_nif_invalid"
	CustomerExists         = "customer_exists"
	FinalConsumerReadonly  = "final_consumer_readonly"
	VATRateInvalid         = "vat_rate_invalid"
	VATExemptionRequired   = "vat_exemption_required"
	ExemptionNeedsBuyerNIF = "exemption_needs_buyer_nif"
	LineAmountInvalid      = "line_amount_invalid"
	TempLineIncomplete     = "temp_line_incomplete"
	ProductUnavailable     = "product_unavailable"
	ProductFieldsRequired  = "product_fields_required"
	ProductFromCloud       = "product_from_cloud"
	ProductNameLocked      = "product_name_locked"
	ProductTypeInvalid     = "product_type_invalid"
	ProductTypeLocked      = "product_type_locked"
	PaymentMethodInvalid   = "payment_method_invalid"
	CashTenderedInvalid    = "cash_tendered_invalid"
	CashPartInvalid        = "cash_part_invalid"
	AmountInvalid          = "amount_invalid"
	PINUnchanged           = "pin_unchanged"
	CorrectionNoChange     = "correction_no_change"
	OriginalNotRecovered   = "original_not_recovered"
	ReasonTooLong          = "reason_too_long"
	NoteLineInvalid        = "note_line_invalid"
	MovementStartInvalid   = "movement_start_invalid"
	ValidUntilInvalid      = "valid_until_invalid"
	DateRangeInvalid       = "date_range_invalid"
	DeliveryLinkNeedsFT    = "delivery_link_needs_ft"
	ClockUnverified        = "clock_unverified"
	StorageFull            = "storage_full"
	IntegrityStop          = "integrity_stop"
	ReportInvalid          = "report_invalid"
	ReportNotForThis       = "report_not_for_this"
	QuantityUnusual        = "quantity_unusual"
	TotalZero              = "total_zero"
	DebitOverOriginal      = "debit_over_original"
	DeliveryInvoiced       = "delivery_already_invoiced"
	SupplyDateInvalid      = "supply_date_invalid"
	InvoiceAgainNotAllowed = "invoice_again_not_allowed"
	InvoicedAgain          = "invoiced_again"
	SourceFullyInvoiced    = "source_fully_invoiced"
	SourceOverRemaining    = "source_over_remaining"
	TerminalLabelRequired  = "terminal_label_required"
	TerminalMaxInvalid     = "terminal_max_invalid"
	TaxpayerFieldsRequired = "taxpayer_fields_required"
	TaxpayerNIFInvalid     = "taxpayer_nif_invalid"
	TaxpayerNIFLocked      = "taxpayer_nif_locked"
	ATLoginRequired        = "at_login_required"
	SeriesCodeInvalid      = "series_code_invalid"
	RecoveredFromInvalid   = "recovery_original_invalid"
	RecoveryDateInvalid    = "recovery_date_invalid"
	RecoveryDuplicate      = "recovery_duplicate"
	RecoveryNotLost        = "recovery_not_lost"
	RecoverySeriesMissing  = "recovery_series_missing"
	SeriesLastInvalid      = "series_last_number_invalid"
	SeriesOpenAtAT         = "series_open_at_at"
	SeriesSuspended        = "series_suspended"
	BackupUnusable         = "backup_unusable"
	BackupFolderInvalid    = "backup_folder_invalid"
	TransportDataInvalid   = "transport_data_invalid"
	TemplateTextTooLong    = "template_text_too_long"
	TemplateTextForbidden  = "template_text_forbidden"
)

// Error is refused input. Line is the 1-based document line, 0 when it is not about a line.
type Error struct {
	Code string
	Msg  string
	Line int
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

// New builds a refusal.
func New(code, format string, args ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// AtLine adds the 1-based line number to a refusal; other errors pass unchanged.
func AtLine(line int, err error) error {
	if e := As(err); e != nil {
		return &Error{Code: e.Code, Msg: e.Msg, Line: line}
	}
	return err
}

// As returns the refusal inside err, or nil.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}
