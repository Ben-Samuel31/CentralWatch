// Package app coordinates persistence and execution for the CentralWatch desktop UI.
package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"CentralWatch/internal/domain"
	"CentralWatch/internal/platform/secrets"
	"CentralWatch/internal/runner"
	"CentralWatch/internal/store/sqlite"
	"github.com/goccy/go-yaml"
)

type App struct {
	store          *sqlite.Store
	runner         *runner.Executor
	secretStore    secrets.Store
	activeRunsMu   sync.Mutex
	activeCancels  map[string]context.CancelFunc
	runtimeSecrets map[string]string
	oauthTokens    map[string]oauthToken
	authMu         sync.Mutex
	schedulerStop  chan struct{}
	schedulerDone  chan struct{}
	scheduledMu    sync.Mutex
	schedulerID    string
}

type oauthToken struct {
	Value     string
	ExpiresAt time.Time
}

type openAPISecurityScheme struct {
	Type   string `json:"type"`
	Scheme string `json:"scheme"`
	Name   string `json:"name"`
	In     string `json:"in"`
}
type openAPIParameter struct {
	Name    string         `json:"name"`
	In      string         `json:"in"`
	Example any            `json:"example"`
	Schema  map[string]any `json:"schema"`
}

func (p openAPIParameter) example() string {
	if p.Example != nil {
		return fmt.Sprint(p.Example)
	}
	if value, ok := p.Schema["example"]; ok {
		return fmt.Sprint(value)
	}
	if value, ok := p.Schema["default"]; ok {
		return fmt.Sprint(value)
	}
	return ""
}

func New(storePath string) (*App, error) {
	store, err := sqlite.Open(storePath)
	if err != nil {
		return nil, err
	}
	if err := store.Seed(); err != nil {
		store.Close()
		return nil, err
	}
	application := &App{store: store, runner: runner.New(), secretStore: secrets.NewKeyringStore(), activeCancels: map[string]context.CancelFunc{}, runtimeSecrets: map[string]string{}, oauthTokens: map[string]oauthToken{}, schedulerStop: make(chan struct{}), schedulerDone: make(chan struct{}), schedulerID: newID("scheduler")}
	go application.runScheduler()
	return application, nil
}

func (a *App) Shutdown(context.Context) {
	close(a.schedulerStop)
	<-a.schedulerDone
	_ = a.store.Close()
}

func (a *App) GetDashboard() (domain.Dashboard, error) {
	services, err := a.store.Services()
	if err != nil {
		return domain.Dashboard{}, err
	}
	environments, err := a.store.Environments()
	if err != nil {
		return domain.Dashboard{}, err
	}
	scenarios, err := a.store.Scenarios()
	if err != nil {
		return domain.Dashboard{}, err
	}
	runs, err := a.store.Runs(30)
	if err != nil {
		return domain.Dashboard{}, err
	}
	last := map[string]domain.RunSummary{}
	for _, run := range runs {
		if _, found := last[run.ScenarioID]; !found {
			last[run.ScenarioID] = run
		}
	}
	for index := range scenarios {
		if run, found := last[scenarios[index].ID]; found {
			scenarios[index].LastStatus = run.Status
			scenarios[index].LastRunAt = run.StartedAt
		}
	}
	return domain.Dashboard{Services: services, Environments: environments, Scenarios: scenarios, Runs: runs}, nil
}

func (a *App) GetQualityInsights() (domain.QualityInsights, error) {
	runs, err := a.store.Runs(250)
	if err != nil {
		return domain.QualityInsights{}, err
	}
	return domain.QualityInsights{Runs: runs}, nil
}

func (a *App) Schedules() ([]domain.Schedule, error)     { return a.store.Schedules() }
func (a *App) AlertEvents() ([]domain.AlertEvent, error) { return a.store.AlertEvents(30) }

const backgroundTaskName = "CentralWatch Background Monitor"

// BackgroundMonitoringEnabled reports whether the opt-in Windows scheduled
// task is registered. The task runs this same executable in --background mode.
func (a *App) BackgroundMonitoringEnabled() (bool, error) {
	if runtime.GOOS != "windows" {
		return false, nil
	}
	err := exec.Command("schtasks", "/Query", "/TN", backgroundTaskName).Run()
	if err != nil {
		return false, nil
	}
	return true, nil
}

