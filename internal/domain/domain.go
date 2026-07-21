// Package domain contains the product language shared by the UI, runner, and store.
package domain

import "time"

type Service struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	DefaultBaseURL string    `json:"defaultBaseUrl"`
	ImportKey      string    `json:"importKey,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type Environment struct {
	ID           string            `json:"id"`
	ServiceID    string            `json:"serviceId"`
	Name         string            `json:"name"`
	BaseURL      string            `json:"baseUrl"`
	Variables    map[string]string `json:"variables,omitempty"`
	Auth         EnvironmentAuth   `json:"auth,omitempty"`
	IsProduction bool              `json:"isProduction"`
}

type AuthType string

const (
	NoAuth                     AuthType = "none"
	BearerAuth                 AuthType = "bearer"
	APIKeyAuth                 AuthType = "api_key"
	BasicAuth                  AuthType = "basic"
	OAuthClientCredentialsAuth AuthType = "oauth2_client_credentials"
)

// EnvironmentAuth contains only configuration and a reference to the secret.
// Secret values are kept in the operating system credential store.
type EnvironmentAuth struct {
	Type      AuthType `json:"type"`
	Name      string   `json:"name,omitempty"`
	In        string   `json:"in,omitempty"`
	Username  string   `json:"username,omitempty"`
	TokenURL  string   `json:"tokenUrl,omitempty"`
	ClientID  string   `json:"clientId,omitempty"`
	Scopes    string   `json:"scopes,omitempty"`
	SecretRef string   `json:"secretRef,omitempty"`
}

type AssertionKind string

const (
	StatusAssertion         AssertionKind = "status"
	FieldEqualsAssertion    AssertionKind = "field_equals"
	FieldExistsAssertion    AssertionKind = "field_exists"
	DurationUnderAssertion  AssertionKind = "duration_under"
	HeaderEqualsAssertion   AssertionKind = "header_equals"
	FieldTypeAssertion      AssertionKind = "field_type"
	ArrayMinLengthAssertion AssertionKind = "array_min_length"
	SchemaShapeAssertion    AssertionKind = "schema_shape"
)

type Assertion struct {
	ID       string        `json:"id"`
	Kind     AssertionKind `json:"kind"`
	Path     string        `json:"path,omitempty"`
	Expected string        `json:"expected,omitempty"`
	Message  string        `json:"message"`
}

type Capture struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type FormField struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	FilePath string `json:"filePath,omitempty"`
}

// ResponseBaseline is an approved, scrubbed JSON response used to detect
// unexpected API contract changes. It deliberately stores no headers.
type ResponseBaseline struct {
	Body        string   `json:"body"`
	IgnorePaths []string `json:"ignorePaths,omitempty"`
	SavedAt     string   `json:"savedAt"`
}

type Step struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Method            string            `json:"method"`
	Path              string            `json:"path"`
	Headers           map[string]string `json:"headers,omitempty"`
	Body              any               `json:"body,omitempty"`
	BodyMode          string            `json:"bodyMode,omitempty"`
	FormFields        []FormField       `json:"formFields,omitempty"`
	Variables         map[string]string `json:"variables,omitempty"`
	Auth              *EnvironmentAuth  `json:"auth,omitempty"`
	UnsupportedReason string            `json:"unsupportedReason,omitempty"`
	TimeoutMS         int               `json:"timeoutMs,omitempty"`
	Captures          []Capture         `json:"captures,omitempty"`
	Baseline          *ResponseBaseline `json:"baseline,omitempty"`
	Assertions        []Assertion       `json:"assertions"`
	Position          int               `json:"position"`
}

type RunStatus string

const (
	RunPassed    RunStatus = "passed"
	RunFailed    RunStatus = "failed"
	RunRunning   RunStatus = "running"
	RunCancelled RunStatus = "cancelled"
)

type Scenario struct {
	ID               string    `json:"id"`
	ServiceID        string    `json:"serviceId"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	Tags             []string  `json:"tags"`
	Enabled          bool      `json:"enabled"`
	Steps            []Step    `json:"steps"`
	SetupScenarioIDs []string  `json:"setupScenarioIds,omitempty"`
	LastStatus       RunStatus `json:"lastStatus,omitempty"`
	LastRunAt        string    `json:"lastRunAt,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
	ImportKey        string    `json:"importKey,omitempty"`
}

type AssertionResult struct {
	Assertion Assertion `json:"assertion"`
	Passed    bool      `json:"passed"`
	Expected  string    `json:"expected,omitempty"`
	Actual    string    `json:"actual,omitempty"`
	Message   string    `json:"message"`
}

type StepResult struct {
	Step             Step              `json:"step"`
	Status           RunStatus         `json:"status"`
	DurationMS       int64             `json:"durationMs"`
	ResponseStatus   int               `json:"responseStatus"`
	ResponseHeaders  map[string]string `json:"responseHeaders,omitempty"`
	ResponseBody     string            `json:"responseBody,omitempty"`
	Error            string            `json:"error,omitempty"`
	AssertionResults []AssertionResult `json:"assertionResults"`
}

type RunSummary struct {
	ID               string    `json:"id"`
	ScenarioID       string    `json:"scenarioId"`
	ScenarioName     string    `json:"scenarioName"`
	EnvironmentName  string    `json:"environmentName"`
	Status           RunStatus `json:"status"`
	StartedAt        string    `json:"startedAt"`
	DurationMS       int64     `json:"durationMs"`
	PassedAssertions int       `json:"passedAssertions"`
	TotalAssertions  int       `json:"totalAssertions"`
	Explanation      string    `json:"explanation,omitempty"`
}

type Run struct {
	RunSummary
	EnvironmentID string       `json:"environmentId"`
	StepResults   []StepResult `json:"stepResults"`
}

type ReadinessIssue struct {
	Severity     string `json:"severity"`
	ScenarioID   string `json:"scenarioId,omitempty"`
	ScenarioName string `json:"scenarioName,omitempty"`
	StepID       string `json:"stepId,omitempty"`
	StepName     string `json:"stepName,omitempty"`
	Message      string `json:"message"`
}

type RunReadiness struct {
	Ready  bool             `json:"ready"`
	Issues []ReadinessIssue `json:"issues"`
}

type Dashboard struct {
	Services     []Service     `json:"services"`
	Environments []Environment `json:"environments"`
	Scenarios    []Scenario    `json:"scenarios"`
	Runs         []RunSummary  `json:"runs"`
}

// QualityInsights retains enough local run history for charting and trend
// analysis without sending workspace data to an external analytics service.
type QualityInsights struct {
	Runs []RunSummary `json:"runs"`
}

type ScheduleTarget string

const (
	ScheduleScenario   ScheduleTarget = "scenario"
	ScheduleCollection ScheduleTarget = "collection"
)

// Schedule is a local recurring check. Schedules run while CentralWatch is
// open; the desktop application never installs a background system service.
type Schedule struct {
	ID                    string         `json:"id"`
	Name                  string         `json:"name"`
	Target                ScheduleTarget `json:"target"`
	ScenarioIDs           []string       `json:"scenarioIds"`
	EnvironmentID         string         `json:"environmentId"`
	IntervalMinutes       int            `json:"intervalMinutes"`
	Enabled               bool           `json:"enabled"`
	AlertsEnabled         bool           `json:"alertsEnabled"`
	TeamsAlertsEnabled    bool           `json:"teamsAlertsEnabled"`
	TeamsWebhookSecretRef string         `json:"teamsWebhookSecretRef,omitempty"`
	AlertState            string         `json:"alertState,omitempty"`
	LastRunAt             string         `json:"lastRunAt,omitempty"`
	LastStatus            RunStatus      `json:"lastStatus,omitempty"`
	NextRunAt             string         `json:"nextRunAt,omitempty"`
}

type AlertEvent struct {
	ID           string `json:"id"`
	ScheduleID   string `json:"scheduleId"`
	ScheduleName string `json:"scheduleName"`
	Kind         string `json:"kind"` // failed or recovered
	Message      string `json:"message"`
	OccurredAt   string `json:"occurredAt"`
}

// WorkspaceExport is a portable workspace file. It never contains run history
// or secret values; imported authentication must be reconnected locally.
type WorkspaceExport struct {
	FormatVersion int           `json:"formatVersion"`
	ExportedAt    time.Time     `json:"exportedAt"`
	Services      []Service     `json:"services"`
	Environments  []Environment `json:"environments"`
	Scenarios     []Scenario    `json:"scenarios"`
}

type ImportSummary struct {
	Services         int `json:"services"`
	Environments     int `json:"environments"`
	Scenarios        int `json:"scenarios"`
	UpdatedScenarios int `json:"updatedScenarios,omitempty"`
}

// CollectionImportPreview describes what a Postman collection will create before it is saved.
type CollectionImportPreview struct {
	CollectionName      string   `json:"collectionName"`
	Requests            int      `json:"requests"`
	GraphQLRequests     int      `json:"graphQLRequests"`
	BearerAuthRequests  int      `json:"bearerAuthRequests"`
	FormDataRequests    int      `json:"formDataRequests"`
	TestAssertions      int      `json:"testAssertions"`
	Variables           []string `json:"variables"`
	UnsupportedRequests []string `json:"unsupportedRequests"`
	UnsupportedTests    []string `json:"unsupportedTests"`
	NewScenarios        int      `json:"newScenarios"`
	UpdatedScenarios    int      `json:"updatedScenarios"`
	RemovedScenarios    int      `json:"removedScenarios"`
	LegacyScenarios     int      `json:"legacyScenarios"`
}

type OpenAPIImportPreview struct {
	Title      string   `json:"title"`
	Version    string   `json:"version"`
	Operations int      `json:"operations"`
	Tags       []string `json:"tags"`
	Servers    []string `json:"servers"`
}

// LegacyDuplicateGroup is a safe, reviewable match between the current
// collection-backed scenario and older unlinked copies left by imports made
// before collection synchronisation was introduced.
type LegacyDuplicateGroup struct {
	ServiceName string                     `json:"serviceName"`
	Source      Scenario                   `json:"source"`
	Duplicates  []LegacyDuplicateCandidate `json:"duplicates"`
}

type LegacyDuplicateCandidate struct {
	Scenario      Scenario `json:"scenario"`
	HasRunHistory bool     `json:"hasRunHistory"`
}
