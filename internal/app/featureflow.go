package app

import (
	"errors"
	"fmt"

	"github.com/henriquesakata/cerne/internal/project"
)

// ErrFeaturesDisabled is the refusal of a command that would mint a card in a
// project that turned features.enabled off (F-0589).
var ErrFeaturesDisabled = errors.New("the feature flow is off")

// RequireFeatureFlow refuses before any write when the feature flow is off.
// Every card-minting path routes through it: the `new` commands, idea promote
// and pending promote.
func RequireFeatureFlow(projDir string) error {
	if project.FeaturesEnabled(projDir) {
		return nil
	}
	return project.WithElsewhere(fmt.Errorf("%w: features.enabled is off in this project; a person turns it on with: cerne settings set features.enabled true --scope project", ErrFeaturesDisabled), projDir, "features.enabled")
}
