<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, toRaw, watch } from 'vue'
import * as echarts from 'echarts'
import type { ECharts } from 'echarts'
import { alertEvents, backgroundMonitoringEnabled, cancelActiveRuns, checkRunReadiness, createBackup, deleteLegacyDuplicates, deleteScenario, deleteService, deleteSchedule, exportWorkspace, getQualityInsights, getRun, getDashboard, importOpenAPI, importPostmanCollection, importWorkspace, legacyDuplicateGroups, previewOpenAPI, previewPostmanCollection, runScenarioChain, runScenarios, saveEnvironment, saveResponseBaseline, saveScenario, saveSchedule, saveSecret, saveService, schedules, setBackgroundMonitoring } from './services/centralwatch'
import type { AlertEvent, Assertion, DashboardData, Environment, LegacyDuplicateGroup, QualityInsights, ReadinessIssue, RunDetail, Scenario, Schedule, Service, Step, StepResult } from './types'

const data = ref<DashboardData>({ services: [], environments: [], scenarios: [], runs: [] })
const activeView = ref<'overview' | 'scenarios' | 'collections' | 'monitoring' | 'insights' | 'results' | 'services' | 'imports'>('overview')
const selectedEnvironment = ref('local')
const darkMode = ref(false)
const running = ref(false)
const cancelling = ref(false)
const selectedScenario = ref<Scenario | null>(null)
const selectedRun = ref<RunDetail | null>(null)
const readinessIssues = ref<ReadinessIssue[]>([])
const serviceDraft = ref<Service | null>(null)
const environmentDraft = ref<Environment | null>(null)
const environmentSecret = ref('')
const importInput = ref<HTMLInputElement | null>(null)
const toast = ref('')
const duplicateGroups = ref<LegacyDuplicateGroup[]>([])
const showDuplicateCleanup = ref(false)
const scheduleItems = ref<Schedule[]>([])
const scheduleDraft = ref<Schedule | null>(null)
const teamsWebhookInput = ref('')
const monitorAlerts = ref<AlertEvent[]>([])
const backgroundMonitoring = ref(false)
const changingBackgroundMonitoring = ref(false)
const runStatusFilter = ref<'all' | 'passed' | 'failed' | 'cancelled'>('all')
const runEnvironmentFilter = ref('all')
const runSearch = ref('')
const runStatusOptions = ['all', 'passed', 'failed', 'cancelled'] as const
const qualityInsights = ref<QualityInsights>({ runs: [] })
const passChart = ref<HTMLDivElement | null>(null)
const durationChart = ref<HTMLDivElement | null>(null)
let passChartInstance: ECharts | undefined
let durationChartInstance: ECharts | undefined
let alertPoll: number | undefined

onMounted(async () => {
	darkMode.value = localStorage.getItem('centralwatch-theme') === 'dark'
	document.documentElement.dataset.theme = darkMode.value ? 'dark' : 'light'
	try { data.value = await getDashboard(); await loadLegacyDuplicates(); await loadSchedules(); await loadAlerts(false); await loadQualityInsights(); backgroundMonitoring.value = await backgroundMonitoringEnabled(); alertPoll = window.setInterval(() => loadAlerts(true), 15000) }
	catch (error) { toast.value = error instanceof Error ? error.message : 'Workspace could not be loaded.' }
})

onUnmounted(() => { if (alertPoll !== undefined) window.clearInterval(alertPoll); passChartInstance?.dispose(); durationChartInstance?.dispose() })

watch(activeView, async (view) => { if (view === 'insights') { await loadQualityInsights(); await nextTick(); renderInsightCharts() } })

async function loadLegacyDuplicates() {
	try { duplicateGroups.value = await legacyDuplicateGroups() }
	catch { duplicateGroups.value = [] }
}

async function loadSchedules() {
	try { scheduleItems.value = await schedules() }
	catch { scheduleItems.value = [] }
}

async function loadAlerts(notify: boolean) {
	try {
		const events = await alertEvents()
		const newest = events.filter((event) => !monitorAlerts.value.some((known) => known.id === event.id))
		monitorAlerts.value = events
		if (!notify) return
		for (const event of newest) {
			toast.value = `${event.kind === 'failed' ? 'Monitor failed' : 'Monitor recovered'}: ${event.scheduleName}`
			if ('Notification' in window && Notification.permission === 'granted') new Notification(`CentralWatch: ${event.kind === 'failed' ? 'monitor failed' : 'monitor recovered'}`, { body: `${event.scheduleName} — ${event.message}` })
		}
	} catch { /* Alert history is non-blocking. */ }
}

async function loadQualityInsights() {
	try { qualityInsights.value = await getQualityInsights() }
	catch { qualityInsights.value = { runs: [] } }
}

const insightMetrics = computed(() => {
	const runs = qualityInsights.value.runs
	const passed = runs.filter((run) => run.status === 'passed').length
	const durations = runs.map((run) => run.durationMs)
	return { total: runs.length, passRate: runs.length ? Math.round((passed / runs.length) * 100) : 0, averageDuration: durations.length ? Math.round(durations.reduce((sum, value) => sum + value, 0) / durations.length) : 0, failures: runs.filter((run) => run.status === 'failed').length }
})
const unreliableScenarios = computed(() => {
	const grouped = new Map<string, { name: string; runs: number; failed: number; duration: number }>()
	for (const run of qualityInsights.value.runs) { const item = grouped.get(run.scenarioId) ?? { name: run.scenarioName, runs: 0, failed: 0, duration: 0 }; item.runs++; item.duration += run.durationMs; if (run.status === 'failed') item.failed++; grouped.set(run.scenarioId, item) }
	return [...grouped.values()].map((item) => ({ ...item, failureRate: Math.round((item.failed / item.runs) * 100), averageDuration: Math.round(item.duration / item.runs) })).sort((a, b) => b.failureRate - a.failureRate || b.runs - a.runs).slice(0, 5)
})

function renderInsightCharts() {
	const runs = [...qualityInsights.value.runs].reverse()
	const labels = runs.map((run) => { const date = new Date(run.startedAt); return Number.isNaN(date.valueOf()) ? run.startedAt : date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) })
	const dark = document.documentElement.dataset.theme === 'dark'
	const text = dark ? '#c9d8ce' : '#617167'
	const grid = dark ? '#314239' : '#e3eae4'
	if (passChart.value) { passChartInstance?.dispose(); passChartInstance = echarts.init(passChart.value); passChartInstance.setOption({ tooltip: { trigger: 'axis' }, grid: { left: 38, right: 18, top: 25, bottom: 34 }, xAxis: { type: 'category', data: labels, axisLabel: { color: text, hideOverlap: true }, axisLine: { lineStyle: { color: grid } } }, yAxis: { type: 'value', min: 0, max: 1, interval: 1, axisLabel: { color: text, formatter: (value: number) => value ? 'Passed' : 'Failed' }, splitLine: { lineStyle: { color: grid } } }, series: [{ type: 'line', data: runs.map((run) => run.status === 'passed' ? 1 : 0), smooth: true, symbolSize: 7, lineStyle: { color: '#2a9b62', width: 3 }, itemStyle: { color: '#2a9b62' }, areaStyle: { color: 'rgba(42,155,98,.12)' } }] }) }
	if (durationChart.value) { durationChartInstance?.dispose(); durationChartInstance = echarts.init(durationChart.value); durationChartInstance.setOption({ tooltip: { trigger: 'axis', valueFormatter: (value: number) => `${value} ms` }, grid: { left: 42, right: 18, top: 25, bottom: 34 }, xAxis: { type: 'category', data: labels, axisLabel: { color: text, hideOverlap: true }, axisLine: { lineStyle: { color: grid } } }, yAxis: { type: 'value', axisLabel: { color: text, formatter: '{value} ms' }, splitLine: { lineStyle: { color: grid } } }, series: [{ type: 'bar', data: runs.map((run) => run.durationMs), itemStyle: { color: '#5b8ee6', borderRadius: [4, 4, 0, 0] }, barMaxWidth: 22 }] }) }
}

const scheduleServiceId = computed(() => scheduleDraft.value ? data.value.environments.find((item) => item.id === scheduleDraft.value?.environmentId)?.serviceId : '')
const scheduleCandidates = computed(() => data.value.scenarios.filter((scenario) => scenario.serviceId === scheduleServiceId.value))

function createSchedule() {
	const environment = data.value.environments[0]
	if (!environment) { toast.value = 'Create an environment before scheduling monitoring.'; return }
	const scenario = data.value.scenarios.find((item) => item.serviceId === environment.serviceId)
	teamsWebhookInput.value = ''
	scheduleDraft.value = { id: crypto.randomUUID(), name: scenario ? `${scenario.name} monitoring` : 'API monitoring', target: 'scenario', scenarioIds: scenario ? [scenario.id] : [], environmentId: environment.id, intervalMinutes: 15, enabled: true, alertsEnabled: true, teamsAlertsEnabled: false }
}

function editSchedule(item: Schedule) { scheduleDraft.value = clonePlain(item); teamsWebhookInput.value = '' }

function updateScheduleTarget() {
	if (!scheduleDraft.value) return
	const candidates = scheduleCandidates.value
	scheduleDraft.value.scenarioIds = scheduleDraft.value.target === 'collection' ? candidates.map((item) => item.id) : (candidates[0] ? [candidates[0].id] : [])
}

