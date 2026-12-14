//go:build darwin

package binutil

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
)

func TestParseCodesignIdentityOutput(t *testing.T) {
	sample := `  1) ABCDEF1234567890ABCDEF1234567890ABCDEF12 "Airhelm Local Sign"
     1 valid identities found`
	if !parseCodesignIdentityOutput(sample, "Airhelm Local Sign") {
		t.Fatal("expected identity to be detected")
	}
	if parseCodesignIdentityOutput(sample, "Other Sign") {
		t.Fatal("did not expect unmatched identity to be detected")
	}
}

func TestIsAdhocCodesignOutput(t *testing.T) {
	adhoc := `Executable=/usr/local/bin/airhelm
Identifier=io.airhelm.agent
Signature=adhoc
TeamIdentifier=not set`
	if !isAdhocCodesignOutput(adhoc) {
		t.Fatal("expected adhoc signature to be detected")
	}

	signed := `Executable=/usr/local/bin/airhelm
Identifier=io.airhelm.agent
Authority=Airhelm Local Sign
TeamIdentifier=not set`
	if isAdhocCodesignOutput(signed) {
		t.Fatal("did not expect Authority-signed binary to be reported as adhoc")
	}
}

func TestCreateLocalCodesignMaterials(t *testing.T) {
	dir := t.TempDir()
	certPath, p12Path, pass, err := createLocalCodesignMaterials(dir, "Airhelm Local Sign Test")
	if err != nil {
		t.Fatalf("createLocalCodesignMaterials failed: %v", err)
	}
	if pass == "" {
		t.Fatal("expected non-empty p12 password")
	}
	certBytes, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatalf("read cert failed: %v", err)
	}
	block, _ := pem.Decode(certBytes)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatalf("expected PEM CERTIFICATE block, got %v", block)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate failed: %v", err)
	}
	if cert.Subject.CommonName != "Airhelm Local Sign Test" {
		t.Fatalf("CN = %q, want Airhelm Local Sign Test", cert.Subject.CommonName)
	}
	hasCodeSignEKU := false
	for _, eku := range cert.ExtKeyUsage {
		if eku == x509.ExtKeyUsageCodeSigning {
			hasCodeSignEKU = true
		}
	}
	if !hasCodeSignEKU {
		t.Fatal("expected ExtKeyUsageCodeSigning on generated certificate")
	}
	info, err := os.Stat(p12Path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty .p12 file at %s (err=%v)", p12Path, err)
	}
}

func TestSafeInstallBinaryReplacesTargetOnDarwin(t *testing.T) {
	dir := t.TempDir()
	src := dir + "/src-bin"
	dst := dir + "/sub/dst-bin"
	if err := os.WriteFile(src, []byte("fake-binary-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := SafeInstallBinary(src, dst, DefaultCodesignAppID); err != nil {
		t.Fatalf("SafeInstallBinary failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "fake-binary-payload" {
		t.Fatalf("installed payload mismatch: got=%q err=%v", string(got), err)
	}
}
