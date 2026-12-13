//go:build production

package main

import (
	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type readOnlyGuard struct{}

func newReadOnlyGuard() *readOnlyGuard {
	return &readOnlyGuard{}
}

func (g *readOnlyGuard) Middleware() application.Middleware {
	return nil
}

func (g *readOnlyGuard) RegisterServices([]application.Service, *logging.Logger) {}
