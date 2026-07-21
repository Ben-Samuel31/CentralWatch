import type { AlertEvent, CollectionImportPreview, DashboardData, Environment, ImportSummary, LegacyDuplicateGroup, OpenAPIImportPreview, QualityInsights, RunDetail, RunReadiness, RunSummary, Scenario, Schedule, Service } from '../types'

declare global {
  interface Window {
    go?: { app?: { App?: DesktopBridge } }
  }
}

interface DesktopBridge {
  GetDashboard(): Promise<DashboardData>
  RunScenarios(ids: string[], environmentId: string): Promise<RunSummary[]>
  RunScenarioChain(ids: string[], environmentId: string): Promise<RunSummary[]>
	 CheckRunReadiness(ids: string[], environmentId: string): Promise<RunReadiness>
  SaveScenario(scenario: Scenario): Promise<Scenario>
	 DeleteScenario(id: string): Promise<void>
  SaveService(service: Service): Promise<Service>
	 DeleteService(id: string): Promise<void>
  SaveEnvironment(environment: Environment): Promise<Environment>
	 SaveSecret(reference: string, value: string): Promise<void>
	 GetRun(id: string): Promise<RunDetail>
	 SaveResponseBaseline(runId: string, stepId: string, ignorePaths: string[]): Promise<Scenario>
  CancelActiveRuns(): Promise<number>
	 ExportWorkspace(): Promise<string>
	 ImportWorkspace(raw: string): Promise<ImportSummary>
	 ImportPostmanCollection(raw: string): Promise<ImportSummary>
	 PreviewPostmanCollection(raw: string): Promise<CollectionImportPreview>
	 PreviewOpenAPI(raw: string): Promise<OpenAPIImportPreview>
	 ImportOpenAPI(raw: string): Promise<ImportSummary>
	 LegacyDuplicateGroups(): Promise<LegacyDuplicateGroup[]>
	 DeleteLegacyDuplicates(ids: string[]): Promise<number>
	 Schedules(): Promise<Schedule[]>
	 SaveSchedule(schedule: Schedule): Promise<Schedule>
	 DeleteSchedule(id: string): Promise<void>
	 AlertEvents(): Promise<AlertEvent[]>
	 BackgroundMonitoringEnabled(): Promise<boolean>
	 SetBackgroundMonitoring(enabled: boolean): Promise<void>
	 GetQualityInsights(): Promise<QualityInsights>
	 CreateBackup(): Promise<string>
}

const seed: DashboardData = {
	services: [{ id: 'events', name: 'Event API', description: 'A sample API workspace', defaultBaseUrl: 'http://localhost:8080' }],
	environments: [
    { id: 'local', serviceId: 'events', name: 'Local', baseUrl: 'http://localhost:8080', auth: { type: 'none' }, isProduction: false },
    { id: 'staging', serviceId: 'events', name: 'Staging', baseUrl: 'https://staging.example.com', auth: { type: 'none' }, isProduction: false },
  ],
  scenarios: [
    {
      id: 'event-create', serviceId: 'events', name: 'A new event can be published',
      description: 'Create an event and confirm it appears in the event list.', tags: ['Events', 'Critical'], enabled: true,
      lastStatus: 'passed', lastRunAt: 'Just now',
      steps: [
        { id: 'create', name: 'Create an event', method: 'POST', path: '/events', assertions: [{ id: 'created', kind: 'status', expected: '201', message: 'Response is created' }] },
        { id: 'list', name: 'Find the new event', method: 'GET', path: '/events', assertions: [{ id: 'title', kind: 'field_exists', path: 'title', message: 'New event is returned' }] },
      ],
    },
    {
      id: 'event-list', serviceId: 'events', name: 'The event list is available',
      description: 'Visitors can see available events.', tags: ['Events'], enabled: true,
      lastStatus: 'failed', lastRunAt: '12 min ago',
      steps: [{ id: 'get', name: 'Load events', method: 'GET', path: '/events', assertions: [{ id: 'ok', kind: 'status', expected: '200', message: 'Response is successful' }] }],
    },
    {
      id: 'health', serviceId: 'events', name: 'Service responds quickly',
      description: 'The event API stays responsive for users.', tags: ['Monitoring'], enabled: true,
      lastStatus: 'passed', lastRunAt: '1 hr ago',
      steps: [{ id: 'health-get', name: 'Load events', method: 'GET', path: '/events', assertions: [{ id: 'fast', kind: 'duration_under', expected: '500', message: 'Response time is under 500ms' }] }],
    },
  ],
  runs: [
    { id: 'run-3', scenarioId: 'event-create', scenarioName: 'A new event can be published', environmentName: 'Local', status: 'passed', startedAt: 'Today, 10:42', durationMs: 184, passedAssertions: 2, totalAssertions: 2 },
    { id: 'run-2', scenarioId: 'event-list', scenarioName: 'The event list is available', environmentName: 'Staging', status: 'failed', startedAt: 'Today, 10:30', durationMs: 612, passedAssertions: 0, totalAssertions: 1, explanation: 'Response took 612ms; the service returned 503 instead of 200.' },
  ],
}