func (a *App) SetBackgroundMonitoring(enabled bool) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("background monitoring is currently available on Windows only")
	}
	if !enabled {
		_ = exec.Command("schtasks", "/End", "/TN", backgroundTaskName).Run()
		_ = exec.Command("schtasks", "/Delete", "/TN", backgroundTaskName, "/F").Run()
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find CentralWatch executable: %w", err)
	}
	command := `"` + executable + `" --background`
	if output, err := exec.Command("schtasks", "/Create", "/TN", backgroundTaskName, "/TR", command, "/SC", "ONLOGON", "/RL", "LIMITED", "/F").CombinedOutput(); err != nil {
		return fmt.Errorf("register background monitor: %s", strings.TrimSpace(string(output)))
	}
	// Start it now as well as on the next sign-in.
	if output, err := exec.Command("schtasks", "/Run", "/TN", backgroundTaskName).CombinedOutput(); err != nil {
		return fmt.Errorf("start background monitor: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

func (a *App) SaveSchedule(schedule domain.Schedule) (domain.Schedule, error) {
	if strings.TrimSpace(schedule.Name) == "" {
		return domain.Schedule{}, fmt.Errorf("schedule name is required")
	}
	if schedule.Target != domain.ScheduleScenario && schedule.Target != domain.ScheduleCollection {
		return domain.Schedule{}, fmt.Errorf("choose a scenario or collection to monitor")
	}
	if len(schedule.ScenarioIDs) == 0 {
		return domain.Schedule{}, fmt.Errorf("choose at least one scenario")
	}
	if schedule.IntervalMinutes < 1 {
		return domain.Schedule{}, fmt.Errorf("interval must be at least one minute")
	}
	if schedule.TeamsAlertsEnabled && strings.TrimSpace(schedule.TeamsWebhookSecretRef) == "" {
		return domain.Schedule{}, fmt.Errorf("Teams alerts need a saved webhook URL")
	}
	if _, err := a.store.Environment(schedule.EnvironmentID); err != nil {
		return domain.Schedule{}, fmt.Errorf("choose a valid environment")
	}
	for _, id := range schedule.ScenarioIDs {
		if _, err := a.store.Scenario(id); err != nil {
			return domain.Schedule{}, fmt.Errorf("scheduled scenario no longer exists")
		}
	}
	if schedule.ID == "" {
		schedule.ID = newID("schedule")
	}
	if schedule.Enabled && schedule.NextRunAt == "" {
		schedule.NextRunAt = time.Now().Add(time.Duration(schedule.IntervalMinutes) * time.Minute).UTC().Format(time.RFC3339)
	}
	if !schedule.Enabled {
		schedule.NextRunAt = ""
	}
	if err := a.store.SaveSchedule(schedule); err != nil {
		return domain.Schedule{}, err
	}
	return schedule, nil
}

func (a *App) DeleteSchedule(id string) error { return a.store.DeleteSchedule(id) }

func (a *App) runScheduler() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	defer close(a.schedulerDone)
	for {
		select {
		case <-a.schedulerStop:
			return
		case <-ticker.C:
			a.runDueSchedules()
		}
	}
}

func (a *App) runDueSchedules() {
	a.scheduledMu.Lock()
	defer a.scheduledMu.Unlock()
	now := time.Now().UTC()
	holdsLease, err := a.store.ClaimSchedulerLease(a.schedulerID, now, 35*time.Second)
	if err != nil || !holdsLease {
		return
	}
	schedules, err := a.store.Schedules()
	if err != nil {
		return
	}
	for _, schedule := range schedules {
		if !schedule.Enabled {
			continue
		}
		due, err := time.Parse(time.RFC3339, schedule.NextRunAt)
		if err != nil || due.After(now) {
			continue
		}
		runs, runErr := a.runScenarios(schedule.ScenarioIDs, schedule.EnvironmentID, schedule.Target == domain.ScheduleCollection)
		schedule.LastRunAt = now.Format(time.RFC1123)
		if runErr != nil {
			schedule.LastStatus = domain.RunFailed
		} else {
			schedule.LastStatus = domain.RunPassed
			for _, run := range runs {
				if run.Status != domain.RunPassed {
					schedule.LastStatus = run.Status
					break
				}
			}
		}
		wasFailing := schedule.AlertState == "failing"
		isFailing := schedule.LastStatus != domain.RunPassed
		if isFailing {
			schedule.AlertState = "failing"
			if !wasFailing {
				message := "A scheduled check needs attention."
				if runErr != nil {
					message = "Scheduled check could not be completed: " + runErr.Error()
				}
				if schedule.AlertsEnabled {
					_ = a.store.SaveAlertEvent(domain.AlertEvent{ID: newID("alert"), ScheduleID: schedule.ID, ScheduleName: schedule.Name, Kind: "failed", Message: message, OccurredAt: now.Format(time.RFC1123)})
				}
				if schedule.TeamsAlertsEnabled {
					_ = a.sendTeamsAlert(schedule, "failed", message)
				}
			}
		} else {
			schedule.AlertState = "healthy"
			if wasFailing {
				if schedule.AlertsEnabled {
					_ = a.store.SaveAlertEvent(domain.AlertEvent{ID: newID("alert"), ScheduleID: schedule.ID, ScheduleName: schedule.Name, Kind: "recovered", Message: "Scheduled checks have recovered.", OccurredAt: now.Format(time.RFC1123)})
				}
				if schedule.TeamsAlertsEnabled {
					_ = a.sendTeamsAlert(schedule, "recovered", "Scheduled checks have recovered.")
				}
			}
		}
		schedule.NextRunAt = now.Add(time.Duration(schedule.IntervalMinutes) * time.Minute).Format(time.RFC3339)
		_ = a.store.SaveSchedule(schedule)
	}
}

func (a *App) ExportWorkspace() (string, error) {
	services, err := a.store.Services()
	if err != nil {
		return "", err
	}
	environments, err := a.store.Environments()
	if err != nil {
		return "", err
	}
	for index := range environments {
		environments[index].Auth.SecretRef = ""
	}
	scenarios, err := a.store.Scenarios()
	if err != nil {
		return "", err
	}
	for scenarioIndex := range scenarios {
		for stepIndex := range scenarios[scenarioIndex].Steps {
			if scenarios[scenarioIndex].Steps[stepIndex].Auth != nil {
				scenarios[scenarioIndex].Steps[stepIndex].Auth.SecretRef = ""
			}
		}
	}
	data, err := json.MarshalIndent(domain.WorkspaceExport{FormatVersion: 1, ExportedAt: time.Now().UTC(), Services: services, Environments: environments, Scenarios: scenarios}, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) ImportWorkspace(raw string) (domain.ImportSummary, error) {
	var workspace domain.WorkspaceExport
	if err := json.Unmarshal([]byte(raw), &workspace); err != nil {
		return domain.ImportSummary{}, fmt.Errorf("read workspace file: %w", err)
	}
	if workspace.FormatVersion != 1 {
		return domain.ImportSummary{}, fmt.Errorf("workspace format version %d is not supported", workspace.FormatVersion)
	}
	serviceIDs := map[string]bool{}
	for _, service := range workspace.Services {
		if service.ID == "" || service.Name == "" {
			return domain.ImportSummary{}, fmt.Errorf("workspace contains an incomplete service")
		}
		serviceIDs[service.ID] = true
	}
	for _, environment := range workspace.Environments {
		if !serviceIDs[environment.ServiceID] {
			return domain.ImportSummary{}, fmt.Errorf("environment %q references a missing service", environment.Name)
		}
		environment.Auth.SecretRef = ""
		if err := validateEnvironmentAuth(environment.Auth); err != nil {
			return domain.ImportSummary{}, err
		}
	}
	for scenarioIndex := range workspace.Scenarios {
		scenario := &workspace.Scenarios[scenarioIndex]
		if !serviceIDs[scenario.ServiceID] {
			return domain.ImportSummary{}, fmt.Errorf("scenario %q references a missing service", scenario.Name)
		}
		if len(scenario.Steps) == 0 {
			return domain.ImportSummary{}, fmt.Errorf("scenario %q has no steps", scenario.Name)
		}
		for stepIndex := range scenario.Steps {
			if scenario.Steps[stepIndex].Auth != nil {
				scenario.Steps[stepIndex].Auth.SecretRef = ""
			}
		}
	}
	for _, service := range workspace.Services {
		if err := a.store.SaveService(service); err != nil {
			return domain.ImportSummary{}, err
		}
	}
	for _, environment := range workspace.Environments {
		environment.Auth.SecretRef = ""
		if err := a.store.SaveEnvironment(environment); err != nil {
			return domain.ImportSummary{}, err
		}
	}
	for _, scenario := range workspace.Scenarios {
		if err := a.store.SaveScenario(scenario); err != nil {
			return domain.ImportSummary{}, err
		}
	}
	return domain.ImportSummary{Services: len(workspace.Services), Environments: len(workspace.Environments), Scenarios: len(workspace.Scenarios)}, nil
}

// ImportPostmanCollection imports Postman Collection v2.1 requests as one-step scenarios.
func (a *App) ImportPostmanCollection(raw string) (domain.ImportSummary, error) {
	var collection struct {
		Info struct {
			Name   string `json:"name"`
			Schema string `json:"schema"`
			ID     string `json:"_postman_id"`
		} `json:"info"`
		Item     []json.RawMessage `json:"item"`
		Variable []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"variable"`
		Auth postmanAuth `json:"auth"`
	}
	if err := json.Unmarshal([]byte(raw), &collection); err != nil {
		return domain.ImportSummary{}, fmt.Errorf("read Postman collection: %w", err)
	}
	if !strings.Contains(collection.Info.Schema, "collection/v2.1") {
		return domain.ImportSummary{}, fmt.Errorf("only Postman Collection v2.1 files are supported")
	}
	collectionKey := strings.TrimSpace(collection.Info.ID)
	if collectionKey == "" {
		collectionKey = "postman:" + strings.TrimSpace(collection.Info.Name)
	}
	service := domain.Service{ID: newID("postman"), Name: strings.TrimSpace(collection.Info.Name), Description: "Imported from a Postman Collection", DefaultBaseURL: "https://example.invalid", ImportKey: collectionKey}
	services, _ := a.store.Services()
	legacyServiceID := ""
	foundKeyedService := false
	for _, existing := range services {
		if existing.ImportKey == collectionKey {
			service.ID = existing.ID
			foundKeyedService = true
			break
		}
		// Older CentralWatch versions did not store an import key. Reuse the
		// single matching legacy Postman service so its scenarios can be linked
		// on this import instead of creating a second service.
		if existing.ImportKey == "" && existing.Name == service.Name && existing.Description == service.Description {
			legacyServiceID = existing.ID
		}
	}
	if !foundKeyedService && legacyServiceID != "" {
		service.ID = legacyServiceID
	}
	if service.Name == "" {
		service.Name = "Imported Postman API"
	}
	baseURL := ""
	variables := map[string]string{}
	for _, variable := range collection.Variable {
		variables[variable.Key] = variable.Value
		if variable.Key == "baseUrl" || variable.Key == "base_url" {
			baseURL = variable.Value
		}
	}
	if baseURL == "" {
		baseURL = "https://example.invalid"
	}
	service.DefaultBaseURL = baseURL
	if err := a.store.SaveService(service); err != nil {
		return domain.ImportSummary{}, err
	}
	environment := domain.Environment{ID: newID("environment"), ServiceID: service.ID, Name: "Imported", BaseURL: baseURL, Variables: variables, Auth: postmanAuthConfig(collection.Auth, "environment:")}
	environments, _ := a.store.Environments()
	for _, existing := range environments {
		if existing.ServiceID == service.ID && existing.Name == "Imported" {
			environment.ID = existing.ID
			for key, value := range existing.Variables {
				if _, imported := environment.Variables[key]; !imported {
					environment.Variables[key] = value
				}
			}
			environment.Auth.SecretRef = existing.Auth.SecretRef
			break
		}
	}
	if environment.Auth.Type != domain.NoAuth {
		if environment.Auth.SecretRef == "" {
			environment.Auth.SecretRef = "environment:" + environment.ID + ":auth"
		}
	}
	if err := a.store.SaveEnvironment(environment); err != nil {
		return domain.ImportSummary{}, err
	}
	var scenarios, updatedScenarios int
	existingScenarios, _ := a.store.Scenarios()
	scenarioIDs := map[string]string{}
	for _, existing := range existingScenarios {
		if existing.ImportKey != "" {
			scenarioIDs[existing.ImportKey] = existing.ID
		}
	}
	var add func([]json.RawMessage, []string, *domain.EnvironmentAuth) error
	add = func(items []json.RawMessage, folders []string, inheritedAuth *domain.EnvironmentAuth) error {
		for _, rawItem := range items {
			var item struct {
				ID      string            `json:"id"`
				Name    string            `json:"name"`
				Item    []json.RawMessage `json:"item"`
				Event   []postmanEvent    `json:"event"`
				Auth    postmanAuth       `json:"auth"`
				Request struct {
					Method string          `json:"method"`
					URL    json.RawMessage `json:"url"`
					Header []struct {
						Key   string `json:"key"`
						Value string `json:"value"`
					} `json:"header"`
					Body struct {
						Mode    string `json:"mode"`
						Raw     string `json:"raw"`
						GraphQL struct {
							Query     string `json:"query"`
							Variables string `json:"variables"`
						} `json:"graphql"`
					} `json:"body"`
					Auth postmanAuth `json:"auth"`
				} `json:"request"`
			}
			if err := json.Unmarshal(rawItem, &item); err != nil {
				return err
			}
			if len(item.Item) > 0 {
				folderAuth := inheritedAuth
				if item.Auth.Type != "" {
					config := postmanAuthConfig(item.Auth, "")
					folderAuth = &config
				}
				if err := add(item.Item, append(folders, item.Name), folderAuth); err != nil {
					return err
				}
				continue
			}
			if item.Request.Method == "" {
				continue
			}
			stepAuth := inheritedAuth
			if item.Request.Auth.Type != "" {
				config := postmanAuthConfig(item.Request.Auth, "")
				stepAuth = &config
			}
			var urlValue any
			_ = json.Unmarshal(item.Request.URL, &urlValue)
			path := fmt.Sprint(urlValue)
			if object, ok := urlValue.(map[string]any); ok {
				if raw, ok := object["raw"].(string); ok {
					path = raw
				}
			}
			path = strings.ReplaceAll(path, "{{baseUrl}}", "")
			if parsed, err := url.Parse(path); err == nil && parsed.IsAbs() {
				path = parsed.RequestURI()
			}
			if path == "" {
				path = "/"
			}
			headers := map[string]string{}
			for _, h := range item.Request.Header {
				headers[h.Key] = h.Value
			}
			var body any
			unsupportedReason := ""
			if item.Request.Body.Mode == "raw" && strings.TrimSpace(item.Request.Body.Raw) != "" {
				_ = json.Unmarshal([]byte(item.Request.Body.Raw), &body)
			}
			if item.Request.Body.Mode == "graphql" {
				variables := map[string]any{}
				if strings.TrimSpace(item.Request.Body.GraphQL.Variables) != "" {
					_ = json.Unmarshal([]byte(item.Request.Body.GraphQL.Variables), &variables)
				}
				body = map[string]any{"query": item.Request.Body.GraphQL.Query, "variables": variables}
				if headers["Content-Type"] == "" {
					headers["Content-Type"] = "application/json"
				}
			}
			if item.Request.Body.Mode == "formdata" || item.Request.Body.Mode == "urlencoded" || item.Request.Body.Mode == "file" {
				unsupportedReason = fmt.Sprintf("Postman %s request bodies are not supported yet", item.Request.Body.Mode)
			}
			assertions := postmanAssertions(item.Event)
			if len(assertions) == 0 {
				assertions = []domain.Assertion{{ID: newID("assertion"), Kind: domain.StatusAssertion, Expected: "200", Message: "Response is successful"}}
			}
			variables := postmanPreRequestVariables(item.Event)
			requestKey := collectionKey + ":" + item.ID
			if item.ID == "" {
				requestKey = collectionKey + ":" + strings.Join(append(folders, item.Name), "/")
			}
			scenarioID := scenarioIDs[requestKey]
			if scenarioID == "" {
				for _, existing := range existingScenarios {
					if existing.ServiceID == service.ID && existing.ImportKey == "" && existing.Name == item.Name && len(existing.Steps) == 1 && existing.Steps[0].Method == item.Request.Method && existing.Steps[0].Path == path {
						scenarioID = existing.ID
						break
					}
				}
			}
			if scenarioID == "" {
				scenarioID = newID("scenario")
			} else {
				updatedScenarios++
			}
			scenario := domain.Scenario{ID: scenarioID, ServiceID: service.ID, Name: item.Name, Description: "Imported Postman request", Tags: folders, Enabled: true, ImportKey: requestKey, Steps: []domain.Step{{ID: newID("step"), Name: item.Name, Method: item.Request.Method, Path: path, Headers: headers, Body: body, Variables: variables, Auth: stepAuth, UnsupportedReason: unsupportedReason, Captures: postmanCaptures(item.Event), Position: 0, Assertions: assertions}}}
			if err := a.store.SaveScenario(scenario); err != nil {
				return err
			}
			scenarios++
		}
		return nil
	}
	rootAuth := environment.Auth
	if err := add(collection.Item, nil, &rootAuth); err != nil {
		return domain.ImportSummary{}, err
	}
	return domain.ImportSummary{Services: 1, Environments: 1, Scenarios: scenarios - updatedScenarios, UpdatedScenarios: updatedScenarios}, nil
}

// PreviewOpenAPI analyses an OpenAPI 3 JSON document before import.
func (a *App) PreviewOpenAPI(raw string) (domain.OpenAPIImportPreview, error) {
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Security   []map[string][]string                 `json:"security"`
		Components struct {
			SecuritySchemes map[string]openAPISecurityScheme `json:"securitySchemes"`
		} `json:"components"`
	}
	normalized, err := normalizeOpenAPIRaw(raw)
	if err != nil {
		return domain.OpenAPIImportPreview{}, err
	}
	if err := json.Unmarshal(normalized, &spec); err != nil {
		return domain.OpenAPIImportPreview{}, fmt.Errorf("read OpenAPI document: %w", err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.") {
		return domain.OpenAPIImportPreview{}, fmt.Errorf("only OpenAPI 3.0 and 3.1 JSON documents are supported")
	}
	preview := domain.OpenAPIImportPreview{Title: spec.Info.Title, Version: spec.Info.Version}
	tags := map[string]bool{}
	for _, server := range spec.Servers {
		if server.URL != "" {
			preview.Servers = append(preview.Servers, server.URL)
		}
	}
	for _, methods := range spec.Paths {
		for method, rawOperation := range methods {
			if !isHTTPMethod(method) {
				continue
			}
			preview.Operations++
			var operation struct {
				Tags []string `json:"tags"`
			}
			_ = json.Unmarshal(rawOperation, &operation)
			for _, tag := range operation.Tags {
				tags[tag] = true
			}
		}
	}
	for tag := range tags {
		preview.Tags = append(preview.Tags, tag)
	}
	return preview, nil
}

// ImportOpenAPI converts documented OpenAPI operations to one-step REST scenarios.
func (a *App) ImportOpenAPI(raw string) (domain.ImportSummary, error) {
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title string `json:"title"`
		} `json:"info"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Security   []map[string][]string                 `json:"security"`
		Components struct {
			SecuritySchemes map[string]openAPISecurityScheme `json:"securitySchemes"`
		} `json:"components"`
	}
	normalized, err := normalizeOpenAPIRaw(raw)
	if err != nil {
		return domain.ImportSummary{}, err
	}
	if err := json.Unmarshal(normalized, &spec); err != nil {
		return domain.ImportSummary{}, fmt.Errorf("read OpenAPI document: %w", err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.") {
		return domain.ImportSummary{}, fmt.Errorf("only OpenAPI 3.0 and 3.1 JSON documents are supported")
	}
	title := strings.TrimSpace(spec.Info.Title)
	if title == "" {
		title = "Imported OpenAPI"
	}
	key := "openapi:" + title
	baseURL := "https://example.invalid"
	if len(spec.Servers) > 0 && spec.Servers[0].URL != "" {
		baseURL = spec.Servers[0].URL
	}
	service := domain.Service{ID: newID("openapi"), Name: title, Description: "Imported from an OpenAPI document", DefaultBaseURL: baseURL, ImportKey: key}
	services, _ := a.store.Services()
	for _, item := range services {
		if item.ImportKey == key {
			service.ID = item.ID
			break
		}
	}
	if err := a.store.SaveService(service); err != nil {
		return domain.ImportSummary{}, err
	}
	environment := domain.Environment{ID: newID("environment"), ServiceID: service.ID, Name: "Imported", BaseURL: baseURL, Variables: map[string]string{}, Auth: openAPIAuth(spec.Security, spec.Components.SecuritySchemes, "")}
	environments, _ := a.store.Environments()
	for _, item := range environments {
		if item.ServiceID == service.ID && item.Name == "Imported" {
			environment.ID = item.ID
			for name, value := range item.Variables {
				environment.Variables[name] = value
			}
			if item.Auth.SecretRef != "" {
				environment.Auth.SecretRef = item.Auth.SecretRef
			}
			break
		}
	}
	if environment.Auth.Type != domain.NoAuth && environment.Auth.SecretRef == "" {
		environment.Auth.SecretRef = "environment:" + environment.ID + ":auth"
	}
	if err := a.store.SaveEnvironment(environment); err != nil {
		return domain.ImportSummary{}, err
	}
	count := 0
	for path, methods := range spec.Paths {
		pathParameters := parseOpenAPIParameters(methods["parameters"])
		for method, rawOperation := range methods {
			if !isHTTPMethod(method) {
				continue
			}
			var operation struct {
				OperationID string                     `json:"operationId"`
				Summary     string                     `json:"summary"`
				Description string                     `json:"description"`
				Tags        []string                   `json:"tags"`
				Responses   map[string]json.RawMessage `json:"responses"`
				Parameters  []json.RawMessage          `json:"parameters"`
				RequestBody struct {
					Content map[string]struct {
						Example any            `json:"example"`
						Schema  map[string]any `json:"schema"`
					} `json:"content"`
				} `json:"requestBody"`
				Security []map[string][]string `json:"security"`
			}
			_ = json.Unmarshal(rawOperation, &operation)
			name := operation.Summary
			if name == "" {
				name = operation.OperationID
			}
			if name == "" {
				name = strings.ToUpper(method) + " " + path
			}
			expected := "200"
			for code := range operation.Responses {
				if strings.HasPrefix(code, "2") {
					expected = code
					break
				}
			}
			stepPath, headers := path, map[string]string{}
			query := []string{}
			for _, parameter := range append(pathParameters, parseOpenAPIParameterList(operation.Parameters)...) {
				value := parameter.example()
				environment.Variables[parameter.Name] = value
				placeholder := "{{" + parameter.Name + "}}"
				switch parameter.In {
				case "path":
					stepPath = strings.ReplaceAll(stepPath, "{"+parameter.Name+"}", placeholder)
				case "query":
					query = append(query, url.QueryEscape(parameter.Name)+"="+placeholder)
				case "header":
					headers[parameter.Name] = placeholder
				}
			}
			if len(query) > 0 {
				stepPath += "?" + strings.Join(query, "&")
			}
			var body any
			if media, found := operation.RequestBody.Content["application/json"]; found {
				body = media.Example
				if body == nil {
					body = openAPISchemaExample(media.Schema)
				}
				headers["Content-Type"] = "application/json"
			}
			stepAuth := openAPIAuth(operation.Security, spec.Components.SecuritySchemes, "step:")
			if stepAuth.Type == domain.NoAuth {
				stepAuth = environment.Auth
			}
			var auth *domain.EnvironmentAuth
			if stepAuth.Type != domain.NoAuth {
				auth = &stepAuth
			}
			scenario := domain.Scenario{ID: newID("scenario"), ServiceID: service.ID, Name: name, Description: operation.Description, Tags: operation.Tags, Enabled: true, ImportKey: key + ":" + method + ":" + path, Steps: []domain.Step{{ID: newID("step"), Name: name, Method: strings.ToUpper(method), Path: stepPath, Headers: headers, Body: body, Auth: auth, Position: 0, Assertions: []domain.Assertion{{ID: newID("assertion"), Kind: domain.StatusAssertion, Expected: expected, Message: "Documented OpenAPI response"}}}}}
			existing, _ := a.store.Scenarios()
			for _, item := range existing {
				if item.ImportKey == scenario.ImportKey {
					scenario.ID = item.ID
					break
				}
			}
			if err := a.store.SaveScenario(scenario); err != nil {
				return domain.ImportSummary{}, err
			}
			count++
		}
	}
	return domain.ImportSummary{Services: 1, Environments: 1, Scenarios: count}, nil
}

func isHTTPMethod(method string) bool {
	switch strings.ToLower(method) {
	case "get", "post", "put", "patch", "delete", "head", "options":
		return true
	}
	return false
}

// normalizeOpenAPIRaw accepts either JSON or YAML while keeping the importer
// itself format-agnostic. YAML is decoded without executing any external refs.
func normalizeOpenAPIRaw(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		return []byte(trimmed), nil
	}
	var document map[string]any
	if err := yaml.Unmarshal([]byte(raw), &document); err != nil {
		return nil, fmt.Errorf("read OpenAPI YAML: %w", err)
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("normalize OpenAPI YAML: %w", err)
	}
	return normalized, nil
}

func parseOpenAPIParameters(raw json.RawMessage) []openAPIParameter {
	if len(raw) == 0 {
		return nil
	}
	var items []openAPIParameter
	_ = json.Unmarshal(raw, &items)
	return items
}
func parseOpenAPIParameterList(raw []json.RawMessage) []openAPIParameter {
	var items []openAPIParameter
	for _, item := range raw {
		var parameter openAPIParameter
		if json.Unmarshal(item, &parameter) == nil {
			items = append(items, parameter)
		}
	}
	return items
}
func openAPIAuth(security []map[string][]string, schemes map[string]openAPISecurityScheme, prefix string) domain.EnvironmentAuth {
	for _, requirement := range security {
		for name := range requirement {
			scheme, found := schemes[name]
			if !found {
				continue
			}
			auth := domain.EnvironmentAuth{}
			switch scheme.Type {
			case "http":
				if strings.EqualFold(scheme.Scheme, "bearer") {
					auth.Type = domain.BearerAuth
				} else if strings.EqualFold(scheme.Scheme, "basic") {
					auth.Type = domain.BasicAuth
				}
			case "apiKey":
				auth.Type = domain.APIKeyAuth
				auth.Name = scheme.Name
				auth.In = scheme.In
			}
			if auth.Type != "" {
				auth.SecretRef = prefix + "auth:" + name
				return auth
			}
		}
	}
	return domain.EnvironmentAuth{Type: domain.NoAuth}
}
func openAPISchemaExample(schema map[string]any) any {
	if value, ok := schema["example"]; ok {
		return value
	}
	switch schema["type"] {
	case "object":
		result := map[string]any{}
		if properties, ok := schema["properties"].(map[string]any); ok {
			for name, raw := range properties {
				if property, ok := raw.(map[string]any); ok {
					result[name] = openAPISchemaExample(property)
				}
			}
		}
		return result
	case "array":
		if items, ok := schema["items"].(map[string]any); ok {
			return []any{openAPISchemaExample(items)}
		}
		return []any{}
	case "integer", "number":
		return 0
	case "boolean":
		return false
	default:
		return ""
	}
}

type postmanEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Exec []string `json:"exec"`
	} `json:"script"`
}

