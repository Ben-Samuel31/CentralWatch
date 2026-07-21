package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"CentralWatch/internal/domain"
)

func TestRunScenarioPersistsAnEndToEndResult(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event":{"id":"evt-42","title":"Team meetup"}}`))
	}))
	defer target.Close()

	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	if err := application.store.SaveEnvironment(domain.Environment{
		ID: "test", ServiceID: "events", Name: "Test", BaseURL: target.URL,
	}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario := domain.Scenario{
		ID: "e2e", ServiceID: "events", Name: "Event is returned", Enabled: true,
		Steps: []domain.Step{{
			ID: "fetch", Name: "Load the event", Method: http.MethodGet, Path: "/events",
			Captures: []domain.Capture{{Name: "eventID", Path: "event.id"}},
			Assertions: []domain.Assertion{
				{ID: "status", Kind: domain.StatusAssertion, Expected: "200", Message: "The response is successful"},
				{ID: "title", Kind: domain.FieldEqualsAssertion, Path: "event.title", Expected: "Team meetup", Message: "The event title is correct"},
			},
		}},
	}
	if _, err := application.SaveScenario(scenario); err != nil {
		t.Fatalf("save scenario: %v", err)
	}

	runs, err := application.RunScenarios([]string{scenario.ID}, "test")
	if err != nil {
		t.Fatalf("run scenario: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != domain.RunPassed {
		t.Fatalf("expected one passed run, got %#v", runs)
	}
	if runs[0].PassedAssertions != 2 || runs[0].TotalAssertions != 2 {
		t.Fatalf("unexpected assertion summary: %#v", runs[0])
	}

	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("read dashboard: %v", err)
	}
	if len(dashboard.Runs) != 1 || dashboard.Runs[0].ScenarioID != scenario.ID {
		t.Fatalf("expected persisted run in dashboard, got %#v", dashboard.Runs)
	}
	detail, err := application.GetRun(dashboard.Runs[0].ID)
	if err != nil {
		t.Fatalf("get persisted run detail: %v", err)
	}
	if len(detail.StepResults) != 1 || detail.StepResults[0].ResponseStatus != http.StatusOK {
		t.Fatalf("expected persisted step details, got %#v", detail.StepResults)
	}
}

