package cli

import (
	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// knowledgeSession is whether the session-start rules are the knowledge
// project's (F-0547): project.knowledge on, or the feature flow off (F-0589).
func knowledgeSession(projDir string) bool {
	return project.KnowledgeProject(projDir) || !project.FeaturesEnabled(projDir)
}

// requireFeatureFlowAt is app.RequireFeatureFlow for the project at dir,
// called first by the four `new` commands so a flow-off project gets the
// remedy before any argument check.
func requireFeatureFlowAt(dir string) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	return app.RequireFeatureFlow(ctx.projDir)
}
