package server

import (
	"context"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/lamlam86/recon_console/agent"
	"github.com/lamlam86/recon_console/db"
	"github.com/lamlam86/recon_console/intercept"
	"github.com/lamlam86/recon_console/traffic"
)

func migrateEnglishDefaults(ctx context.Context, pg *db.DB) error {
	return pg.MigrateLegacyEnglishDefaults(ctx, legacyEnglishDefaults())
}

func legacyEnglishDefaults() db.LegacyEnglishDefaults {
	current := agent.EnglishPromptDefaults()
	for key, text := range agent.EnglishWrapupDefaults() {
		current[key] = text
	}
	current["judge"] = intercept.DefaultJudgePrompt
	defaults := db.NewLegacyEnglishDefaults(current)
	defaults.ToolDefaults = make(map[string]db.EnglishToolDefault)
	for _, seed := range agent.BuiltinToolSeeds() {
		defaults.ToolDefaults[seed.Key] = db.EnglishToolDefault{Description: seed.Desc, Schema: seed.Schema}
	}
	// Constructors only capture handlers; metadata does not require live stores.
	s := &Server{}
	for _, group := range [][]actool.CoreTool{
		traffic.SeedToolMetas(), s.orchestrationTools(), s.platformTools(),
	} {
		for _, tool := range group {
			defaults.ToolDefaults[tool.Name()] = db.EnglishToolDefault{Description: tool.Description(), Schema: tool.InputSchema()}
		}
	}
	return defaults
}
