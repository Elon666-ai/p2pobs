# multi-obs-launcher obs多流启动管理器

Windows multi-OBS launcher written in Go, with both CLI and GUI entry points. OBS同时推多个独立配置流。

## Features
- Start multiple OBS workers from `manifest.json`
- Write logs to `logs/master.log` and `logs/stream-<name>.log`
- Optional status API at `/status` (enabled by `-status-port`)
- Probe local encoder capabilities (FFmpeg and GPU)
- GUI controls:
- `Start All` / `Stop All` / `Restart Selected`
- Periodic CPU, memory, and worker status display
- Update `streaming_server_address` and write back to manifest
- Update `txSecret` and `txTime` in each profile `service.json`

## Project Layout
- `cmd/main.go`: CLI entry
- `cmd/gui/main.go`: GUI entry (Fyne)
- `internal/launcher/launcher.go`: worker lifecycle and status server
- `internal/utils/*.go`: `service.json` updates and token generation
- `internal/tracer/*.go`: logging utilities
- `build.bat`: CLI build script
- `build-gui.sh`: GUI build script
- `test/`: bundled test resources and third-party binaries

## Requirements
- Go 1.22+
- Windows
- OBS executable available at `./obs64.exe` (currently hardcoded in launcher)
- External config files (not included in this repo by default):
- Manifest default path: `../../config/manifest.json`
- OBS profile service files default path:
  `../../config/obs-studio/basic/profiles/<profile>/service.json`

## Build
From repo root:

```powershell
go mod tidy
go build -o bin/obs-32.0.2/64bit/multi-obs-launcher.exe cmd/main.go
go build -o bin/obs-32.0.2/64bit/multi-obs-gui-launcher.exe cmd/gui/main.go
```

Or use scripts:

```powershell
.\build.bat
.\build-gui.sh
```

## Usage
### CLI
```powershell
.\multi-obs-launcher.exe -manifest ..\..\config\manifest.json -logdir logs -status-port 18080
```

- Enter `q` + Enter in console to stop
- Status endpoint: `http://127.0.0.1:18080/status`

### GUI
```powershell
.\multi-obs-gui-launcher.exe
```

- Set streaming domain in UI, then click `Start All`
- Select one worker and click `Restart Selected` if needed

## Manifest Example
```json
{
  "streaming_server_address": "publish.example.com",
  "sampling_interval_sec": 4,
  "cpu_warning_threshold_pct": 80,
  "streams": [
    { "name": "stream-a", "profile": "profile-a", "enabled": true },
    { "name": "stream-b", "profile": "profile-b", "enabled": false }
  ]
}
```

## Code Review Findings (2026-03-12)
- `internal/tracer/log_test.go` does not match `InitLog` signature, so
  `go test ./...` fails to compile.
- `cmd/gui` cannot build in this environment because OpenGL/driver
  constraints are not satisfied (`go-gl` build constraints).
- Previous README paths (`profiles_obs/`, `conf/manifest.json`,
  `start_multi_obs.bat`) were out of date and are corrected here.

## Known Limitations
- `obs64.exe` path is hardcoded as a relative path (`./obs64.exe`).
- `service.json` update paths are relative and depend on process CWD.
- Worker status read/write lacks full synchronization and may race
  under load.
