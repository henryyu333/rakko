package shell

// The usage feature's test constructor, shared by the Mac and Windows test
// builds: the shell's seams point agent reads at the temporary home each
// platform's TestMain installs.

import appusage "rakko/internal/app/usage"

func newUsageForTest(a *rakko, deps appusage.Deps) *appusage.Feature {
	return appusage.NewWithSeams(a, deps, usageSeams(&launchSeams))
}

// usageSeamsWith is usageSeams with a test's main-thread hand-off.
func usageSeamsWith(runOnMain func(func())) appusage.Seams {
	s := launchSeams
	s.RunOnMain = runOnMain
	return usageSeams(&s)
}