type postmanAuth struct {
	Type   string `json:"type"`
	Bearer []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"bearer"`
	APIKey []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"apikey"`
	Basic []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"basic"`
}

func postmanAuthConfig(auth postmanAuth, secretRef string) domain.EnvironmentAuth {
	config := domain.EnvironmentAuth{Type: domain.NoAuth}
	switch strings.ToLower(auth.Type) {
	case "bearer":
		config.Type = domain.BearerAuth
	case "apikey":
		config.Type = domain.APIKeyAuth
		for _, item := range auth.APIKey {
			switch item.Key {
			case "key":
				config.Name = item.Value
			case "in":
				config.In = item.Value
			}
		}
	case "basic":
		config.Type = domain.BasicAuth
		for _, item := range auth.Basic {
			if item.Key == "username" {
				config.Username = item.Value
			}
		}
	case "noauth", "":
		return config
	default:
		return config
	}
	config.SecretRef = secretRef
	return config
}

var postmanResponseCapture = regexp.MustCompile(`pm\.(?:collectionVariables|environment|variables)\.set\(\s*["']([^"']+)["']\s*,\s*pm\.response\.json\(\)((?:\.[A-Za-z_][A-Za-z0-9_]*)*)\s*\)`)
var postmanPreRequestVariable = regexp.MustCompile(`pm\.(?:variables|collectionVariables|environment)\.set\(\s*["']([^"']+)["']\s*,\s*["']([^"']*)["']\s*\)`)
var interpolationVariable = regexp.MustCompile(`\{\{\s*([^{}\s]+)\s*\}\}`)
var postmanStatusAssertion = regexp.MustCompile(`pm\.response\.to\.have\.status\(\s*([0-9]{3})\s*\)|pm\.expect\(\s*pm\.response\.code\s*\)\.to\.(?:eql|equal)\(\s*([0-9]{3})\s*\)`)
var postmanDurationAssertion = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.responseTime\s*\)\.to\.be\.(?:below|lessThan)\(\s*([0-9]+)\s*\)`)
var postmanFieldEqualsAssertion = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.json\(\)((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\s*\)\.to\.(?:eql|equal)\(\s*(?:"([^"]*)"|'([^']*)'|([0-9]+|true|false|null))\s*\)`)
var postmanFieldExistsAssertion = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.json\(\)((?:\.[A-Za-z_][A-Za-z0-9_]*)+)\s*\)\.to\.exist`)
var postmanPropertyExistsAssertion = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.json\(\)((?:\.[A-Za-z_][A-Za-z0-9_]*)*)\s*\)\.to\.have\.property\(\s*["']([^"']+)["']\s*\)`)

