package shell

// The shell's own Finder/browser seams, shared by the update window, the
// app switcher and the support link.

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	appIconOnce   sync.Once
	appIconBitmap *ui.Bitmap
)

// bundleIcon is the running app's icon: the bundle's icon.png while packaged,
// the checkout's resources file under go test. The update window draws it as
// its hero image and the guide's move step as the app on the path. Loaded
// once; nil when the file is missing.
func bundleIcon() *ui.Bitmap {
	appIconOnce.Do(func() {
		dir, err := mygo.App.Path(mygo.PathResources)
		if err != nil {
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "icon.png"))
		if err == nil {
			appIconBitmap, _ = ui.DecodeBitmap(data)
		}
	})
	return appIconBitmap
}
