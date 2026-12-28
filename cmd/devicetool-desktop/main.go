package main

import (
	_ "embed"
	"log"
	"runtime"
	"sync/atomic"
	"time"

	"devicetool/app"
	"devicetool/frontend"
	_ "devicetool/products/builtin"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	// applicationID 是 Linux 窗口的应用 ID，桌面环境据此查找同名 .desktop 文件。
	applicationID = "io.devicetool.DeviceTool"
	// programName 是 WebKitGTK 数据目录名，修改后主题、语言等界面偏好会丢失。
	// Wails 在设置 ApplicationID 后默认改用它，因此必须显式保留原值。
	programName = "devicetool-desktop"
)

// Windows 的窗口和任务栏图标来自 .exe 资源（见 packaging/package.sh）；此处供 Linux 和开发构建使用。
//
//go:embed icon.png
var icon []byte

func main() {
	service, err := app.New()
	if err != nil {
		log.Fatal(err)
	}
	var current atomic.Pointer[application.WebviewWindow] // 单实例回调可能早于窗口创建
	desktop := application.New(application.Options{
		Name:        "DeviceTool",
		Description: "统一设备维护工作台",
		Icon:        icon,
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets()), Middleware: noStore},
		Services:    []application.Service{application.NewService(service)},
		Linux:       application.LinuxOptions{ApplicationID: applicationID, ProgramName: programName},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "io.devicetool.desktop",
			// 第二个进程会直接退出。把已有窗口带到前台，标题中的版本号可说明当前运行的是哪一版。
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				window := current.Load()
				if window == nil {
					return
				}
				if window.IsMinimised() {
					window.UnMinimise()
				}
				window.Show()
				window.Focus()
			},
		},
	})
	if version != "dev" { // 开发构建不改动用户的应用菜单。
		if err := registerDesktopEntry(); err != nil {
			log.Printf("desktop entry not registered: %v", err)
		}
	}
	if err := app.EnableUpdates(service, desktop.Updater, version, runtime.GOOS == "windows" || runtime.GOOS == "linux"); err != nil {
		log.Printf("online updates disabled: %v", err)
	}
	window := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: windowTitle(), URL: startURL(), Width: 1280, Height: 800, MinWidth: 1024, MinHeight: 680,
		Hidden:           true,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGB(0x0e, 0x11, 0x16), // 与 HTML 首屏的深色背景一致。
	})
	current.Store(window)
	desktop.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		// 正常由前端在壳层就绪后显示。页面或 IPC 加载失败时仍显示窗口。
		go func() {
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			ctx := desktop.Context()
			select {
			case <-timer.C:
				application.InvokeSync(func() {
					if ctx.Err() == nil && !window.IsVisible() {
						window.Show()
					}
				})
			case <-ctx.Done():
			}
		}()
	})
	if err := desktop.Run(); err != nil {
		log.Fatal(err)
	}
}
