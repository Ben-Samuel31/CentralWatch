// Package runner executes CentralWatch scenario steps without depending on storage or UI.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"CentralWatch/internal/domain"
)

const maxResponseBytes = 1 << 20 // 1 MiB is enough for diagnostics without retaining unbounded data.

type Executor struct{ Client *http.Client }

// Auth is resolved immediately before a request runs. It is intentionally not
// persisted in scenario definitions or results.
type Auth struct {
	Type     domain.AuthType
	Name     string
	In       string
	Username string
	Secret   string
}

func New() *Executor { return &Executor{Client: &http.Client{Timeout: 15 * time.Second}} }

func (e *Executor) Execute(ctx context.Context, step domain.Step, baseURL string, variables map[string]string, auth Auth) (domain.StepResult, map[string]string) {
	started := time.Now()
	result := domain.StepResult{Step: step, Status: domain.RunFailed, ResponseHeaders: map[string]string{}}
	defer func() { result.DurationMS = time.Since(started).Milliseconds() }()
	for name, value := range step.Variables {
		variables[name] = interpolate(value, variables)
	}

	target, err := resolveURL(baseURL, interpolate(step.Path, variables))
	if err != nil {
		result.Error = fmt.Sprintf("The request address is not valid: %v", err)
		return result, variables
	}
	var body io.Reader
	contentType := ""
	switch step.BodyMode {
	case "urlencoded":
		values := url.Values{}
		for _, field := range step.FormFields {
			values.Add(field.Name, interpolate(field.Value, variables))
		}
		body = strings.NewReader(values.Encode())
		contentType = "application/x-www-form-urlencoded"
	case "formdata":
		var data bytes.Buffer
		writer := multipart.NewWriter(&data)
		for _, field := range step.FormFields {
			if field.FilePath == "" {
				if err := writer.WriteField(field.Name, interpolate(field.Value, variables)); err != nil {
					result.Error = fmt.Sprintf("The form body could not be prepared: %v", err)
					return result, variables
				}
				continue
			}
			file, err := os.Open(interpolate(field.FilePath, variables))
			if err != nil {
				result.Error = fmt.Sprintf("The upload file for %s could not be opened: %v", field.Name, err)
				return result, variables
			}
			part, err := writer.CreateFormFile(field.Name, file.Name())
			if err == nil {
				_, err = io.Copy(part, file)
			}
			_ = file.Close()
			if err != nil {
				result.Error = fmt.Sprintf("The upload file for %s could not be prepared: %v", field.Name, err)
				return result, variables
			}
		}
		if err := writer.Close(); err != nil {
			result.Error = fmt.Sprintf("The form body could not be completed: %v", err)
			return result, variables
		}
		body = &data
		contentType = writer.FormDataContentType()
	case "", "json":
		if step.Body != nil {
			data, marshalErr := json.Marshal(interpolateValue(step.Body, variables))
			if marshalErr != nil {
				result.Error = fmt.Sprintf("The request body could not be prepared: %v", marshalErr)
				return result, variables
			}
			body = bytes.NewReader(data)
		}
	}
	timeout := 15 * time.Second
	if step.TimeoutMS > 0 {
		timeout = time.Duration(step.TimeoutMS) * time.Millisecond
	}
	requestContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestContext, strings.ToUpper(step.Method), target, body)
	if err != nil {
		result.Error = fmt.Sprintf("The request could not be created: %v", err)
		return result, variables
	}
	for key, value := range step.Headers {
		req.Header.Set(key, interpolate(value, variables))
	}
	applyAuth(req, auth)
	if contentType != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", contentType)
	} else if step.Body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	client := *e.Client
	client.Timeout = timeout
	resp, err := client.Do(req)
	if err != nil {
		result.Error = fmt.Sprintf("The request did not finish: %v", err)
		return result, variables
	}
	defer resp.Body.Close()
	result.ResponseStatus = resp.StatusCode
	for key, values := range resp.Header {
		result.ResponseHeaders[key] = strings.Join(values, ", ")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		result.Error = fmt.Sprintf("The response could not be read: %v", err)
		return result, variables
	}
	if len(data) > maxResponseBytes {
		result.Error = "The response is larger than the 1 MiB safety limit"
		return result, variables
	}
	result.ResponseBody = string(data)

	var payload any
	_ = json.Unmarshal(data, &payload) // Assertions can still run against status/time when body is not JSON.
	allPassed := true
	for _, assertion := range step.Assertions {
		assertionResult := evaluate(assertion, resp.StatusCode, result.DurationMS, payload, result.ResponseHeaders)
		result.AssertionResults = append(result.AssertionResults, assertionResult)
		allPassed = allPassed && assertionResult.Passed
	}
	if step.Baseline != nil {
		baselineResult := evaluateBaseline(*step.Baseline, payload)
		result.AssertionResults = append(result.AssertionResults, baselineResult)
		allPassed = allPassed && baselineResult.Passed
	}
	if allPassed {
		result.Status = domain.RunPassed
	} else {
		result.Error = firstFailure(result.AssertionResults)
	}
	for _, capture := range step.Captures {
		if value, found := jsonValue(payload, capture.Path); found {
			variables[capture.Name] = fmt.Sprint(value)
		}
	}
	return result, variables
}

