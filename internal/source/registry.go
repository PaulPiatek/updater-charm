package source

import (
	"updater-charm/internal/config"
	"updater-charm/internal/source/custom"
	"updater-charm/internal/source/npm"
	"updater-charm/internal/source/store"
	"updater-charm/internal/source/windowsupdate"
	"updater-charm/internal/source/winget"
	"updater-charm/internal/types"
)

func BuiltinSources() []types.Source {
	return []types.Source{
		npm.New(),
		winget.New(),
		store.New(),
		windowsupdate.New(),
	}
}

func CreateSources(cfg config.LoadedConfig) []types.Source {
	sources := BuiltinSources()
	if len(cfg.Scripts) > 0 {
		sources = append(sources, custom.New(cfg.Scripts))
	}
	return sources
}

func FindSource(sources []types.Source, id string) types.Source {
	for _, src := range sources {
		if src.ID() == id {
			return src
		}
	}
	return nil
}
