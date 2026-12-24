package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

func (h *Host) writeRun(j *Journey) error {
	j.VisitCount = len(j.Visits)
	j.Updated = now()
	if j.Ended == "" && j.Status != "running" && j.Status != "waiting" {
		j.Ended = j.Updated
	}
	if err := h.path("runs", j.ID).put(j); err != nil {
		return err
	}
	h.listeners.Range(func(k, v any) bool {
		if v == j.ID {
			select {
			case k.(chan struct{}) <- struct{}{}:
			default:
			}
		}
		return true
	})
	return nil
}
func (h *Host) events(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	updates := make(chan struct{}, 1)
	h.listeners.Store(updates, id)
	defer h.listeners.Delete(updates)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	emit := func() bool {
		tr, e := get[Trace](h.path("runs", id))
		if e != nil {
			http.NotFound(w, r)
			return true
		}
		raw, _ := json.Marshal(tr)
		if _, e = fmt.Fprintf(w, "id: %s\ndata: %s\n\n", hash(raw), raw); e != nil {
			return true
		}
		return http.NewResponseController(w).Flush() != nil || (tr.Status != "running" && tr.Status != "waiting")
	}
	if emit() {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-updates:
			if emit() {
				return
			}
		case <-tick.C:
			if _, e := fmt.Fprint(w, ": keepalive\n\n"); e != nil || http.NewResponseController(w).Flush() != nil {
				return
			}
		}
	}
}
func sendAsset(w http.ResponseWriter, r *http.Request, b []byte) {
	ext := strings.ToLower(filepath.Ext(r.URL.Query().Get("name")))
	actual := http.DetectContentType(b)
	allowed := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif", ".pdf": "application/pdf", ".txt": "text/plain; charset=utf-8", ".csv": "text/plain; charset=utf-8"}
	kind := allowed[ext]
	if r.URL.Query().Get("name") == "" && strings.HasPrefix(actual, "image/") {
		for _, v := range allowed {
			if actual == v {
				kind = v
			}
		}
	}
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Content-Disposition", "inline")
	if kind == "" || kind != actual {
		kind = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", kind)
	w.Write(b)
}
