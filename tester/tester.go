package tester

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"time"
)

type TestCase struct {
	ID             int64             `json:"id,omitempty"`
	Name           string            `json:"name"`
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers"`
	Body           any               `json:"body"`
	ExpectedStatus int               `json:"expected_status"`
	ExpectedBody   map[string]any    `json:"expected_body,omitempty"`
	Description    string            `json:"description"`
}

type TestResult struct {
	TestCase TestCase      `json:"test_case"`
	Passed   bool          `json:"passed"`
	Status   int           `json:"status"`
	Error    string        `json:"error,omitempty"`
	Duration time.Duration `json:"duration"`
	Response string        `json:"response,omitempty"`
}

func RunTest(tc TestCase) (result TestResult) {
	start := time.Now()
	result = TestResult{TestCase: tc}
	defer func() { result.Duration = time.Since(start) }()

	var bodyReader io.Reader
	if tc.Body != nil {
		bodyBytes, err := json.Marshal(tc.Body)
		if err != nil {
			result.Error = fmt.Sprintf("failed to marshal body: %v", err)
			return result
		}
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequest(tc.Method, tc.URL, bodyReader)
	if err != nil {
		result.Error = fmt.Sprintf("failed to create request: %v", err)
		return result
	}

	for k, v := range tc.Headers {
		req.Header.Set(k, v)
	}
	if tc.Body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)

	if err != nil {
		result.Error = fmt.Sprintf("request failed: %v", err)
		return result
	}
	defer resp.Body.Close()

	result.Status = resp.StatusCode

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		result.Error = fmt.Sprintf("failed to read response body: %v", err)
		return result
	}
	result.Response = string(respBody)

	if tc.ExpectedStatus != 0 && resp.StatusCode != tc.ExpectedStatus {
		result.Passed = false
		result.Error = fmt.Sprintf("expected status %d, got %d", tc.ExpectedStatus, resp.StatusCode)
		return result
	}

	if tc.ExpectedBody != nil {
		var actualBody map[string]any
		err := json.Unmarshal(respBody, &actualBody)
		if err != nil {
			result.Passed = false
			result.Error = fmt.Sprintf("failed to unmarshal response body: %v", err)
			return result
		}

		if err := matchesExpectedBody(actualBody, tc.ExpectedBody); err != nil {
			result.Passed = false
			result.Error = err.Error()
			return result
		}
	}

	result.Passed = true
	return result
}

func matchesExpectedBody(actual, expected map[string]any) error {
	for key, expectedValue := range expected {
		actualValue, ok := actual[key]
		if !ok {
			return fmt.Errorf("missing expected key: %s", key)
		}
		if expectedMap, ok := expectedValue.(map[string]any); ok {
			actualMap, ok := actualValue.(map[string]any)
			if !ok {
				return fmt.Errorf("key %s: expected object, got %T", key, actualValue)
			}
			if err := matchesExpectedBody(actualMap, expectedMap); err != nil {
				return fmt.Errorf("key %s.%w", key, err)
			}
			continue
		}

		if !reflect.DeepEqual(normalizeJSONValue(actualValue), normalizeJSONValue(expectedValue)) {
			return fmt.Errorf("key %s: expected %v, got %v", key, expectedValue, actualValue)
		}
	}
	return nil
}

func normalizeJSONValue(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return value
	}
	return normalized
}

func RunTests(tests []TestCase) []TestResult {
	results := make([]TestResult, 0, len(tests))
	for _, tc := range tests {
		fmt.Printf("Running test: %s... ", tc.Name)
		res := RunTest(tc)
		if res.Passed {
			fmt.Println("PASSED")
		} else {
			fmt.Printf("FAILED (%s)\n", res.Error)
		}
		results = append(results, res)
	}
	return results
}

func SaveResultsToFile(results []TestResult, filename string) error {
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filename, data, 0644)
}

func LoadTestsFromFile(filename string) ([]TestCase, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var tests []TestCase
	err = json.Unmarshal(data, &tests)
	return tests, err
}
