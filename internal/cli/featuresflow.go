package cli

import (
	"errors"
	"fmt"

	"github.com/henriquesakata/cerne/internal/project"
)

// ErrFeaturesDisabled is the refusal of a card-creating command in a project
// that turned features.enabled off (F-0589).
var ErrFeaturesDisabled = errors.New("the feature flow is off")

// requireFeatureFlow refuses before any write when the project turned the
// feature flow off; the four `new` commands call it once they know the project.
func requireFeatureFlow(projDir string) error {
	if project.FeaturesEnabled(projDir) {
		return nil
	}
	return fmt.Errorf("%w: features.enabled is off in this project; a person turns it on with: cerne settings set features.enabled true --scope project", ErrFeaturesDisabled)
}