async function saveScheduleDraft() {
	if (!scheduleDraft.value) return
	try {
		const draft = clonePlain(scheduleDraft.value)
		if (draft.teamsAlertsEnabled) {
			draft.teamsWebhookSecretRef ||= `schedule:${draft.id}:teams-webhook`
			if (!teamsWebhookInput.value.trim() && !scheduleDraft.value.teamsWebhookSecretRef) throw new Error('Enter a Teams webhook URL the first time you enable Teams alerts.')
			if (teamsWebhookInput.value.trim()) await saveSecret(draft.teamsWebhookSecretRef, teamsWebhookInput.value.trim())
		}
		const saved = await saveSchedule(draft)
		const index = scheduleItems.value.findIndex((item) => item.id === saved.id)
		if (index >= 0) scheduleItems.value[index] = saved
		else scheduleItems.value.push(saved)
		scheduleDraft.value = null; teamsWebhookInput.value = ''
		if (saved.alertsEnabled && 'Notification' in window && Notification.permission === 'default') void Notification.requestPermission()
		toast.value = 'Monitoring schedule saved. It runs while CentralWatch is open.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Schedule could not be saved.' }
}

async function toggleSchedule(item: Schedule) {
	try {
		const saved = await saveSchedule({ ...item, enabled: !item.enabled, nextRunAt: !item.enabled ? '' : item.nextRunAt })
		const index = scheduleItems.value.findIndex((schedule) => schedule.id === saved.id)
		if (index >= 0) scheduleItems.value[index] = saved
		toast.value = saved.enabled ? 'Monitoring resumed.' : 'Monitoring paused.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Schedule could not be updated.' }
}

async function removeSchedule(item: Schedule) {
	if (!window.confirm(`Remove monitoring schedule “${item.name}”?`)) return
	try { await deleteSchedule(item.id); scheduleItems.value = scheduleItems.value.filter((schedule) => schedule.id !== item.id); toast.value = 'Monitoring schedule removed.' }
	catch (error) { toast.value = error instanceof Error ? error.message : 'Schedule could not be removed.' }
}

async function toggleBackgroundMonitoring() {
	const enabled = !backgroundMonitoring.value
	if (enabled && !window.confirm('Enable background monitoring? CentralWatch will register a Windows task that starts your installed app after sign-in and runs enabled schedules while the window is closed.')) return
	changingBackgroundMonitoring.value = true
	try {
		await setBackgroundMonitoring(enabled)
		backgroundMonitoring.value = enabled
		toast.value = enabled ? 'Background monitoring is on. Enabled schedules can run after you close the window.' : 'Background monitoring is off. Schedules run only while CentralWatch is open.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Background monitoring could not be updated.' }
	finally { changingBackgroundMonitoring.value = false }
}

const duplicateCount = computed(() => duplicateGroups.value.reduce((count, group) => count + group.duplicates.length, 0))

