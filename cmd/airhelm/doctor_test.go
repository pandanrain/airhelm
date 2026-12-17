package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/local/doctor"
)

func TestHandleDoctorCommandTextAndJSON(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AIRHELM_DIR", "")

	var textBuf bytes.Buffer
	if _, err := handleDoctorCommand(nil, &textBuf); err != nil {
		t.Fatalf("handleDoctorCommand text failed: %v", err)
	}
	if !strings.Contains(textBuf.String(), "airhelm doctor") {
		t.Fatalf("expected doctor header in output, got: %s", textBuf.String())
	}

	var jsonBuf bytes.Buffer
	if _, err := handleDoctorCommand([]string{"--json"}, &jsonBuf); err != nil {
		t.Fatalf("handleDoctorCommand --json failed: %v", err)
	}
	var rep doctor.DoctorReport
	if err := json.Unmarshal(jsonBuf.Bytes(), &rep); err != nil {
		t.Fatalf("expected valid JSON DoctorReport, got err=%v raw=%s", err, jsonBuf.String())
	}
	if len(rep.Categories) < 4 {
		t.Fatalf("expected >=4 categories in DoctorReport, got %d", len(rep.Categories))
	}
}