// NewResponseBaseline validates and scrubs a JSON response before it is saved.
// Values under token/password/secret-like fields are never retained.
func NewResponseBaseline(body string, ignoredPaths []string) (domain.ResponseBaseline, error) {
	var payload any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return domain.ResponseBaseline{}, fmt.Errorf("only JSON responses can be used as a baseline")
	}
	clean, err := json.Marshal(scrubSensitive(payload))
	if err != nil {
		return domain.ResponseBaseline{}, fmt.Errorf("prepare baseline: %w", err)
	}
	ignored := []string{}
	seen := map[string]bool{}
	for _, path := range ignoredPaths {
		path = strings.TrimSpace(path)
		if path != "" && !seen[path] {
			ignored = append(ignored, path)
			seen[path] = true
		}
	}
	return domain.ResponseBaseline{Body: string(clean), IgnorePaths: ignored, SavedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

func evaluateBaseline(baseline domain.ResponseBaseline, payload any) domain.AssertionResult {
	assertion := domain.Assertion{ID: "response-baseline", Kind: "response_baseline", Message: "Response matches approved baseline"}
	result := domain.AssertionResult{Assertion: assertion, Expected: "approved response baseline", Message: assertion.Message}
	var approved any
	if err := json.Unmarshal([]byte(baseline.Body), &approved); err != nil {
		result.Actual, result.Message = "invalid baseline", "The approved response baseline is invalid. Save it again from a successful run."
		return result
	}
	if payload == nil {
		result.Actual, result.Message = "non-JSON response", "The response is not JSON and cannot be compared with the approved baseline."
		return result
	}
	approved = removeIgnoredPaths(scrubSensitive(approved), baseline.IgnorePaths)
	actual := removeIgnoredPaths(scrubSensitive(payload), baseline.IgnorePaths)
	result.Passed = reflect.DeepEqual(approved, actual)
	if result.Passed {
		result.Actual = "matches approved response"
		return result
	}
	result.Actual = "response changed"
	result.Message = "Response differs from the approved baseline. Inspect the response and approve an intentional change."
	return result
}

func scrubSensitive(value any) any {
	switch item := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(item))
		for key, child := range item {
			lower := strings.ToLower(strings.ReplaceAll(key, "_", ""))
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "authorization") || strings.Contains(lower, "apikey") || strings.Contains(lower, "credential") {
				copy[key] = "[redacted]"
			} else {
				copy[key] = scrubSensitive(child)
			}
		}
		return copy
	case []any:
		copy := make([]any, len(item))
		for index := range item {
			copy[index] = scrubSensitive(item[index])
		}
		return copy
	default:
		return value
	}
}

func removeIgnoredPaths(value any, paths []string) any {
	data, _ := json.Marshal(value)
	var copy any
	_ = json.Unmarshal(data, &copy)
	for _, path := range paths {
		removeJSONPath(copy, path)
	}
	return copy
}

func removeJSONPath(value any, path string) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$")
	path = regexp.MustCompile(`\[([0-9]+)\]`).ReplaceAllString(path, ".$1")
	parts := []string{}
	for _, part := range strings.Split(path, ".") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return
	}
	current := value
	for _, part := range parts[:len(parts)-1] {
		if index, err := strconv.Atoi(part); err == nil {
			array, ok := current.([]any)
			if !ok || index < 0 || index >= len(array) {
				return
			}
			current = array[index]
		} else {
			object, ok := current.(map[string]any)
			if !ok {
				return
			}
			next, ok := object[part]
			if !ok {
				return
			}
			current = next
		}
	}
	last := parts[len(parts)-1]
	if object, ok := current.(map[string]any); ok {
		delete(object, last)
		return
	}
	if index, err := strconv.Atoi(last); err == nil {
		if array, ok := current.([]any); ok && index >= 0 && index < len(array) {
			array[index] = nil
		}
	}
}

