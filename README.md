# CentralWatch

> A local-first desktop workspace for checking whether your APIs still do what users rely on.

CentralWatch helps product, QA, support, and engineering teams test APIs without requiring everyone to become an API-testing expert. Create a readable scenario such as **“A vehicle status can be retrieved”**, run it against Local or Staging, and get a plain-language record of what passed, failed, or changed.

It supports REST and GraphQL APIs, Postman and OpenAPI imports, reusable environments, secure credentials, scheduled monitoring, Teams notifications, response baselines, reports, and a CI-friendly command-line runner.

## Who it is for

- QA and product teams validating important API journeys.
- Developers who need repeatable API regression checks.
- Support teams who need a simple way to verify a service before escalation.
- Teams moving existing Postman collections into understandable business checks.

CentralWatch is local-first: your workspace, run history, and API configuration remain on the device unless you explicitly export a workspace or send an optional Teams alert.

## OpenAI Build Week submission

**Category:** Developer Tools  
**Devpost project:** [CentralWatch](https://devpost.com/software/centralwatch)

CentralWatch is a practical API-quality workspace for teams that need dependable, repeatable checks without turning every product or support teammate into an API specialist. It turns readable business scenarios into REST or GraphQL checks, records the result in plain language, and makes those same checks available to CI.

### Judge quick start

The quickest way to evaluate the working desktop app on Windows is:

1. Run `release\CentralWatch-Setup-0.1.0.exe`, or build from source using the [Developer setup](#developer-setup) instructions below.
2. In **Import & backup**, import [`examples/jsonplaceholder-workspace.json`](examples/jsonplaceholder-workspace.json).
3. Open **Scenarios**, select either imported read-only JSONPlaceholder scenario, and choose **Run**.
4. Review the saved result in **Run history**, then inspect its step-level request, response, and expectation details.

The sample workspace uses the public JSONPlaceholder API and does not require credentials. It gives judges a safe, working path to test scenario execution, assertions, run history, and reporting.

### How Codex and GPT-5.6 were used

Codex with GPT-5.6 accelerated the implementation and refinement of CentralWatch. It was used as a development collaborator to inspect the Go/Wails/Vue codebase, trace product behavior across the desktop UI, application layer, HTTP runner, SQLite store, and CLI, and turn that understanding into clearer documentation and a reproducible judge path. It also helped identify the most relevant project capabilities to surface for evaluation: scenario-first API checks, secure local credential handling, imports, monitoring, baselines, reports, and CI output.

Human decisions remained responsible for the product scope, safety model, and final changes. In particular, the local-first architecture, protected production writes, keychain-backed secrets, and example-based evaluation flow reflect intentional product constraints rather than automatically generated behavior.

## What you can do

| Area | What CentralWatch provides |
|---|---|
| API testing | REST, GraphQL, JSON, URL-encoded and multipart requests |
| Scenario authoring | Multi-step flows, headers, bodies, variables, response captures, setup scenarios |
| Expectations | Status, fields, headers, types, array length, schema shape, duration, and response baselines |
| Environments | Local, Staging, Production, variables, Bearer/API-key/Basic/OAuth client-credential authentication |
| Import | Postman Collection v2.1 and OpenAPI JSON/YAML |
| Visibility | Run history, response details, CSV/HTML reports, trends and pass/fail charts |
| Monitoring | Local schedules, desktop alerts, optional Microsoft Teams webhooks, optional Windows background run |
| Safety | Production write protection, keychain secret storage, secret redaction, safe exports and backups |
| Automation | CLI runs with JSON and JUnit reports for CI pipelines |

## Install CentralWatch (Windows)

Use the Windows installer when you only want to use the app:

1. Download and run `CentralWatch-Setup-0.1.0.exe` from the project release package.
2. Choose an install folder and, if wanted, a desktop shortcut.
3. Open **CentralWatch** from the Start Menu.

The installer is per-user, so it does not require administrator access. It preserves the CentralWatch workspace when you install a later version or uninstall the application.

> The installer is currently unsigned. Windows may show a SmartScreen warning; use **More info → Run anyway** only when you obtained the installer from a source you trust.

Most current Windows systems already include the Microsoft Edge WebView2 Runtime required by Wails. If the app does not launch on a new machine, install the Evergreen WebView2 Runtime and try again.

## Quick start: your first API check

This takes about five minutes and works well with the public JSONPlaceholder API.

### 1. Create a service

1. Open **Services & environments**.
2. Select **New service**.
3. Enter:
   - Name: `JSONPlaceholder`
   - Base URL: `https://jsonplaceholder.typicode.com`
4. Save the service.

### 2. Create an environment

1. On the service, choose **Add environment**.
2. Name it `Demo`.
3. Use the same base URL: `https://jsonplaceholder.typicode.com`.
4. Leave authentication as **No authentication** and save.

### 3. Create a scenario

1. Open **Scenarios** and select **New scenario**.
2. Name it `A post can be retrieved`.
3. Create one step:
   - Method: `GET`
   - Path: `/posts/1`
4. Add these expectations:
   - Status equals `200`
   - Field exists at `title`
5. Save, then select **Run**.

The result is stored in **Run history**. Open **View details** to see the exact request, response, and each expectation.

## Core concepts

| Term | Meaning |
|---|---|
| **Service** | An API you want to test, for example `Vehicle API`. |
| **Environment** | A named target such as Local, Staging, or Production, with a base URL and safe variables. |
| **Scenario** | A user-facing outcome, for example `A service token can be generated`. |
| **Step** | One HTTP request inside a scenario. |
| **Expectation** | A rule that decides whether a step passed. |
| **Capture** | A value from one response used by a later step. |
| **Run** | The saved outcome of one scenario execution. |
| **Collection** | Imported requests grouped by their original Postman folders/service. |

### Variables and captures

Use `{{variableName}}` in paths, headers, bodies, and form values.

For example, one step can capture `token` from a response field and a later step can send it:

```text
Capture: token  ←  token
Header: Authorization: Bearer {{token}}
```

Use **setup scenarios** when a scenario must run first to obtain a token, session, VIN-specific value, or test object. Setup captures are shared with the scenario that follows.

## Authoring scenarios

Each scenario can contain one or more steps. A step supports:

- HTTP methods: `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, and related supported methods.
- Request path and query parameters.
- Headers, JSON body, URL-encoded forms, multipart forms, and GraphQL requests.
- Per-step timeout.
- Environment authentication or a step-specific authentication override.
- Captures from JSON responses.

### Expectations

Choose the expectation that describes what matters to the business:

| Expectation | Example |
|---|---|
| Status | Response status is `201` |
| Field exists | `data.vehicle.vin` exists |
| Field equals | `status` equals `ACTIVE` |
| Header equals | `content-type` equals `application/json` |
| Field type | `items` is an `array` |
| Array minimum | `items` contains at least `1` item |
| Schema shape | A response contains required fields such as `id, name, status` |
| Duration | Response completes under `800` ms |
| Response baseline | The approved JSON response has not unexpectedly changed |

### GraphQL

Choose **GraphQL** as the body type in a step. Enter the query and a JSON object of variables separately.

```graphql
query Vehicle($vin: String!) {
  vehicle(vin: $vin) {
    vin
    status
  }
}
```

```json
{ "vin": "{{vin}}" }
```

CentralWatch posts the standard GraphQL `{ "query", "variables" }` body to the configured endpoint.

## Configure authentication safely

Credentials are stored in your operating-system credential store, not in the workspace database, exports, reports, or scenario JSON.

In an environment, choose one of:

- **No authentication**
- **Bearer token**
- **API key** in a header or query parameter
- **Basic authentication**
- **OAuth 2.0 client credentials** — token URL, client ID, optional scopes, and client secret

For OAuth client credentials, CentralWatch requests an access token at runtime, keeps it only in memory until it is near expiry, and redacts it from saved run detail.

> Never paste a password, API key, or token directly into a scenario body, header, collection export, or source-control file.

## Import existing API definitions

Open **Import & backup** and select a file.

### Postman collections

CentralWatch supports **Postman Collection v2.1** files. It imports requests, folders, common authentication patterns, variables, GraphQL requests, form bodies, selected captures, and common test assertions.

Before import, CentralWatch shows a preview so you can review the collection name, request count, variables, supported features, and unsupported script patterns.

Importing the same collection again synchronizes collection-backed scenarios instead of creating duplicate copies. The app highlights older duplicate scenarios left by legacy imports so you can review and remove them safely.

### OpenAPI

OpenAPI JSON and YAML imports create a service, environment, and scenarios from operations. CentralWatch maps common path/query/header parameters, request-body examples, servers, and basic security schemes into editable request inputs and environment settings.

After any import, review base URLs, variables, authentication references, and write operations before running against a real system.

## Run, review, and approve changes

### Run history and reports

Run history records the scenario, environment, status, timing, expectation count, explanation, and step-level request/response detail. Use filters to focus on a status, environment, or scenario.

Export the visible run history as:

- **CSV** for spreadsheet analysis.
- **Self-contained HTML** for sharing a readable quality report with pass/fail summary and chart.

### Response baselines

For a successful JSON response:

1. Open **Run history → View details**.
2. Select **Save baseline** on the JSON response step.
3. Optionally enter fields to ignore, such as `id`, `updatedAt`, or `items[0].createdAt`.

Future runs add a baseline expectation. If a meaningful response change occurs, the run fails with an explanation so you can inspect it and intentionally update the baseline if appropriate. Token-, password-, secret-, credential-, and API-key-like JSON fields are scrubbed before a baseline is saved.

## Monitoring and notifications

Open **Monitoring** to create a recurring check for one scenario or every request in an imported collection.

For each monitor, choose:

- Environment and scenario/collection target.
- Interval in minutes.
- Local desktop notifications for failures and recoveries.
- Optional Microsoft Teams alerts.

CentralWatch alerts on the first failure and again when the monitor recovers. It does not repeat the same failure alert every interval.

### Microsoft Teams alerts

Create a Teams Workflows webhook using **When a Teams webhook request is received**, then paste its HTTPS URL when editing a monitor. The URL is stored in the system keychain. The alert contains only the monitor name and failure/recovery status.

### Background monitoring on Windows

The **Turn on background run** option registers a Windows sign-in task so enabled schedules can keep running after the app window closes. It is off by default and may require administrator permission depending on your organization’s Windows policy.

Only one CentralWatch process can execute a due monitor at a time, even when the visible app and background process overlap.

## Workspace, export, and backup

The **Import & backup** page lets you:

- Export services, environments, and scenarios as a portable CentralWatch JSON workspace.
- Import a CentralWatch workspace, Postman collection, or OpenAPI file.
- Create a timestamped SQLite backup.

Exports intentionally exclude stored credentials and run history. Re-enter credentials locally after importing a workspace on another machine.

## CI and command-line runs

Run the same saved scenarios without opening the desktop UI:

```powershell
go run ./cmd/centralwatch-cli --workspace "C:\path\to\centralwatch.db" --environment Staging --json centralwatch-report.json --junit centralwatch-report.xml
```

By default, the CLI runs every enabled scenario for the selected environment’s service. Narrow the selection with scenario IDs or names:

```powershell
go run ./cmd/centralwatch-cli --workspace "C:\path\to\centralwatch.db" --environment Staging --scenarios "Service token,Vehicle status" --chain --json -
```

Use `--chain` when later scenarios depend on captures from earlier scenarios. The command returns:

| Exit code | Meaning |
|---:|---|
| `0` | All selected scenarios passed |
| `1` | One or more scenarios failed or were cancelled |
| `2` | Invalid command, workspace, or configuration error |

For CI-only credentials, provide a temporary secret without saving it to the workspace or keychain:

```powershell
go run ./cmd/centralwatch-cli --workspace "C:\path\to\centralwatch.db" --environment Staging --secret "environment:staging:auth=$env:API_TOKEN"
```

## Developer setup

End users should use the installer. To develop CentralWatch, install:

- Go 1.26 or later
- Node.js 22 or later
- Wails v2 CLI

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.13.0
```

Start the desktop app in development mode:

```powershell
cd frontend
npm install
cd ..\cmd\centralwatch
wails dev
```

Run checks before contributing:

```powershell
go test ./internal/app ./internal/runner ./internal/ci ./cmd/centralwatch-cli
cd frontend
npm run build
```

## Build a Windows release

Build the Wails application:

```powershell
cd cmd\centralwatch
wails build
```

The executable is written to:

```text
cmd\centralwatch\build\bin\CentralWatch.exe
```

To build the installer, install Inno Setup 6 and run:

```powershell
& "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe" installer\CentralWatch.iss
```

The setup file is written to `release\CentralWatch-Setup-0.1.0.exe`. See [desktop-build.md](desktop-build.md) for release details.

## Architecture

```text
Vue 3 + TypeScript UI
          │ Wails bindings
          ▼
Go application layer
├─ Scenario authoring and validation
├─ HTTP/GraphQL runner and assertions
├─ Monitoring, baselines, reports, and imports
├─ SQLite workspace and run history
└─ OS keychain secret storage
          │
          ▼
Your target APIs
```

| Area | Technology |
|---|---|
| Desktop shell | Wails v2 |
| Frontend | Vue 3, TypeScript, Vite |
| Backend | Go |
| Persistence | SQLite via `modernc.org/sqlite` |
| Charts | Apache ECharts |
| Windows installer | Inno Setup |

## Project layout

```text
cmd/
  centralwatch/       Wails desktop entry point
  centralwatch-cli/   CI/terminal scenario runner
  apitest/            Legacy JSON test runner
  server/             Legacy Gin/PostgreSQL demo server
frontend/             Vue desktop UI
internal/
  app/                Application use cases and integration tests
  ci/                 JSON and JUnit report rendering
  domain/             Shared product models
  runner/             HTTP execution, captures, and assertions
  store/sqlite/       Local database and migrations
installer/            Inno Setup installer definition
docs/                 Product design and build notes
```

## Important safety notes

- Start with Local or Staging environments whenever possible.
- Production environments block write methods (`POST`, `PUT`, `PATCH`, `DELETE`) until an explicit approval flow is introduced.
- Review imported collections before running them: imported requests can make real API calls.
- Keep secrets in environment configuration, never in scenario bodies or version control.
- Back up your workspace before importing large collections or making broad changes.

## Current limitations and next steps

CentralWatch is a local desktop product. Team synchronization, accounts, a shared server workspace, and centralized results are future capabilities.

Import support deliberately favors safe, understandable conversions. Advanced Postman scripting, every OpenAPI edge case, test-data templates, and OAuth flows beyond client credentials remain areas for future expansion.

## License

MIT
