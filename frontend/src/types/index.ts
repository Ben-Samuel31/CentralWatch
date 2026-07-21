export type RunStatus = 'passed' | 'failed' | 'running' | 'cancelled'

export interface Service {
  id: string
  name: string
  description: string
  defaultBaseUrl: string
}

export interface Environment {
  id: string
  serviceId: string
  name: string
  baseUrl: string
  variables?: Record<string, string>
	 auth: EnvironmentAuth
	 variableText?: string
  isProduction: boolean
}

export type AuthType = 'none' | 'bearer' | 'api_key' | 'basic' | 'oauth2_client_credentials'

export interface EnvironmentAuth {
	 type: AuthType
	 name?: string
	 in?: 'header' | 'query'
	 username?: string
	 tokenUrl?: string
	 clientId?: string
	 scopes?: string
	 secretRef?: string
}

export interface Assertion {
  id: string
  kind: 'status' | 'field_equals' | 'field_exists' | 'duration_under' | 'header_equals' | 'field_type' | 'array_min_length' | 'schema_shape'
  path?: string
  expected?: string
  message: string
}

export interface Capture {
  name: string
  path: string
}

export interface FormField {
	name: string
	value?: string
	filePath?: string
}

export interface ResponseBaseline {
	body: string
	ignorePaths?: string[]
	savedAt: string
}

export interface Step {
  id: string
  name: string
  method: string
  path: string
  headers?: Record<string, string>
	 variables?: Record<string, string>
	 auth?: EnvironmentAuth
  headerText?: string
  body?: unknown
	 bodyMode?: 'json' | 'urlencoded' | 'formdata' | 'graphql'
	 formFields?: FormField[]
	 unsupportedReason?: string
	 bodyText?: string
	 graphqlVariablesText?: string
  timeoutMs?: number
	 captures?: Capture[]
	 baseline?: ResponseBaseline
	 assertions: Assertion[]
}

export interface Scenario {
  id: string
  serviceId: string
  name: string
  description: string
  tags: string[]
  enabled: boolean
  steps: Step[]
	setupScenarioIds?: string[]
  lastStatus?: RunStatus
  lastRunAt?: string
}

export interface RunSummary {
  id: string
  scenarioId: string
  scenarioName: string
  environmentName: string
  status: RunStatus
  startedAt: string
  durationMs: number
  passedAssertions: number
  totalAssertions: number
  explanation?: string
}

export type ScheduleTarget = 'scenario' | 'collection'

export interface Schedule {
	id: string
	name: string
	target: ScheduleTarget
	scenarioIds: string[]
	environmentId: string
	intervalMinutes: number
	enabled: boolean
	alertsEnabled: boolean
	teamsAlertsEnabled?: boolean
	teamsWebhookSecretRef?: string
	alertState?: 'healthy' | 'failing'
	lastRunAt?: string
	lastStatus?: RunStatus
	nextRunAt?: string
}

export interface AlertEvent {
	id: string
	scheduleId: string
	scheduleName: string
	kind: 'failed' | 'recovered'
	message: string
	occurredAt: string
}

export interface AssertionResult {
  assertion: Assertion
  passed: boolean
  expected?: string
  actual?: string
  message: string
}

export interface StepResult {
  step: Step
  status: RunStatus
  durationMs: number
  responseStatus: number
  responseHeaders?: Record<string, string>
  responseBody?: string
  error?: string
  assertionResults: AssertionResult[]
}

export interface RunDetail extends RunSummary {
  environmentId: string
  stepResults: StepResult[]
}

export interface ReadinessIssue {
	severity: 'blocker' | 'warning'
	scenarioId?: string
	scenarioName?: string
	stepId?: string
	stepName?: string
	message: string
}

export interface RunReadiness {
	ready: boolean
	issues: ReadinessIssue[]
}

export interface DashboardData {
	services: Service[]
  environments: Environment[]
  scenarios: Scenario[]
  runs: RunSummary[]
}

export interface QualityInsights {
	runs: RunSummary[]
}

export interface ImportSummary {
	services: number
	environments: number
	scenarios: number
	updatedScenarios?: number
}

export interface CollectionImportPreview {
  collectionName: string
  requests: number
  graphQLRequests: number
  bearerAuthRequests: number
  formDataRequests: number
	 testAssertions: number
  variables: string[]
  unsupportedRequests: string[]
  unsupportedTests: string[]
	newScenarios: number
	updatedScenarios: number
	removedScenarios: number
	legacyScenarios: number
}
export interface OpenAPIImportPreview { title: string; version: string; operations: number; tags: string[]; servers: string[] }

export interface LegacyDuplicateCandidate {
	scenario: Scenario
	hasRunHistory: boolean
}

export interface LegacyDuplicateGroup {
	serviceName: string
	source: Scenario
	duplicates: LegacyDuplicateCandidate[]
}
