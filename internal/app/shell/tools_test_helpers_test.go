package shell

// Convenience helpers for the tool-page integration tests: they build the
// real catalogue from a bare shell, so the test does not repeat it.

import apptools "rakko/internal/app/tools"

func testToolCatalog() []apptools.Card { return (&rakko{}).toolCatalog() }

func testToolCard(id string) *apptools.Card { return (&rakko{}).toolCardDefFor(id) }

func testCardSizes(id string) [][2]int { return (&rakko{}).toolsPage().CardSizes(id) }

// editingToolsPage is a page already in edit mode.
func editingToolsPage(a *rakko) *apptools.Page {
	p := a.toolsPage()
	p.EditingMode = true
	return p
}
