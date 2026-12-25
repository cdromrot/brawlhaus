package launcher

// onboarding.go: first-run onboarding bookkeeping. The GUI shows a setup
// walkthrough when the config isn't healthy yet; completing or skipping it
// drops a marker file beside the config so it isn't offered again.

import (
	"os"
	"path/filepath"
)

func (l *Launcher) onboardingMarker() string {
	return filepath.Join(filepath.Dir(l.cfgPath), "onboarding.done")
}

// OnboardingDone reports whether the first-run walkthrough was finished or
// skipped.
func (l *Launcher) OnboardingDone() bool {
	_, err := os.Stat(l.onboardingMarker())
	return err == nil
}

// MarkOnboardingDone records that the walkthrough should not be shown again.
func (l *Launcher) MarkOnboardingDone() {
	_ = os.WriteFile(l.onboardingMarker(), []byte("1\n"), 0o644)
}
