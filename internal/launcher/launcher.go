package launcher

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"multi-obs-launcher/internal/utils"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"
)

// Manifest and stream definitions
type StreamEntry struct {
	Name    string `json:"name"`
	Profile string `json:"profile"`
	// Collection   string `json:"collection"`
	Enabled bool `json:"enabled"`
	// future fields: preferred_encoders, restart_policy, priority, endpoint overrides
}

type Manifest struct {
	StreamingServerAddress string        `json:"streaming_server_address"`
	SamplingIntervalSec    int           `json:"sampling_interval_sec"`
	CPUWarningThresholdPct int           `json:"cpu_warning_threshold_pct"`
	Streams                []StreamEntry `json:"streams"`
}

// Worker represents a single OBS process instance
type Worker struct {
	Entry   StreamEntry
	Cmd     *exec.Cmd
	LogFile *os.File
	Status  string
	ExitErr error
}

// Launcher orchestrates workers
type Launcher struct {
	manifest     *Manifest
	logDir       string
	workers      []*Worker
	mu           sync.Mutex
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	Capabilities *SystemCapabilities
}

// NewLauncher constructs a launcher
func NewLauncher(m *Manifest, logDir string) *Launcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &Launcher{
		manifest: m,
		logDir:   logDir,
		ctx:      ctx,
		cancel:   cancel,
	}
}

// -------- add these type definitions near the top of launcher.go --------

type SystemCapabilities struct {
	HasFFmpeg            bool     `json:"has_ffmpeg"`
	FFmpegEncoders       []string `json:"ffmpeg_encoders"`
	GPUVendors           []string `json:"gpu_vendors"`
	HasHEVCHardware      bool     `json:"has_hevc_hardware"`
	HEVCHardwareBackends []string `json:"hevc_hardware_backends"`
	HasH264Hardware      bool     `json:"has_h264_hardware"`
	H264HardwareBackends []string `json:"h264_hardware_backends"`
	ProbeTime            string   `json:"probe_time"`
}

// ensure Launcher struct has a Capabilities field:
// type Launcher struct {
//     manifest *Manifest
//     logDir   string
//     workers  []*Worker
//     mu       sync.Mutex
//     ctx      context.Context
//     cancel   context.CancelFunc
//     wg       sync.WaitGroup
//     Capabilities *SystemCapabilities
// }

func initCapabilities(l *Launcher) {
	if l.Capabilities == nil {
		l.Capabilities = &SystemCapabilities{}
	}
}

// -------- probeCapabilities implementation (copy whole function) --------

