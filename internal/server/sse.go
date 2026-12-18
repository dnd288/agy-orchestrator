package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"agy-orchestrator/internal/domain"
)

type SSEHub struct {
	mu        sync.Mutex
	subs      map[string]map[chan domain.SSEEvent]struct{}
	keepalive time.Duration
}

func NewSSEHub() *SSEHub {
	return &SSEHub{
		subs:      make(map[string]map[chan domain.SSEEvent]struct{}),
		keepalive: 15 * time.Second,
	}
}

func (h *SSEHub) Broadcast(ev domain.SSEEvent) {
	if h == nil || ev.RoomID == "" {
		return
	}
	h.mu.Lock()
	roomSubs := h.subs[ev.RoomID]
	targets := make([]chan domain.SSEEvent, 0, len(roomSubs))
	for ch := range roomSubs {
		targets = append(targets, ch)
	}
	h.mu.Unlock()
	for _, ch := range targets {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *SSEHub) Subscribe(roomID string) (<-chan domain.SSEEvent, func()) {
	ch := make(chan domain.SSEEvent, 256)
	h.mu.Lock()
	rs := h.subs[roomID]
	if rs == nil {
		rs = make(map[chan domain.SSEEvent]struct{})
		h.subs[roomID] = rs
	}
	rs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if cur := h.subs[roomID]; cur != nil {
				delete(cur, ch)
				if len(cur) == 0 {
					delete(h.subs, roomID)
				}
			}
			h.mu.Unlock()
			close(ch)
		})
	}
}

func (s *Server) handleRoomStream(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("id")
	if roomID == "" {
		http.Error(w, "missing room id", http.StatusBadRequest)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	ch, unsub := s.hub.Subscribe(roomID)
	defer unsub()

	_, _ = fmt.Fprintf(w, ": connected %s\n\n", roomID)
	flusher.Flush()

	ticker := time.NewTicker(s.hub.keepalive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			data, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
