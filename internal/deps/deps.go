// Package deps holds the dependency-direction contract of the app layout,
// checked by the test in deps_test.go:
//
//  1. base packages (rakko/internal/… other than internal/app/…) must not
//     import rakko/cmd/… or rakko/internal/app/…;
//  2. feature packages (rakko/internal/app/<feature>) must not import each
//     other or the shell; internal/app/shell may import every feature;
//  3. nothing under rakko/internal/app/… may import rakko/cmd/….
//
// The check fails the build on every violation it finds.
package deps
