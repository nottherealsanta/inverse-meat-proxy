package board

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

type Handler struct {
	store *Store
	name  string
	mux   *http.ServeMux
}

func NewHandler(store *Store, name string) *Handler {
	h := &Handler{store: store, name: name, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/info", h.handleInfo)
	h.mux.HandleFunc("POST /api/messages", h.handlePost)
	h.mux.HandleFunc("GET /api/messages", h.handleList)
	h.mux.HandleFunc("GET /api/messages/wait", h.handleWait)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Info(h.name))
}

type postRequest struct {
	From    string `json:"from"`
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

func (h *Handler) handlePost(w http.ResponseWriter, r *http.Request) {
	var req postRequest
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	m, err := h.store.Post(req.From, req.Channel, req.Text)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrTextTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	since, ok := parseNonNeg(q.Get("since"))
	if !ok {
		writeError(w, http.StatusBadRequest, "since must be a non-negative integer")
		return
	}
	limit, ok := parseNonNeg(q.Get("limit"))
	if !ok {
		writeError(w, http.StatusBadRequest, "limit must be a non-negative integer")
		return
	}
	msgs := h.store.List(since, q.Get("channel"), int(limit))
	writeJSON(w, http.StatusOK, msgs)
}

func (h *Handler) handleWait(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	since, ok := parseNonNeg(q.Get("since"))
	if !ok {
		writeError(w, http.StatusBadRequest, "since must be a non-negative integer")
		return
	}
	timeout := 30 * time.Second
	if v := q.Get("timeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "timeout must be a duration such as 30s")
			return
		}
		timeout = d
	}
	msgs := h.store.Wait(r.Context(), since, q.Get("channel"), timeout)
	writeJSON(w, http.StatusOK, msgs)
}

func parseNonNeg(s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
