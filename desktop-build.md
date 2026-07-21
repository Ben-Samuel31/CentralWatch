# Building CentralWatch Desktop

CentralWatch has two executable paths during the transition:

- `go run main.go` runs the existing Gin/PostgreSQL demonstration server.
- `wails build` produces the new desktop app after the P0 dependencies are installed.

## Prerequisites

- Go 1.26 or later
- Node.js 22 or later
- Wails v2 CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

## Local development

```bash
cd frontend
npm install
npm run build
cd ../cmd/centralwatch
wails dev
```

The desktop application stores its SQLite workspace in the OS application-config directory under `CentralWatch/centralwatch.db`. It does not use the repository's legacy `api.db` artifact.

## Package

```bash
cd cmd/centralwatch
wails build
```

Platform-specific signing and installer generation are the next release-engineering step. See `docs/PRODUCT_DESIGN.md` for the P0 scope and acceptance criteria.

## Windows installer

CentralWatch ships as a per-user installer so upgrades do not require local
administrator rights and the local workspace under the user's app-config folder
is left untouched. Install Inno Setup 6, then run:

```powershell
cd cmd/centralwatch
wails build
& "C:\Program Files (x86)\Inno Setup 6\ISCC.exe" ..\..\installer\CentralWatch.iss
```

The result is written to `release\CentralWatch-Setup-0.1.0.exe`.
