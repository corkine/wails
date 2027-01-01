//go:build server

package application

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/wailsapp/wails/v3/pkg/events"
	"net/http"
	"sync"
	"time"
)

//go:embed views_server.js
var viewsJS []byte

type viewHub struct {
	sync.Mutex
	main    string
	views   map[string]*view
	clients map[string]*peer
	calls   map[string]time.Time
}
type view struct {
	window                  *WebviewWindow
	key, url                string
	panel, pending, closing bool
	generation              uint64
	peer                    *peer
	timer                   *time.Timer
}
type peer struct {
	v             *view
	client, token string
	out           chan any
	cancel        context.CancelFunc
}
type control struct {
	Kind       string `json:"kind"`
	Key        string `json:"key,omitempty"`
	URL        string `json:"url,omitempty"`
	Token      string `json:"token,omitempty"`
	Generation uint64 `json:"generation,omitempty"`
	ID         uint   `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
}

func newHub(main string) *viewHub {
	return &viewHub{main: main, views: map[string]*view{}, clients: map[string]*peer{}, calls: map[string]time.Time{}}
}

// Called under the registry lock. A slow reader must reconnect.
func (v *view) send(msg any) {
	if v == nil || v.peer == nil {
		return
	}
	select {
	case v.peer.out <- msg:
	default:
		v.peer.cancel()
	}
}

func (h *viewHub) expire(v *view, d time.Duration) {
	if v.timer != nil {
		v.timer.Stop()
	}
	gen := v.generation
	var current *time.Timer
	current = time.AfterFunc(d, func() {
		h.Lock()
		ok := current == v.timer && h.views[v.key] == v && v.peer == nil && v.generation == gen && !v.closing
		if ok {
			v.closing = true
		}
		h.Unlock()
		if ok {
			v.window.Close()
		}
	})
	v.timer = current
}

func (w *serverWebviewWindow) change(action string) {
	h := globalApplication.impl.(*serverApp).hub
	if h == nil {
		return
	}
	win := w.parent
	h.Lock()
	defer h.Unlock()
	v := w.view
	if action == "run" {
		key := rand.Text()
		if win.Name() == h.main {
			key = "main"
		}
		v = &view{window: win, key: key, url: win.options.URL, panel: win.options.LifecycleOnly}
		w.view = v
		h.views[key] = v
		if win.options.Hidden {
			return
		}
	}
	if v == nil || h.views[v.key] != v {
		return
	}
	if action == "close" {
		delete(h.views, v.key)
		if v.timer != nil {
			v.timer.Stop()
		}
		v.send(control{Kind: "close"})
		h.views["main"].send(control{Kind: "expired", Key: v.key})
		return
	}
	if v.peer != nil {
		v.send(control{Kind: "focus"})
		return
	}
	h.requestOpen(v)
}

// Show and Focus can arrive while the previous tab is in reconnect grace.
// Preserve its key and ID. Only the first page to claim it gets a lease.
// The caller holds h.Mutex.
func (h *viewHub) requestOpen(v *view) {
	if v.key != "main" && !v.pending && !v.closing {
		v.pending = true
		h.expire(v, 2*time.Minute)
		h.views["main"].send(control{Kind: "open", Key: v.key, URL: v.url})
	}
}

func (h *viewHub) claim(key, id string, p *peer) (*view, bool) {
	h.Lock()
	defer h.Unlock()
	v := h.views[key]
	if id == "" || len(id) > 128 || h.clients[id] != nil || v == nil || v.closing || v.peer != nil || key != "main" && !v.pending && v.generation == 0 {
		return nil, false
	}
	if v.timer != nil {
		v.timer.Stop()
	}
	v.generation++
	v.pending = false
	v.peer = p
	p.client = id
	p.v = v
	p.token = rand.Text()
	h.clients[id] = p
	v.send(control{Kind: "ready", Token: p.token, ID: v.window.id, Name: v.window.Name(), Generation: v.generation})
	if key == "main" {
		for _, child := range h.views {
			if child.pending {
				v.send(control{Kind: "open", Key: child.key, URL: child.url})
			}
		}
	} else {
		h.views["main"].send(control{Kind: "expired", Key: key})
	}
	return v, v.generation == 1
}

func (h *viewHub) detach(p *peer) {
	h.Lock()
	defer h.Unlock()
	v := p.v
	if v.peer != p {
		return
	}
	delete(h.clients, p.client)
	v.peer = nil
	if v.key != "main" && h.views[v.key] == v {
		h.expire(v, 20*time.Second)
	}
}

func (h *viewHub) serve(c *websocket.Conn, r *http.Request) {
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	p := &peer{out: make(chan any, 128), cancel: cancel}
	q := r.URL.Query()
	v, first := h.claim(q.Get("view"), q.Get("clientId"), p)
	if v == nil {
		c.Close(4009, "view unavailable")
		return
	}
	defer h.detach(p)
	if first {
		go v.window.emit(events.Common.WindowShow)
	}
	go func() {
		defer cancel()
		for {
			var m control
			if wsjson.Read(ctx, c, &m) != nil {
				return
			}
			if m.Kind == "cancel" && v.key == "main" {
				h.Lock()
				child := h.views[m.Key]
				ok := v.peer == p && child != nil && child.pending && !child.closing
				if ok {
					child.closing = true
				}
				h.Unlock()
				if ok {
					child.window.Close()
				}
			}
		}
	}()
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-heartbeat.C:
			ping, stop := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(ping)
			stop()
			if err != nil {
				return
			}
		case <-ctx.Done():
			return
		case msg := <-p.out:
			write, stop := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(write, c, msg)
			stop()
			if err != nil {
				return
			}
			if m, ok := msg.(control); ok && m.Kind == "close" {
				return
			}
		}
	}
}

func (h *viewHub) dispatch(e *CustomEvent) {
	h.Lock()
	defer h.Unlock()
	for _, v := range h.views {
		if !v.panel && (e.target == nil || e.target == v.window) {
			v.send(e)
		}
	}
}

func (h *viewHub) authorize(r *http.Request, id string) (*WebviewWindow, bool) {
	h.Lock()
	defer h.Unlock()
	p := h.clients[id]
	if p == nil || p.token != r.Header.Get("X-Wails-Lease") || p.v.panel || h.views[p.v.key] != p.v {
		return nil, false
	}
	return p.v.window, true
}

func (h *viewHub) admit(id string) bool {
	h.Lock()
	defer h.Unlock()
	now := time.Now()
	for k, until := range h.calls {
		if now.After(until) {
			delete(h.calls, k)
		}
	}
	if id == "" || len(id) > 256 || len(h.calls) >= 8192 || !h.calls[id].IsZero() {
		return false
	}
	h.calls[id] = now.Add(15 * time.Minute)
	return true
}

func (h *viewHub) prepare(w http.ResponseWriter, r *http.Request, req *RuntimeRequest) (context.Context, func(), error) {
	win, ok := h.authorize(r, req.ClientID)
	if !ok {
		return nil, nil, errView
	}
	req.resolved = win
	if req.Object != callRequest {
		return r.Context(), func() {}, nil
	}
	id := req.Args.AsMap().String("call-id")
	if id == nil || !h.admit(*id) {
		return nil, nil, errView
	}
	const budget = time.Hour
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(budget + 30*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	stop := context.AfterFunc(globalApplication.ctx, cancel)
	return ctx, func() { stop(); cancel(); rc.SetWriteDeadline(time.Now().Add(30 * time.Second)) }, nil
}

var errView = errors.New("invalid window lease, duplicate call or capacity exceeded")

func (w *serverWebviewWindow) closeVetoed() {
	h := globalApplication.impl.(*serverApp).hub
	if h == nil {
		return
	}
	h.Lock()
	defer h.Unlock()
	if w.view != nil {
		w.view.closing = false
	}
}

func (h *viewHub) shutdown() {
	h.Lock()
	defer h.Unlock()
	for _, v := range h.views {
		if v.timer != nil {
			v.timer.Stop()
		}
		if v.peer != nil {
			v.peer.cancel()
		}
	}
	clear(h.views)
}
