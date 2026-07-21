package tester

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunTestMatchesNestedExpectedBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event":{"title":"created","id":7},"ok":true}`))
	}))
	defer server.Close()

	result := RunTest(TestCase{
		Name:           "nested response",
		Method:         http.MethodGet,
		URL:            server.URL,
		ExpectedStatus: http.StatusOK,
		ExpectedBody: map[string]any{
			"event": map[string]any{"title": "created"},
			"ok":    true,
		},
	})

	if !result.Passed {
		t.Fatalf("expected test to pass, got error: %s", result.Error)
	}
}

func TestRunTestRejectsMissingNestedExpectedKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event":{"title":"created"}}`))
	}))
	defer server.Close()

	result := RunTest(TestCase{
		Method:         http.MethodGet,
		URL:            server.URL,
		ExpectedStatus: http.StatusOK,
		ExpectedBody:   map[string]any{"event": map[string]any{"id": 7}},
	})

	if result.Passed || result.Error != "key event.missing expected key: id" {
		t.Fatalf("expected a missing nested-key failure, got passed=%t error=%q", result.Passed, result.Error)
	}
}

func TestRunTestNormalizesNumericExpectedValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"count":2}`))
	}))
	defer server.Close()

	result := RunTest(TestCase{
		Method:         http.MethodGet,
		URL:            server.URL,
		ExpectedStatus: http.StatusOK,
		ExpectedBody:   map[string]any{"count": 2},
	})

	if !result.Passed {
		t.Fatalf("expected numeric comparison to pass, got error: %s", result.Error)
	}
}

func TestRunTestRecordsDurationForInvalidURL(t *testing.T) {
	result := RunTest(TestCase{Method: http.MethodGet, URL: "://invalid"})
	if result.Error == "" {
		t.Fatal("expected invalid URL to fail")
	}
	if result.Duration <= 0 {
		t.Fatal("expected failure duration to be recorded")
	}
}