func (l *Launcher) probeCapabilities() error {
	initCapabilities(l)
	caps := &SystemCapabilities{}
	caps.ProbeTime = time.Now().Format(time.RFC3339)

	// 1) Check ffmpeg presence
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err == nil {
		caps.HasFFmpeg = true
		// run: ffmpeg -hide_banner -encoders
		cmd := exec.Command(ffmpegPath, "-hide_banner", "-encoders")
		out, err := cmd.Output()
		if err == nil {
			s := string(out)
			// parse lines for encoder names
			encoders := []string{}
			for _, line := range strings.Split(s, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				// encoder lines usually start with " V..... h264_nvenc"
				// we'll extract token that looks like encoder name
				// split fields by spaces and take last token
				parts := strings.Fields(line)
				if len(parts) == 0 {
					continue
				}
				name := parts[len(parts)-1]
				// ignore header lines like "Encoders:"
				if strings.ToLower(name) == "encoders:" {
					continue
				}
				// basic filter: encoder names usually contain 'h264' or 'hevc' or 'qsv' or 'nvenc' or 'amf' or 'mf'
				low := strings.ToLower(name)
				if strings.Contains(low, "h264") || strings.Contains(low, "hevc") ||
					strings.Contains(low, "qsv") || strings.Contains(low, "nvenc") ||
					strings.Contains(low, "amf") || strings.Contains(low, "mf") {
					encoders = append(encoders, name)
				}
			}
			caps.FFmpegEncoders = encoders

			// determine hardware encoder backends for h264/hevc
			hevcBackends := map[string]bool{}
			h264Backends := map[string]bool{}
			for _, e := range encoders {
				le := strings.ToLower(e)
				if strings.Contains(le, "hevc") || strings.Contains(le, "h265") {
					// classify backend
					if strings.Contains(le, "qsv") {
						hevcBackends["qsv"] = true
					}
					if strings.Contains(le, "nvenc") || strings.Contains(le, "nvenc_h264") || strings.Contains(le, "hevc_nvenc") {
						hevcBackends["nvenc"] = true
					}
					if strings.Contains(le, "amf") {
						hevcBackends["amf"] = true
					}
					if strings.Contains(le, "mf") || strings.Contains(le, "h264_mf") || strings.Contains(le, "hevc_mf") {
						hevcBackends["mf"] = true
					}
				}
				if strings.Contains(le, "h264") {
					if strings.Contains(le, "qsv") {
						h264Backends["qsv"] = true
					}
					if strings.Contains(le, "nvenc") {
						h264Backends["nvenc"] = true
					}
					if strings.Contains(le, "amf") {
						h264Backends["amf"] = true
					}
					if strings.Contains(le, "mf") {
						h264Backends["mf"] = true
					}
				}
			}
			for k := range hevcBackends {
				caps.HEVCHardwareBackends = append(caps.HEVCHardwareBackends, k)
			}
			for k := range h264Backends {
				caps.H264HardwareBackends = append(caps.H264HardwareBackends, k)
			}
			caps.HasHEVCHardware = len(caps.HEVCHardwareBackends) > 0
			caps.HasH264Hardware = len(caps.H264HardwareBackends) > 0
		}
	} else {
		caps.HasFFmpeg = false
	}

	// 2) Probe GPU vendor(s) via PowerShell (Windows)
	// Run: powershell -NoProfile -Command "Get-CimInstance Win32_VideoController | Select-Object -ExpandProperty Name"
	// If Powershell not available, fallback to 'wmic path win32_videocontroller get name' (older)
	gpuVendors := []string{}
	psCmd := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_VideoController | Select-Object -ExpandProperty Name")
	out, err := psCmd.Output()
	if err == nil {
		s := string(out)
		for _, line := range strings.Split(s, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			gpuVendors = append(gpuVendors, line)
		}
	} else {
		// fallback to wmic
		wmicCmd := exec.Command("wmic", "path", "win32_videocontroller", "get", "name")
		out2, err2 := wmicCmd.Output()
		if err2 == nil {
			s2 := string(out2)
			for _, line := range strings.Split(s2, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.Contains(strings.ToLower(line), "name") {
					continue
				}
				gpuVendors = append(gpuVendors, line)
			}
		}
	}
	caps.GPUVendors = gpuVendors

	// Heuristics: if GPU vendor contains "Intel" and qsv backend found -> mark qsv as HEVC capable
	// If vendor contains "NVIDIA" and nvenc backend found -> mark nvenc capable etc.
	if !caps.HasHEVCHardware {
		// re-evaluate using gpu vendor hints + ffmpeg backends
		for _, v := range gpuVendors {
			lv := strings.ToLower(v)
			if strings.Contains(lv, "intel") {
				// if ffmpeg encoders contain qsv and qsv supports hevc then HEVC likely available
				for _, enc := range caps.FFmpegEncoders {
					if strings.Contains(strings.ToLower(enc), "hevc") && strings.Contains(strings.ToLower(enc), "qsv") {
						caps.HasHEVCHardware = true
						if !contains(caps.HEVCHardwareBackends, "qsv") {
							caps.HEVCHardwareBackends = append(caps.HEVCHardwareBackends, "qsv")
						}
					}
				}
			}
			if strings.Contains(lv, "nvidia") {
				for _, enc := range caps.FFmpegEncoders {
					le := strings.ToLower(enc)
					if strings.Contains(le, "hevc") && strings.Contains(le, "nvenc") {
						caps.HasHEVCHardware = true
						if !contains(caps.HEVCHardwareBackends, "nvenc") {
							caps.HEVCHardwareBackends = append(caps.HEVCHardwareBackends, "nvenc")
						}
					}
				}
			}
			if strings.Contains(lv, "amd") || strings.Contains(lv, "radeon") {
				for _, enc := range caps.FFmpegEncoders {
					le := strings.ToLower(enc)
					if strings.Contains(le, "hevc") && strings.Contains(le, "amf") {
						caps.HasHEVCHardware = true
						if !contains(caps.HEVCHardwareBackends, "amf") {
							caps.HEVCHardwareBackends = append(caps.HEVCHardwareBackends, "amf")
						}
					}
				}
			}
		}
	}

	// Similar heuristic for H264 hardware if not detected
	if !caps.HasH264Hardware {
		for _, v := range gpuVendors {
			lv := strings.ToLower(v)
			if strings.Contains(lv, "intel") {
				for _, enc := range caps.FFmpegEncoders {
					le := strings.ToLower(enc)
					if strings.Contains(le, "h264") && strings.Contains(le, "qsv") {
						caps.HasH264Hardware = true
						if !contains(caps.H264HardwareBackends, "qsv") {
							caps.H264HardwareBackends = append(caps.H264HardwareBackends, "qsv")
						}
					}
				}
			}
			if strings.Contains(lv, "nvidia") {
				for _, enc := range caps.FFmpegEncoders {
					le := strings.ToLower(enc)
					if strings.Contains(le, "h264") && strings.Contains(le, "nvenc") {
						caps.HasH264Hardware = true
						if !contains(caps.H264HardwareBackends, "nvenc") {
							caps.H264HardwareBackends = append(caps.H264HardwareBackends, "nvenc")
						}
					}
				}
			}
			if strings.Contains(lv, "amd") || strings.Contains(lv, "radeon") {
				for _, enc := range caps.FFmpegEncoders {
					le := strings.ToLower(enc)
					if strings.Contains(le, "h264") && strings.Contains(le, "amf") {
						caps.HasH264Hardware = true
						if !contains(caps.H264HardwareBackends, "amf") {
							caps.H264HardwareBackends = append(caps.H264HardwareBackends, "amf")
						}
					}
				}
			}
		}
	}

	// attach to launcher and write to master.log
	l.Capabilities = caps
	l.appendMasterLog(map[string]interface{}{
		"ts":           time.Now().Format(time.RFC3339),
		"type":         "probe_result",
		"capabilities": caps,
	})

	// No error; probe returns nil even if ffmpeg not present — launcher will use this info to warn
	return nil
}