// postmanCaptures converts the common Postman test-script pattern that stores
// a JSON response value into a variable. Captured values are held in memory
// only while a collection chain is running.
func postmanCaptures(events []postmanEvent) []domain.Capture {
	var captures []domain.Capture
	for _, event := range events {
		if event.Listen != "test" {
			continue
		}
		for _, line := range event.Script.Exec {
			matches := postmanResponseCapture.FindStringSubmatch(line)
			if len(matches) != 3 || matches[2] == "" {
				continue
			}
			captures = append(captures, domain.Capture{Name: matches[1], Path: strings.TrimPrefix(matches[2], ".")})
		}
	}
	return captures
}

// postmanPreRequestVariables supports literal variable assignments only; no
// Postman JavaScript is evaluated during import or execution.
func postmanPreRequestVariables(events []postmanEvent) map[string]string {
	variables := map[string]string{}
	for _, event := range events {
		if event.Listen != "prerequest" {
			continue
		}
		for _, line := range event.Script.Exec {
			for _, match := range postmanPreRequestVariable.FindAllStringSubmatch(line, -1) {
				variables[match[1]] = match[2]
			}
		}
	}
	return variables
}

// postmanAssertions translates the safe, declarative portion of Postman's
// test syntax. JavaScript is deliberately not executed during import.
func postmanAssertions(events []postmanEvent) []domain.Assertion {
	var assertions []domain.Assertion
	for _, event := range events {
		if event.Listen != "test" {
			continue
		}
		for _, line := range event.Script.Exec {
			for _, match := range postmanStatusAssertion.FindAllStringSubmatch(line, -1) {
				expected := match[1]
				if expected == "" {
					expected = match[2]
				}
				assertions = append(assertions, domain.Assertion{ID: newID("assertion"), Kind: domain.StatusAssertion, Expected: expected, Message: "Imported Postman status test"})
			}
			for _, match := range postmanDurationAssertion.FindAllStringSubmatch(line, -1) {
				assertions = append(assertions, domain.Assertion{ID: newID("assertion"), Kind: domain.DurationUnderAssertion, Expected: match[1], Message: "Imported Postman response-time test"})
			}
			for _, match := range postmanFieldEqualsAssertion.FindAllStringSubmatch(line, -1) {
				expected := firstNonEmpty(match[2], match[3], match[4])
				assertions = append(assertions, domain.Assertion{ID: newID("assertion"), Kind: domain.FieldEqualsAssertion, Path: strings.TrimPrefix(match[1], "."), Expected: expected, Message: "Imported Postman JSON equality test"})
			}
			for _, match := range postmanFieldExistsAssertion.FindAllStringSubmatch(line, -1) {
				assertions = append(assertions, domain.Assertion{ID: newID("assertion"), Kind: domain.FieldExistsAssertion, Path: strings.TrimPrefix(match[1], "."), Message: "Imported Postman JSON existence test"})
			}
			for _, match := range postmanPropertyExistsAssertion.FindAllStringSubmatch(line, -1) {
				path := strings.TrimPrefix(match[1], ".")
				if path != "" {
					path += "."
				}
				assertions = append(assertions, domain.Assertion{ID: newID("assertion"), Kind: domain.FieldExistsAssertion, Path: path + match[2], Message: "Imported Postman JSON property test"})
			}
		}
	}
	return assertions
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// PreviewPostmanCollection analyses a collection without writing it to the workspace.
func (a *App) PreviewPostmanCollection(raw string) (domain.CollectionImportPreview, error) {
	var collection struct {
		Info struct {
			Name   string `json:"name"`
			Schema string `json:"schema"`
			ID     string `json:"_postman_id"`
		} `json:"info"`
		Item     []json.RawMessage `json:"item"`
		Variable []struct {
			Key string `json:"key"`
		} `json:"variable"`
	}
	if err := json.Unmarshal([]byte(raw), &collection); err != nil {
		return domain.CollectionImportPreview{}, fmt.Errorf("read Postman collection: %w", err)
	}
	if !strings.Contains(collection.Info.Schema, "collection/v2.1") {
		return domain.CollectionImportPreview{}, fmt.Errorf("only Postman Collection v2.1 files are supported")
	}
	preview := domain.CollectionImportPreview{CollectionName: collection.Info.Name}
	collectionKey := strings.TrimSpace(collection.Info.ID)
	if collectionKey == "" {
		collectionKey = "postman:" + strings.TrimSpace(collection.Info.Name)
	}
	requestKeys := map[string]bool{}
	for _, variable := range collection.Variable {
		preview.Variables = append(preview.Variables, variable.Key)
	}
	var visit func([]json.RawMessage) error
	visit = func(items []json.RawMessage) error {
		for _, rawItem := range items {
			var item struct {
				ID      string            `json:"id"`
				Name    string            `json:"name"`
				Item    []json.RawMessage `json:"item"`
				Event   []postmanEvent    `json:"event"`
				Request struct {
					Method string `json:"method"`
					Auth   struct {
						Type string `json:"type"`
					} `json:"auth"`
					Body struct {
						Mode string `json:"mode"`
					} `json:"body"`
				} `json:"request"`
			}
			if err := json.Unmarshal(rawItem, &item); err != nil {
				return err
			}
			if len(item.Item) > 0 {
				if err := visit(item.Item); err != nil {
					return err
				}
				continue
			}
			// A request can be a simple unauthenticated GET with no body, so its
			// HTTP method is the reliable way to distinguish it from a folder.
			if item.Request.Method == "" {
				continue
			}
			preview.Requests++
			requestKey := collectionKey + ":" + item.ID
			if item.ID == "" {
				requestKey = collectionKey + ":" + item.Name
			}
			requestKeys[requestKey] = true
			switch item.Request.Body.Mode {
			case "graphql":
				preview.GraphQLRequests++
			case "formdata", "urlencoded":
				preview.FormDataRequests++
			case "file":
				preview.UnsupportedRequests = append(preview.UnsupportedRequests, item.Name)
			}
			if item.Request.Auth.Type == "bearer" {
				preview.BearerAuthRequests++
			}
			preview.TestAssertions += len(postmanAssertions(item.Event))
			if hasPostmanTest(eventLines(item.Event)) && len(postmanAssertions(item.Event)) == 0 {
				preview.UnsupportedTests = append(preview.UnsupportedTests, item.Name)
			}
		}
		return nil
	}
	if err := visit(collection.Item); err != nil {
		return domain.CollectionImportPreview{}, err
	}
	services, _ := a.store.Services()
	serviceID := ""
	for _, service := range services {
		if service.ImportKey == collectionKey {
			serviceID = service.ID
			break
		}
		if serviceID == "" && service.ImportKey == "" && service.Name == collection.Info.Name && service.Description == "Imported from a Postman Collection" {
			serviceID = service.ID
		}
	}
	scenarios, _ := a.store.Scenarios()
	for _, scenario := range scenarios {
		if scenario.ImportKey == "" && scenario.ServiceID == serviceID {
			preview.LegacyScenarios++
			continue
		}
		if !strings.HasPrefix(scenario.ImportKey, collectionKey+":") {
			continue
		}
		if requestKeys[scenario.ImportKey] {
			preview.UpdatedScenarios++
		} else {
			preview.RemovedScenarios++
		}
	}
	preview.NewScenarios = preview.Requests - preview.UpdatedScenarios
	return preview, nil
}

// LegacyDuplicateGroups finds only high-confidence duplicates: unlinked
// scenarios that exactly match a collection-backed scenario in the same
// service. It never guesses from a similar name alone.
func (a *App) LegacyDuplicateGroups() ([]domain.LegacyDuplicateGroup, error) {
	services, err := a.store.Services()
	if err != nil {
		return nil, err
	}
	scenarios, err := a.store.Scenarios()
	if err != nil {
		return nil, err
	}
	serviceNames := map[string]string{}
	for _, service := range services {
		serviceNames[service.ID] = service.Name
	}
	keyed := map[string]domain.Scenario{}
	for _, scenario := range scenarios {
		if scenario.ImportKey != "" && len(scenario.Steps) == 1 {
			keyed[legacyScenarioSignature(scenario)] = scenario
		}
	}
	groups := map[string]*domain.LegacyDuplicateGroup{}
	for _, scenario := range scenarios {
		if scenario.ImportKey != "" || len(scenario.Steps) != 1 {
			continue
		}
		source, ok := keyed[legacyScenarioSignature(scenario)]
		if !ok {
			continue
		}
		group := groups[source.ID]
		if group == nil {
			group = &domain.LegacyDuplicateGroup{ServiceName: serviceNames[source.ServiceID], Source: source}
			groups[source.ID] = group
		}
		hasRuns, err := a.store.ScenarioHasRuns(scenario.ID)
		if err != nil {
			return nil, err
		}
		group.Duplicates = append(group.Duplicates, domain.LegacyDuplicateCandidate{Scenario: scenario, HasRunHistory: hasRuns})
	}
	result := make([]domain.LegacyDuplicateGroup, 0, len(groups))
	for _, group := range groups {
		result = append(result, *group)
	}
	return result, nil
}

// DeleteLegacyDuplicates removes only scenarios returned by
// LegacyDuplicateGroups. This prevents arbitrary IDs, current imported
// requests, and manually-created scenarios from being deleted through cleanup.
func (a *App) DeleteLegacyDuplicates(ids []string) (int, error) {
	groups, err := a.LegacyDuplicateGroups()
	if err != nil {
		return 0, err
	}
	allowed := map[string]bool{}
	for _, group := range groups {
		for _, duplicate := range group.Duplicates {
			allowed[duplicate.Scenario.ID] = true
		}
	}
	deleted := 0
	for _, id := range ids {
		if !allowed[id] {
			continue
		}
		if err := a.store.DeleteScenario(id); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

func legacyScenarioSignature(scenario domain.Scenario) string {
	step := scenario.Steps[0]
	return scenario.ServiceID + "\x00" + scenario.Name + "\x00" + step.Method + "\x00" + step.Path
}

func eventLines(events []postmanEvent) []string {
	var lines []string
	for _, event := range events {
		if event.Listen == "test" {
			lines = append(lines, event.Script.Exec...)
		}
	}
	return lines
}

func hasPostmanTest(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, "pm.expect") || strings.Contains(line, "pm.response.to") {
			return true
		}
	}
	return false
}

func (a *App) CreateBackup() (string, error) { return a.store.Backup() }

func (a *App) SaveService(service domain.Service) (domain.Service, error) {
	service.Name = strings.TrimSpace(service.Name)
	service.Description = strings.TrimSpace(service.Description)
	service.DefaultBaseURL = strings.TrimSpace(service.DefaultBaseURL)
	if service.ID == "" {
		service.ID = newID("service")
	}
	if service.Name == "" {
		return domain.Service{}, fmt.Errorf("a service name is required")
	}
	if err := validateBaseURL(service.DefaultBaseURL); err != nil {
		return domain.Service{}, err
	}
	if err := a.store.SaveService(service); err != nil {
		return domain.Service{}, err
	}
	return service, nil
}

func (a *App) DeleteService(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("a service id is required")
	}
	if err := a.store.DeleteService(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("service not found")
		}
		return err
	}
	return nil
}

