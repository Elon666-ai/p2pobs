package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"

	"multi-obs-launcher/internal/launcher"
	"multi-obs-launcher/internal/utils"
)

// ========== Status 灯色 ==========
func statusIconAndColor(status string) (string, string) {

	switch strings.ToLower(status) {
	case "running":
		return "🟢", "#07f169ff"
	case "starting", "pending":
		return "🟡", "#e0b60bff"
	case "exited", "failed", "killed":
		return "🔴", "#d32917ff"
	default:
		return "⚪", "#a4a8aaff"
	}
}

// ========== 捕获 stdout/stderr 到 log ==========
func appendLog(r io.ReadCloser, f *os.File) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), sc.Text())
	}
}

// ========== Markdown 转义 ==========
func mdEscape(s string) string {
	r := strings.NewReplacer(
		"*", "\\*",
		"_", "\\_",
		"`", "\\`",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(s)
}

type myTheme struct {
	fyne.Theme // 嵌入默认主题
}

// 重写按钮颜色
func (m myTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameButton {
		return color.NRGBA{R: 173, G: 216, B: 230, A: 255} // 自定义按钮背景色
	}
	return m.Theme.Color(name, variant)
}

func main() {
	a := app.New()
	w := a.NewWindow(fmt.Sprintf("multi-obs-launcher:%s Author: Amor@2025", utils.VERSION))
	a.Settings().SetTheme(&myTheme{theme.DefaultTheme()})

	manifestPath := "../../config/manifest.json"
	logDir := "logs"

	// ========== 读取 Manifest ==========
	var m launcher.Manifest
	{
		b, err := os.ReadFile(manifestPath)
		if err != nil {
			fmt.Println("read manifest:", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(b, &m); err != nil {
			fmt.Println("parse manifest:", err)
			os.Exit(1)
		}
	}

	// ---------------- UI 控件 ----------------
	serverEntry := widget.NewEntry()
	serverEntry.SetText(m.StreamingServerAddress)

	startBtn := widget.NewButton("Start All", nil)
	stopBtn := widget.NewButton("Stop All", nil)
	restartBtn := widget.NewButton("Restart Selected", nil)

	statusLabel := widget.NewLabel("status: idle")
	cpuLabel := widget.NewLabel("CPU: --")
	memLabel := widget.NewLabel("Memory: --")

	workerRich := widget.NewRichTextFromMarkdown("### OBS Worker Status\n\n")
	workerRich.Wrapping = fyne.TextWrapWord
	workerScroll := container.NewVScroll(workerRich)
	workerScroll.SetMinSize(fyne.NewSize(700, 420))

	// workerList := []string{}
	workerSelect := widget.NewSelect([]string{}, func(string) {})
	workerSelect.PlaceHolder = "Select Stream to Restart"

	// 左侧控制区
	leftCol := container.NewVBox(
		widget.NewLabel("Streaming Server pubDomain"),
		serverEntry,
		container.NewGridWithColumns(2, startBtn, stopBtn),
		widget.NewLabel("Restart Worker"),
		workerSelect,
		restartBtn,
		widget.NewSeparator(),
		statusLabel,
		cpuLabel,
		memLabel,
	)

	// 左右分栏
	root := container.New(
		layout.NewHBoxLayout(),
		container.NewStack(leftCol),
		container.NewStack(workerScroll),
	)

	w.SetContent(root)
	w.Resize(fyne.NewSize(800, 600))

	// ========== Launcher 对象 ==========
	var l *launcher.Launcher
	var ctx context.Context
	var cancel context.CancelFunc
	var mu sync.Mutex

	// 刷新下拉框
	updateSelectList := func() {
		if l == nil {
			workerSelect.Options = []string{}
			workerSelect.Refresh()
			return
		}
		names := []string{}
		for _, wkr := range l.Workers() {
			names = append(names, wkr.Entry.Profile)
		}
		workerSelect.Options = names
		workerSelect.Refresh()
	}

	// ---------------- Start All ----------------
	startBtn.OnTapped = func() {
		mu.Lock()
		defer mu.Unlock()
		startBtn.Disable()
		stopBtn.Enable()

		// 更新域名 if different
		newAddr := serverEntry.Text
		if newAddr != m.StreamingServerAddress {
			for _, s := range m.Streams {
				servicePath := "../../config/obs-studio/basic/profiles/" +
					s.Profile + "/service.json"
				utils.UpdateServiceJsonSRTDomain(servicePath, newAddr)
				// workerList = append(workerList, s.Profile)
			}
			// workerSelect.Options = workerList

			// 写回 manifest
			m.StreamingServerAddress = newAddr
			b, _ := json.MarshalIndent(m, "", "  ")
			_ = os.WriteFile(manifestPath, b, 0644)
		}
		statusLabel.SetText("starting all workers...")

		ctx, cancel = context.WithCancel(context.Background())
		l = launcher.NewLauncher(&m, logDir)
		//每次推流都重新生成txSecret，防止过期! 30 days不重新推流的可能性为0，所以不记录过期时间，直接无条件重新生成txSecret就行了。
		l.UpdateSrtTxSecret()

		go func() {
			if err := l.StartAll(ctx); err != nil {
				fyne.Do(func() {
					statusLabel.SetText("start failure!" + err.Error())
				})
				return
			}
			fyne.Do(func() {
				statusLabel.SetText("all workers started")
				updateSelectList()
			})
		}()
	}

	// ---------------- Stop All ----------------
	stopBtn.OnTapped = func() {
		mu.Lock()
		defer mu.Unlock()
		stopBtn.Disable()
		startBtn.Enable()

		if l == nil {
			statusLabel.SetText("not running")
			return
		}
		cancel()
		l.StopAll()
		l = nil

		fyne.Do(func() {
			statusLabel.SetText("all stopped")
			updateSelectList()
		})
	}

	// ---------------- Restart Selected ----------------
	restartBtn.OnTapped = func() {
		name := workerSelect.Selected
		if name == "" {
			statusLabel.SetText("select worker")
			return
		}

		mu.Lock()
		defer mu.Unlock()

		if l == nil {
			statusLabel.SetText("launcher not run")
			return
		}

		go func(n string) {
			err := l.RestartWorker(n)
			if err != nil {
				fyne.Do(func() { statusLabel.SetText("Restart failed: " + err.Error()) })
				return
			}
			fyne.Do(func() {
				statusLabel.SetText(n + " restarted OK")
			})
		}(name)
	}

	// ==================== 后台监控（CPU / Memory / Worker 状态） ====================
	go func() {
		for {
			time.Sleep(4 * time.Second)

			mu.Lock()
			var (
				md string
				// err error
			)

			// CPU / Mem
			percs, _ := cpu.Percent(0, false)
			memStat, _ := mem.VirtualMemory()
			cpuV := 0.0
			if len(percs) > 0 {
				cpuV = percs[0]
			}
			cpuText := fmt.Sprintf("CPU: %.1f%%", cpuV)
			memText := fmt.Sprintf("Memory: %.1f%% (%d MB)",
				memStat.UsedPercent,
				memStat.Used/1024/1024,
			)

			// Worker 状态 Markdown
			md = "### OBS Subprocess Status\n\n"
			if l == nil {
				md += "obs not running\n"
			} else {
				for _, wkr := range l.Workers() {

					// icon, color := statusIconAndColor(wkr.Status)
					// fmt.Printf("stream:%s status:%s\n", wkr.Entry.Profile, wkr.Status)

					md += fmt.Sprintf(
						// "%s <b><span style=\"color:%s;\">%s</span></b> %s\n\n\n\n\n",
						// icon, color, mdEscape(wkr.Entry.Profile), wkr.Status,
						"%s ------- %s\n\n", wkr.Entry.Profile, wkr.Status,
					)
				}
			}

			mu.Unlock()

			// UI 更新
			fyne.Do(func() {
				cpuLabel.SetText(cpuText)
				memLabel.SetText(memText)
				workerRich.ParseMarkdown(md)

			})
		}
	}()

	w.ShowAndRun()
}