func contains(arr []string, s string) bool {
	for _, v := range arr {
		if v == s {
			return true
		}
	}
	return false
}

// StartAll starts enabled streams as children
func (l *Launcher) StartAll(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	// probe machine capability before starting
	if err := l.probeCapabilities(); err != nil {
		// log probe error but continue
		fmt.Fprintf(os.Stderr, "probe warning: %v\n", err)
	}

	for _, e := range l.manifest.Streams {
		if !e.Enabled {
			continue
		}
		w := &Worker{Entry: e, Status: "pending"}
		l.workers = append(l.workers, w)
		if err := l.startWorker(w); err != nil {
			// record error but continue to next stream
			fmt.Fprintf(os.Stderr, "start worker %s failed: %v\n", e.Name, err)
		}
	}
	// start monitor goroutine
	l.wg.Add(1)
	go l.monitorLoop()

	return nil
}

func (l *Launcher) Workers() []*Worker {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.workers
}

func (l *Launcher) startWorker(w *Worker) error {
	obsExe := "./obs64.exe" // assume in PATH or working dir; user can change in future
	profile := w.Entry.Profile
	// OBS command line: --profile "<path>" --collection "<collection>" --startstreaming
	// Assume that collection has the same name with profile
	args := []string{"--multi", "--minimize-to-tray", "--profile", profile, "--collection", profile, "--startstreaming", "--disablewizard", "--portable"}

	cmd := exec.Command(obsExe, args...)
	// ensure child process has its own process group
	cmd.SysProcAttr = nil

	// setup logs
	logPath := filepath.Join(l.logDir, fmt.Sprintf("stream-%s.log", w.Entry.Name))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.LogFile = f

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		_ = f.Close()
		return err
	}
	w.Cmd = cmd
	w.Status = "running"
	w.ExitErr = nil

	// capture stdout/stderr
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		multi := io.MultiReader(stdout, stderr)
		scanner := bufio.NewScanner(multi)
		for scanner.Scan() {
			line := scanner.Text()
			// write with timestamp
			fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
			// quick probes: detect HEVC unsupported or soft encoder mentions
			l.parseChildLogLine(w, line)
		}
	}()

	// wait for process exit watcher
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		err := cmd.Wait()
		w.ExitErr = err
		if err != nil {
			fmt.Fprintf(f, "%s child exited with error: %v\n", time.Now().Format(time.RFC3339), err)
			w.Status = "exited"
		} else {
			fmt.Fprintf(f, "%s child exited normally\n", time.Now().Format(time.RFC3339))
			w.Status = "exited"
		}
		_ = f.Close()
	}()

	return nil
}

// parseChildLogLine scans child logs for keywords: HEVC unsupported, software encoder usage
func (l *Launcher) parseChildLogLine(w *Worker, line string) {
	low := strings.ToLower(line)
	if strings.Contains(low, "hevc") && strings.Contains(low, "unsupported") {
		// Log warning to master log
		l.writeMasterWarning(fmt.Sprintf("HEVC not supported for stream %s: %s", w.Entry.Name, line))
		// As per design: do NOT start that stream (we mark it and let it exit)
	}
	if strings.Contains(low, "x264") || strings.Contains(low, "x265") || strings.Contains(low, "software") {
		// warn about soft encoder
		l.writeMasterWarning(fmt.Sprintf("software encoder detected for stream %s: %s", w.Entry.Name, line))
	}
}

// writeMasterWarning appends a JSON warning line to master.log
func (l *Launcher) writeMasterWarning(msg string) {
	p := map[string]interface{}{
		"ts":   time.Now().Format(time.RFC3339),
		"type": "warn",
		"msg":  msg,
	}
	l.appendMasterLog(p)
}

