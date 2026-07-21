# CentralWatch product design

## 1. Product definition

CentralWatch is a desktop API quality workspace for teams who do not need to be API-testing experts. It turns business expectations into repeatable checks, runs them against named environments, and explains failures in plain language.

It is **not** a general-purpose HTTP client or a Postman clone. A user should normally start with a business scenario (for example, “a new event can be published”), not a blank `GET` request.

### Target user

- Product, QA, support, and engineering teams that use APIs but have limited testing experience.
- A technical user may configure advanced requests; a non-technical user must be able to run, read, and create common checks without writing code or JSON.

### Product principles

1. **Guided before advanced.** Show meaningful defaults and templates; expose raw HTTP only when needed.
2. **Scenario first.** A test is a sequence of intentful steps, not an isolated request.
3. **Explain the result.** Every failure identifies the failed expectation, expected value, actual value, and likely next action.
4. **Local by default.** The first release works offline with data stored on the user’s machine.
5. **Portable by design.** Tests, environments (without secrets), and reports can be exported.

## 2. Product boundary and release model

The first product is a cross-platform desktop application:

```text
CentralWatch desktop application
  Vue + TypeScript UI  <-->  Go application services  <-->  SQLite file
                                     |
                                     +--> Target APIs under test
```

The app does not require a local PostgreSQL service, a browser server, or internet access for its UI.

A future shared/team-server edition may expose the same Go services through Gin and use PostgreSQL. That is explicitly a later deployment option, not a requirement for the first installable product.

## 3. Technology decisions

| Area | Decision | Rationale |
|---|---|---|
| Desktop shell | Wails | Keeps the existing Go backend and uses a native desktop window. |
| UI | Vue 3, TypeScript, Vite | Builds on existing Vue knowledge while making the growing UI type-safe and maintainable. |
| Styling | Tailwind CSS plus a Vue component library | Provides a consistent accessible UI without CDN dependencies. |
| Application state | Pinia | Holds selected workspace, environment, and run state. |
| Form validation | Zod | Validates test definitions before execution. |
| Database | SQLite with a pure-Go driver | One local file; no server installation or native dependency required. |
| Backend | Go application-service packages | Reuses and improves the existing HTTP runner. |
| Transport | Wails TypeScript bindings | Desktop UI calls typed Go methods directly. |
| Packaging | Wails platform builds; automated release tooling later | Produces native desktop artifacts and installers. |

Gin remains useful only for a future browser/server mode. The desktop application should not start an HTTP server merely to communicate with its own UI.

## 4. Core concepts and data model

### Workspace

A local collection of services, scenarios, environments, and historical runs. Version 1 supports one default workspace; the model must allow several later.

### Service

A named API under test.

```text
Service
  id, name, description, defaultBaseURL, createdAt, updatedAt
```

### Environment

A named target configuration, such as Local, Staging, or Production.

```text
Environment
  id, serviceId, name, baseURL, variables, isProduction, createdAt, updatedAt
```

Variables are non-secret strings, e.g. `apiVersion=v1`. Secrets are stored separately in the operating system credential store when available and never included in exports or reports.

### Scenario

A business-level automated check.

```text
Scenario
  id, serviceId, name, description, tags, enabled, steps, createdAt, updatedAt
```

Example: “A customer can create an event and find it in the event list.”

### Step

One HTTP operation inside a scenario.

```text
Step
  id, scenarioId, name, method, pathOrURL, headers, body,
  timeoutMs, captures, assertions, position
```

`pathOrURL` is normally a path appended to the selected environment’s base URL. It supports variables such as `{{eventId}}`. A full URL is available only in advanced mode.

### Capture

Extracts a response value for later steps. Example: capture `event.id` as `eventId` after a successful create call.

### Assertion

The user-facing rule that defines success.

```text
Assertion
  id, stepId, kind, jsonPath, operator, expectedValue, message
```

Initial kinds:

- status equals / one of
- response time under threshold
- field exists / does not exist
- field equals / contains / matches a pattern
- field has type
- list contains an item matching fields
- response matches saved baseline

### Run and step result

Runs are immutable records used by the result view and history.

```text
Run
  id, scenarioId, environmentId, startedAt, completedAt,
  status, trigger, applicationVersion

StepResult
  id, runId, stepId, status, durationMs, requestSummary,
  responseStatus, responseHeaders, responseBody, error,
  assertionResults
```

Store response bodies with configurable size limits and redaction rules.

## 5. User experience

### Primary journey

```text
Choose service/environment
      -> create a scenario from a template
      -> configure readable expectations
      -> run it
      -> understand pass/fail and share the result
```

### Main screens

| Screen | Purpose |
|---|---|
| Home | Latest run, overall health, recent failures, and quick “Run all” action. |
| Services & environments | Register APIs, base URLs, variables, and credentials. Production is visually distinct. |
| Scenarios | Browse, tag, enable/disable, duplicate, and organize business checks. |
| Scenario builder | A step-by-step guided form with an optional Advanced request tab. |
| Run centre | Run one scenario, a filtered set, or all checks; show live progress and cancellation. |
| Results | Explain failures, show assertion comparison, request/response details, and historical trend. |
| Import/export | Import OpenAPI or CentralWatch files; export scenarios and shareable reports. |

