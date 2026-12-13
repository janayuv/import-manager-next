//go:build production

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func devWindowsOptions() application.WindowsOptions {
	return application.WindowsOptions{}
}
