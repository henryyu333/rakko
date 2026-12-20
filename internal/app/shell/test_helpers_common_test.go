package shell

// Fixtures every platform's tests share.

import (
	apptools "rakko/internal/app/tools"
	"rakko/internal/platform"
)

// seededNowPlaying installs a player showing st, without a helper process.
func seededNowPlaying(a *rakko, st platform.NowPlayingState) *apptools.NowPlaying {
	np := a.playerFeature().SeedPlayerForTest(st)
	mountPlayer(a, np)
	return np
}
