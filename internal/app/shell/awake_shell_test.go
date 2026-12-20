//go:build darwin

package shell

// The keep-awake feature's shell-side status: an assertion failure must be
// visible without forcing the panel open.

import (
	"errors"
	"testing"
	"time"

	apptools "rakko/internal/app/tools"
)

func TestAwakeFailureUsesTheCapsule(t *testing.T) {
	p := newFakePower()
	p.fail = errors.New("denied")
	a := &rakko{}
	mountAwake(a, apptools.NewAwake(a, &apptools.Cards{}, apptools.AwakeSeams{Create: p.create, Release: p.release}))
	if a.visible {
		t.Fatal("panel started visible")
	}
	a.awakeWidget().Start(time.Now(), 30*time.Minute)
	if a.visible || a.fb.text == "" || a.fb.color() != fbRed {
		t.Fatal("the assertion failure did not reach the closed notch's error capsule")
	}
	if a.status == "" || a.statusKind != statusErr {
		t.Fatalf("toast = %q err=%v, want the error notice", a.status, a.statusKind == statusErr)
	}
	if left := time.Until(a.statusUntil); left < 3*time.Second {
		t.Fatalf("notice expires in %v, want the full 4s from opening", left)
	}
}