func (a *App) SaveEnvironment(environment domain.Environment) (domain.Environment, error) {
	environment.Name = strings.TrimSpace(environment.Name)
	environment.BaseURL = strings.TrimSpace(environment.BaseURL)
	if environment.ID == "" {
		environment.ID = newID("environment")
	}
	if environment.ServiceID == "" {
		return domain.Environment{}, fmt.Errorf("an environment must belong to a service")
	}
	services, err := a.store.Services()
	if err != nil {
		return domain.Environment{}, err
	}
	if !hasService(services, environment.ServiceID) {
		return domain.Environment{}, fmt.Errorf("service not found")
	}
	if environment.Name == "" {
		return domain.Environment{}, fmt.Errorf("an environment name is required")
	}
	if err := validateBaseURL(environment.BaseURL); err != nil {
		return domain.Environment{}, err
	}
	if environment.Variables == nil {
		environment.Variables = map[string]string{}
	}
	if environment.Auth.Type == "" {
		environment.Auth.Type = domain.NoAuth
	}
	if err := validateEnvironmentAuth(environment.Auth); err != nil {
		return domain.Environment{}, err
	}
	if err := a.store.SaveEnvironment(environment); err != nil {
		return domain.Environment{}, err
	}
	return environment, nil
}

func hasService(services []domain.Service, id string) bool {
	for _, service := range services {
		if service.ID == id {
			return true
		}
	}
	return false
}