function bridge(): DesktopBridge | undefined { return window.go?.app?.App }

export async function getDashboard(): Promise<DashboardData> {
  const app = bridge()
  if (!app) return structuredClone(seed)
  const dashboard = await app.GetDashboard()
  if (!dashboard || !Array.isArray(dashboard.services) || !Array.isArray(dashboard.environments) || !Array.isArray(dashboard.scenarios)) {
    throw new Error('The desktop backend returned an invalid workspace dashboard.')
  }
	return {
		...dashboard,
		runs: Array.isArray(dashboard.runs) ? dashboard.runs : [],
		scenarios: dashboard.scenarios.map((scenario) => ({
			...scenario,
			tags: Array.isArray(scenario.tags) ? scenario.tags : [],
			steps: Array.isArray(scenario.steps) ? scenario.steps : [],
		})),
	}
}

export async function runScenarios(ids: string[], environmentId: string): Promise<RunSummary[]> {
  const app = bridge()
  if (app) return app.RunScenarios(ids, environmentId)
  await new Promise((resolve) => window.setTimeout(resolve, 650))
  return seed.scenarios.filter((scenario) => ids.includes(scenario.id)).map((scenario, index) => ({
    id: `demo-${Date.now()}-${index}`, scenarioId: scenario.id, scenarioName: scenario.name,
    environmentName: seed.environments.find((environment) => environment.id === environmentId)?.name ?? 'Local',
    status: scenario.id === 'event-list' ? 'failed' : 'passed', startedAt: 'Just now', durationMs: scenario.id === 'event-list' ? 612 : 184,
    passedAssertions: scenario.id === 'event-list' ? 0 : scenario.steps.length, totalAssertions: scenario.steps.length,
    explanation: scenario.id === 'event-list' ? 'Response took 612ms; the service returned 503 instead of 200.' : undefined,
  }))
}

export async function runScenarioChain(ids: string[], environmentId: string): Promise<RunSummary[]> {
	const app = bridge()
	if (app) return app.RunScenarioChain(ids, environmentId)
	return runScenarios(ids, environmentId)
}

export async function checkRunReadiness(ids: string[], environmentId: string): Promise<RunReadiness> {
	const app = bridge()
	if (app) return app.CheckRunReadiness(ids, environmentId)
	return { ready: true, issues: [] }
}

export async function saveScenario(scenario: Scenario): Promise<Scenario> {
  const app = bridge()
  return app ? app.SaveScenario(scenario) : scenario
}

export async function deleteScenario(id: string): Promise<void> {
	const app = bridge()
	if (app) await app.DeleteScenario(id)
}

export async function saveService(service: Service): Promise<Service> {
	const app = bridge()
	return app ? app.SaveService(service) : service
}

export async function deleteService(id: string): Promise<void> {
	const app = bridge()
	if (app) await app.DeleteService(id)
}

export async function saveEnvironment(environment: Environment): Promise<Environment> {
	const app = bridge()
	return app ? app.SaveEnvironment(environment) : environment
}

export async function saveSecret(reference: string, value: string): Promise<void> {
	const app = bridge()
	if (app) await app.SaveSecret(reference, value)
}

export async function getRun(id: string): Promise<RunDetail> {
	const app = bridge()
	if (app) return app.GetRun(id)
	const summary = seed.runs.find((run) => run.id === id)
	if (!summary) throw new Error('Run not found.')
	return { ...summary, environmentId: 'local', stepResults: [] }
}

export async function saveResponseBaseline(runId: string, stepId: string, ignorePaths: string[]): Promise<Scenario> {
	const app = bridge()
	if (!app) throw new Error('Response baselines are available in the CentralWatch desktop app.')
	return app.SaveResponseBaseline(runId, stepId, ignorePaths)
}

export async function cancelActiveRuns(): Promise<number> {
	const app = bridge()
	return app ? app.CancelActiveRuns() : 0
}

export async function exportWorkspace(): Promise<string> {
	const app = bridge()
	if (app) return app.ExportWorkspace()
	return JSON.stringify({ formatVersion: 1, exportedAt: new Date().toISOString(), services: seed.services, environments: seed.environments.map(({ auth: _auth, ...environment }) => environment), scenarios: seed.scenarios }, null, 2)
}

