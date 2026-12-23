package doctor

import (
	"os"
	"strings"
)

func normalizeDoctorLang(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "zh") {
		return "zh"
	}
	if strings.HasPrefix(s, "en") {
		return "en"
	}
	return ""
}

// ResolveDoctorLang resolves the active output language ("zh" or "en")
// from an explicit override or environment variables (AIRHELM_LANG, LC_ALL, LC_MESSAGES, LANG).
// Defaults to "en" when unset or non-Chinese so English environments never see mixed Chinese text.
func ResolveDoctorLang(explicit string) string {
	if l := normalizeDoctorLang(explicit); l != "" {
		return l
	}
	for _, key := range []string{"AIRHELM_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := normalizeDoctorLang(os.Getenv(key)); l != "" {
			return l
		}
	}
	return "en"
}

func docL(lang, zh, en string) string {
	if lang == "zh" {
		return zh
	}
	return en
}