func applyAuth(req *http.Request, auth Auth) {
	if auth.Secret == "" {
		return
	}
	switch auth.Type {
	case domain.BearerAuth:
		if req.Header.Get("Authorization") == "" {
			req.Header.Set("Authorization", "Bearer "+auth.Secret)
		}
	case domain.BasicAuth:
		if req.Header.Get("Authorization") == "" {
			req.SetBasicAuth(auth.Username, auth.Secret)
		}
	case domain.APIKeyAuth:
		name := auth.Name
		if name == "" {
			name = "X-API-Key"
		}
		if auth.In == "query" {
			query := req.URL.Query()
			if !query.Has(name) {
				query.Set(name, auth.Secret)
				req.URL.RawQuery = query.Encode()
			}
		} else if req.Header.Get(name) == "" {
			req.Header.Set(name, auth.Secret)
		}
	}
}

func evaluate(assertion domain.Assertion, status int, duration int64, payload any, headers map[string]string) domain.AssertionResult {
	result := domain.AssertionResult{Assertion: assertion, Expected: assertion.Expected, Message: assertion.Message}
	switch assertion.Kind {
	case domain.StatusAssertion:
		expected, err := strconv.Atoi(assertion.Expected)
		result.Actual = strconv.Itoa(status)
		result.Passed = err == nil && status == expected
	case domain.DurationUnderAssertion:
		expected, err := strconv.ParseInt(assertion.Expected, 10, 64)
		result.Actual = fmt.Sprintf("%dms", duration)
		result.Passed = err == nil && duration <= expected
	case domain.FieldExistsAssertion:
		value, found := jsonValue(payload, assertion.Path)
		result.Actual = fmt.Sprint(value)
		result.Passed = found
	case domain.FieldEqualsAssertion:
		value, found := jsonValue(payload, assertion.Path)
		result.Actual = fmt.Sprint(value)
		result.Passed = found && fmt.Sprint(value) == assertion.Expected
	case domain.HeaderEqualsAssertion:
		for name, value := range headers {
			if strings.EqualFold(name, assertion.Path) {
				result.Actual = value
				result.Passed = value == assertion.Expected
				break
			}
		}
	case domain.FieldTypeAssertion:
		value, found := jsonValue(payload, assertion.Path)
		result.Actual = jsonType(value)
		result.Passed = found && result.Actual == strings.ToLower(assertion.Expected)
	case domain.ArrayMinLengthAssertion:
		value, found := jsonValue(payload, assertion.Path)
		expected, err := strconv.Atoi(assertion.Expected)
		items, array := value.([]any)
		result.Actual = fmt.Sprintf("%d", len(items))
		result.Passed = found && array && err == nil && len(items) >= expected
	case domain.SchemaShapeAssertion:
		value, found := jsonValue(payload, assertion.Path)
		required := strings.Split(assertion.Expected, ",")
		missing := []string{}
		for _, field := range required {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			if _, exists := jsonValue(value, field); !exists {
				missing = append(missing, field)
			}
		}
		result.Actual = "shape matches"
		if len(missing) > 0 {
			result.Actual = "missing: " + strings.Join(missing, ", ")
		}
		result.Passed = found && len(missing) == 0
	default:
		result.Message = "This expectation type is not supported yet"
	}
	if !result.Passed && result.Message == "" {
		result.Message = fmt.Sprintf("Expected %s but received %s", result.Expected, result.Actual)
	}
	return result
}

func jsonType(value any) string {
	switch value.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	}
	return "unknown"
}

func resolveURL(base, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("base URL must include http:// or https://")
	}
	p, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	return u.ResolveReference(p).String(), nil
}
func interpolate(value string, variables map[string]string) string {
	for key, replacement := range variables {
		value = strings.ReplaceAll(value, "{{"+key+"}}", replacement)
	}
	return value
}
func interpolateValue(value any, variables map[string]string) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	return json.RawMessage(interpolate(string(data), variables))
}
func jsonValue(value any, path string) (any, bool) {
	current := value
	path = strings.TrimPrefix(path, "$")
	// Convert familiar array notation (items[0].id) into path tokens.
	path = regexp.MustCompile(`\[([0-9]+)\]`).ReplaceAllString(path, ".$1")
	for _, key := range strings.Split(path, ".") {
		if key == "" {
			continue
		}
		if index, err := strconv.Atoi(key); err == nil {
			array, ok := current.([]any)
			if !ok || index < 0 || index >= len(array) {
				return nil, false
			}
			current = array[index]
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
func firstFailure(results []domain.AssertionResult) string {
	for _, result := range results {
		if !result.Passed {
			if result.Message != "" {
				return result.Message
			}
			return fmt.Sprintf("Expectation failed: %s", result.Assertion.Message)
		}
	}
	return "Expectation failed"
}
