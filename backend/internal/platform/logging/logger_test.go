package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNewRejectsInvalidSettings(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "json", "LOUD", "local"); err == nil {
		t.Error("invalid level accepted")
	}
	if _, err := New(&bytes.Buffer{}, "yaml", "INFO", "local"); err == nil {
		t.Error("invalid format accepted")
	}
}

func TestNewDefaultsToJSONWithServiceFields(t *testing.T) {
	var out bytes.Buffer
	logger, err := New(&out, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hello", "fund_id", "f1")

	var record map[string]any
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatalf("output is not JSON: %v: %q", err, out.String())
	}
	want := map[string]any{"msg": "hello", "service": "qor-api", "env": "local", "fund_id": "f1"}
	for key, value := range want {
		if record[key] != value {
			t.Errorf("%s = %v, want %v", key, record[key], value)
		}
	}
}

func TestNewRespectsLevel(t *testing.T) {
	var out bytes.Buffer
	logger, err := New(&out, "json", "warn", "test")
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hidden")
	logger.Warn("shown")

	if strings.Contains(out.String(), "hidden") || !strings.Contains(out.String(), "shown") {
		t.Errorf("level filter does not work: %q", out.String())
	}
}

func TestNewTextFormatUsesUTCTime(t *testing.T) {
	var out bytes.Buffer
	logger, err := New(&out, "TEXT", "INFO", "test")
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hello")

	line := out.String()
	if !strings.Contains(line, "msg=hello") || !strings.Contains(line, "Z ") {
		t.Errorf("unexpected text output: %q", line)
	}
}