async function cleanLegacyDuplicates() {
	const ids = duplicateGroups.value.flatMap((group) => group.duplicates.map((item) => item.scenario.id))
	if (!ids.length) return
	try {
		const deleted = await deleteLegacyDuplicates(ids)
		data.value = await getDashboard()
		await loadLegacyDuplicates()
		showDuplicateCleanup.value = false
		toast.value = `${deleted} legacy duplicate${deleted === 1 ? '' : 's'} removed. Any past run history was kept.`
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Duplicates could not be cleaned up.' }
}

function toggleDarkMode() {
	darkMode.value = !darkMode.value
	document.documentElement.dataset.theme = darkMode.value ? 'dark' : 'light'
	localStorage.setItem('centralwatch-theme', darkMode.value ? 'dark' : 'light')
}

const health = computed(() => {
  const total = data.value.scenarios.length || 1
  const passing = data.value.scenarios.filter((scenario) => scenario.lastStatus === 'passed').length
  return Math.round((passing / total) * 100)
})
const failures = computed(() => data.value.scenarios.filter((scenario) => scenario.lastStatus === 'failed'))
const filteredRuns = computed(() => data.value.runs.filter((run) => {
	const matchesStatus = runStatusFilter.value === 'all' || run.status === runStatusFilter.value
	const matchesEnvironment = runEnvironmentFilter.value === 'all' || run.environmentName === runEnvironmentFilter.value
	const term = runSearch.value.trim().toLowerCase()
	return matchesStatus && matchesEnvironment && (!term || run.scenarioName.toLowerCase().includes(term) || run.environmentName.toLowerCase().includes(term))
}))
const runMetrics = computed(() => {
	const runs = data.value.runs
	return {
		total: runs.length,
		passed: runs.filter((run) => run.status === 'passed').length,
		failed: runs.filter((run) => run.status === 'failed').length,
		averageDuration: runs.length ? Math.round(runs.reduce((sum, run) => sum + run.durationMs, 0) / runs.length) : 0,
	}
})
const recentScenarios = computed(() => data.value.scenarios.slice(0, 5))
const isEditingScenario = computed(() => !!selectedScenario.value && data.value.scenarios.some((scenario) => scenario.id === selectedScenario.value?.id))
const isEditingService = computed(() => !!serviceDraft.value && data.value.services.some((service) => service.id === serviceDraft.value?.id))
const selectedEnvironmentName = computed(() => data.value.environments.find((item) => item.id === selectedEnvironment.value)?.name ?? 'Local')
const selectedService = computed(() => data.value.services.find((item) => item.id === data.value.environments.find((environment) => environment.id === selectedEnvironment.value)?.serviceId) ?? data.value.services[0])
const runnableScenarios = computed(() => data.value.scenarios.filter((scenario) => scenario.enabled && scenario.serviceId === selectedService.value?.id))
const collectionGroups = computed(() => {
	const groups = new Map<string, { serviceId: string; serviceName: string; folder: string; scenarios: Scenario[] }>()
	for (const scenario of data.value.scenarios) {
		const serviceName = data.value.services.find((service) => service.id === scenario.serviceId)?.name ?? 'Imported service'
		const folder = scenario.tags.length ? scenario.tags.join(' / ') : 'Ungrouped requests'
		const key = `${scenario.serviceId}:${folder}`
		const group = groups.get(key) ?? { serviceId: scenario.serviceId, serviceName, folder, scenarios: [] }
		group.scenarios.push(scenario)
		groups.set(key, group)
	}
	return [...groups.values()]
})
const collectionRuns = computed(() => {
	const collections = new Map<string, { serviceId: string; serviceName: string; scenarios: Scenario[] }>()
	for (const scenario of data.value.scenarios) {
		const serviceName = data.value.services.find((service) => service.id === scenario.serviceId)?.name ?? 'Imported service'
		const collection = collections.get(scenario.serviceId) ?? { serviceId: scenario.serviceId, serviceName, scenarios: [] }
		collection.scenarios.push(scenario)
		collections.set(scenario.serviceId, collection)
	}
	return [...collections.values()]
})

async function runAll() {
	if (runnableScenarios.value.length === 0) {
		toast.value = `There are no enabled scenarios for ${selectedEnvironmentName.value}.`
		return
	}
	if (!await canRun(runnableScenarios.value.map((item) => item.id))) return
	running.value = true
	try {
    const results = await runScenarios(runnableScenarios.value.map((item) => item.id), selectedEnvironment.value)
    data.value.runs = [...results, ...data.value.runs]
    for (const result of results) {
      const scenario = data.value.scenarios.find((item) => item.id === result.scenarioId)
      if (scenario) { scenario.lastStatus = result.status; scenario.lastRunAt = 'Just now' }
    }
    toast.value = `${results.length} scenarios finished in ${selectedEnvironmentName.value}.`
    activeView.value = 'results'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Checks could not be run.' }
	finally { running.value = false }
}

async function runOne(scenario: Scenario) {
	if (scenario.serviceId !== selectedService.value?.id) {
		toast.value = `Choose an environment for ${data.value.services.find((service) => service.id === scenario.serviceId)?.name ?? 'this service'} before running this scenario.`
		return
	}
	if (!await canRun([scenario.id])) return
  running.value = true
  try {
    const [result] = await runScenarios([scenario.id], selectedEnvironment.value)
    if (result) { data.value.runs.unshift(result); scenario.lastStatus = result.status; scenario.lastRunAt = 'Just now' }
    toast.value = result?.status === 'passed' ? 'Scenario passed.' : 'Scenario needs attention.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Scenario could not be run.' }
	finally { running.value = false }
}

async function runCollection(scenarios: Scenario[]) {
	if (scenarios.length === 0) return
	if (scenarios[0].serviceId !== selectedService.value?.id) {
		toast.value = `Choose an environment for ${data.value.services.find((service) => service.id === scenarios[0].serviceId)?.name ?? 'this collection'} before running it.`
		return
	}
	const ids = scenarios.filter((scenario) => scenario.enabled).map((scenario) => scenario.id)
	if (!await canRun(ids)) return
	running.value = true
	try {
		const results = await runScenarioChain(ids, selectedEnvironment.value)
		data.value.runs = [...results, ...data.value.runs]
		for (const result of results) {
			const scenario = data.value.scenarios.find((item) => item.id === result.scenarioId)
			if (scenario) { scenario.lastStatus = result.status; scenario.lastRunAt = 'Just now' }
		}
		toast.value = `${results.length} collection requests finished in ${selectedEnvironmentName.value}. Captured values were used only for this run.`
		activeView.value = 'results'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Collection could not be run.' }
	finally { running.value = false }
}

async function canRun(ids: string[]): Promise<boolean> {
	try {
		const readiness = await checkRunReadiness(ids, selectedEnvironment.value)
		if (readiness.ready) return true
		readinessIssues.value = readiness.issues
		return false
	} catch (error) {
		toast.value = error instanceof Error ? error.message : 'Run readiness could not be checked.'
		return false
	}
}

async function cancelRuns() {
	cancelling.value = true
	try {
		const count = await cancelActiveRuns()
		toast.value = count ? 'Stopping active checks…' : 'There are no active desktop checks to stop.'
	} finally { cancelling.value = false }
}

async function openRun(runId: string) {
	try { selectedRun.value = await getRun(runId) }
	catch (error) { toast.value = error instanceof Error ? error.message : 'Run details could not be loaded.' }
}

function formatJSON(value: unknown): string { return JSON.stringify(value, null, 2) }

function isJSONResponse(value?: string): boolean { if (!value) return false; try { JSON.parse(value); return true } catch { return false } }

async function approveResponseBaseline(result: StepResult) {
	if (!selectedRun.value) return
	const current = result.step.baseline?.ignorePaths?.join(', ') ?? ''
	const entered = window.prompt('Optional paths to ignore, separated by commas. Use paths such as id, updatedAt, or items[0].createdAt.', current)
	if (entered === null) return
	try {
		const saved = await saveResponseBaseline(selectedRun.value.id, result.step.id, entered.split(',').map((path) => path.trim()).filter(Boolean))
		const scenarioIndex = data.value.scenarios.findIndex((scenario) => scenario.id === saved.id)
		if (scenarioIndex >= 0) data.value.scenarios[scenarioIndex] = saved
		const savedStep = saved.steps.find((step) => step.id === result.step.id)
		if (savedStep) result.step.baseline = savedStep.baseline
		toast.value = 'Approved response baseline saved. Future runs will flag unexpected changes.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'The response baseline could not be saved.' }
}

function downloadFile(name: string, content: string, type: string) {
	const url = URL.createObjectURL(new Blob([content], { type }))
	const link = document.createElement('a')
	link.href = url; link.download = name; link.click()
	window.setTimeout(() => URL.revokeObjectURL(url), 0)
}

function csvCell(value: unknown): string { return `"${String(value ?? '').replaceAll('"', '""')}"` }
function escapeHTML(value: unknown): string { return String(value ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;') }

function exportRunCSV() {
	const rows = [['Status', 'Scenario', 'Environment', 'Started', 'Duration (ms)', 'Assertions passed', 'Assertions total', 'Explanation'], ...filteredRuns.value.map((run) => [run.status, run.scenarioName, run.environmentName, run.startedAt, run.durationMs, run.passedAssertions, run.totalAssertions, run.explanation ?? ''])]
	downloadFile(`centralwatch-run-report-${new Date().toISOString().slice(0, 10)}.csv`, rows.map((row) => row.map(csvCell).join(',')).join('\n'), 'text/csv;charset=utf-8')
	toast.value = `CSV report exported with ${filteredRuns.value.length} runs.`
}

function reportDonut(passed: number, failed: number, cancelled: number): string {
	const total = passed + failed + cancelled
	if (!total) return '<div class="donut-empty">No runs</div>'
	const circumference = 326.7256
	let offset = 0
	const segments = [{ value: passed, color: '#24945d' }, { value: failed, color: '#d65e48' }, { value: cancelled, color: '#c28a32' }].map((segment) => {
		if (!segment.value) return ''
		const length = segment.value / total * circumference
		const circle = `<circle cx="60" cy="60" r="52" fill="none" stroke="${segment.color}" stroke-width="13" stroke-linecap="butt" stroke-dasharray="${length} ${circumference - length}" stroke-dashoffset="${-offset}" transform="rotate(-90 60 60)"/>`
		offset += length
		return circle
	}).join('')
	const rate = Math.round(passed / total * 100)
	return `<svg class="report-donut" viewBox="0 0 120 120" role="img" aria-label="${rate}% passed"><circle cx="60" cy="60" r="52" fill="none" stroke="#e7eee9" stroke-width="13"/>${segments}<text x="60" y="57" text-anchor="middle" class="donut-rate">${rate}%</text><text x="60" y="73" text-anchor="middle" class="donut-label">passed</text></svg>`
}

function exportRunHTML() {
	const runs = filteredRuns.value
	const passed = runs.filter((run) => run.status === 'passed').length
	const failed = runs.filter((run) => run.status === 'failed').length
	const cancelled = runs.filter((run) => run.status === 'cancelled').length
	const rows = runs.map((run) => `<tr class="${escapeHTML(run.status)}"><td><b>${escapeHTML(run.status)}</b></td><td>${escapeHTML(run.scenarioName)}</td><td>${escapeHTML(run.environmentName)}</td><td>${escapeHTML(run.startedAt)}</td><td>${escapeHTML(run.durationMs)} ms</td><td>${escapeHTML(run.passedAssertions)}/${escapeHTML(run.totalAssertions)}</td><td>${escapeHTML(run.explanation || '—')}</td></tr>`).join('')
	const report = `<!doctype html><html><head><meta charset="utf-8"><title>CentralWatch Quality Report</title><style>body{font:14px system-ui;color:#24352b;margin:40px;background:#f7faf8}main{max-width:1100px;margin:auto;background:#fff;padding:34px;border-radius:16px;border:1px solid #dde8e0}h1{margin:0;color:#175d3d}p{color:#68796e}.report-overview{display:flex;justify-content:space-between;align-items:center;gap:32px;margin:24px 0}.summary{display:flex;gap:12px;flex-wrap:wrap}.summary div{padding:14px 18px;border:1px solid #dce8df;border-radius:10px;min-width:105px}.summary strong{font-size:24px;display:block}.report-donut{width:150px;height:150px;flex:0 0 auto}.donut-rate{font:700 21px system-ui;fill:#23372a}.donut-label{font:11px system-ui;fill:#718076}.donut-empty{width:120px;height:120px;display:grid;place-items:center;border-radius:50%;background:#f0f4f1;color:#718076}.legend{display:flex;gap:12px;flex-wrap:wrap;font-size:11px}.legend span:before{content:'';display:inline-block;width:8px;height:8px;border-radius:50%;margin-right:5px}.legend .passed:before{background:#24945d}.legend .failed:before{background:#d65e48}.legend .cancelled:before{background:#c28a32}table{width:100%;border-collapse:collapse;font-size:12px}th{text-align:left;background:#eff7f1}th,td{padding:11px;border-bottom:1px solid #e6ede8;vertical-align:top}.passed b{color:#177548}.failed b{color:#bc4d3a}.cancelled b{color:#93651f}</style></head><body><main><p>CentralWatch · Local quality report</p><h1>API Quality Report</h1><p>Generated ${escapeHTML(new Date().toLocaleString())}. Includes ${runs.length} runs matching the current filters.</p><section class="report-overview"><div><section class="summary"><div><span>Total runs</span><strong>${runs.length}</strong></div><div><span>Passed</span><strong>${passed}</strong></div><div><span>Failed</span><strong>${failed}</strong></div><div><span>Cancelled</span><strong>${cancelled}</strong></div></section><div class="legend"><span class="passed">Passed ${passed}</span><span class="failed">Failed ${failed}</span><span class="cancelled">Cancelled ${cancelled}</span></div></div>${reportDonut(passed, failed, cancelled)}</section><table><thead><tr><th>Status</th><th>Scenario</th><th>Environment</th><th>Started</th><th>Duration</th><th>Assertions</th><th>What happened</th></tr></thead><tbody>${rows || '<tr><td colspan="7">No runs match the selected filters.</td></tr>'}</tbody></table></main></body></html>`
	downloadFile(`centralwatch-quality-report-${new Date().toISOString().slice(0, 10)}.html`, report, 'text/html;charset=utf-8')
	toast.value = `HTML quality report exported with ${runs.length} runs.`
}

// Form values are Vue proxies. Convert them back to ordinary data before
// cloning or passing them through the desktop bridge.
function clonePlain<T>(value: T): T { return structuredClone(toRaw(value)) }

async function downloadWorkspace() {
	try {
		const data = await exportWorkspace()
		const url = URL.createObjectURL(new Blob([data], { type: 'application/json' }))
		const link = document.createElement('a')
		link.href = url; link.download = 'centralwatch-workspace.json'; link.click()
		URL.revokeObjectURL(url)
		toast.value = 'Workspace exported without secrets or run history.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Workspace could not be exported.' }
}

async function importWorkspaceFile(event: Event) {
	const input = event.target as HTMLInputElement
	const file = input.files?.[0]
	if (!file) return
	try {
		const raw = await file.text()
		let parsed: { info?: { schema?: string }; openapi?: unknown } = {}
		try { parsed = JSON.parse(raw) as { info?: { schema?: string }; openapi?: unknown } } catch { /* OpenAPI YAML is parsed by the desktop backend. */ }
		const isOpenAPI = typeof parsed.openapi === 'string' || /^\s*openapi\s*:/mi.test(raw)
		let summary
		if (parsed.info?.schema?.includes('collection/v2.1')) {
			const preview = await previewPostmanCollection(raw)
			const variables = preview.variables.length ? `\nVariables: ${preview.variables.join(', ')}` : ''
			const unsupported = preview.unsupportedRequests.length ? `\nUnsupported request bodies: ${preview.unsupportedRequests.slice(0, 5).join(', ')}${preview.unsupportedRequests.length > 5 ? '…' : ''}` : ''
			const unsupportedTests = preview.unsupportedTests.length ? `\nTest scripts needing review: ${preview.unsupportedTests.slice(0, 5).join(', ')}${preview.unsupportedTests.length > 5 ? '…' : ''}` : ''
			const sync = preview.updatedScenarios || preview.removedScenarios || preview.legacyScenarios ? `\n\nSync impact:\n${preview.newScenarios} new\n${preview.updatedScenarios} updated\n${preview.removedScenarios} removed from source (kept locally)\n${preview.legacyScenarios} legacy scenarios eligible for matching` : ''
			const details = `${preview.requests} requests\n${preview.graphQLRequests} GraphQL\n${preview.bearerAuthRequests} bearer-auth\n${preview.testAssertions} Postman assertions converted\n${preview.formDataRequests} form requests supported${sync}${variables}${unsupported}${unsupportedTests}`
			if (!window.confirm(`Import ${preview.collectionName}?\n\n${details}`)) return
			summary = await importPostmanCollection(raw)
		} else if (isOpenAPI) { const preview = await previewOpenAPI(raw); if (!window.confirm(`Import OpenAPI ${preview.title}?\n\n${preview.operations} operations\nVersion: ${preview.version || 'not specified'}\nServers: ${preview.servers.join(', ') || 'not specified'}\nTags: ${preview.tags.join(', ') || 'none'}`)) return; summary = await importOpenAPI(raw) } else summary = await importWorkspace(raw)
		data.value = await getDashboard()
		await loadLegacyDuplicates()
		const synchronized = summary.updatedScenarios ? ` ${summary.updatedScenarios} existing scenario${summary.updatedScenarios === 1 ? '' : 's'} updated; no duplicates created.` : ''
		toast.value = `Imported ${summary.services} services, ${summary.environments} environments, and ${summary.scenarios} new scenarios.${synchronized} Re-enter any credentials locally.`
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Workspace could not be imported.' }
	finally { input.value = '' }
}

async function backupWorkspace() {
	try { toast.value = `Backup created at ${await createBackup()}` }
	catch (error) { toast.value = error instanceof Error ? error.message : 'Backup could not be created.' }
}

function createScenario() {
  selectedScenario.value = {
    id: crypto.randomUUID(), serviceId: selectedService.value?.id ?? 'events', name: 'Untitled scenario', description: 'Describe the outcome this scenario protects.', tags: [], enabled: true,
		setupScenarioIds: [], steps: [newStep(1)],
  }
}

function editScenario(scenario: Scenario) {
	const draft = clonePlain(scenario)
	for (const step of draft.steps) {
		step.headerText = Object.entries(step.headers ?? {}).map(([name, value]) => `${name}: ${value}`).join('\n')
		step.bodyText = step.body === undefined || step.body === null ? '' : JSON.stringify(step.body, null, 2)
		if (step.bodyMode === 'graphql' && step.body && typeof step.body === 'object') { const graph = step.body as { query?: string; variables?: unknown }; step.bodyText = graph.query ?? ''; step.graphqlVariablesText = JSON.stringify(graph.variables ?? {}, null, 2) }
	}
	selectedScenario.value = draft
}

function newStep(number: number): Step {
	return { id: crypto.randomUUID(), name: `Step ${number}`, method: 'GET', path: '/events', bodyMode: 'json', formFields: [], headerText: '', bodyText: '', graphqlVariablesText: '{}', captures: [], assertions: [newAssertion()] }
}

function newAssertion(): Assertion {
	return { id: crypto.randomUUID(), kind: 'status', expected: '200', message: 'Response is successful' }
}

function addStep() {
	if (selectedScenario.value) selectedScenario.value.steps.push(newStep(selectedScenario.value.steps.length + 1))
}

function removeStep(index: number) {
	if (selectedScenario.value && selectedScenario.value.steps.length > 1) selectedScenario.value.steps.splice(index, 1)
}

function addAssertion(step: Step) { step.assertions.push(newAssertion()) }
function removeAssertion(step: Step, index: number) { if (step.assertions.length > 1) step.assertions.splice(index, 1) }
function addCapture(step: Step) { (step.captures ??= []).push({ name: '', path: '' }) }
function removeCapture(step: Step, index: number) { step.captures?.splice(index, 1) }
function addFormField(step: Step) { (step.formFields ??= []).push({ name: '', value: '' }) }
function removeFormField(step: Step, index: number) { step.formFields?.splice(index, 1) }

function prepareScenario(scenario: Scenario): Scenario {
	const prepared = clonePlain(scenario)
	for (const [index, step] of prepared.steps.entries()) {
		const headerText = step.headerText?.trim() ?? ''
		if (headerText) {
			step.headers = Object.fromEntries(headerText.split('\n').filter(Boolean).map((line) => {
				const separator = line.indexOf(':')
				if (separator < 1) throw new Error(`Step ${index + 1}: headers must use Name: value.`)
				return [line.slice(0, separator).trim(), line.slice(separator + 1).trim()]
			}))
		}
		delete step.headerText
		const bodyText = step.bodyText?.trim() ?? ''
		if ((step.bodyMode ?? 'json') === 'json' && bodyText) {
			try { step.body = JSON.parse(bodyText) }
			catch { throw new Error(`Step ${index + 1}: request body must be valid JSON.`) }
		}
		if (step.bodyMode === 'graphql') { try { step.body = { query: bodyText, variables: JSON.parse(step.graphqlVariablesText?.trim() || '{}') }; step.headers ??= {}; step.headers['Content-Type'] ??= 'application/json' } catch { throw new Error(`Step ${index + 1}: GraphQL variables must be valid JSON.`) } }
		if (step.bodyMode && step.bodyMode !== 'json') delete step.body
		delete step.bodyText
	}
	return prepared
}

function createService() {
	serviceDraft.value = { id: crypto.randomUUID(), name: '', description: '', defaultBaseUrl: 'http://localhost:8080' }
}

function createEnvironment(serviceId = selectedService.value?.id ?? '') {
	environmentDraft.value = { id: crypto.randomUUID(), serviceId, name: '', baseUrl: 'http://localhost:8080', isProduction: false, variables: {}, variableText: '', auth: { type: 'none' } }
	environmentSecret.value = ''
}

function editEnvironment(environment: Environment) {
	environmentDraft.value = { ...clonePlain(environment), variableText: Object.entries(environment.variables ?? {}).map(([name, value]) => `${name}=${value}`).join('\n') }
	environmentSecret.value = ''
}

function prepareEnvironment(environment: Environment): Environment {
	const prepared = clonePlain(environment)
	const variableText = prepared.variableText?.trim() ?? ''
	prepared.variables = variableText ? Object.fromEntries(variableText.split('\n').filter(Boolean).map((line) => {
		const separator = line.indexOf('=')
		if (separator < 1) throw new Error('Variables must use name=value, one per line.')
		return [line.slice(0, separator).trim(), line.slice(separator + 1).trim()]
	})) : {}
	delete prepared.variableText
	if (prepared.auth.type === 'api_key') {
		prepared.auth.name ||= 'X-API-Key'
		prepared.auth.in ||= 'header'
	}
	if (prepared.auth.type !== 'none') {
		prepared.auth.secretRef ||= `environment:${prepared.id}:auth`
	}
	return prepared
}

async function addScenario() {
  if (!selectedScenario.value) return
	try {
		const saved = await saveScenario(prepareScenario(selectedScenario.value))
		const index = data.value.scenarios.findIndex((scenario) => scenario.id === saved.id)
		if (index >= 0) data.value.scenarios[index] = saved
		else data.value.scenarios.unshift(saved)
		selectedScenario.value = null
		toast.value = index >= 0 ? 'Scenario updated and ready to run.' : 'Scenario saved and ready to run.'
		activeView.value = 'scenarios'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Scenario could not be saved.' }
}

async function removeScenario() {
	const scenario = selectedScenario.value
	if (!scenario) return
	if (!window.confirm(`Delete “${scenario.name}”?\n\nThe scenario will be removed. Its past run history will stay available.`)) return
	try {
		await deleteScenario(scenario.id)
		data.value.scenarios = data.value.scenarios.filter((item) => item.id !== scenario.id)
		selectedScenario.value = null
		toast.value = 'Scenario deleted. Past run history was kept.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Scenario could not be deleted.' }
}

async function addService() {
	if (!serviceDraft.value) return
	const saved = await saveService(clonePlain(serviceDraft.value))
	const index = data.value.services.findIndex((item) => item.id === saved.id)
	if (index >= 0) data.value.services[index] = saved
	else data.value.services.push(saved)
	serviceDraft.value = null
	toast.value = `${saved.name} is ready for environments and scenarios.`
}

async function removeService() {
	const service = serviceDraft.value
	if (!service) return
	if (!window.confirm(`Delete “${service.name}” and its environments and scenarios?`)) return
	try {
		await deleteService(service.id)
		data.value.services = data.value.services.filter((item) => item.id !== service.id)
		data.value.environments = data.value.environments.filter((item) => item.serviceId !== service.id)
		data.value.scenarios = data.value.scenarios.filter((item) => item.serviceId !== service.id)
		serviceDraft.value = null
		toast.value = 'Service, environments, and scenarios deleted.'
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Service could not be deleted.' }
}

async function addEnvironment() {
	if (!environmentDraft.value) return
	try {
		const prepared = prepareEnvironment(environmentDraft.value)
		if (prepared.auth.type !== 'none' && !prepared.auth.secretRef) throw new Error('Authentication needs a secret.')
		if (prepared.auth.type !== 'none' && !environmentSecret.value.trim() && !environmentDraft.value.auth.secretRef) throw new Error('Enter a secret for this authentication method.')
		if (environmentSecret.value.trim()) {
			const secretRef = prepared.auth.secretRef
			if (!secretRef) throw new Error('Authentication needs a secret.')
			await saveSecret(secretRef, environmentSecret.value.trim())
		}
		const saved = await saveEnvironment(prepared)
		const index = data.value.environments.findIndex((item) => item.id === saved.id)
		if (index >= 0) data.value.environments[index] = saved
		else data.value.environments.push(saved)
		selectedEnvironment.value = saved.id
		environmentDraft.value = null
		environmentSecret.value = ''
		toast.value = `${saved.name} is ready to run checks.`
	} catch (error) { toast.value = error instanceof Error ? error.message : 'Environment could not be saved.' }
}
</script>

<template>
  <main class="shell">
    <aside class="sidebar">
      <div class="brand"><span class="brand-mark">C</span><span>Central<span>Watch</span></span></div>
      <p class="eyebrow">QUALITY WORKSPACE</p>
      <nav>
        <button :class="{ active: activeView === 'overview' }" @click="activeView = 'overview'"><span>⌂</span> Overview</button>
        <button :class="{ active: activeView === 'scenarios' }" @click="activeView = 'scenarios'"><span>◫</span> Scenarios <b>{{ data.scenarios.length }}</b></button>
        <button :class="{ active: activeView === 'results' }" @click="activeView = 'results'"><span>◷</span> Run history</button>
        <button :class="{ active: activeView === 'services' }" @click="activeView = 'services'"><span>◇</span> Services <b>{{ data.services.length }}</b></button>
        <button :class="{ active: activeView === 'imports' }" @click="activeView = 'imports'"><span>⇆</span> Import & backup</button>
        <button :class="{ active: activeView === 'collections' }" @click="activeView = 'collections'"><span>☷</span> Collections <b>{{ collectionGroups.length }}</b></button>
        <button :class="{ active: activeView === 'monitoring' }" @click="activeView = 'monitoring'"><span>◷</span> Monitoring <b>{{ scheduleItems.filter((item) => item.enabled).length }}</b></button>
        <button :class="{ active: activeView === 'insights' }" @click="activeView = 'insights'"><span>◔</span> Insights</button>
      </nav>
      <div class="sidebar-bottom"><div class="offline-dot"></div><div><strong>Local workspace</strong><small>Your data stays on this device</small></div></div>
    </aside>

    <section class="workspace">
      <header class="topbar">
        <div><p class="breadcrumb">Workspace / {{ selectedService?.name ?? 'No service selected' }}</p><h1>{{ activeView === 'overview' ? 'Good morning, team.' : activeView === 'scenarios' ? 'Scenarios' : activeView === 'services' ? 'Services & environments' : activeView === 'imports' ? 'Import & backup' : activeView === 'monitoring' ? 'Monitoring' : activeView === 'insights' ? 'Quality insights' : 'Run history' }}</h1></div>
        <div class="top-actions">
          <select v-model="selectedEnvironment" aria-label="Target environment"><option v-for="environment in data.environments" :key="environment.id" :value="environment.id">{{ environment.name }} · {{ environment.baseUrl }}</option></select>
		  <button class="theme-toggle" type="button" :aria-label="darkMode ? 'Switch to light mode' : 'Switch to dark mode'" @click="toggleDarkMode">{{ darkMode ? '☀ Light' : '☾ Dark' }}</button>
          <button v-if="running" class="ghost cancel-run" :disabled="cancelling" @click="cancelRuns">{{ cancelling ? 'Stopping…' : 'Stop checks' }}</button>
          <button class="primary" :disabled="running" @click="runAll"><span v-if="running" class="spinner"></span>{{ running ? 'Running checks…' : 'Run all checks' }}</button>
        </div>
      </header>

      <div v-if="toast" class="toast" role="status">{{ toast }} <button @click="toast = ''">×</button></div>

      <template v-if="activeView === 'overview'">
        <section class="hero">
          <div><p class="eyebrow mint">API QUALITY, WITHOUT THE JARGON</p><h2>Know what works.<br><em>Understand what changed.</em></h2><p>Run your team’s important journeys in {{ selectedEnvironmentName }} and get answers that make sense to everyone.</p><div class="hero-actions"><button class="primary" @click="runAll">Run health check <span>→</span></button><button class="ghost" @click="createScenario">Create a scenario</button></div></div>
          <div class="health-orb"><strong>{{ health }}<small>%</small></strong><span>scenarios healthy</span><i></i></div>
        </section>
        <section class="metric-grid">
          <article><p>Scenarios protected</p><strong>{{ data.scenarios.length }}</strong><span class="up">↑ 1 this week</span></article>
          <article><p>Last run</p><strong>{{ data.runs[0]?.passedAssertions }}/{{ data.runs[0]?.totalAssertions }}</strong><span>expectations passed</span></article>
          <article><p>Response time</p><strong>{{ data.runs[0]?.durationMs }}<small>ms</small></strong><span class="up">↓ 18ms from yesterday</span></article>
          <article><p>Needs attention</p><strong :class="{ danger: failures.length }">{{ failures.length }}</strong><span>{{ failures.length ? 'review the latest failure' : 'everything looks good' }}</span></article>
        </section>
        <section class="two-column">
          <article class="panel focus-panel"><div class="panel-heading"><div><p class="eyebrow">START HERE</p><h3>Your quality routine</h3></div><button class="text-button" @click="activeView = 'scenarios'">View all →</button></div><div v-for="scenario in recentScenarios" :key="scenario.id" class="scenario-row"><span :class="['status-dot', scenario.lastStatus]"></span><div><strong>{{ scenario.name }}</strong><p>{{ scenario.description }}</p></div><span class="last-run">{{ scenario.lastRunAt }}</span><button class="run-icon" title="Run scenario" :disabled="running" @click="runOne(scenario)">▶</button></div></article>
          <article class="panel"><div class="panel-heading"><div><p class="eyebrow">RECENT SIGNALS</p><h3>What changed</h3></div></div><div v-for="run in data.runs.slice(0, 5)" :key="run.id" class="signal"><span :class="['signal-icon', run.status]">{{ run.status === 'passed' ? '✓' : '!' }}</span><div><strong>{{ run.scenarioName }}</strong><p v-if="run.status === 'passed'">Passed {{ run.passedAssertions }} checks in {{ run.durationMs }}ms</p><p v-else>{{ run.explanation }}</p></div><small>{{ run.startedAt }}</small></div></article>
        </section>
      </template>

      <template v-else-if="activeView === 'scenarios'">
        <section class="view-intro"><div><p class="eyebrow mint">BUSINESS CHECKS</p><h2>Protect what your users rely on.</h2><p>Each scenario describes an outcome, then verifies it step by step.</p></div><button class="primary" @click="createScenario">+ New scenario</button></section>
        <div class="scenario-cards"><article v-for="scenario in data.scenarios" :key="scenario.id" class="scenario-card"><div class="card-top"><span :class="['status-pill', scenario.lastStatus]">{{ scenario.lastStatus === 'passed' ? 'Healthy' : scenario.lastStatus === 'failed' ? 'Needs attention' : 'Not run' }}</span><button class="more" title="Edit scenario" @click="editScenario(scenario)">•••</button></div><h3>{{ scenario.name }}</h3><p>{{ scenario.description }}</p><div class="tag-list"><span v-for="tag in scenario.tags" :key="tag">{{ tag }}</span></div><div class="step-summary"><span>{{ scenario.steps.length }} {{ scenario.steps.length === 1 ? 'step' : 'steps' }}</span><span v-for="step in scenario.steps" :key="step.id" class="method">{{ step.method }}</span></div><footer><span>{{ scenario.lastRunAt ?? 'Never run' }}</span><button @click="runOne(scenario)">Run →</button></footer></article></div>
      </template>

      <template v-else-if="activeView === 'collections'">
        <section class="view-intro"><div><p class="eyebrow mint">IMPORTED COLLECTIONS</p><h2>Browse request folders.</h2><p>Imported requests are grouped by service and their original Postman folder path.</p></div><button v-if="duplicateCount" class="ghost" @click="showDuplicateCleanup = true">Review {{ duplicateCount }} legacy duplicate{{ duplicateCount === 1 ? '' : 's' }}</button></section>
        <section class="collection-runs"><article v-for="collection in collectionRuns" :key="collection.serviceId"><div><strong>{{ collection.serviceName }}</strong><small>{{ collection.scenarios.length }} requests · captures can flow across folders</small></div><button class="ghost" :disabled="running" @click="runCollection(collection.scenarios)">Run collection →</button></article></section>
        <section class="collection-browser"><details v-for="group in collectionGroups" :key="`${group.serviceName}:${group.folder}`" open><summary><strong>{{ group.serviceName }}</strong> / {{ group.folder }} <small>{{ group.scenarios.length }} requests</small></summary><div class="collection-requests"><button v-for="scenario in group.scenarios" :key="scenario.id" @click="editScenario(scenario)"><span>{{ scenario.steps[0]?.method }}</span>{{ scenario.name }}</button></div></details></section>
      </template>
      <template v-else-if="activeView === 'monitoring'">
        <section class="view-intro"><div><p class="eyebrow mint">LOCAL AUTOMATION</p><h2>Keep an eye on what matters.</h2><p>Schedules run while CentralWatch is open. Each result is saved in run history.</p></div><button class="primary" @click="createSchedule">+ New monitor</button></section>
        <section class="panel background-monitor"><div><p class="eyebrow">OPTIONAL WINDOWS AUTOMATION</p><h3>Run monitors after the window closes</h3><p>When on, CentralWatch registers a local sign-in task. It runs enabled schedules in the background; no workspace data leaves this computer.</p></div><button :class="backgroundMonitoring ? 'ghost' : 'primary'" :disabled="changingBackgroundMonitoring" @click="toggleBackgroundMonitoring">{{ changingBackgroundMonitoring ? 'Updating…' : backgroundMonitoring ? 'Turn off background run' : 'Turn on background run' }}</button><small :class="{ healthy: backgroundMonitoring }">{{ backgroundMonitoring ? 'Background run is enabled for this Windows account.' : 'Off — monitors run only while the CentralWatch window is open.' }}</small></section>
        <section v-if="!scheduleItems.length" class="panel empty-monitoring"><h3>No monitors yet</h3><p>Create a recurring check for one scenario or all requests in an imported collection.</p><button class="ghost" @click="createSchedule">Create monitoring schedule</button></section>
        <section v-else class="schedule-list"><article v-for="item in scheduleItems" :key="item.id" class="run-card schedule-card"><span :class="['run-status', item.enabled ? (item.lastStatus || 'passed') : 'cancelled']">{{ item.enabled ? '◷' : '—' }}</span><div class="run-main"><div><h3>{{ item.name }}</h3><p>{{ item.target === 'collection' ? `${item.scenarioIds.length} collection requests` : 'One scenario' }} · every {{ item.intervalMinutes }} min · {{ data.environments.find((environment) => environment.id === item.environmentId)?.name ?? 'Environment unavailable' }}</p></div><p :class="['explanation', { 'alert-copy': item.alertState === 'failing' }]">{{ item.alertState === 'failing' ? 'Ongoing failure — alerts are muted until recovery.' : item.enabled ? (item.nextRunAt ? `Next run: ${new Date(item.nextRunAt).toLocaleString()}` : 'Preparing next run…') : 'Paused' }}<span v-if="item.lastRunAt"> · Last: {{ item.lastRunAt }}</span></p></div><div class="assertion-count"><strong>{{ item.alertState === 'failing' ? 'Failing' : item.lastStatus ? (item.lastStatus === 'passed' ? 'Healthy' : 'Review') : 'New' }}</strong><span>{{ item.teamsAlertsEnabled ? 'Teams + alerts' : item.alertsEnabled ? 'alerts on' : 'alerts off' }}</span></div><button class="text-button" @click="editSchedule(item)">Edit</button><button class="text-button" @click="toggleSchedule(item)">{{ item.enabled ? 'Pause' : 'Resume' }}</button><button class="text-button danger-button" @click="removeSchedule(item)">Remove</button></article></section>
        <section v-if="monitorAlerts.length" class="panel alert-timeline"><div class="panel-heading"><div><p class="eyebrow">MONITORING SIGNALS</p><h3>Failures and recoveries</h3></div></div><div v-for="event in monitorAlerts.slice(0, 8)" :key="event.id" class="signal"><span :class="['signal-icon', event.kind === 'recovered' ? 'passed' : 'failed']">{{ event.kind === 'recovered' ? '✓' : '!' }}</span><div><strong>{{ event.scheduleName }}</strong><p>{{ event.kind === 'recovered' ? 'Recovered' : 'New failure' }} · {{ event.message }}</p></div><small>{{ event.occurredAt }}</small></div></section>
      </template>
      <template v-else-if="activeView === 'insights'">
        <section class="view-intro"><div><p class="eyebrow mint">LOCAL QUALITY ANALYTICS</p><h2>See the pattern, not just the latest run.</h2><p>Insights are calculated from your latest {{ insightMetrics.total }} local runs. Nothing is sent outside this device.</p></div></section>
        <section class="insight-metrics"><article><span>Pass rate</span><strong>{{ insightMetrics.passRate }}<small>%</small></strong><p>across recorded runs</p></article><article><span>Failed runs</span><strong :class="{ danger: insightMetrics.failures }">{{ insightMetrics.failures }}</strong><p>need attention</p></article><article><span>Average response</span><strong>{{ insightMetrics.averageDuration }}<small>ms</small></strong><p>across all requests</p></article><article><span>Runs analysed</span><strong>{{ insightMetrics.total }}</strong><p>latest local history</p></article></section>
        <section v-if="!insightMetrics.total" class="panel empty-monitoring"><h3>Analytics will appear after your first run</h3><p>Run a scenario or collection, then return here to see quality and performance trends.</p><button class="ghost" @click="activeView = 'scenarios'">Go to scenarios</button></section>
        <template v-else><section class="insight-charts"><article class="panel chart-panel"><div class="panel-heading"><div><p class="eyebrow">RELIABILITY</p><h3>Pass/fail trend</h3></div><small>Each recorded run</small></div><div ref="passChart" class="chart-canvas"></div></article><article class="panel chart-panel"><div class="panel-heading"><div><p class="eyebrow">PERFORMANCE</p><h3>Response-time trend</h3></div><small>Milliseconds</small></div><div ref="durationChart" class="chart-canvas"></div></article></section><section class="panel reliability-panel"><div class="panel-heading"><div><p class="eyebrow">FOCUS AREAS</p><h3>Scenario reliability</h3></div><button class="text-button" @click="activeView = 'results'">Inspect runs →</button></div><div v-for="scenario in unreliableScenarios" :key="scenario.name" class="reliability-row"><div><strong>{{ scenario.name }}</strong><p>{{ scenario.runs }} runs · {{ scenario.averageDuration }}ms average</p></div><div class="reliability-bar"><i :style="{ width: `${Math.max(4, 100 - scenario.failureRate)}%` }"></i></div><span :class="{ danger: scenario.failureRate }">{{ scenario.failureRate }}% failed</span></div></section></template>
      </template>
      <template v-else-if="activeView === 'results'">
        <section class="view-intro"><div><p class="eyebrow mint">RUN HISTORY</p><h2>Every result has a story.</h2><p>Scan outcomes quickly, then open the exact request and expectation behind any failure.</p></div><div class="report-actions"><button class="ghost" :disabled="!filteredRuns.length" @click="exportRunCSV">Export CSV</button><button class="primary" :disabled="!filteredRuns.length" @click="exportRunHTML">Share HTML report</button></div></section>
        <section class="run-summary-grid"><article><span>All runs</span><strong>{{ runMetrics.total }}</strong></article><article class="passed"><span>Passed</span><strong>{{ runMetrics.passed }}</strong></article><article class="failed"><span>Failed</span><strong>{{ runMetrics.failed }}</strong></article><article><span>Average response</span><strong>{{ runMetrics.averageDuration }}<small>ms</small></strong></article></section>
        <section class="run-filters"><div class="filter-chips"><button v-for="status in runStatusOptions" :key="status" :class="{ active: runStatusFilter === status }" @click="runStatusFilter = status">{{ status === 'all' ? 'All' : status[0].toUpperCase() + status.slice(1) }}</button></div><select v-model="runEnvironmentFilter" aria-label="Filter run history by environment"><option value="all">All environments</option><option v-for="environment in [...new Set(data.runs.map((run) => run.environmentName))]" :key="environment" :value="environment">{{ environment }}</option></select><input v-model="runSearch" type="search" placeholder="Search scenario or environment" aria-label="Search run history" /></section>
        <p v-if="!filteredRuns.length" class="empty-details">No runs match these filters.</p>
        <article v-for="run in filteredRuns" :key="run.id" :class="['history-run', run.status]">
          <div :class="['history-status', run.status]"><strong>{{ run.status === 'passed' ? 'Passed' : run.status === 'failed' ? 'Failed' : 'Cancelled' }}</strong><span>{{ run.status === 'passed' ? 'All checks met' : run.status === 'failed' ? 'Needs attention' : 'Stopped before completion' }}</span></div>
          <div class="history-main"><h3>{{ run.scenarioName }}</h3><p>{{ run.environmentName }} · {{ run.startedAt }} · {{ run.durationMs }}ms</p><p v-if="run.explanation" class="history-reason"><strong>What happened:</strong> {{ run.explanation }}</p></div>
          <div class="history-assertions"><strong>{{ run.passedAssertions }}/{{ run.totalAssertions }}</strong><span>expectations passed</span></div>
          <button class="details-button" @click="openRun(run.id)">View details →</button>
        </article>
      </template>

      <template v-else-if="activeView === 'services'">
        <section class="view-intro"><div><p class="eyebrow mint">YOUR API TARGETS</p><h2>Connect the APIs your team relies on.</h2><p>Each service can have safe Local, Staging, and Production environments.</p></div><button class="primary" @click="createService">+ New service</button></section>
        <div class="scenario-cards">
          <article v-for="service in data.services" :key="service.id" class="scenario-card service-card">
            <div class="card-top"><span class="status-pill passed">API service</span><button class="more" title="Edit service" @click="serviceDraft = { ...service }">•••</button></div>
            <h3>{{ service.name }}</h3><p>{{ service.description || 'No description yet.' }}</p>
            <div class="service-url">{{ service.defaultBaseUrl }}</div>
            <div class="environment-list"><div v-for="environment in data.environments.filter((item) => item.serviceId === service.id)" :key="environment.id" class="environment-item"><button class="environment-row" @click="selectedEnvironment = environment.id"><span :class="{ production: environment.isProduction }"></span>{{ environment.name }}<small>{{ environment.baseUrl }}</small></button><button class="more environment-edit" title="Edit environment" @click="editEnvironment(environment)">•••</button></div></div>
            <footer><span>{{ data.environments.filter((item) => item.serviceId === service.id).length }} environments</span><button @click="createEnvironment(service.id)">+ Add environment</button></footer>
          </article>
        </div>
      </template>

      <template v-else>
        <section class="view-intro"><div><p class="eyebrow mint">PORTABLE WORKSPACE</p><h2>Move safely. Recover confidently.</h2><p>Exports contain services, environments, and scenarios—never secrets or run history.</p></div></section>
        <section class="transfer-grid"><article class="panel"><p class="eyebrow">EXPORT</p><h3>Share this workspace</h3><p>Create a portable JSON file for another CentralWatch workspace. Authentication methods come along, but credentials do not.</p><button class="primary" @click="downloadWorkspace">Download workspace →</button></article><article class="panel"><p class="eyebrow">IMPORT</p><h3>Bring in a workspace</h3><p>Merge a CentralWatch workspace, Postman Collection, or OpenAPI JSON/YAML file. Imported environments require local credentials to be entered again.</p><input ref="importInput" type="file" accept="application/json,.json,.yaml,.yml,application/yaml,text/yaml" hidden @change="importWorkspaceFile" /><button class="ghost" @click="importInput?.click()">Choose workspace file</button></article><article class="panel"><p class="eyebrow">BACKUP</p><h3>Protect local work</h3><p>Create a timestamped copy of the local SQLite database in your CentralWatch backup folder.</p><button class="ghost" @click="backupWorkspace">Create backup</button></article></section>
      </template>
    </section>

    <div v-if="selectedScenario" class="modal-backdrop" @click.self="selectedScenario = null">
      <form class="modal scenario-builder" @submit.prevent="addScenario">
        <div class="modal-heading"><div><p class="eyebrow mint">GUIDED SETUP</p><h2>Build the outcome</h2></div><button type="button" class="close" @click="selectedScenario = null">×</button></div>
        <label>What should work?<input v-model="selectedScenario.name" autofocus placeholder="For example: A user can sign in" /></label>
        <label>Describe why it matters<textarea v-model="selectedScenario.description" rows="2"></textarea></label>
		<details><summary>Reusable setup</summary><p class="setup-help">Select scenarios to run first. Captured values, such as <code>serviceToken</code>, are available to this scenario’s steps.</p><label v-for="setup in data.scenarios.filter((item) => item.serviceId === selectedScenario?.serviceId && item.id !== selectedScenario?.id)" :key="setup.id" class="checkbox-label"><input v-model="selectedScenario.setupScenarioIds" type="checkbox" :value="setup.id" /> {{ setup.name }}</label></details>
        <section v-for="(step, stepIndex) in selectedScenario.steps" :key="step.id" class="builder-step">
          <header><div><p class="eyebrow mint">STEP {{ stepIndex + 1 }}</p><input v-model="step.name" aria-label="Step name" placeholder="Name this step" /></div><button v-if="selectedScenario.steps.length > 1" type="button" class="text-button danger-button" @click="removeStep(stepIndex)">Remove</button></header>
          <div class="request-line"><select v-model="step.method" aria-label="Request method"><option>GET</option><option>POST</option><option>PUT</option><option>PATCH</option><option>DELETE</option><option>HEAD</option><option>OPTIONS</option></select><input v-model="step.path" aria-label="Endpoint path" placeholder="/events/{{eventId}}" /></div>
          <details><summary>Request details</summary><label>Headers <textarea v-model="step.headerText" rows="3" placeholder="Content-Type: application/json"></textarea></label><label>Body type<select v-model="step.bodyMode"><option value="json">JSON</option><option value="graphql">GraphQL</option><option value="urlencoded">URL encoded form</option><option value="formdata">Multipart form</option></select></label><label v-if="!step.bodyMode || step.bodyMode === 'json'">JSON request body<textarea v-model="step.bodyText" rows="5" placeholder='{"title":"Example"}'></textarea></label><template v-else-if="step.bodyMode === 'graphql'"><label>GraphQL query<textarea v-model="step.bodyText" rows="6" placeholder="query GetUser($id: ID!) { user(id: $id) { id name } }"></textarea></label><label>GraphQL variables<textarea v-model="step.graphqlVariablesText" rows="3" placeholder='{"id":"123"}'></textarea></label></template><div v-else class="form-fields"><label>Form fields</label><div v-for="(field, fieldIndex) in step.formFields" :key="fieldIndex" class="capture-row"><input v-model="field.name" placeholder="Field name" /><input v-model="field.value" placeholder="Value" /><input v-if="step.bodyMode === 'formdata'" v-model="field.filePath" placeholder="Optional file path" /><button type="button" class="remove-chip" @click="removeFormField(step, fieldIndex)">×</button></div><button type="button" class="add-inline" @click="addFormField(step)">+ Add form field</button></div><label>Timeout in milliseconds <input v-model.number="step.timeoutMs" type="number" min="1" placeholder="Uses 15000 by default" /></label></details>
          <details open><summary>What should happen?</summary><div v-for="(assertion, assertionIndex) in step.assertions" :key="assertion.id" class="expectation-row"><select v-model="assertion.kind" aria-label="Expectation type"><option value="status">Response status is</option><option value="field_exists">Response field exists</option><option value="field_equals">Response field equals</option><option value="field_type">Response field type is</option><option value="array_min_length">Response array has at least</option><option value="schema_shape">Response shape includes fields</option><option value="header_equals">Response header equals</option><option value="duration_under">Response time is under</option></select><input v-if="['field_exists','field_equals','field_type','header_equals','array_min_length','schema_shape'].includes(assertion.kind)" v-model="assertion.path" :placeholder="assertion.kind === 'header_equals' ? 'Content-Type' : assertion.kind === 'schema_shape' ? '$ for response root' : 'items[0].id'" aria-label="Response path or header name" /><select v-if="assertion.kind === 'field_type'" v-model="assertion.expected" aria-label="Expected JSON type"><option value="object">object</option><option value="array">array</option><option value="string">string</option><option value="number">number</option><option value="boolean">boolean</option><option value="null">null</option></select><input v-else-if="assertion.kind !== 'field_exists'" v-model="assertion.expected" :placeholder="assertion.kind === 'array_min_length' ? '1' : assertion.kind === 'schema_shape' ? 'id, name, status' : assertion.kind === 'duration_under' ? '500 ms' : assertion.kind === 'header_equals' ? 'application/json' : assertion.kind === 'field_equals' ? 'Expected value' : '200'" aria-label="Expected value" /><button v-if="step.assertions.length > 1" type="button" class="remove-chip" @click="removeAssertion(step, assertionIndex)">×</button></div><button type="button" class="add-inline" @click="addAssertion(step)">+ Add expectation</button></details>
          <details><summary>Save response values for later steps</summary><div v-for="(capture, captureIndex) in step.captures" :key="captureIndex" class="capture-row"><input v-model="capture.path" placeholder="event.id" aria-label="Response path to capture" /><span>as</span><input v-model="capture.name" placeholder="eventId" aria-label="Variable name" /><button type="button" class="remove-chip" @click="removeCapture(step, captureIndex)">×</button></div><button type="button" class="add-inline" @click="addCapture(step)">+ Capture a value</button></details>
        </section>
        <button type="button" class="ghost add-step" @click="addStep">+ Add another step</button>
        <div class="template-note"><span>✦</span><div><strong>Scenarios share data step by step</strong><p>Capture a response value, then use it later as <code v-pre>{{variableName}}</code>.</p></div></div>
        <footer><button v-if="isEditingScenario" type="button" class="text-button danger-button" @click="removeScenario">Delete scenario</button><button type="button" class="ghost" @click="selectedScenario = null">Cancel</button><button class="primary" type="submit">Save scenario →</button></footer>
      </form>
    </div>
    <div v-if="showDuplicateCleanup" class="modal-backdrop" @click.self="showDuplicateCleanup = false">
      <section class="modal readiness-modal">
        <div class="modal-heading"><div><p class="eyebrow mint">SAFE CLEANUP</p><h2>Review legacy duplicates</h2></div><button type="button" class="close" @click="showDuplicateCleanup = false">×</button></div>
        <p>These older scenarios exactly match the current imported request. CentralWatch keeps the current source scenario and removes only the listed legacy copies.</p>
        <ul><li v-for="group in duplicateGroups" :key="group.source.id"><strong>{{ group.serviceName }} · {{ group.source.name }}</strong><p v-for="duplicate in group.duplicates" :key="duplicate.scenario.id">{{ duplicate.scenario.steps[0]?.method }} {{ duplicate.scenario.steps[0]?.path }} <em v-if="duplicate.hasRunHistory">· past run history will remain</em></p></li></ul>
        <footer><button type="button" class="ghost" @click="showDuplicateCleanup = false">Keep all</button><button type="button" class="primary danger-primary" @click="cleanLegacyDuplicates">Remove {{ duplicateCount }} duplicate{{ duplicateCount === 1 ? '' : 's' }}</button></footer>
      </section>
    </div>
    <div v-if="scheduleDraft" class="modal-backdrop" @click.self="scheduleDraft = null">
      <form class="modal readiness-modal" @submit.prevent="saveScheduleDraft">
        <div class="modal-heading"><div><p class="eyebrow mint">LOCAL MONITOR</p><h2>Schedule recurring checks</h2></div><button type="button" class="close" @click="scheduleDraft = null">×</button></div>
        <label>Name<input v-model="scheduleDraft.name" placeholder="For example: Staging API health" autofocus /></label>
        <label>Environment<select v-model="scheduleDraft.environmentId" @change="updateScheduleTarget"><option v-for="environment in data.environments" :key="environment.id" :value="environment.id">{{ environment.name }} · {{ environment.baseUrl }}</option></select></label>
        <label>Monitor<select v-model="scheduleDraft.target" @change="updateScheduleTarget"><option value="scenario">One scenario</option><option value="collection">Entire collection / service</option></select></label>
        <label v-if="scheduleDraft.target === 'scenario'">Scenario<select v-model="scheduleDraft.scenarioIds[0]"><option v-for="scenario in scheduleCandidates" :key="scenario.id" :value="scenario.id">{{ scenario.name }}</option></select></label>
        <p v-else class="template-note"><span>✦</span><span>All {{ scheduleCandidates.length }} scenarios for this environment’s service will run in their collection order.</span></p>
        <label>Repeat every <input v-model.number="scheduleDraft.intervalMinutes" type="number" min="1" max="10080" /> minutes</label>
        <label class="checkbox-label"><input v-model="scheduleDraft.alertsEnabled" type="checkbox" /> Notify me when this monitor fails or recovers</label>
        <label class="checkbox-label"><input v-model="scheduleDraft.teamsAlertsEnabled" type="checkbox" /> Send failures and recoveries to Microsoft Teams</label>
        <template v-if="scheduleDraft.teamsAlertsEnabled"><label>Teams webhook URL <small>{{ scheduleDraft.teamsWebhookSecretRef ? 'Leave blank to keep the current URL.' : 'Create a Teams Workflows “When a Teams webhook request is received” URL.' }}</small><input v-model="teamsWebhookInput" type="password" autocomplete="off" placeholder="https://..." /></label><p class="template-note"><span>✦</span><span>Stored securely in your keychain. Alerts include only the monitor and its status.</span></p></template>
        <footer><button type="button" class="ghost" @click="scheduleDraft = null">Cancel</button><button class="primary" type="submit">Save monitor</button></footer>
      </form>
    </div>
    <div v-if="readinessIssues.length" class="modal-backdrop" @click.self="readinessIssues = []">
      <section class="modal readiness-modal">
        <div class="modal-heading"><div><p class="eyebrow mint">RUN READINESS</p><h2>Resolve these before running.</h2></div><button type="button" class="close" @click="readinessIssues = []">×</button></div>
        <p>CentralWatch did not send any requests.</p>
        <ul><li v-for="(issue, index) in readinessIssues" :key="index"><strong v-if="issue.scenarioName">{{ issue.scenarioName }}</strong><span v-if="issue.stepName"> · {{ issue.stepName }}</span><p>{{ issue.message }}</p></li></ul>
        <footer><button class="primary" type="button" @click="readinessIssues = []">Got it</button></footer>
      </section>
    </div>
    <div v-if="selectedRun" class="modal-backdrop" @click.self="selectedRun = null">
      <section class="modal run-detail">
        <div class="modal-heading"><div><p class="eyebrow mint">RUN DETAILS</p><h2>{{ selectedRun.scenarioName }}</h2><p class="run-detail-meta">{{ selectedRun.environmentName }} · {{ selectedRun.startedAt }}</p></div><button type="button" class="close" @click="selectedRun = null">×</button></div>
        <div :class="['run-detail-summary', selectedRun.status]"><div><span class="detail-status-label">{{ selectedRun.status === 'passed' ? 'Passed' : selectedRun.status === 'failed' ? 'Failed' : 'Cancelled' }}</span><strong>{{ selectedRun.passedAssertions }}/{{ selectedRun.totalAssertions }} expectations passed</strong></div><div class="detail-metrics"><span>{{ selectedRun.durationMs }}ms</span><small>total duration</small></div><p v-if="selectedRun.explanation">{{ selectedRun.explanation }}</p></div>
        <article v-for="(result, index) in selectedRun.stepResults" :key="result.step.id" :class="['detail-step', result.status]">
          <header><div class="detail-step-title"><span class="step-number">{{ index + 1 }}</span><div><p class="eyebrow">REQUEST STEP</p><h3>{{ result.step.name }}</h3><p><code>{{ result.step.method }}</code> {{ result.step.path }}</p></div></div><div class="detail-step-outcome"><strong :class="result.status">{{ result.status === 'passed' ? 'Passed' : result.status === 'failed' ? 'Failed' : 'Cancelled' }}</strong><span>{{ result.responseStatus ? `HTTP ${result.responseStatus}` : 'No response' }} · {{ result.durationMs }}ms</span></div></header>
          <div class="detail-columns"><section><h4>Request sent</h4><p v-if="result.step.headers && Object.keys(result.step.headers).length" class="detail-caption">Headers</p><pre v-if="result.step.headers && Object.keys(result.step.headers).length">{{ formatJSON(result.step.headers) }}</pre><p v-if="result.step.body" class="detail-caption">Body</p><pre v-if="result.step.body">{{ formatJSON(result.step.body) }}</pre><p v-if="!result.step.headers && !result.step.body">No headers or body</p></section><section :class="{ 'response-failure': !!result.error || result.status === 'failed' }"><h4>Response received</h4><p><strong>Status:</strong> {{ result.responseStatus || 'No response' }}</p><pre v-if="result.responseBody">{{ result.responseBody }}</pre><p v-if="result.error" class="detail-error">{{ result.error }}</p></section></div>
          <section v-if="isJSONResponse(result.responseBody)" class="baseline-panel"><div><p class="eyebrow">RESPONSE BASELINE</p><h4>{{ result.step.baseline ? 'Approved response protected' : 'Approve this response as a baseline' }}</h4><p>{{ result.step.baseline ? `Future runs compare this JSON response${result.step.baseline.ignorePaths?.length ? `, ignoring ${result.step.baseline.ignorePaths.join(', ')}` : ''}.` : 'Save this successful JSON response to catch unexpected API contract changes later.' }}</p></div><button class="ghost" @click="approveResponseBaseline(result)">{{ result.step.baseline ? 'Update baseline' : 'Save baseline' }}</button></section>
          <section class="expectation-results"><div class="expectation-heading"><h4>Expectations</h4><span>{{ result.assertionResults.filter((assertion) => assertion.passed).length }}/{{ result.assertionResults.length }} passed</span></div><div v-for="assertion in result.assertionResults" :key="assertion.assertion.id" :class="['assertion-result', { failed: !assertion.passed }]"><span>{{ assertion.passed ? '✓' : '!' }}</span><div><strong>{{ assertion.assertion.message || assertion.assertion.kind }}</strong><p>{{ assertion.passed ? 'Passed' : assertion.message }}<template v-if="!assertion.passed && assertion.expected"> — expected {{ assertion.expected }}, received {{ assertion.actual }}</template></p></div></div></section>
        </article>
        <p v-if="!selectedRun.stepResults.length" class="empty-details">This run has no stored step detail.</p>
      </section>
    </div>
    <div v-if="serviceDraft" class="modal-backdrop" @click.self="serviceDraft = null"><form class="modal" @submit.prevent="addService"><div class="modal-heading"><div><p class="eyebrow mint">API SETUP</p><h2>Connect a service</h2></div><button type="button" class="close" @click="serviceDraft = null">×</button></div><label>Service name<input v-model="serviceDraft.name" autofocus placeholder="For example: Billing API" /></label><label>Describe its purpose<textarea v-model="serviceDraft.description" rows="2" placeholder="What does this API support?"></textarea></label><label>Default base URL<input v-model="serviceDraft.defaultBaseUrl" type="url" placeholder="https://api.example.com" /></label><footer><button v-if="isEditingService" type="button" class="text-button danger-button" @click="removeService">Delete service</button><button type="button" class="ghost" @click="serviceDraft = null">Cancel</button><button class="primary" type="submit">Save service →</button></footer></form></div>
    <div v-if="environmentDraft" class="modal-backdrop" @click.self="environmentDraft = null"><form class="modal environment-editor" @submit.prevent="addEnvironment"><div class="modal-heading"><div><p class="eyebrow mint">SAFE TARGET</p><h2>Configure an environment</h2></div><button type="button" class="close" @click="environmentDraft = null">×</button></div><label>Environment name<input v-model="environmentDraft.name" autofocus placeholder="For example: Staging" /></label><label>Base URL<input v-model="environmentDraft.baseUrl" type="url" placeholder="https://staging.example.com" /></label><label>Variables <small>Non-secret values only, one per line: <code>apiVersion=v1</code></small><textarea v-model="environmentDraft.variableText" rows="3" placeholder="tenant=demo\napiVersion=v1"></textarea></label><fieldset><legend>Authentication</legend><label>Method<select v-model="environmentDraft.auth.type"><option value="none">No authentication</option><option value="bearer">Bearer token</option><option value="api_key">API key</option><option value="basic">Basic authentication</option><option value="oauth2_client_credentials">OAuth 2.0 client credentials</option></select></label><template v-if="environmentDraft.auth.type === 'api_key'"><label>API-key name<input v-model="environmentDraft.auth.name" placeholder="X-API-Key" /></label><label>Send API key in<select v-model="environmentDraft.auth.in"><option value="header">Request header</option><option value="query">Query parameter</option></select></label></template><template v-if="environmentDraft.auth.type === 'oauth2_client_credentials'"><label>Token URL<input v-model="environmentDraft.auth.tokenUrl" type="url" placeholder="https://identity.example.com/oauth/token" /></label><label>Client ID<input v-model="environmentDraft.auth.clientId" autocomplete="username" /></label><label>Scopes <small>Optional, space-separated</small><input v-model="environmentDraft.auth.scopes" placeholder="api.read api.write" /></label></template><label v-if="environmentDraft.auth.type === 'basic'">Username<input v-model="environmentDraft.auth.username" autocomplete="username" /></label><label v-if="environmentDraft.auth.type !== 'none'">{{ environmentDraft.auth.type === 'oauth2_client_credentials' ? (environmentDraft.auth.secretRef ? 'Replace client secret (optional)' : 'Client secret') : (environmentDraft.auth.secretRef ? 'Replace secret (optional)' : 'Secret') }}<input v-model="environmentSecret" type="password" autocomplete="off" placeholder="Stored in your system keychain" /><small>CentralWatch never stores this value in the workspace database or run history.</small></label></fieldset><label class="checkbox-label"><input v-model="environmentDraft.isProduction" type="checkbox" /> This is a production environment</label><div class="template-note"><span>✦</span><div><strong>Production is protected</strong><p>CentralWatch blocks write requests to production until an explicit approval flow is added.</p></div></div><footer><button type="button" class="ghost" @click="environmentDraft = null">Cancel</button><button class="primary" type="submit">Save environment →</button></footer></form></div>
  </main>
</template>
