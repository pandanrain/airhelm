//go:build darwin

package binutil

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultCodesignIdentity is the local self-signed Code Signing identity reused across upgrades
	// so macOS TCC permissions (e.g. Accessibility for Gemini.app automation) stay valid.
	DefaultCodesignIdentity = "Airhelm Local Sign"
	// DefaultCodesignAppID is the designated identifier embedded in macOS code signatures.
	DefaultCodesignAppID = "io.airhelm.agent"
)

// ResolveCodesignIdentity returns the preferred Keychain signing identity name.
func ResolveCodesignIdentity() string {
	if id := strings.TrimSpace(os.Getenv("AIRHELM_CODESIGN_IDENTITY")); id != "" {
		return id
	}
	return DefaultCodesignIdentity
}

// IsInteractiveSession reports whether the current process is attached to an interactive
// terminal session where prompting macOS Keychain trust UI is safe and expected.
func IsInteractiveSession() bool {
	if flag.Lookup("test.v") != nil {
		return false
	}
	if strings.TrimSpace(os.Getenv("AIRHELM_NO_CODESIGN_CREATE")) == "1" {
		return false
	}
	if strings.TrimSpace(os.Getenv("CI")) != "" || strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != "" {
		return false
	}
	if strings.TrimSpace(os.Getenv("AIRHELM_AUTO_CREATE_CODESIGN_CERT")) == "1" {
		return true
	}
	return isCharDevice(os.Stdin) || isCharDevice(os.Stdout) || isCharDevice(os.Stderr)
}

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func loginKeychainPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db"), nil
}

func parseCodesignIdentityOutput(output, identity string) bool {
	if identity == "" {
		return false
	}
	return strings.Contains(output, `"`+identity+`"`)
}

func hasCodesignIdentity(keychainPath, identity string) bool {
	out, err := exec.Command("security", "find-identity", "-v", "-p", "codesigning", keychainPath).CombinedOutput()
	if err != nil {
		return false
	}
	return parseCodesignIdentityOutput(string(out), identity)
}

func isAdhocCodesignOutput(output string) bool {
	return strings.Contains(output, "Signature=adhoc") || !strings.Contains(output, "Authority=")
}

// BinaryNeedsStableSignature reports whether targetPath on macOS is unsigned or only ad-hoc signed.
func BinaryNeedsStableSignature(targetPath string) bool {
	if strings.TrimSpace(targetPath) == "" {
		return false
	}
	out, err := exec.Command("codesign", "-dvv", targetPath).CombinedOutput()
	if err != nil {
		return true
	}
	return isAdhocCodesignOutput(string(out))
}

func createLocalCodesignMaterials(dir, commonName string) (certPath, p12Path, pass string, err error) {
	opensslBin, err := exec.LookPath("openssl")
	if err != nil {
		return "", "", "", fmt.Errorf("未找到 openssl: %w", err)
	}

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", "", fmt.Errorf("生成 RSA 私钥失败: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", "", fmt.Errorf("生成证书序列号失败: %w", err)
	}

	now := time.Now().Add(-time.Hour)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now,
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", "", fmt.Errorf("签发本地代码签名证书失败: %w", err)
	}

	certPath = filepath.Join(dir, "cert.crt")
	keyPath := filepath.Join(dir, "key.pem")
	p12Path = filepath.Join(dir, "cert.p12")

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	if err := os.WriteFile(certPath, certPEM, 0644); err != nil {
		return "", "", "", err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		return "", "", "", err
	}

	passBytes := make([]byte, 16)
	if _, err := rand.Read(passBytes); err != nil {
		return "", "", "", err
	}
	pass = hex.EncodeToString(passBytes)

	cmd := exec.Command(opensslBin, "pkcs12", "-export",
		"-inkey", keyPath,
		"-in", certPath,
		"-name", commonName,
		"-out", p12Path,
		"-passout", "pass:"+pass,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", "", "", fmt.Errorf("导出 PKCS12 证书失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return certPath, p12Path, pass, nil
}

// EnsureCodesignIdentity ensures the stable local Code Signing identity exists in the user's
// login Keychain. When allowCreate is true, it creates and trusts a new self-signed certificate
// if missing (triggering a single macOS Touch ID / password confirmation).
func EnsureCodesignIdentity(allowCreate bool) (identity string, created bool) {
	if flag.Lookup("test.v") != nil {
		return "", false
	}
	identity = ResolveCodesignIdentity()
	keychainPath, err := loginKeychainPath()
	if err != nil {
		return "", false
	}
	if hasCodesignIdentity(keychainPath, identity) {
		return identity, false
	}
	if !allowCreate || !IsInteractiveSession() {
		return "", false
	}

	tmpDir, err := os.MkdirTemp("", "airhelm-codesign-*")
	if err != nil {
		return "", false
	}
	defer os.RemoveAll(tmpDir)

	certPath, p12Path, pass, err := createLocalCodesignMaterials(tmpDir, identity)
	if err != nil {
		return "", false
	}

	importCmd := exec.Command("security", "import", p12Path,
		"-k", keychainPath,
		"-f", "pkcs12",
		"-P", pass,
		"-T", "/usr/bin/codesign",
		"-T", "/usr/bin/security",
	)
	if err := importCmd.Run(); err != nil {
		return "", false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	trustCmd := exec.CommandContext(ctx, "security", "add-trusted-cert",
		"-r", "trustRoot",
		"-p", "codeSign",
		"-k", keychainPath,
		certPath,
	)
	if err := trustCmd.Run(); err != nil {
		return "", false
	}

	if hasCodesignIdentity(keychainPath, identity) {
		return identity, true
	}
	return "", false
}

// SignBinary signs targetPath using the stable local Code Signing identity when available
// (creating it if allowCreate && IsInteractiveSession), otherwise falling back to ad-hoc signing.
func SignBinary(targetPath, signID string, allowCreate bool) (usedIdentity string, created bool, err error) {
	if _, lookErr := exec.LookPath("codesign"); lookErr != nil {
		return "", false, nil
	}
	if strings.TrimSpace(signID) == "" {
		signID = DefaultCodesignAppID
	}

	identity, newlyCreated := EnsureCodesignIdentity(allowCreate)
	if identity != "" {
		cmd := exec.Command("codesign", "-s", identity, "-f", "-i", signID, targetPath)
		if out, runErr := cmd.CombinedOutput(); runErr == nil {
			return identity, newlyCreated, nil
		} else if !IsInteractiveSession() {
			// Fall back to ad-hoc below if Keychain refuses unattended signing.
			_ = out
		}
	}

	cmd := exec.Command("codesign", "-s", "-", "-f", "-i", signID, targetPath)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		return "", newlyCreated, fmt.Errorf("codesign 失败: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	return "", newlyCreated, nil
}