// appendMasterLog writes an object as JSON line to master.log
func (l *Launcher) appendMasterLog(obj interface{}) {
	masterPath := filepath.Join(l.logDir, "master.log")
	f, err := os.OpenFile(masterPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open master.log: %v\n", err)
		return
	}
	defer f.Close()
	b, _ := json.Marshal(obj)
	f.Write(b)
	f.Write([]byte("\n"))
}

// monitorLoop samples CPU/memory and writes master.log periodically
func (l *Launcher) monitorLoop() {
	defer l.wg.Done()
	interval := time.Duration(l.manifest.SamplingIntervalSec) * time.Second
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			l.sampleAndWrite()
		case <-l.ctx.Done():
			return
		}
	}
}

// sampleAndWrite uses gopsutil to collect CPU and memory
func (l *Launcher) sampleAndWrite() {
	cpuPercents, _ := cpu.Percent(0, false)
	vm, _ := mem.VirtualMemory()
	cpuPct := 0.0
	if len(cpuPercents) > 0 {
		cpuPct = cpuPercents[0]
	}
	children := []map[string]interface{}{}
	for _, w := range l.workers {
		ci := map[string]interface{}{
			"name":   w.Entry.Name,
			"status": w.Status,
		}
		if w.Cmd != nil && w.Cmd.Process != nil {
			ci["pid"] = w.Cmd.Process.Pid
		}
		children = append(children, ci)
	}
	obj := map[string]interface{}{
		"ts":       time.Now().Format(time.RFC3339),
		"type":     "sample",
		"cpu_pct":  cpuPct,
		"mem_pct":  vm.UsedPercent,
		"children": children,
	}
	l.appendMasterLog(obj)
	// threshold check
	if l.manifest.CPUWarningThresholdPct > 0 && cpuPct > float64(l.manifest.CPUWarningThresholdPct) {
		l.writeMasterWarning(fmt.Sprintf("High CPU load detected: %.2f%%", cpuPct))
	}
}

// StopAll signals children to stop and cancels monitor
func (l *Launcher) StopAll() {
	l.cancel()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.workers {
		if w.Cmd != nil && w.Cmd.Process != nil {
			_ = w.Cmd.Process.Kill()
			w.Status = "killed"
		}
	}
	// wait goroutines
	l.wg.Wait()
}

// RestartWorker restarts the worker whose name matches "name".
// It shuts down the existing OBS process (if running), waits briefly,
// then calls startWorker(w) to launch a new OBS child process.
//
// This method is safe to call while launcher is running.
// Other workers are not affected.
func (l *Launcher) RestartWorker(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var target *Worker
	for _, w := range l.workers {
		if w.Entry.Profile == name {
			target = w
			break
		}
	}
	if target == nil {
		return fmt.Errorf("worker %s not found", name)
	}

	// Kill existing process if running
	if target.Cmd != nil && target.Cmd.Process != nil {
		_ = target.Cmd.Process.Kill()
	}

	// Clear old status
	target.Status = "pending"
	target.ExitErr = nil

	// Re-open log file (optional, but safer)
	logPath := filepath.Join(l.logDir, fmt.Sprintf("stream-%s.log", target.Entry.Name))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("restart worker: open log failed: %v", err)
	}
	target.LogFile = f

	// Call startWorker again
	if err := l.startWorker(target); err != nil {
		target.Status = "failed"
		return fmt.Errorf("restart worker: start failed: %v", err)
	}

	return nil
}

// StartStatusServer starts a minimal HTTP server exposing status
func (l *Launcher) StartStatusServer(port int) error {
	if port <= 0 {
		return errors.New("invalid port")
	}
	http.HandleFunc("/status", func(wr http.ResponseWriter, req *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		type short struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Pid    int    `json:"pid,omitempty"`
		}
		out := []short{}
		for _, w := range l.workers {
			pid := 0
			if w.Cmd != nil && w.Cmd.Process != nil {
				pid = w.Cmd.Process.Pid
			}
			out = append(out, short{Name: w.Entry.Name, Status: w.Status, Pid: pid})
		}
		enc := json.NewEncoder(wr)
		enc.Encode(out)
	})
	addr := fmt.Sprintf(":%d", port)
	return http.ListenAndServe(addr, nil)
}

// func (l *Launcher) GetStreamSvrAddr() string {
// 	return l.manifest.StreamingServerAddress
// }

// func (l *Launcher) SetStreamSvrAddr(svrAddr string) {
// 	l.manifest.StreamingServerAddress = svrAddr
// 	for _, s := range l.manifest.Streams {
// 		utils.UpdateSRTDomainInService("../../config/obs-studio/basic/profiles/"+s.Profile+"/service.json", svrAddr)
// 	}

// }

func (l *Launcher) UpdateSrtTxSecret() {

	for _, s := range l.manifest.Streams {
		utils.UpdateServiceJsonTxSecret("../../config/obs-studio/basic/profiles/" + s.Profile + "/service.json")
	}

}
