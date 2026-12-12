package cli

import (
	"github.com/henriquesakata/cerne/internal/app"
)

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