func (a *App) GetRun(id string) (domain.Run, error) {
	return a.store.Run(id)
}

// SaveResponseBaseline approves the JSON response captured by a completed run.
// The runner scrubs secret-like fields before the baseline is stored.
func (a *App) SaveResponseBaseline(runID, stepID string, ignorePaths []string) (domain.Scenario, error) {
	run, err := a.store.Run(runID)
	if err != nil {
		return domain.Scenario{}, fmt.Errorf("find run: %w", err)
	}
	if strings.TrimSpace(stepID) == "" {
		return domain.Scenario{}, fmt.Errorf("a step is required")
	}
	var response string
	for _, result := range run.StepResults {
		if result.Step.ID == stepID {
			response = result.ResponseBody
			break
		}
	}
	if response == "" {
		return domain.Scenario{}, fmt.Errorf("this step has no response body to approve")
	}
	baseline, err := runner.NewResponseBaseline(response, ignorePaths)
	if err != nil {
		return domain.Scenario{}, err
	}
	scenario, err := a.store.Scenario(run.ScenarioID)
	if err != nil {
		return domain.Scenario{}, fmt.Errorf("find scenario: %w", err)
	}
	found := false
	for index := range scenario.Steps {
		if scenario.Steps[index].ID == stepID {
			scenario.Steps[index].Baseline = &baseline
			found = true
			break
		}
	}
	if !found {
		return domain.Scenario{}, fmt.Errorf("the scenario step no longer exists")
	}
	if err := a.store.SaveScenario(scenario); err != nil {
		return domain.Scenario{}, err
	}
	return scenario, nil
}

func (a *App) SaveSecret(reference, value string) error {
	if !strings.HasPrefix(reference, "environment:") && !strings.HasPrefix(reference, "schedule:") {
		return fmt.Errorf("invalid secret reference")
	}
	return a.secretStore.Set(reference, value)
}

func (a *App) sendTeamsAlert(schedule domain.Schedule, kind, message string) error {
	webhook, err := a.secretStore.Get(schedule.TeamsWebhookSecretRef)
	if err != nil {
		return fmt.Errorf("read Teams webhook: %w", err)
	}
	endpoint, err := url.Parse(webhook)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" {
		return fmt.Errorf("Teams webhook must be an HTTPS URL")
	}
	title := "CentralWatch monitor needs attention"
	if kind == "recovered" {
		title = "CentralWatch monitor recovered"
	}
	payload, _ := json.Marshal(map[string]string{"text": fmt.Sprintf("**%s**\n\nSchedule: %s\n\n%s", title, schedule.Name, message)})
	request, err := http.NewRequest(http.MethodPost, webhook, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("post Teams alert: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Teams webhook returned HTTP %d", response.StatusCode)
	}
	return nil
}

// SetRuntimeSecret supplies a non-persistent credential for a single CLI run.
// It is never written to the workspace database or OS credential store.
func (a *App) SetRuntimeSecret(reference, value string) error {
	if !strings.HasPrefix(reference, "environment:") || strings.TrimSpace(value) == "" {
		return fmt.Errorf("a valid secret reference and value are required")
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.runtimeSecrets[reference] = value
	return nil
}

func (a *App) CancelActiveRuns() int {
	a.activeRunsMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(a.activeCancels))
	for _, cancel := range a.activeCancels {
		cancels = append(cancels, cancel)
	}
	a.activeRunsMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return len(cancels)
}

func (a *App) SaveScenario(scenario domain.Scenario) (domain.Scenario, error) {
	scenario.Name = strings.TrimSpace(scenario.Name)
	if scenario.ServiceID == "" {
		scenario.ServiceID = "events"
	}
	if scenario.ID == "" {
		scenario.ID = newID("scenario")
	}
	if err := a.validateScenario(scenario); err != nil {
		return domain.Scenario{}, err
	}
	for stepIndex := range scenario.Steps {
		scenario.Steps[stepIndex].Name = strings.TrimSpace(scenario.Steps[stepIndex].Name)
		scenario.Steps[stepIndex].Method = strings.ToUpper(strings.TrimSpace(scenario.Steps[stepIndex].Method))
		scenario.Steps[stepIndex].Path = strings.TrimSpace(scenario.Steps[stepIndex].Path)
		if scenario.Steps[stepIndex].ID == "" {
			scenario.Steps[stepIndex].ID = newID("step")
		}
		scenario.Steps[stepIndex].Position = stepIndex
		for assertionIndex := range scenario.Steps[stepIndex].Assertions {
			if scenario.Steps[stepIndex].Assertions[assertionIndex].ID == "" {
				scenario.Steps[stepIndex].Assertions[assertionIndex].ID = newID("assertion")
			}
		}
	}
	if err := a.store.SaveScenario(scenario); err != nil {
		return domain.Scenario{}, err
	}
	return scenario, nil
}

// DeleteScenario removes the editable scenario definition while retaining any
// recorded runs as historical evidence.
func (a *App) DeleteScenario(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("a scenario id is required")
	}
	if err := a.store.DeleteScenario(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("scenario not found")
		}
		return err
	}
	return nil
}

