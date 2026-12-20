package tools

// Surface is where a tool card draws: the panel's grid, the panel's edit
// mode (with its badge and resize handle inset) or a desktop pin window.
type Surface int

const (
	SurfacePanel Surface = iota
	SurfaceEdit
	SurfaceDesktop
)
