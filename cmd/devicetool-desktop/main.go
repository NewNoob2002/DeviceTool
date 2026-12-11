package main

import (
	"log"
	"time"

	"devicetool/app"
	"devicetool/frontend"
	_ "devicetool/products/builtin"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	service, err := app.New()
	if err != nil {
		log.Fatal(err)
	}
	desktop := application.New(application.Options{
		Name:           "DeviceTool",
		Description:    "统一设备维护工作台",
		Assets:         application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets())},
		Services:       []application.Service{application.NewService(service)},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: "io.devicetool.desktop"},
	})
	window := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "DeviceTool · 设备维护", Width: 1280, Height: 800, MinWidth: 1024, MinHeight: 680,
		Hidden:           true,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGB(0x0e, 0x11, 0x16), // 与 HTML 首屏的深色背景一致。
	})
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