// CheckRunReadiness validates that selected scenarios can run before any HTTP
// request is made. It never resolves or returns secret values.
func (a *App) CheckRunReadiness(ids []string, environmentID string) (domain.RunReadiness, error) {
	environments, err := a.store.Environments()
	if err != nil {
		return domain.RunReadiness{}, err
	}
	var environment domain.Environment
	for _, item := range environments {
		if item.ID == environmentID {
			environment = item
			break
		}
	}
	if environment.ID == "" {
		return domain.RunReadiness{}, fmt.Errorf("environment not found")
	}
	report := domain.RunReadiness{Ready: true}
	add := func(issue domain.ReadinessIssue) {
		report.Ready = false
		issue.Severity = "blocker"
		report.Issues = append(report.Issues, issue)
	}
	if err := validateBaseURL(environment.BaseURL); err != nil {
		add(domain.ReadinessIssue{Message: "The selected environment has an invalid base URL."})
	}
	if environment.Auth.Type != "" && environment.Auth.Type != domain.NoAuth {
		if _, _, authErr := a.resolveAuth(environment.Auth); authErr != nil {
			add(domain.ReadinessIssue{Message: "The selected environment needs its authentication secret entered locally."})
		}
	}
	for _, id := range ids {
		scenario, scenarioErr := a.store.Scenario(id)
		if scenarioErr != nil {
			add(domain.ReadinessIssue{ScenarioID: id, Message: "This scenario no longer exists."})
			continue
		}
		if scenario.ServiceID != environment.ServiceID {
			add(domain.ReadinessIssue{ScenarioID: scenario.ID, ScenarioName: scenario.Name, Message: "This scenario belongs to a different service than the selected environment."})
			continue
		}
		knownVariables := make(map[string]bool, len(environment.Variables))
		for name, value := range environment.Variables {
			knownVariables[name] = strings.TrimSpace(value) != ""
		}
		for _, setupID := range scenario.SetupScenarioIDs {
			setup, setupErr := a.store.Scenario(setupID)
			if setupErr != nil || setup.ServiceID != environment.ServiceID {
				add(domain.ReadinessIssue{ScenarioID: scenario.ID, ScenarioName: scenario.Name, Message: "A reusable setup scenario is missing or belongs to another service."})
				continue
			}
			for _, setupStep := range setup.Steps {
				for _, capture := range setupStep.Captures {
					knownVariables[capture.Name] = true
				}
			}
		}
		for _, step := range scenario.Steps {
			issue := domain.ReadinessIssue{ScenarioID: scenario.ID, ScenarioName: scenario.Name, StepID: step.ID, StepName: step.Name}
			for name := range step.Variables {
				knownVariables[name] = true
			}
			if environment.IsProduction && isWriteMethod(step.Method) {
				issue.Message = "This write request is blocked for a production environment."
				add(issue)
			}
			if step.UnsupportedReason != "" {
				issue.Message = step.UnsupportedReason
				add(issue)
			}
			if step.Auth != nil && step.Auth.Type != "" && step.Auth.Type != domain.NoAuth {
				authConfig := *step.Auth
				if authConfig.SecretRef == "" {
					authConfig.SecretRef = environment.Auth.SecretRef
				}
				if _, _, authErr := a.resolveAuth(authConfig); authErr != nil {
					issue.Message = "This request needs its authentication secret entered locally."
					add(issue)
				}
			}
			for _, variable := range unresolvedStepVariables(step) {
				if !knownVariables[variable] {
					issue.Message = fmt.Sprintf("Variable {{%s}} has no environment value or earlier response capture.", variable)
					add(issue)
				}
			}
			for _, capture := range step.Captures {
				knownVariables[capture.Name] = true
			}
		}
	}
	return report, nil
}

func unresolvedStepVariables(step domain.Step) []string {
	values := []string{step.Path}
	for _, value := range step.Headers {
		values = append(values, value)
	}
	if step.Body != nil {
		if encoded, err := json.Marshal(step.Body); err == nil {
			values = append(values, string(encoded))
		}
	}
	seen := map[string]bool{}
	var names []string
	for _, value := range values {
		for _, match := range interpolationVariable.FindAllStringSubmatch(value, -1) {
			if !seen[match[1]] {
				seen[match[1]] = true
				names = append(names, match[1])
			}
		}
	}
	return names
}

func (a *App) validateScenario(scenario domain.Scenario) error {
	if scenario.Name == "" {
		return fmt.Errorf("a scenario name is required")
	}
	services, err := a.store.Services()
	if err != nil {
		return err
	}
	if !hasService(services, scenario.ServiceID) {
		return fmt.Errorf("service not found")
	}
	if len(scenario.Steps) == 0 {
		return fmt.Errorf("a scenario needs at least one step")
	}
	for number, step := range scenario.Steps {
		if strings.TrimSpace(step.Name) == "" {
			return fmt.Errorf("step %d needs a name", number+1)
		}
		if !isSupportedMethod(strings.ToUpper(strings.TrimSpace(step.Method))) {
			return fmt.Errorf("step %d has an unsupported HTTP method", number+1)
		}
		if strings.TrimSpace(step.Path) == "" {
			return fmt.Errorf("step %d needs an endpoint path", number+1)
		}
		if len(step.Assertions) == 0 {
			return fmt.Errorf("step %d needs at least one expectation", number+1)
		}
		for _, capture := range step.Captures {
			if strings.TrimSpace(capture.Name) == "" || strings.TrimSpace(capture.Path) == "" {
				return fmt.Errorf("step %d has an incomplete response capture", number+1)
			}
		}
		for _, assertion := range step.Assertions {
			if err := validateAssertion(assertion); err != nil {
				return fmt.Errorf("step %d: %w", number+1, err)
			}
		}
	}
	return nil
}

func isSupportedMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func validateEnvironmentAuth(auth domain.EnvironmentAuth) error {
	switch auth.Type {
	case domain.NoAuth:
		return nil
	case domain.BearerAuth:
		return nil
	case domain.APIKeyAuth:
		if auth.In != "" && auth.In != "header" && auth.In != "query" {
			return fmt.Errorf("API key location must be header or query")
		}
	case domain.BasicAuth:
		if auth.Username == "" {
			return fmt.Errorf("basic authentication needs a username")
		}
	case domain.OAuthClientCredentialsAuth:
		if auth.SecretRef == "" || strings.TrimSpace(auth.ClientID) == "" || strings.TrimSpace(auth.TokenURL) == "" {
			return fmt.Errorf("OAuth client credentials need a token URL, client ID, and stored client secret")
		}
		tokenURL, err := url.Parse(auth.TokenURL)
		if err != nil || tokenURL.Scheme == "" || tokenURL.Host == "" {
			return fmt.Errorf("OAuth token URL must include http:// or https://")
		}
	default:
		return fmt.Errorf("authentication type %q is not supported", auth.Type)
	}
	return nil
}

func validateAssertion(assertion domain.Assertion) error {
	switch assertion.Kind {
	case domain.StatusAssertion:
		if _, err := strconv.Atoi(assertion.Expected); err != nil {
			return fmt.Errorf("status expectation needs a numeric value")
		}
	case domain.DurationUnderAssertion:
		if _, err := strconv.ParseInt(assertion.Expected, 10, 64); err != nil {
			return fmt.Errorf("response-time expectation needs milliseconds")
		}
	case domain.FieldExistsAssertion:
		if strings.TrimSpace(assertion.Path) == "" {
			return fmt.Errorf("field-exists expectation needs a response path")
		}
	case domain.FieldEqualsAssertion:
		if strings.TrimSpace(assertion.Path) == "" {
			return fmt.Errorf("field-equals expectation needs a response path")
		}
	case domain.HeaderEqualsAssertion:
		if strings.TrimSpace(assertion.Path) == "" || strings.TrimSpace(assertion.Expected) == "" {
			return fmt.Errorf("header expectation needs a header name and expected value")
		}
	case domain.FieldTypeAssertion:
		if strings.TrimSpace(assertion.Path) == "" {
			return fmt.Errorf("field-type expectation needs a response path")
		}
		switch strings.ToLower(assertion.Expected) {
		case "object", "array", "string", "number", "boolean", "null":
		default:
			return fmt.Errorf("field type must be object, array, string, number, boolean, or null")
		}
	case domain.ArrayMinLengthAssertion:
		if strings.TrimSpace(assertion.Path) == "" {
			return fmt.Errorf("array-length expectation needs a response path")
		}
		if value, err := strconv.Atoi(assertion.Expected); err != nil || value < 0 {
			return fmt.Errorf("array minimum needs a non-negative number")
		}
	case domain.SchemaShapeAssertion:
		if strings.TrimSpace(assertion.Expected) == "" {
			return fmt.Errorf("schema-shape expectation needs one or more required fields")
		}
	default:
		return fmt.Errorf("expectation type %q is not supported", assertion.Kind)
	}
	return nil
}

func (a *App) RunScenarios(ids []string, environmentID string) ([]domain.RunSummary, error) {
	return a.runScenarios(ids, environmentID, false)
}

// RunScenarioChain runs requests in their collection order and shares response
// captures with later requests. Those values are never saved to the environment.
func (a *App) RunScenarioChain(ids []string, environmentID string) ([]domain.RunSummary, error) {
	return a.runScenarios(ids, environmentID, true)
}

