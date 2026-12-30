package main

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPrinterAddrForJob_receiptFirstMappedWithoutId(t *testing.T) {
	c := &config{
		StationPrinters: map[string]string{
			"kitchen": "tcp:10.0.0.1:9100",
			"bar":     "tcp:10.0.0.2:9100",
		},
	}
	addr, err := c.printerAddrForJob(printJob{
		Type:      "pre_bill",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("expected route, got err=%v", err)
	}
	if addr != "tcp:10.0.0.2:9100" {
		t.Fatalf("expected first sorted station (bar), got %q", addr)
	}
}

func TestPrinterAddrForJob_receiptSoleMappedWithoutId(t *testing.T) {
	c := &config{
		StationPrinters: map[string]string{"kitchen": "tcp:10.0.0.1:9100"},
	}
	addr, err := c.printerAddrForJob(printJob{Type: "pre_bill"})
	if err != nil || addr != "tcp:10.0.0.1:9100" {
		t.Fatalf("got %q err=%v", addr, err)
	}
}

func TestPrinterAddrForJob_receiptStationPicker(t *testing.T) {
	c := &config{
		StationPrinters: map[string]string{"kitchen": "tcp:10.0.0.1:9100"},
	}
	payload := []byte(`{"receipt_printer_id":"station:kitchen"}`)
	addr, err := c.printerAddrForJob(printJob{Type: "order_receipt", Payload: payload})
	if err != nil || addr != "tcp:10.0.0.1:9100" {
		t.Fatalf("got %q err=%v", addr, err)
	}
}

func TestPrinterAddrForJob_receiptCashierIdRejected(t *testing.T) {
	c := &config{CashierPrinter: "tcp:10.0.0.2:9100"}
	payload := []byte(`{"receipt_printer_id":"cashier"}`)
	_, err := c.printerAddrForJob(printJob{Type: "order_receipt", Payload: payload})
	if err == nil {
		t.Fatal("expected error for legacy cashier id")
	}
}

func TestPrinterAddrForJob_stationDoesNotUseCashier(t *testing.T) {
	c := &config{CashierPrinter: "tcp:10.0.0.2:9100"}
	payload := []byte(`{"print_station_id":"kitchen"}`)
	_, err := c.printerAddrForJob(printJob{Type: "station_ticket", Payload: payload})
	if err == nil {
		t.Fatal("expected error when station unmapped")
	}
}

func TestPrinterAddrForJob_stationMapped(t *testing.T) {
	c := &config{
		StationPrinters: map[string]string{"kitchen": "tcp:10.0.0.1:9100"},
	}
	payload := []byte(`{"print_station_id":"kitchen"}`)
	addr, err := c.printerAddrForJob(printJob{Type: "station_ticket", Payload: payload})
	if err != nil || addr != "tcp:10.0.0.1:9100" {
		t.Fatalf("got %q err=%v", addr, err)
	}
}

func TestDeviceIDForPairingReusesExistingConfigID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := "11111111-2222-4333-8444-555555555555"
	if err := saveConfig(path, &config{DeviceID: want}); err != nil {
		t.Fatal(err)
	}
	if got := deviceIDForPairing(path); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDeviceIDForPairingCreatesIDWhenMissing(t *testing.T) {
	got := deviceIDForPairing(filepath.Join(t.TempDir(), "missing.json"))
	if !looksLikeUUID(got) {
		t.Fatalf("expected generated uuid, got %q", got)
	}
}

// Pairing writes its own fields and leaves every other setting of this PC alone, whichever are added later.
func TestPairingKeepsEveryOtherSetting(t *testing.T) {
	saved := &config{}
	v := reflect.ValueOf(saved).Elem()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() {
		case reflect.String:
			f.SetString("saved")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int:
			f.SetInt(5)
		case reflect.Map:
			f.Set(reflect.ValueOf(map[string]string{"kitchen": "tcp:10.0.0.1:9100"}))
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		default:
			t.Fatalf("%s: teach this test the kind %s", v.Type().Field(i).Name, f.Kind())
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfig(path, saved); err != nil {
		t.Fatal(err)
	}
	ofRestaurant := map[string]bool{"StationPrinters": true, "Schedule": true, "Poll": true}
	for _, restaurant := range []string{"saved", "another"} {
		p := pairing{RestaurantID: restaurant}
		pv := reflect.ValueOf(&p).Elem()
		for i := range pv.NumField() {
			if pv.Type().Field(i).Name != "RestaurantID" {
				pv.Field(i).SetString("paired")
			}
		}
		got := reflect.ValueOf(pairedConfig(path, p)).Elem()
		for i := range got.NumField() {
			name := got.Type().Field(i).Name
			want := v.Field(i).Interface()
			if f := pv.FieldByName(name); f.IsValid() {
				want = f.Interface()
			} else if ofRestaurant[name] && restaurant == "another" {
				want = reflect.Zero(got.Field(i).Type()).Interface()
			}
			if !reflect.DeepEqual(got.Field(i).Interface(), want) {
				t.Errorf("restaurant %q: %s = %v, want %v", restaurant, name, got.Field(i).Interface(), want)
			}
		}
	}
}

func TestSameRestaurant(t *testing.T) {
	for _, c := range []struct {
		saved, paired string
		want          bool
	}{{"a", "a", true}, {"a", "b", false}, {"a", "", false}, {"", "b", true}} {
		if got := sameRestaurant(c.saved, c.paired); got != c.want {
			t.Errorf("sameRestaurant(%q, %q) = %v", c.saved, c.paired, got)
		}
	}
}
