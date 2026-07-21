package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"CentralWatch/internal/domain"
)

func TestJSONValueSupportsArrayIndexes(t *testing.T) {
	payload := map[string]any{"items": []any{map[string]any{"id": "first"}}}
	value, found := jsonValue(payload, "items[0].id")
	if !found || value != "first" {
		t.Fatalf("expected first item id, got %#v (found=%t)", value, found)
	}
}

func TestExecuteSupportsHeaderAndJSONTypeAssertions(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":7}],"active":true}`))
	}))
	defer target.Close()
	step := domain.Step{Method: http.MethodGet, Path: "/check", Assertions: []domain.Assertion{
		{Kind: domain.HeaderEqualsAssertion, Path: "content-type", Expected: "application/json"},
		{Kind: domain.FieldTypeAssertion, Path: "items", Expected: "array"},
		{Kind: domain.FieldTypeAssertion, Path: "items[0].id", Expected: "number"},
		{Kind: domain.FieldTypeAssertion, Path: "active", Expected: "boolean"},
	}}
	result, _ := New().Execute(context.Background(), step, target.URL, map[string]string{}, Auth{})
	if result.Status != domain.RunPassed {
		t.Fatalf("new assertions should pass against live response: %#v", result)
	}
	if len(result.AssertionResults) != 4 {
		t.Fatalf("expected four assertion results, got %#v", result.AssertionResults)
	}
}

func TestExecuteComparesApprovedResponseBaselineAndIgnoresVolatilePaths(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"new-id","name":"Ada","token":"live-secret"}`))
	}))
	defer target.Close()
	baseline, err := NewResponseBaseline(`{"id":"old-id","name":"Ada","token":"saved-secret"}`, []string{"id"})
	if err != nil {
		t.Fatalf("create baseline: %v", err)
	}
	if strings.Contains(baseline.Body, "saved-secret") {
		t.Fatalf("baseline retained a secret: %s", baseline.Body)
	}
	step := domain.Step{Method: http.MethodGet, Path: "/check", Baseline: &baseline}
	result, _ := New().Execute(context.Background(), step, target.URL, map[string]string{}, Auth{})
	if result.Status != domain.RunPassed || len(result.AssertionResults) != 1 || !result.AssertionResults[0].Passed {
		t.Fatalf("expected ignored volatile value and scrubbed token to pass: %#v", result)
	}

	step.Baseline.IgnorePaths = nil
	result, _ = New().Execute(context.Background(), step, target.URL, map[string]string{}, Auth{})
	if result.Status != domain.RunFailed || result.AssertionResults[0].Actual != "response changed" {
		t.Fatalf("expected changed baseline to fail: %#v", result)
	}
}

func TestExecuteSupportsEncodedAndMultipartForms(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/encoded" {
			if err := r.ParseForm(); err != nil || r.Form.Get("name") != "Ada" {
				http.Error(w, "invalid encoded form", http.StatusBadRequest)
				return
			}
		}
		if r.URL.Path == "/multipart" {
			if err := r.ParseMultipartForm(1024); err != nil || r.FormValue("name") != "Ada" {
				http.Error(w, "invalid multipart form", http.StatusBadRequest)
				return
			}
			files := r.MultipartForm.File["document"]
			if len(files) != 1 || files[0].Filename != "note.txt" {
				http.Error(w, "missing upload file", http.StatusBadRequest)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	filePath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write upload file: %v", err)
	}
	executor := New()
	for _, step := range []domain.Step{
		{Method: http.MethodPost, Path: "/encoded", BodyMode: "urlencoded", FormFields: []domain.FormField{{Name: "name", Value: "Ada"}}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "204"}}},
		{Method: http.MethodPost, Path: "/multipart", BodyMode: "formdata", FormFields: []domain.FormField{{Name: "name", Value: "Ada"}, {Name: "document", FilePath: filePath}}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "204"}}},
	} {
		result, _ := executor.Execute(context.Background(), step, target.URL, map[string]string{}, Auth{})
		if result.Status != domain.RunPassed {
			t.Fatalf("form request failed: %#v", result)
		}
	}
}
