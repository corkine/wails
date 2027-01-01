//go:build server

package application

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestLogicalViewLifecycle(t *testing.T) {
	h := newHub("root")
	defer h.shutdown()
	makePeer := func() *peer { return &peer{out: make(chan any, 16), cancel: func() {}} }
	v := &view{key: "main", window: &WebviewWindow{id: 42}}
	h.views[v.key] = v
	first := makePeer()
	if got, show := h.claim("main", "a", first); got != v || !show {
		t.Fatal("first claim")
	}
	if got, _ := h.claim("main", "b", makePeer()); got != nil {
		t.Fatal("double ownership")
	}
	h.detach(first)
	second := makePeer()
	if got, show := h.claim("main", "a", second); got != v || show {
		t.Fatal("reclaim")
	}
	h.detach(first)
	r := httptest.NewRequest("POST", "/wails/runtime", nil)
	r.Header.Set("X-Wails-Lease", first.token)
	if _, ok := h.authorize(r, "a"); ok {
		t.Fatal("stale lease")
	}
	r.Header.Set("X-Wails-Lease", second.token)
	if win, ok := h.authorize(r, "a"); !ok || win != v.window {
		t.Fatal("current lease")
	}
	<-second.out
	panel := makePeer()
	h.views["panel"] = &view{key: "panel", window: &WebviewWindow{}, panel: true, pending: true}
	h.claim("panel", "p", panel)
	<-panel.out
	<-second.out
	h.dispatch(&CustomEvent{target: &WebviewWindow{}})
	h.dispatch(&CustomEvent{target: v.window})
	h.dispatch(&CustomEvent{})
	if len(panel.out) != 0 || len(second.out) != 2 {
		t.Fatal("event isolation")
	}
}
func TestViewReplay(t *testing.T) {
	h := newHub("root")
	if !h.admit("x") || h.admit("x") {
		t.Fatal("duplicate")
	}
	h.calls["x"] = time.Now().Add(-time.Second)
	if !h.admit("x") {
		t.Fatal("expired")
	}
}

func TestReopenDuringGrace(t *testing.T) {
	h := newHub("root")
	defer h.shutdown()
	v := &view{key: "child", window: &WebviewWindow{id: 9}, pending: true}
	h.views[v.key] = v
	initial := &peer{out: make(chan any, 8), cancel: func() {}}
	if _, ok := h.claim(v.key, "one", initial); !ok {
		t.Fatal("first claim")
	}
	h.detach(initial)
	h.Lock()
	previous := v.timer
	h.requestOpen(v)
	replacement := v.timer
	h.requestOpen(v)
	repeated := v.timer
	h.Unlock()
	if previous == replacement || replacement != repeated {
		t.Fatal("incorrect pending timer")
	}
	second := &peer{out: make(chan any, 8), cancel: func() {}}
	if got, first := h.claim(v.key, "two", second); got != v || first || v.generation != 2 {
		t.Fatal("failed to reopen")
	}
}