### Scenario builder rules

- Default to templates: “check a list endpoint”, “create then verify”, “authentication check”, and “health check”.
- Use friendly labels such as “Response must be successful” rather than “Expected status”.
- Display JSON in an editor only after a user opens Advanced mode.
- Let users add assertions through forms, not scripts.
- Show a natural-language summary as the scenario is edited.
- Validate URLs, JSON, duplicate variable names, and missing assertions before saving.

### Results experience

Each failed assertion must include:

```text
What failed:    Event title should equal “Team meetup”
Expected:       Team meetup
Received:       Team meet-up
Where:          Create event -> response.event.title
Next action:    Review the API response or update the approved expectation.
```

Raw request/response information remains available in a details panel for technical users.

## 6. Feature roadmap

### P0 — usable desktop MVP

- Installable desktop application with local SQLite persistence.
- Services and named environments.
- Scenario list and guided multi-step builder.
- HTTP methods, headers, JSON body, configurable timeout.
- Status, field, list, and duration assertions.
- Variable interpolation and response-value capture between steps.
- Run one, selected, or all scenarios; cancel an in-progress run.
- Clear results, response viewer, and persisted run history.
- Export/import CentralWatch scenarios, excluding secrets.
- Local application logs and database backup/export.

### P1 — team productivity

- OpenAPI import that produces a service catalogue and starter scenarios.
- Baseline capture and structured regression comparison.
- Tags, folders, search, and suite runs.
- Test data templates and generated values.
- HTML/PDF-friendly shareable reports.
- Optional scheduled local runs and desktop notifications.
- Accessibility review, keyboard navigation, and dark mode.

### P2 — collaboration and governance

- Optional shared server, PostgreSQL storage, user accounts, and role-based access.
- Shared workspaces and synchronized run history.
- CI command-line runner using the same scenario format.
- Remote schedules, alerts, and integrations.
- Audit trail for changed tests and approved baselines.

### Explicitly out of scope for P0

- General arbitrary scripting.
- API mocking, load testing, or browser/E2E testing.
- Publishing user secrets or production credentials.
- Multi-user synchronization.
- Mobile applications.

## 7. Safety and reliability requirements

1. A test runner must use request contexts, a default timeout, cancellation, redirect policy, and response-size limit.
2. Production environments require an explicit confirmation before writes (`POST`, `PUT`, `PATCH`, `DELETE`), configurable per service.
3. Secrets must be masked in UI, logs, exports, and reports.
4. Full URLs and local/private network targets must be clearly indicated. A future server edition must enforce SSRF protection.
5. The app must never mutate a target API outside a configured test action.
6. Database migrations must be versioned and backup-compatible.
7. Runs must preserve the scenario/environment snapshot used for execution, with secrets redacted.

## 8. Backend design

Move the current functionality from `main.go` into independent packages:

```text
cmd/centralwatch/          Wails startup and dependency wiring
internal/domain/           typed models: Service, Scenario, Step, Run
internal/app/              use cases: SaveScenario, RunScenarios, ExportWorkspace
internal/runner/           HTTP request execution, capture, assertions, redaction
internal/store/            SQLite repositories and migrations
internal/platform/         credentials, file paths, app logging
frontend/                  Vue + TypeScript + Vite source
```

Key service methods exposed to the UI:

```text
ListServices() / SaveService(service)
ListEnvironments(serviceID) / SaveEnvironment(environment)
ListScenarios(filters) / SaveScenario(scenario) / DeleteScenario(id)
ValidateScenario(scenario)
RunScenarios(scenarioIDs, environmentID)
CancelRun(runID)
GetRun(runID) / ListRuns(filters)
ImportWorkspace(file) / ExportWorkspace(selection)
```

The existing `tester.RunTest` is the starting point for `internal/runner`; it must become context-aware, return structured request/response data, and run against the new assertion model.

The current event API is retained only as a demo/test target during development. CentralWatch itself must become API-agnostic.

## 9. Delivery plan

1. Establish the new module layout, domain types, SQLite migrations, and repository tests.
2. Extract and harden the HTTP runner without changing its externally observable basic behavior.
3. Scaffold Vue/TypeScript/Vite and build Services, Environments, and Scenario list screens.
4. Build the guided scenario builder, assertion editor, variable capture, and validation.
5. Build run execution, progress, cancellation, and results/history screens.
6. Add import/export, backups, installer assets, automated tests, and release pipeline.
7. Add P1 capabilities only after P0 users can independently define and understand common checks.

## 10. P0 acceptance criteria

The first desktop release is ready when a new user can:

1. Install and launch CentralWatch without installing Go, Node, PostgreSQL, or a web server.
2. Create Local and Staging environments for a service.
3. Create a two-step scenario using forms: create an object, capture its ID, and verify it with a second request.
4. Run that scenario and see status, assertion results, duration, and a readable failure explanation.
5. Reopen the application and retain scenarios, environments, and run history.
6. Export scenarios safely, without exporting secrets, and import them on another machine.
7. Cancel a slow run and prevent unintentional write requests to Production.

