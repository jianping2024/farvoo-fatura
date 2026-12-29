// Command fiscal-report writes the producer's technical report on altered data (DL 28/2019 art. 11.º 2 c).
// It stays with the producer: it is not part of the installer, and nor is its key.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"farvoo-fiscal-agent/internal/fiscal/software"
	"farvoo-fiscal-agent/internal/fiscal/techreport"
)

const usage = `fiscal-report show   --in anomaly.json
fiscal-report sign   --in anomaly.json --key KEYFILE --out report.json [--number N --technician NAME --cause TEXT --conclusion TEXT]
fiscal-report keygen --key KEYFILE     (a new key needs a new program version)
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fiscal-report:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("\n" + usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	in := fs.String("in", "", "file exported by the store")
	out := fs.String("out", "", "report to write")
	keyFile := fs.String("key", "", "private key file")
	var r techreport.Report
	fs.StringVar(&r.Number, "number", "RT-"+time.Now().UTC().Format("20060102-150405"), "number of the report")
	fs.StringVar(&r.Technician, "technician", "", "who examined it")
	fs.StringVar(&r.Cause, "cause", "", "what caused the anomaly")
	fs.StringVar(&r.Conclusion, "conclusion", "", "conclusion and measures")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		return keygen(*keyFile)
	case "show", "sign":
	default:
		return errors.New("\n" + usage)
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &r.Anomaly); err != nil {
		return err
	}
	show(&r.Anomaly)
	if args[0] == "show" {
		return nil
	}
	key, err := loadKey(*keyFile)
	if err != nil {
		return err
	}
	stdin := bufio.NewReader(os.Stdin)
	for _, f := range []struct {
		label string
		value *string
	}{{"Técnico", &r.Technician}, {"Causa", &r.Cause}, {"Conclusão", &r.Conclusion}} {
		if strings.TrimSpace(*f.value) == "" {
			fmt.Print(f.label + ": ")
			line, _ := stdin.ReadString('\n')
			*f.value = strings.TrimSpace(line)
		}
	}
	r.Producer = software.ProducerName + " · NIF " + software.ProducerTaxID
	file, err := techreport.Sign(&r, key)
	if err != nil {
		return err
	}
	if _, err := techreport.Open(file); err != nil {
		return fmt.Errorf("the installed programs would refuse it, this is not their key: %w", err)
	}
	if err := writeNew(*out, file); err != nil {
		return err
	}
	fmt.Println("\n" + *out)
	return nil
}

func show(a *techreport.Anomaly) {
	fmt.Printf("%s · NIF %s · %s\n", a.Store.Name, a.Store.NIF, a.Store.StoreID)
	for _, f := range a.Findings {
		fmt.Printf("%s %s %s\n", f.At, f.Kind, f.Detail)
	}
	for _, c := range a.Changes {
		fmt.Printf("  %s %s: %q -> %q (%s)\n", c.Document, c.Field, c.Was, c.Now, c.Backup)
	}
	if a.ChangesNote != "" {
		fmt.Println("  " + a.ChangesNote)
	}
}

// writeNew never replaces a file: a lost key cannot be made again.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func keygen(path string) error {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeNew(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
		return err
	}
	fmt.Println("techreport.producerKey =", base64.StdEncoding.EncodeToString(pub))
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("not a key file")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("not a report key")
	}
	return key, nil
}
