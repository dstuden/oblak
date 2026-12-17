package agentapi_test

import (
	"crypto/x509"
	"encoding/pem"
	"testing"

	"oblak/internal/agentapi"
)

func TestFingerprintPEM(t *testing.T) {
	certPEM, keyPEM, err := agentapi.NewSelfSignedCert()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}

	// A key block before the certificate is skipped.
	fp, err := agentapi.FingerprintPEM(append(append([]byte{}, keyPEM...), certPEM...))
	if err != nil || fp != agentapi.Fingerprint(cert.Raw) || len(fp) != 64 {
		t.Fatalf("FingerprintPEM = %q, %v", fp, err)
	}
	if _, err := agentapi.FingerprintPEM([]byte("not pem")); err == nil {
		t.Fatal("garbage accepted")
	}
	if _, err := agentapi.FingerprintPEM(keyPEM); err == nil {
		t.Fatal("a key without a certificate accepted")
	}
}
