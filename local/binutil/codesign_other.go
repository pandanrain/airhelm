//go:build !darwin

package binutil

// DefaultCodesignIdentity is only used on macOS.
const DefaultCodesignIdentity = ""

// DefaultCodesignAppID is only used on macOS.
const DefaultCodesignAppID = "io.airhelm.agent"

// ResolveCodesignIdentity returns an empty identity on non-macOS platforms.
func ResolveCodesignIdentity() string {
	return ""
}

// IsInteractiveSession reports false for codesign purposes on non-macOS platforms.
func IsInteractiveSession() bool {
	return false
}

// BinaryNeedsStableSignature reports false on non-macOS platforms.
func BinaryNeedsStableSignature(string) bool {
	return false
}

// EnsureCodesignIdentity is a no-op on non-macOS platforms.
func EnsureCodesignIdentity(bool) (string, bool) {
	return "", false
}

// SignBinary is a no-op on non-macOS platforms.
func SignBinary(string, string, bool) (string, bool, error) {
	return "", false, nil
}
