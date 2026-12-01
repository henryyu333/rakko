//go:build darwin

package main

// Native smoke groups. The whole suite is still the default: with no
// RAKKO_SMOKE_GROUP the tests run as before. To run one part:
//
//	RAKKO_BASKET_SMOKE=1 RAKKO_SMOKE_GROUP=tray go test -count=1 -timeout 2400s -v ./cmd/rakko
//
// Several groups may be named with commas. A group narrows -test.run; when
// a -run pattern is already given, the group's other tests are added to
// -test.skip instead, so the caller's pattern still decides.
//
// Group names and what they cover:
//
//	notch      the panel and island shell: open/close, hover, drag, hit tests, snap
//	motion     frame traces and animation pacing (the timing metrics live here)
//	tray       the basket, drop zone, drop actions and the otter's catch
//	clipboard  paste, the real copy shortcut and the clipboard page shots
//	capture    screenshots, pinned pictures, OCR and screen text
//	tools      the tools page, drag-out, rename and its shots
//	board      whiteboard and sticky-note windows
//	pet        the desktop otter and its settings
//	prefs      settings, first-launch guide and update windows
//	apps       app switcher, live activity, now playing and the usage page
//	agent      agent completion reminders and approval cards
//	misc       regression evidence that does not fit the feature groups
//
// When a new smoke test is added, put its name in a group here: the
// completeness test below fails when a smoke-like test is missing.