func (a *App) runScenarios(ids []string, environmentID string, shareVariables bool) ([]domain.RunSummary, error) {
	environments, err := a.store.Environments()
	if err != nil {
		return nil, err
	}
	var environment domain.Environment
	for _, item := range environments {
		if item.ID == environmentID {
			environment = item
			break
		}
	}
	if environment.ID == "" {
		return nil, fmt.Errorf("environment not found")
	}
	ctx, cancel := context.WithCancel(context.Background())
	token := newID("batch")
	a.activeRunsMu.Lock()
	a.activeCancels[token] = cancel
	a.activeRunsMu.Unlock()
	defer func() {
		cancel()
		a.activeRunsMu.Lock()
		delete(a.activeCancels, token)
		a.activeRunsMu.Unlock()
	}()
	results := make([]domain.RunSummary, 0, len(ids))
	chainVariables := copyVariables(environment.Variables)
	executedSetups := map[string]bool{}
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		scenario, getErr := a.store.Scenario(id)
		if getErr != nil {
			return results, getErr
		}
		if scenario.ServiceID != environment.ServiceID {
			return results, fmt.Errorf("%s belongs to a different service than %s", scenario.Name, environment.Name)
		}
		variables := copyVariables(environment.Variables)
		if shareVariables {
			variables = chainVariables
		}
		for _, setupID := range scenario.SetupScenarioIDs {
			if setupID == scenario.ID || executedSetups[setupID] {
				continue
			}
			setup, setupErr := a.store.Scenario(setupID)
			if setupErr != nil {
				return results, fmt.Errorf("setup scenario for %s no longer exists", scenario.Name)
			}
			if setup.ServiceID != environment.ServiceID {
				return results, fmt.Errorf("setup scenario %s belongs to a different service", setup.Name)
			}
			setupRun, setupErr := a.runScenario(ctx, setup, environment, variables)
			if setupErr != nil {
				return results, setupErr
			}
			if saveErr := a.store.SaveRun(setupRun); saveErr != nil {
				return results, saveErr
			}
			if setupRun.Status != domain.RunPassed {
				return results, fmt.Errorf("setup scenario %s did not pass", setup.Name)
			}
			executedSetups[setupID] = true
		}
		run, runErr := a.runScenario(ctx, scenario, environment, variables)
		if runErr != nil {
			return results, runErr
		}
		if saveErr := a.store.SaveRun(run); saveErr != nil {
			return results, saveErr
		}
		results = append(results, run.RunSummary)
	}
	return results, nil
}

func (a *App) runScenario(ctx context.Context, scenario domain.Scenario, environment domain.Environment, variables map[string]string) (domain.Run, error) {
	started := time.Now()
	run := domain.Run{RunSummary: domain.RunSummary{ID: newID("run"), ScenarioID: scenario.ID, ScenarioName: scenario.Name, EnvironmentName: environment.Name, Status: domain.RunRunning, StartedAt: started.Format(time.RFC1123), TotalAssertions: countAssertions(scenario)}, EnvironmentID: environment.ID}
	for _, step := range scenario.Steps {
		if errors.Is(ctx.Err(), context.Canceled) {
			run.Status = domain.RunCancelled
			run.Explanation = "Run cancelled before the next step."
			break
		}
		if environment.IsProduction && isWriteMethod(step.Method) {
			return domain.Run{}, fmt.Errorf("%s includes a write step; production writes require explicit approval", scenario.Name)
		}
		authConfig := environment.Auth
		if step.Auth != nil {
			authConfig = *step.Auth
			if authConfig.SecretRef == "" {
				authConfig.SecretRef = environment.Auth.SecretRef
			}
		}
		auth, secret, err := a.resolveAuth(authConfig)
		if err != nil {
			return domain.Run{}, err
		}
		result, nextVariables := a.runner.Execute(ctx, step, environment.BaseURL, variables, auth)
		redactStepResult(&result, secret, auth)
		variables = nextVariables
		run.StepResults = append(run.StepResults, result)
		if errors.Is(ctx.Err(), context.Canceled) {
			run.Status = domain.RunCancelled
			run.Explanation = "Run cancelled."
			break
		}
		for _, assertion := range result.AssertionResults {
			if assertion.Passed {
				run.PassedAssertions++
			}
		}
		if result.Status != domain.RunPassed {
			run.Status = domain.RunFailed
			run.Explanation = explainFailure(step, result)
			break
		}
	}
	if run.Status == domain.RunRunning {
		run.Status = domain.RunPassed
	}
	run.DurationMS = time.Since(started).Milliseconds()
	return run, nil
}

func (a *App) resolveAuth(config domain.EnvironmentAuth) (runner.Auth, string, error) {
	if config.Type == "" || config.Type == domain.NoAuth {
		return runner.Auth{}, "", nil
	}
	a.authMu.Lock()
	secret := a.runtimeSecrets[config.SecretRef]
	a.authMu.Unlock()
	if secret == "" {
		var err error
		secret, err = a.secretStore.Get(config.SecretRef)
		if err != nil {
			return runner.Auth{}, "", fmt.Errorf("read authentication secret: %w", err)
		}
	}
	if config.Type == domain.OAuthClientCredentialsAuth {
		return a.clientCredentialsToken(config, secret)
	}
	return runner.Auth{Type: config.Type, Name: config.Name, In: config.In, Username: config.Username, Secret: secret}, secret, nil
}

func (a *App) clientCredentialsToken(config domain.EnvironmentAuth, clientSecret string) (runner.Auth, string, error) {
	key := config.TokenURL + "\x00" + config.ClientID + "\x00" + config.SecretRef + "\x00" + config.Scopes
	a.authMu.Lock()
	cached, found := a.oauthTokens[key]
	a.authMu.Unlock()
	if found && cached.ExpiresAt.After(time.Now().Add(20*time.Second)) {
		return runner.Auth{Type: domain.BearerAuth, Secret: cached.Value}, cached.Value, nil
	}
	values := url.Values{"grant_type": {"client_credentials"}}
	if strings.TrimSpace(config.Scopes) != "" {
		values.Set("scope", config.Scopes)
	}
	request, err := http.NewRequest(http.MethodPost, config.TokenURL, strings.NewReader(values.Encode()))
	if err != nil {
		return runner.Auth{}, "", fmt.Errorf("create OAuth token request: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth(config.ClientID, clientSecret)
	response, err := (&http.Client{Timeout: 15 * time.Second}).Do(request)
	if err != nil {
		return runner.Auth{}, "", fmt.Errorf("request OAuth token: %w", err)
	}
	defer response.Body.Close()
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return runner.Auth{}, "", fmt.Errorf("read OAuth token response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.AccessToken == "" {
		return runner.Auth{}, "", fmt.Errorf("OAuth token request failed with HTTP %d", response.StatusCode)
	}
	if payload.ExpiresIn <= 0 {
		payload.ExpiresIn = 300
	}
	token := oauthToken{Value: payload.AccessToken, ExpiresAt: time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second)}
	a.authMu.Lock()
	a.oauthTokens[key] = token
	a.authMu.Unlock()
	return runner.Auth{Type: domain.BearerAuth, Secret: token.Value}, token.Value, nil
}

func redactStepResult(result *domain.StepResult, secret string, auth runner.Auth) {
	if secret == "" {
		return
	}
	replacements := []string{secret, "Bearer " + secret}
	if auth.Type == domain.BasicAuth {
		replacements = append(replacements, base64.StdEncoding.EncodeToString([]byte(auth.Username+":"+secret)))
	}
	redact := func(value string) string {
		for _, replacement := range replacements {
			value = strings.ReplaceAll(value, replacement, "••••••")
		}
		return value
	}
	result.ResponseBody = redact(result.ResponseBody)
	result.Error = redact(result.Error)
	for key, value := range result.Step.Headers {
		result.Step.Headers[key] = redact(value)
	}
	for index := range result.Step.Assertions {
		result.Step.Assertions[index].Expected = redact(result.Step.Assertions[index].Expected)
		result.Step.Assertions[index].Message = redact(result.Step.Assertions[index].Message)
	}
	for key, value := range result.ResponseHeaders {
		result.ResponseHeaders[key] = redact(value)
	}
	for index := range result.AssertionResults {
		assertion := &result.AssertionResults[index]
		assertion.Expected = redact(assertion.Expected)
		assertion.Actual = redact(assertion.Actual)
		assertion.Message = redact(assertion.Message)
		assertion.Assertion.Expected = redact(assertion.Assertion.Expected)
		assertion.Assertion.Message = redact(assertion.Assertion.Message)
	}
}

func countAssertions(scenario domain.Scenario) int {
	total := 0
	for _, step := range scenario.Steps {
		total += len(step.Assertions)
		if step.Baseline != nil {
			total++
		}
	}
	return total
}
func copyVariables(source map[string]string) map[string]string {
	target := make(map[string]string, len(source))
	for key, value := range source {
		target[key] = value
	}
	return target
}
func isWriteMethod(method string) bool {
	return method == "POST" || method == "PUT" || method == "PATCH" || method == "DELETE"
}
func explainFailure(step domain.Step, result domain.StepResult) string {
	if result.Error != "" {
		return fmt.Sprintf("%s: %s", step.Name, result.Error)
	}
	return fmt.Sprintf("%s did not meet its expectations", step.Name)
}
func newID(prefix string) string {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%x", prefix, bytes)
}

func validateBaseURL(value string) error {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("base URL must be an absolute http:// or https:// address")
	}
	return nil
}
