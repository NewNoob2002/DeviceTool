package main

import (
	"log"

	"github.com/hc32-proj/devicetool/app"
	"github.com/hc32-proj/devicetool/frontend"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	service, err := app.New()
	if err != nil {
		log.Fatal(err)
	}
	desktop := application.New(application.Options{
		Name:           "DeviceTool",
		Description:    "HC32 设备维护工作台",
		Assets:         application.AssetOptions{Handler: application.AssetFileServerFS(frontend.Assets())},
		Services:       []application.Service{application.NewService(service)},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: "io.hc32-proj.devicetool"},
	})
	desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "DeviceTool · HC32 设备维护", Width: 1280, Height: 800, MinWidth: 1024, MinHeight: 680,
	})
	if err := desktop.Run(); err != nil {
		log.Fatal(err)
	}
}