export async function importWorkspace(raw: string): Promise<ImportSummary> {
	const app = bridge()
	if (app) return app.ImportWorkspace(raw)
	const parsed = JSON.parse(raw) as { services?: unknown[]; environments?: unknown[]; scenarios?: unknown[] }
	return { services: parsed.services?.length ?? 0, environments: parsed.environments?.length ?? 0, scenarios: parsed.scenarios?.length ?? 0 }
}

export async function importPostmanCollection(raw: string): Promise<ImportSummary> {
	const app = bridge()
	if (app) return app.ImportPostmanCollection(raw)
	const parsed = JSON.parse(raw) as { item?: unknown[] }
	return { services: 1, environments: 1, scenarios: parsed.item?.length ?? 0 }
}
export async function importOpenAPI(raw: string): Promise<ImportSummary> { const app = bridge(); return app ? app.ImportOpenAPI(raw) : { services: 1, environments: 1, scenarios: 0 } }
export async function previewOpenAPI(raw: string): Promise<OpenAPIImportPreview> { const app = bridge(); if (app) return app.PreviewOpenAPI(raw); const parsed = JSON.parse(raw) as { info?: { title?: string; version?: string }; paths?: Record<string, Record<string, unknown>> }; return { title: parsed.info?.title ?? 'OpenAPI', version: parsed.info?.version ?? '', operations: Object.values(parsed.paths ?? {}).reduce((count, item) => count + Object.keys(item).length, 0), tags: [], servers: [] } }

export async function previewPostmanCollection(raw: string): Promise<CollectionImportPreview> {
	const app = bridge()
	if (app) {
		const preview = await app.PreviewPostmanCollection(raw)
		return {
			...preview,
			variables: Array.isArray(preview.variables) ? preview.variables : [],
			unsupportedRequests: Array.isArray(preview.unsupportedRequests) ? preview.unsupportedRequests : [],
			unsupportedTests: Array.isArray(preview.unsupportedTests) ? preview.unsupportedTests : [],
		}
	}
	const parsed = JSON.parse(raw) as { info?: { name?: string }; item?: unknown[] }
	return { collectionName: parsed.info?.name ?? 'Postman collection', requests: parsed.item?.length ?? 0, graphQLRequests: 0, bearerAuthRequests: 0, formDataRequests: 0, testAssertions: 0, variables: [], unsupportedRequests: [], unsupportedTests: [], newScenarios: 0, updatedScenarios: 0, removedScenarios: 0, legacyScenarios: 0 }
}

export async function legacyDuplicateGroups(): Promise<LegacyDuplicateGroup[]> {
	const app = bridge()
	return app ? app.LegacyDuplicateGroups() : []
}

export async function deleteLegacyDuplicates(ids: string[]): Promise<number> {
	const app = bridge()
	return app ? app.DeleteLegacyDuplicates(ids) : 0
}

export async function schedules(): Promise<Schedule[]> {
	const app = bridge()
	if (!app) return []
	const items = await app.Schedules()
	// A nil Go slice is encoded as null across the Wails bridge. Keep the UI
	// contract stable: callers can always safely iterate schedules.
	return Array.isArray(items) ? items : []
}

export async function saveSchedule(schedule: Schedule): Promise<Schedule> {
	const app = bridge()
	return app ? app.SaveSchedule(schedule) : schedule
}

export async function deleteSchedule(id: string): Promise<void> {
	const app = bridge()
	if (app) await app.DeleteSchedule(id)
}

export async function alertEvents(): Promise<AlertEvent[]> {
	const app = bridge()
	if (!app) return []
	const events = await app.AlertEvents()
	return Array.isArray(events) ? events : []
}

export async function backgroundMonitoringEnabled(): Promise<boolean> {
	const app = bridge()
	return app ? app.BackgroundMonitoringEnabled() : false
}

export async function setBackgroundMonitoring(enabled: boolean): Promise<void> {
	const app = bridge()
	if (!app) throw new Error('Background monitoring is available in the CentralWatch desktop app.')
	await app.SetBackgroundMonitoring(enabled)
}

export async function getQualityInsights(): Promise<QualityInsights> {
	const app = bridge()
	if (!app) return { runs: [] }
	const insights = await app.GetQualityInsights()
	return { ...insights, runs: Array.isArray(insights?.runs) ? insights.runs : [] }
}

export async function createBackup(): Promise<string> {
	const app = bridge()
	if (app) return app.CreateBackup()
	throw new Error('Backups are available in the desktop app.')
}
