package browser

import (
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestMain は、試験の TLS サーバー（httptest の証明書）を信頼する証明書の束を作り、SSL_CERT_FILE に入れてから試験を流します。
// 物販の決済の試験（checkout_test.go）は、偽の Stripe を TLS で立て、製品と同じ https の接続先（S-2）と標準の検証で呼ぶため（TASK-8）。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kit-test-ca-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := func() int {
		defer os.RemoveAll(dir)
		srv := httptest.NewTLSServer(nil)
		bundle := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
		srv.Close()
		// 前からある束（あれば）も残す
		if prev := os.Getenv("SSL_CERT_FILE"); prev != "" {
			if b, err := os.ReadFile(prev); err == nil {
				bundle = append(append(b, '\n'), bundle...)
			}
		}
		path := filepath.Join(dir, "ca.pem")
		if err := os.WriteFile(path, bundle, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		os.Setenv("SSL_CERT_FILE", path)
		return m.Run()
	}()
	os.Exit(code)
}