import (
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

var smokeGroups = map[string][]string{
	"notch": {
		"TestIdleOverlayLetsClicksThrough",
		"TestCapsuleTakesClicksOnlyOnItsBody",
		"TestShakingCapsuleHitBoxFollowsTheOffset",
		"TestDragBandKeepsShelfInTheMenuBar",
		"TestSmokeDragReturnReopensThePanel",
		"TestCollapsedMarginsReachUnderlyingWindow",
		"TestFixFWingsOpenTheSearchBar",
		"TestSmokeHomeModes",
		"TestSmokeIslandCapsuleHandover",
		"TestIslandDragSmokeShots",
		"TestIslandSmokeScreenshots",
		"TestIslandLiveSmokeShots",
		"TestIslandPanelDragSmoke",
		"TestSmokePanelEvidence",
		"TestSmokePanelHeightFitsMusicAndUsage",
		"TestSmokeHomeSpotlight",
		"TestSearchOpenFocusesWindow",
		"TestSnapSmokeDragToNotch",
		"TestSnapSmokeIslandPanel",
		"TestSmokeShellOnlyTakesTheMouseOnItsShape",
		"TestRedesignPeekMusic",
		"TestRedesignPeekPlain",
		"TestRedesignPeekDrop",
		"TestRedesignPeekDragHint",
	},
	"motion": {
		"TestMotionMetricSmoke",
		"TestFixNativeMotionTraces",
		"TestFixNativeCapsuleScreenshots",
		"TestFixNativeFoldTrace",
		"TestSmokeOpenPanelKeepsOneFrame",
		"TestSmokeSettledPanelBottomMarginPassesThrough",
		"TestSmokeEdgeOpenedDropZoneFollowsPointer",
		"TestSmokeOpeningIsElasticAndNotClipped",
		"TestSmokeCapsuleSuccess",
		"TestSmokeCapsuleFailure",
		"TestSmokeCapsuleRunning",
		"TestSmokePeekMorphNeverClipped",
		"TestSmokeHomeTypingMotion",
		"TestSmokeFocusDropKeepsTheTopContinuous",
		"TestSmokeOpeningResizesOnABlankFrame",
	},
	"tray": {
		"TestBasketWindowShownAndPlaced",
		"TestDropZoneScreenshots",
		"TestDropActionsRun",
		"TestSmokeDropCatchDefersTheHide",
		"TestRedesignTrayMusic",
		"TestRedesignTrayEmpty",
		"TestRedesignBasket",
	},
	"clipboard": {
		"TestSmokePasteIntoReceiver",
		"TestSmokeTrayCmdCCopiesThroughTheRealKey",
		"TestSmokeClipListEdgeBlur",
		"TestRedesignClipboardSearch",
		"TestRedesignClipboardMusic",
	},
	"capture": {
		"TestPinSmokeWindowsAndShots",
		"TestPinSmokeDragSnap",
		"TestPinSmokeReturnBulge",
		"TestSmokeOCRSearchAndCopy",
		"TestSmokeScreenOCRSheetAndCopy",
		"TestSmokePinnedOneColumnMusic",
		"TestScreenshotSmokeOverlay",
		"TestScreenshotRealCaptureTiming",
	},
	"tools": {
		"TestFixFToolsPageShots",
		"TestFixFToolsMusicCardShots",
		"TestRenameSmoke",
		"TestToolsNativeDragOutStaysVisible",
		"TestToolsPageScreenshots",
	},
	"board": {
		"TestNoteSmokeWindowAndCards",
		"TestNoteSmokeTypesAndOutlivesPanel",
		"TestNoteWindowKeepsOnTop",
		"TestSmokeNoteCardAndWindow",
		"TestFix1186bBoardTypingAndKeysSmoke",
		"TestWindowButtonsMacSmokeAndScreenshots",
	},
	"pet": {
		"TestSmokePetPoseOnARealDrag",
		"TestSmokePetDesktop",
		"TestSmokePetSettings",
	},
	"prefs": {
		"TestOnboardingFirstLaunchNative",
		"TestSettingsWindowAnswersClicksAndScroll",
		"TestSettingsClipboardAlwaysOnNative",
		"TestSettingsWindowBlurEndsRecording",
		"TestSettingsWindowSmoke",
		"TestSettingsResizeAndRememberSmoke",
		"TestUpdateWindowShots",
		"TestAppVersionFallback",
	},
	"apps": {
		"TestHIDAppsClickLaunchesTargets",
		"TestSmokeAppsWingsOpenAndLaunch",
		"TestSmokeAppsPopoverAndManage",
		"TestSmokeAppsCenterSearchAndCancel",
		"TestSmokeAppsPausesLiveNotice",
		"TestSmokeAppsCorneredIsland",
		"TestSmokeAppsReduceMotionState",
		"TestLiveSmokeStates",
		"TestLiveMachineProbe",
		"TestNowPlayingPeekSmokeScreenshot",
		"TestClockSmokeStates",
		"TestSmokeUsageRefreshAnswers",
		"TestUsagePageScreenshot",
	},
	"agent": {
		"TestAgentNotifySmoke",
		"TestApprovalSmoke",
	},
	"misc": {
		"TestFix1186bAwakeTimerPinsAndPetDragSmoke",
	},
}

// applySmokeGroup narrows the test run to the groups RAKKO_SMOKE_GROUP
// names. It runs from TestMain before m.Run, so a missing group name (a
// typo) stops the run instead of silently running everything.
func applySmokeGroup() {
	spec := strings.TrimSpace(os.Getenv("RAKKO_SMOKE_GROUP"))
	if spec == "" || spec == "all" {
		return
	}
	flag.Parse()
	selected := map[string]bool{}
	var chosen []string
	for _, group := range strings.Split(spec, ",") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		names, ok := smokeGroups[group]
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown smoke group %q; groups: %s\n", group, strings.Join(smokeGroupNames(), ", "))
			os.Exit(2)
		}
		for _, name := range names {
			if !selected[name] {
				selected[name] = true
				chosen = append(chosen, name)
			}
		}
	}
	if len(chosen) == 0 {
		fmt.Fprintln(os.Stderr, "smoke group selected no tests")
		os.Exit(2)
	}
	sort.Strings(chosen)
	if flag.Lookup("test.run").Value.String() == "" {
		if err := flag.Set("test.run", "^(?:"+strings.Join(chosen, "|")+")$"); err != nil {
			fmt.Fprintf(os.Stderr, "smoke group: set -test.run: %v\n", err)
			os.Exit(2)
		}
	} else {
		// The group decides which tests exist for this run; -run then picks
		// inside it. Skipping only the other smoke groups would leave the
		// package's ordinary unit tests in the run whenever -run happened to
		// match one of them.
		all, err := readTestFuncs()
		if err != nil {
			fmt.Fprintf(os.Stderr, "smoke group: list tests: %v\n", err)
			os.Exit(2)
		}
		var others []string
		for name := range all {
			if !selected[name] {
				others = append(others, name)
			}
		}
		sort.Strings(others)
		if len(others) != 0 {
			skip := "^(?:" + strings.Join(others, "|") + ")$"
			if old := flag.Lookup("test.skip").Value.String(); old != "" {
				skip = old + "|" + skip
			}
			if err := flag.Set("test.skip", skip); err != nil {
				fmt.Fprintf(os.Stderr, "smoke group: set -test.skip: %v\n", err)
				os.Exit(2)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "smoke group %s: %d tests\n", spec, len(chosen))
}

func smokeGroupNames() []string {
	names := make([]string, 0, len(smokeGroups))
	for name := range smokeGroups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestSmokeGroupsCoverTheSuite keeps the group map honest: every name is a
// real test, no test is in two groups, and every test that uses the smoke
// harness appears in a group. The harness markers are deliberately the same
// ones the smoke tests already use; a test that only shells out to
// `screencapture` is not a smoke test.
func TestSmokeGroupsCoverTheSuite(t *testing.T) {
	real := smokeTestNames(t)
	seen := map[string]string{}
	for group, names := range smokeGroups {
		for _, name := range names {
			if !real[name] {
				t.Errorf("group %s names %s, which is not a test in this package", group, name)
			}
			if prev, ok := seen[name]; ok {
				t.Errorf("%s is in both %s and %s", name, prev, group)
			}
			seen[name] = group
		}
	}
	for name := range smokeLikeTests(t) {
		if name == "TestMain" || name == "TestSmokeGroupsCoverTheSuite" {
			continue
		}
		if _, ok := seen[name]; !ok {
			t.Errorf("smoke test %s is not in any group; add it to smokeGroups", name)
		}
	}
}

// smokeTestNames is every top-level Test function in the package.
func smokeTestNames(t *testing.T) map[string]bool {
	t.Helper()
	funcs, err := readTestFuncs()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for name := range funcs {
		out[name] = true
	}
	return out
}

// smokeLikeTests is the tests whose body uses the smoke harness. The marker
// list matches what the harness needs: the app loop, the shared shelf, or a
// frame trace.
func smokeLikeTests(t *testing.T) map[string]bool {
	t.Helper()
	markers := []string{
		"RAKKO_BASKET_SMOKE", "redesignShelf", "dropSmokeShelf", "smokeShelf",
		"onMain(", "frameTrace", "startMotionTicker", "waitRestingFold",
		"shotNotch",
	}
	out := map[string]bool{}
	forEachTestFunc(t, func(name, body string) {
		for _, marker := range markers {
			if strings.Contains(body, marker) {
				out[name] = true
				return
			}
		}
	})
	return out
}

func forEachTestFunc(t *testing.T, fn func(name, body string)) {
	t.Helper()
	funcs, err := readTestFuncs()
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range funcs {
		fn(name, body)
	}
}

// readTestFuncs reads every top-level Test function in the package, keyed by
// name and carrying its body. It works before m.Run, so the group filter can
// hide the tests the group did not select.
func readTestFuncs() (map[string]string, error) {
	entries, err := os.ReadDir(".")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		// Windows-only files do not compile into this package on the Mac;
		// their tests are not part of the Darwin smoke suite.
		if ok, err := build.Default.MatchFile(".", entry.Name()); err != nil || !ok {
			continue
		}
		src, err := os.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, entry.Name(), src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Recv != nil || !strings.HasPrefix(f.Name.Name, "Test") {
				continue
			}
			start := fset.Position(f.Pos()).Offset
			end := fset.Position(f.End()).Offset
			out[f.Name.Name] = string(src[start:end])
		}
	}
	return out, nil
}
