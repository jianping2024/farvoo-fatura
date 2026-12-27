package store

import (
	"errors"
	"testing"

	"farvoo-fiscal-agent/internal/fiscal/domain"
)

func saveWithBarcodes(db *DB, code string, barcodes ...string) (*FiscalProductRow, error) {
	in := []BarcodeInput{}
	for _, b := range barcodes {
		in = append(in, BarcodeInput{Barcode: b})
	}
	return db.UpsertLocalFiscalProduct(LocalProductInput{
		ProductCode: code, DisplayName: "Item " + code, SaftName: "Item " + code,
		UnitPriceGross: "1.00", VATRate: "23.00", Barcodes: &in,
	})
}

func TestProductBarcodes(t *testing.T) {
	db := openTestDB(t)
	p, err := saveWithBarcodes(db, "A", "LOJA-1", "5601234567892", "96385074", "05601234567892")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Barcodes) != 3 || p.Barcodes[0].Barcode != "5601234567892" || !p.Barcodes[0].IsPrimary ||
		p.Barcodes[1].IsPrimary || p.Barcodes[2].IsPrimary {
		t.Fatalf("first standard code must be the primary, repeats dropped: %+v", p.Barcodes)
	}

	// Taken barcode: refused with the holder's name, and nothing of the product is saved.
	_, err = saveWithBarcodes(db, "B", "036000291452", "5601234567892")
	var be *domain.BarcodeError
	if !errors.As(err, &be) || be.Reason != domain.BarcodeReasonInUse || be.ProductCode != "A" || be.ProductName != "Item A" {
		t.Fatalf("want in use by A, got %v", err)
	}
	if _, err := db.GetFiscalProductByCode("B"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("B must not be half saved: %v", err)
	}

	// Saving without a barcode list leaves the barcodes alone.
	p, err = db.UpsertLocalFiscalProduct(LocalProductInput{
		ProductCode: "A", DisplayName: "A2", SaftName: "A2", UnitPriceGross: "2.00", VATRate: "23.00"})
	if err != nil || len(p.Barcodes) != 3 {
		t.Fatalf("barcodes %+v err %v", p, err)
	}

	// Taken off A: kept as history, free for B, and refused if A wants it back.
	if p, err = saveWithBarcodes(db, "A", "96385074"); err != nil || len(p.Barcodes) != 1 || !p.Barcodes[0].IsPrimary {
		t.Fatalf("%+v %v", p, err)
	}
	var kept int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM product_barcodes WHERE active = 0`).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("kept %d err %v", kept, err)
	}
	if _, err = saveWithBarcodes(db, "B", "5601234567892"); err != nil {
		t.Fatal(err)
	}
	if _, err = saveWithBarcodes(db, "A", "5601234567892"); !errors.As(err, &be) {
		t.Fatalf("want in use, got %v", err)
	}
	if _, err = saveWithBarcodes(db, "B"); err != nil {
		t.Fatal(err)
	}
	if p, err = saveWithBarcodes(db, "A", "5601234567892", "96385074"); err != nil || p.Barcodes[0].Barcode != "5601234567892" {
		t.Fatalf("reuse: %+v %v", p, err)
	}

	// Search by barcode, also when the scanner adds the leading zero.
	if _, err = saveWithBarcodes(db, "C", "036000291452"); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"0036000291452": "C", "5601234": "A"} {
		res, err := db.ListFiscalProductsPaged(CatalogListQuery{Page: 1, PageSize: 10, Q: q})
		if err != nil || res.Total != 1 || res.Items[0].ProductCode != want || len(res.Items[0].Barcodes) == 0 {
			t.Fatalf("search %s: %+v %v", q, res, err)
		}
	}
}

func TestCreateProductRefusesExistingCode(t *testing.T) {
	db := openTestDB(t)
	in := LocalProductInput{ProductCode: "A", DisplayName: "Item", SaftName: "Item", UnitPriceGross: "1.00", VATRate: "23.00", Create: true}
	if _, err := db.UpsertLocalFiscalProduct(in); err != nil {
		t.Fatal(err)
	}
	in.UnitPriceGross = "9.00"
	if _, err := db.UpsertLocalFiscalProduct(in); !errors.Is(err, ErrProductExists) {
		t.Fatalf("want ErrProductExists, got %v", err)
	}
	if p, _ := db.GetFiscalProductByCode("A"); p.UnitPriceGross != "1.00" {
		t.Fatalf("price overwritten: %s", p.UnitPriceGross)
	}
}
