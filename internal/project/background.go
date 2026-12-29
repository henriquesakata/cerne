package project

// BackgroundEnv marks a cerne process nobody is waiting for as part of their
// own work: one another cerne left running, or ran for itself (F-0781). Its
// commands, and theirs, are in no card's time or size.
const BackgroundEnv = "CERNE_BACKGROUND"

// Backgrounded is env with the BackgroundEnv mark.
func Backgrounded(env []string) []string {
	return append(env, BackgroundEnv+"=1")
}
