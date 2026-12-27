package backend

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareValidationBeforeStartup(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c := Config{Data: filepath.Join(dir, "data"), Share: ln.Addr().String(), Cert: filepath.Join(dir, "cert"), Key: filepath.Join(dir, "key")}
	check := func(want string) {
		t.Helper()
		if err := c.Serve(nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %s, got %v", want, err)
		}
		if _, err := os.Stat(c.Data); !os.IsNotExist(err) {
			t.Fatalf("unexpected data directory: %v", err)
		}
	}
	check("证书")
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1)}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, kind string, b []byte) {
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(c.Cert, "CERTIFICATE", cert)
	write(c.Key, "PRIVATE KEY", der)
	check("监听共享地址")
}
