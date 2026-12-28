//go:build !linux

package main

// registerDesktopEntry 仅 Linux 需要，其他平台的图标随程序文件提供。
func registerDesktopEntry() error { return nil }
