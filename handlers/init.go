package handlers

import (
	"github.com/Oussamabh242/vision/handlers/home"
	"github.com/Oussamabh242/vision/handlers/tables"
	"github.com/Oussamabh242/vision/handlers/web"
)

type Deps = web.Deps

type HandlersEntryPoint struct {
	Deps Deps
}

func NewHandlerEntryPoint(deps Deps) *HandlersEntryPoint {
	return &HandlersEntryPoint{Deps: deps}
}

func (hep *HandlersEntryPoint) Init() {
	home.NewHomeHandler(hep.Deps).Register()
	tables.NewTablesHandler(hep.Deps).Register()
}