func TestSaveResponseBaselineUsesRecordedResponseAndAffectsLaterRuns(t *testing.T) {
	response := `{"id":"first","name":"Ada","token":"do-not-store"}`
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	defer target.Close()
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	if err := application.store.SaveEnvironment(domain.Environment{ID: "test", ServiceID: "events", Name: "Test", BaseURL: target.URL}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario, err := application.SaveScenario(domain.Scenario{ID: "baseline", ServiceID: "events", Name: "Baseline check", Enabled: true, Steps: []domain.Step{{ID: "load", Name: "Load", Method: http.MethodGet, Path: "/", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	runs, err := application.RunScenarios([]string{scenario.ID}, "test")
	if err != nil || len(runs) != 1 {
		t.Fatalf("run scenario: %#v %v", runs, err)
	}
	saved, err := application.SaveResponseBaseline(runs[0].ID, "load", []string{"id"})
	if err != nil {
		t.Fatalf("save baseline: %v", err)
	}
	if saved.Steps[0].Baseline == nil || strings.Contains(saved.Steps[0].Baseline.Body, "do-not-store") {
		t.Fatalf("expected scrubbed saved baseline: %#v", saved.Steps[0].Baseline)
	}
	response = `{"id":"second","name":"Ada","token":"new-secret"}`
	runs, err = application.RunScenarios([]string{scenario.ID}, "test")
	if err != nil || runs[0].Status != domain.RunPassed || runs[0].TotalAssertions != 2 {
		t.Fatalf("expected baseline run to pass with ignored id: %#v %v", runs, err)
	}
	response = `{"id":"third","name":"Grace","token":"new-secret"}`
	runs, err = application.RunScenarios([]string{scenario.ID}, "test")
	if err != nil || runs[0].Status != domain.RunFailed {
		t.Fatalf("expected changed baseline to fail: %#v %v", runs, err)
	}
}

func TestSaveServiceAndEnvironmentAppearOnDashboard(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	service, err := application.SaveService(domain.Service{
		Name: "Billing API", Description: "Charges and invoices", DefaultBaseURL: "https://billing.example.com",
	})
	if err != nil {
		t.Fatalf("save service: %v", err)
	}
	environment, err := application.SaveEnvironment(domain.Environment{
		ServiceID: service.ID, Name: "Staging", BaseURL: "https://staging.billing.example.com",
	})
	if err != nil {
		t.Fatalf("save environment: %v", err)
	}

	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("read dashboard: %v", err)
	}
	if !containsService(dashboard.Services, service.ID) {
		t.Fatalf("expected saved service in dashboard, got %#v", dashboard.Services)
	}
	if !containsEnvironment(dashboard.Environments, environment.ID) {
		t.Fatalf("expected saved environment in dashboard, got %#v", dashboard.Environments)
	}
}

func TestSaveServiceRejectsInvalidBaseURL(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	if _, err := application.SaveService(domain.Service{Name: "Invalid", DefaultBaseURL: "not-a-url"}); err == nil {
		t.Fatal("expected invalid base URL to be rejected")
	}
}

func TestSaveEnvironmentRejectsUnknownService(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	if _, err := application.SaveEnvironment(domain.Environment{ServiceID: "missing", Name: "Local", BaseURL: "http://localhost:8080"}); err == nil {
		t.Fatal("expected an unknown service to be rejected")
	}
}

func TestRunScenarioRejectsEnvironmentFromAnotherService(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	service, err := application.SaveService(domain.Service{Name: "Other API", DefaultBaseURL: "https://other.example.com"})
	if err != nil {
		t.Fatalf("save service: %v", err)
	}
	if _, err := application.SaveEnvironment(domain.Environment{ID: "other-environment", ServiceID: service.ID, Name: "Other", BaseURL: "https://other.example.com"}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	if _, err := application.RunScenarios([]string{"event-create"}, "other-environment"); err == nil {
		t.Fatal("expected a scenario to reject an environment from a different service")
	}
}

func TestSaveScenarioRejectsIncompleteBuilderInput(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	cases := []struct {
		name     string
		scenario domain.Scenario
	}{
		{name: "missing scenario name", scenario: domain.Scenario{ServiceID: "events", Steps: []domain.Step{{Name: "Fetch", Method: http.MethodGet, Path: "/events", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}}},
		{name: "missing step path", scenario: domain.Scenario{Name: "List events", ServiceID: "events", Steps: []domain.Step{{Name: "Fetch", Method: http.MethodGet, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}}},
		{name: "missing field path", scenario: domain.Scenario{Name: "List events", ServiceID: "events", Steps: []domain.Step{{Name: "Fetch", Method: http.MethodGet, Path: "/events", Assertions: []domain.Assertion{{Kind: domain.FieldEqualsAssertion, Expected: "ready"}}}}}},
		{name: "invalid timeout expectation", scenario: domain.Scenario{Name: "List events", ServiceID: "events", Steps: []domain.Step{{Name: "Fetch", Method: http.MethodGet, Path: "/events", Assertions: []domain.Assertion{{Kind: domain.DurationUnderAssertion, Expected: "fast"}}}}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := application.SaveScenario(testCase.scenario); err == nil {
				t.Fatal("expected invalid scenario to be rejected")
			}
		})
	}
}

func TestDeleteScenarioRetainsRunHistory(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	scenario, err := application.SaveScenario(domain.Scenario{Name: "Disposable check", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Check", Method: http.MethodGet, Path: "/health", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	if err := application.store.SaveRun(domain.Run{RunSummary: domain.RunSummary{ID: "historical-run", ScenarioID: scenario.ID, ScenarioName: scenario.Name, EnvironmentName: "Local", Status: domain.RunPassed, StartedAt: time.Now().UTC().Format(time.RFC1123)}, EnvironmentID: "local"}); err != nil {
		t.Fatalf("save run: %v", err)
	}
	if err := application.DeleteScenario(scenario.ID); err != nil {
		t.Fatalf("delete scenario: %v", err)
	}
	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("get dashboard: %v", err)
	}
	if containsScenario(dashboard.Scenarios, scenario.ID) {
		t.Fatalf("deleted scenario remains in dashboard: %#v", dashboard.Scenarios)
	}
	if len(dashboard.Runs) != 1 || dashboard.Runs[0].ID != "historical-run" {
		t.Fatalf("expected preserved run history, got %#v", dashboard.Runs)
	}
}

func TestDeleteServiceRetainsRunHistory(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	if err := application.store.SaveRun(domain.Run{RunSummary: domain.RunSummary{ID: "service-history", ScenarioID: "event-create", ScenarioName: "A new event can be published", EnvironmentName: "Local", Status: domain.RunPassed, StartedAt: time.Now().UTC().Format(time.RFC1123)}, EnvironmentID: "local"}); err != nil {
		t.Fatalf("save run: %v", err)
	}
	if err := application.DeleteService("events"); err != nil {
		t.Fatalf("delete service with history: %v", err)
	}
	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if len(dashboard.Services) != 0 || len(dashboard.Runs) != 1 || dashboard.Runs[0].ID != "service-history" {
		t.Fatalf("service deletion should retain only history, got %#v", dashboard)
	}
}

func TestCheckRunReadinessReportsBlockingConditions(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	if _, err := application.SaveEnvironment(domain.Environment{ID: "production", ServiceID: "events", Name: "Production", BaseURL: "https://api.example.com", IsProduction: true, Auth: domain.EnvironmentAuth{Type: domain.BearerAuth, SecretRef: "environment:production:auth"}}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario, err := application.SaveScenario(domain.Scenario{Name: "Needs setup", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Send data", Method: http.MethodPost, Path: "/items/{{missingValue}}", UnsupportedReason: "Postman formdata request bodies are not supported yet", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	report, err := application.CheckRunReadiness([]string{scenario.ID}, "production")
	if err != nil {
		t.Fatalf("check readiness: %v", err)
	}
	if report.Ready || len(report.Issues) != 4 {
		t.Fatalf("expected four blocking issues, got %#v", report)
	}
}

func TestCheckRunReadinessAllowsEarlierCaptures(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	scenario, err := application.SaveScenario(domain.Scenario{Name: "Capture then use", ServiceID: "events", Enabled: true, Steps: []domain.Step{
		{Name: "Get token", Method: http.MethodGet, Path: "/token", Captures: []domain.Capture{{Name: "token", Path: "token"}}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}},
		{Name: "Use token", Method: http.MethodGet, Path: "/protected", Headers: map[string]string{"Authorization": "Bearer {{token}}"}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}},
	}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	report, err := application.CheckRunReadiness([]string{scenario.ID}, "local")
	if err != nil || !report.Ready {
		t.Fatalf("expected captured variable to be ready, report=%#v err=%v", report, err)
	}
}

func TestCancelActiveRunsCancelsTheInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer target.Close()

	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	if _, err := application.SaveEnvironment(domain.Environment{ID: "slow", ServiceID: "events", Name: "Slow", BaseURL: target.URL}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario, err := application.SaveScenario(domain.Scenario{Name: "Slow endpoint", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Wait", Method: http.MethodGet, Path: "/slow", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200", Message: "Returns successfully"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}

	done := make(chan []domain.RunSummary, 1)
	go func() {
		runs, runErr := application.RunScenarios([]string{scenario.ID}, "slow")
		if runErr != nil {
			t.Errorf("run scenario: %v", runErr)
		}
		done <- runs
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	if count := application.CancelActiveRuns(); count != 1 {
		t.Fatalf("expected one active batch to cancel, got %d", count)
	}
	select {
	case runs := <-done:
		if len(runs) != 1 || runs[0].Status != domain.RunCancelled {
			t.Fatalf("expected a cancelled result, got %#v", runs)
		}
	case <-time.After(time.Second):
		t.Fatal("run did not stop after cancellation")
	}
}

func TestAuthenticatedRunsUseAndRedactTheStoredSecret(t *testing.T) {
	const secret = "top-secret-token"
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			http.Error(w, "missing authentication", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"authorization":%q}`, r.Header.Get("Authorization"))))
	}))
	defer target.Close()

	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	application.secretStore = memorySecrets{"environment:secured:auth": secret}
	if _, err := application.SaveEnvironment(domain.Environment{ID: "secured", ServiceID: "events", Name: "Secured", BaseURL: target.URL, Auth: domain.EnvironmentAuth{Type: domain.BearerAuth, SecretRef: "environment:secured:auth"}}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario, err := application.SaveScenario(domain.Scenario{Name: "Authenticated endpoint", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Load secured data", Method: http.MethodGet, Path: "/secured", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200", Message: "Response is successful"}, {Kind: domain.FieldEqualsAssertion, Path: "authorization", Expected: "Bearer " + secret, Message: "Authorization is applied"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	runs, err := application.RunScenarios([]string{scenario.ID}, "secured")
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunPassed {
		t.Fatalf("run authenticated scenario: runs=%#v err=%v", runs, err)
	}
	detail, err := application.GetRun(runs[0].ID)
	if err != nil {
		t.Fatalf("get run detail: %v", err)
	}
	if stringContains(fmt.Sprintf("%#v", detail), secret) {
		t.Fatalf("secret leaked into persisted run detail: %#v", detail)
	}
}

func TestOAuthClientCredentialsGetsAndCachesBearerToken(t *testing.T) {
	tokenCalls := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokenCalls++
			user, password, ok := r.BasicAuth()
			if !ok || user != "client-id" || password != "client-secret" || r.FormValue("grant_type") != "client_credentials" {
				http.Error(w, "invalid client", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"short-lived-token","expires_in":300}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer short-lived-token" {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	application.secretStore = memorySecrets{"environment:oauth:auth": "client-secret"}
	if err := application.store.SaveEnvironment(domain.Environment{ID: "oauth", ServiceID: "events", Name: "OAuth", BaseURL: target.URL, Auth: domain.EnvironmentAuth{Type: domain.OAuthClientCredentialsAuth, TokenURL: target.URL + "/token", ClientID: "client-id", SecretRef: "environment:oauth:auth"}}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	scenario, err := application.SaveScenario(domain.Scenario{ID: "oauth-check", ServiceID: "events", Name: "OAuth check", Enabled: true, Steps: []domain.Step{{ID: "first", Name: "First", Method: http.MethodGet, Path: "/resource", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}, {ID: "second", Name: "Second", Method: http.MethodGet, Path: "/resource", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save scenario: %v", err)
	}
	runs, err := application.RunScenarios([]string{scenario.ID}, "oauth")
	if err != nil || len(runs) != 1 || runs[0].Status != domain.RunPassed || tokenCalls != 1 {
		t.Fatalf("expected one successful cached OAuth token request: runs=%#v calls=%d err=%v", runs, tokenCalls, err)
	}
}

func TestWorkspaceExportImportsWithoutSecretReferences(t *testing.T) {
	source, err := New(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatalf("create source application: %v", err)
	}
	defer source.Shutdown(nil)
	service, err := source.SaveService(domain.Service{Name: "Inventory API", DefaultBaseURL: "https://inventory.example.com"})
	if err != nil {
		t.Fatalf("save service: %v", err)
	}
	if _, err := source.SaveEnvironment(domain.Environment{ID: "inventory-staging", ServiceID: service.ID, Name: "Staging", BaseURL: "https://staging.inventory.example.com", Auth: domain.EnvironmentAuth{Type: domain.BearerAuth, SecretRef: "environment:inventory-staging:auth"}}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	if _, err := source.SaveScenario(domain.Scenario{Name: "Inventory health", ServiceID: service.ID, Steps: []domain.Step{{Name: "Health", Method: http.MethodGet, Path: "/health", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}}); err != nil {
		t.Fatalf("save scenario: %v", err)
	}

	exported, err := source.ExportWorkspace()
	if err != nil {
		t.Fatalf("export workspace: %v", err)
	}
	if strings.Contains(exported, "environment:inventory-staging:auth") || strings.Contains(exported, "top-secret-token") {
		t.Fatalf("export must not contain secret material: %s", exported)
	}
	target, err := New(filepath.Join(t.TempDir(), "target.db"))
	if err != nil {
		t.Fatalf("create target application: %v", err)
	}
	defer target.Shutdown(nil)
	summary, err := target.ImportWorkspace(exported)
	if err != nil {
		t.Fatalf("import workspace: %v", err)
	}
	if summary.Services < 2 || summary.Environments < 3 || summary.Scenarios < 2 {
		t.Fatalf("unexpected import summary: %#v", summary)
	}
	dashboard, err := target.GetDashboard()
	if err != nil {
		t.Fatalf("get imported dashboard: %v", err)
	}
	for _, environment := range dashboard.Environments {
		if environment.ID == "inventory-staging" && environment.Auth.SecretRef != "" {
			t.Fatalf("imported environment retained a secret reference: %#v", environment.Auth)
		}
	}
}

func TestPreviewPostmanCollectionCountsAllRequests(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)

	preview, err := application.PreviewPostmanCollection(`{
		"info": {"name": "Preview API", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"variable": [{"key": "baseUrl"}],
		"item": [
			{"name": "Simple GET", "request": {"method": "GET", "url": "{{baseUrl}}/health"}},
			{"name": "GraphQL", "request": {"method": "POST", "auth": {"type": "bearer"}, "body": {"mode": "graphql"}}},
			{"name": "Upload", "request": {"method": "POST", "body": {"mode": "formdata"}}},
			{"name": "Folder", "item": [{"name": "Nested GET", "request": {"method": "GET"}}]}
		]
	}`)
	if err != nil {
		t.Fatalf("preview collection: %v", err)
	}
	if preview.Requests != 4 || preview.GraphQLRequests != 1 || preview.BearerAuthRequests != 1 || preview.FormDataRequests != 1 {
		t.Fatalf("unexpected preview counts: %#v", preview)
	}
	if len(preview.Variables) != 1 || preview.Variables[0] != "baseUrl" {
		t.Fatalf("unexpected preview variables: %#v", preview.Variables)
	}
	if len(preview.UnsupportedRequests) != 0 {
		t.Fatalf("form-data requests should now be supported: %#v", preview.UnsupportedRequests)
	}
}

func TestRunScenarioChainSharesResponseCapturesWithoutPersistingThem(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"token":"chain-token"}`))
		case "/protected":
			if r.Header.Get("Authorization") != "Bearer chain-token" {
				http.Error(w, "missing chained token", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer target.Close()

	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	if _, err := application.SaveEnvironment(domain.Environment{ID: "chain", ServiceID: "events", Name: "Chain", BaseURL: target.URL}); err != nil {
		t.Fatalf("save environment: %v", err)
	}
	getToken, err := application.SaveScenario(domain.Scenario{Name: "Get token", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Get token", Method: http.MethodGet, Path: "/token", Captures: []domain.Capture{{Name: "sessionToken", Path: "token"}}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save token scenario: %v", err)
	}
	useToken, err := application.SaveScenario(domain.Scenario{Name: "Use token", ServiceID: "events", Enabled: true, Steps: []domain.Step{{Name: "Use token", Method: http.MethodGet, Path: "/protected", Headers: map[string]string{"Authorization": "Bearer {{sessionToken}}"}, Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}})
	if err != nil {
		t.Fatalf("save protected scenario: %v", err)
	}

	runs, err := application.RunScenarioChain([]string{getToken.ID, useToken.ID}, "chain")
	if err != nil || len(runs) != 2 || runs[0].Status != domain.RunPassed || runs[1].Status != domain.RunPassed {
		t.Fatalf("expected chained scenarios to pass, runs=%#v err=%v", runs, err)
	}
	environments, err := application.store.Environments()
	if err != nil {
		t.Fatalf("read environments: %v", err)
	}
	for _, environment := range environments {
		if environment.ID == "chain" && environment.Variables["sessionToken"] != "" {
			t.Fatalf("captured token must not be persisted: %#v", environment.Variables)
		}
	}
}

func TestPostmanCapturesConvertsResponseVariableScripts(t *testing.T) {
	events := []postmanEvent{{Listen: "test"}}
	events[0].Script.Exec = []string{
		`pm.collectionVariables.set("serviceToken", pm.response.json().data.generateServiceAuthToken.token);`,
		`pm.environment.set("vinToken", pm.response.json().token);`,
	}
	captures := postmanCaptures(events)
	if len(captures) != 2 || captures[0] != (domain.Capture{Name: "serviceToken", Path: "data.generateServiceAuthToken.token"}) || captures[1] != (domain.Capture{Name: "vinToken", Path: "token"}) {
		t.Fatalf("unexpected Postman captures: %#v", captures)
	}
}

func TestPostmanAssertionsConvertsCommonTests(t *testing.T) {
	events := []postmanEvent{{Listen: "test"}}
	events[0].Script.Exec = []string{
		`pm.response.to.have.status(201);`,
		`pm.expect(pm.response.responseTime).to.be.below(500);`,
		`pm.expect(pm.response.json().data.id).to.exist;`,
		`pm.expect(pm.response.json().data.state).to.eql("ready");`,
		`pm.expect(pm.response.json().data).to.have.property("token");`,
	}
	assertions := postmanAssertions(events)
	if len(assertions) != 5 {
		t.Fatalf("expected five assertions, got %#v", assertions)
	}
	want := []domain.Assertion{
		{Kind: domain.StatusAssertion, Expected: "201"},
		{Kind: domain.DurationUnderAssertion, Expected: "500"},
		{Kind: domain.FieldExistsAssertion, Path: "data.id"},
		{Kind: domain.FieldEqualsAssertion, Path: "data.state", Expected: "ready"},
		{Kind: domain.FieldExistsAssertion, Path: "data.token"},
	}
	for index, expected := range want {
		actual := assertions[index]
		if actual.Kind != expected.Kind || actual.Path != expected.Path || actual.Expected != expected.Expected {
			t.Fatalf("assertion %d: got %#v, want %#v", index, actual, expected)
		}
	}
}

func TestPostmanAuthConfigUsesConfigurationWithoutTokenValues(t *testing.T) {
	auth := postmanAuth{Type: "apikey"}
	auth.APIKey = append(auth.APIKey, struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}{Key: "key", Value: "X-Client-Key"}, struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}{Key: "in", Value: "header"})
	config := postmanAuthConfig(auth, "environment:test:auth")
	if config.Type != domain.APIKeyAuth || config.Name != "X-Client-Key" || config.In != "header" || config.SecretRef != "environment:test:auth" {
		t.Fatalf("unexpected imported auth config: %#v", config)
	}
}

func TestPostmanPreRequestVariablesOnlyConvertsLiteralAssignments(t *testing.T) {
	events := []postmanEvent{{Listen: "prerequest"}}
	events[0].Script.Exec = []string{`pm.variables.set("region", "in");`, `pm.variables.set("dynamic", Date.now());`}
	variables := postmanPreRequestVariables(events)
	if len(variables) != 1 || variables["region"] != "in" {
		t.Fatalf("unexpected pre-request variables: %#v", variables)
	}
}

func TestPostmanReimportUpdatesInsteadOfDuplicating(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	first := `{"info":{"_postman_id":"sync-collection","name":"Sync API","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"id":"request-1","name":"Health","request":{"method":"GET","url":"https://example.com/health"}}]}`
	second := `{"info":{"_postman_id":"sync-collection","name":"Sync API","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"id":"request-1","name":"Health updated","request":{"method":"GET","url":"https://example.com/status"}}]}`
	if _, err := application.ImportPostmanCollection(first); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := application.ImportPostmanCollection(second); err != nil {
		t.Fatalf("second import: %v", err)
	}
	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	var matched []domain.Scenario
	for _, scenario := range dashboard.Scenarios {
		if scenario.ImportKey == "sync-collection:request-1" {
			matched = append(matched, scenario)
		}
	}
	if len(matched) != 1 || matched[0].Name != "Health updated" || matched[0].Steps[0].Path != "/status" {
		t.Fatalf("expected one updated imported scenario, got %#v", matched)
	}
}

func TestPostmanImportLinksLegacyServiceAndCleanupOnlyRemovesExactDuplicates(t *testing.T) {
	application, err := New(filepath.Join(t.TempDir(), "centralwatch.db"))
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	defer application.Shutdown(nil)
	legacyService := domain.Service{ID: "legacy-api", Name: "Legacy API", Description: "Imported from a Postman Collection", DefaultBaseURL: "https://example.com"}
	if err := application.store.SaveService(legacyService); err != nil {
		t.Fatalf("save legacy service: %v", err)
	}
	duplicate := domain.Scenario{ID: "legacy-health", ServiceID: legacyService.ID, Name: "Health", Enabled: true, Steps: []domain.Step{{ID: "legacy-step", Name: "Health", Method: http.MethodGet, Path: "/health", Assertions: []domain.Assertion{{Kind: domain.StatusAssertion, Expected: "200"}}}}}
	if err := application.store.SaveScenario(duplicate); err != nil {
		t.Fatalf("save legacy scenario: %v", err)
	}
	collection := `{"info":{"_postman_id":"legacy-sync","name":"Legacy API","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"id":"health-request","name":"Health","request":{"method":"GET","url":"https://example.com/health"}}]}`
	summary, err := application.ImportPostmanCollection(collection)
	if err != nil {
		t.Fatalf("import collection: %v", err)
	}
	if summary.Scenarios != 0 || summary.UpdatedScenarios != 1 {
		t.Fatalf("legacy scenario should be linked, got %#v", summary)
	}
	dashboard, err := application.GetDashboard()
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if len(dashboard.Services) != 2 { // includes the seeded Event API
		t.Fatalf("import created a second legacy service: %#v", dashboard.Services)
	}
	if !containsScenario(dashboard.Scenarios, duplicate.ID) {
		t.Fatalf("linked legacy scenario is missing")
	}
	groups, err := application.LegacyDuplicateGroups()
	if err != nil {
		t.Fatalf("list cleanup groups: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("linked legacy scenario should no longer need cleanup: %#v", groups)
	}
	// An intentionally duplicated legacy copy is the only item cleanup may remove.
	copy := duplicate
	copy.ID = "old-copy"
	if err := application.store.SaveScenario(copy); err != nil {
		t.Fatalf("save duplicate copy: %v", err)
	}
	groups, err = application.LegacyDuplicateGroups()
	if err != nil || len(groups) != 1 || len(groups[0].Duplicates) != 1 {
		t.Fatalf("expected one safe cleanup candidate, groups=%#v err=%v", groups, err)
	}
	deleted, err := application.DeleteLegacyDuplicates([]string{copy.ID, duplicate.ID})
	if err != nil || deleted != 1 {
		t.Fatalf("cleanup should delete only the unlinked copy, deleted=%d err=%v", deleted, err)
	}
}

type memorySecrets map[string]string

func (s memorySecrets) Get(reference string) (string, error) {
	value, found := s[reference]
	if !found {
		return "", fmt.Errorf("secret not found")
	}
	return value, nil
}

func (s memorySecrets) Set(reference, value string) error { s[reference] = value; return nil }
func (s memorySecrets) Delete(reference string) error     { delete(s, reference); return nil }

func stringContains(value, substring string) bool { return strings.Contains(value, substring) }

func containsService(services []domain.Service, id string) bool {
	for _, service := range services {
		if service.ID == id {
			return true
		}
	}
	return false
}

func containsEnvironment(environments []domain.Environment, id string) bool {
	for _, environment := range environments {
		if environment.ID == id {
			return true
		}
	}
	return false
}

func containsScenario(scenarios []domain.Scenario, id string) bool {
	for _, scenario := range scenarios {
		if scenario.ID == id {
			return true
		}
	}
	return false
}
