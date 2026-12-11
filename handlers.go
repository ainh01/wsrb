package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return false
	}
	return true
}

// --- config ---

func (s *Store) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.GetConfig()
		writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "ready": ConfigReady(cfg)})
	case http.MethodPut:
		var c Config
		if !decodeJSON(w, r, &c) {
			return
		}
		if err := s.UpdateConfig(c); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg := s.GetConfig()
		writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "ready": ConfigReady(cfg)})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// POST /api/v1/reset — wipe all RAM data, config back to defaults.
func (s *Store) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.Reset()
	cfg := s.GetConfig()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg, "ready": ConfigReady(cfg)})
}

// GET /api/catalog — the picker data. UI renders straight from this.
func (s *Store) handleCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         ItemCatalog(),
		"all_tradeable": true,
		"group_by":      "rarity",
		"sort":          "rarity_desc",
		"tiers": []map[string]any{
			{"name": "Divine", "color": "FF96DC"},
			{"name": "Secret", "color": "C496FF"},
			{"name": "Limited", "color": "3CEBC8"},
			{"name": "Mythic", "color": "FF466E"},
			{"name": "Legendary", "color": "FFC42E"},
			{"name": "Epic", "color": "C460FF"},
			{"name": "Rare", "color": "56AAFF"},
			{"name": "Item", "color": "FFFFFF"},
		},
	})
}

// GET /api/v1/servers/pool — the whole pool, so a sender/main can poll
// it and decide locally whether to hop. No forced hop: the backend only
// suggests a better jobId (see receiver dirty / suggested_job_id).
func (s *Store) handleServerPool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	servers, checkedAt, errStr := s.GetPool()
	writeJSON(w, http.StatusOK, map[string]any{
		"place_id":   PlaceID,
		"checked_at": checkedAt,
		"count":      len(servers),
		"servers":    servers,
		"error":      errStr,
	})
}

// POST /api/v1/servers/refresh — refresh the pool now instead of waiting
// for the 1-minute tick.
func (s *Store) handleServerPoolRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.RefreshPool(); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	servers, checkedAt, _ := s.GetPool()
	writeJSON(w, http.StatusOK, map[string]any{
		"place_id":   PlaceID,
		"checked_at": checkedAt,
		"count":      len(servers),
		"servers":    servers,
	})
}

// --- receivers ---

func (s *Store) handleReceivers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.ListReceivers())
}

func (s *Store) handleReceiverHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		Username    string `json:"username"`
		JobID       string `json:"job_id"`
		PlayerCount int    `json:"player_count"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Username) == "" {
		writeErr(w, http.StatusBadRequest, "username is required")
		return
	}
	writeJSON(w, http.StatusOK, s.ReceiverHeartbeat(in.Username, in.JobID, in.PlayerCount))
}

// POST /api/v1/receivers/{username}/batches/{id}/start
func (s *Store) handleBatchStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// path: /api/v1/receivers/<username>/batches/<id>/start
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/receivers/")
	parts := strings.Split(rest, "/")
	if len(parts) != 4 || parts[1] != "batches" || parts[3] != "start" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	b, err := s.StartBatch(parts[0], parts[2])
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// GET /api/v1/receivers/{username}/next-batch
func (s *Store) handleNextBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/receivers/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "next-batch" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	username := parts[0]
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *Batch
	for _, b := range s.batches {
		if b.ReceiverUsername != username || b.Status != "waiting" {
			continue
		}
		if best == nil || b.CreatedAt.Before(best.CreatedAt) {
			best = b
		}
	}
	if best == nil {
		writeJSON(w, http.StatusOK, map[string]any{"batch": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": best})
}

// --- senders ---

func (s *Store) handleSenderRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		Username string `json:"username"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Username) == "" {
		writeErr(w, http.StatusBadRequest, "username is required")
		return
	}
	b, snd, errStr := s.RegisterSender(in.Username)
	if errStr != "" {
		writeErr(w, http.StatusBadRequest, errStr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": b, "sender": snd})
}

// GET /api/v1/senders/{username}/poll
func (s *Store) handleSenderPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/senders/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "poll" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	username := parts[0]
	s.mu.Lock()
	s.sweepLocked()
	s.mu.Unlock()

	s.mu.RLock()
	sender := s.senders[username]
	var batch *Batch
	if sender != nil && sender.BatchID != "" {
		batch = s.batches[sender.BatchID]
	}
	cfg := s.config
	s.mu.RUnlock()

	wanted, have := s.tradeManifest(username)

	// Receiver server info for the assigned batch, if any.
	var receiver any
	if batch != nil {
		s.mu.RLock()
		if r, ok := s.receivers[batch.ReceiverUsername]; ok {
			receiver = r
		}
		s.mu.RUnlock()
	}
	action := "wait"
	if batch != nil {
		switch batch.Status {
		case "waiting":
			action = "join"
		case "doing":
			action = "trade"
		case "done":
			action = "leave"
		}
	}
	if sender != nil && sender.Status == "done" {
		action = "leave"
	}
	serverAssignment := map[string]any{"place_id": PlaceID, "pool_count": 0}
	if batch != nil {
		serverAssignment = s.ServerAssignment(batch.ReceiverUsername)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sender":   sender,
		"batch":    batch,
		"receiver": receiver,
		"servers":  serverAssignment,
		"pool_url": "/api/v1/servers/pool",
		"action":   action,
		"trade": map[string]any{
			"ready":                       ConfigReady(cfg),
			"wanted":                      wanted,
			"have_to_trade":               have,
			"units_to_send":               cfg.UnitsToSend,
			"pets_to_send":                cfg.PetsToSend,
			"gear_rarities":               cfg.GearRaritiesToSend,
			"stacks_to_send":              cfg.StacksToSend,
			"leave_when_nothing_to_trade": cfg.LeaveWhenNothingToTrade,
		},
	})
}

func (s *Store) handleSenderReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/senders/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "report" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var in struct {
		BatchID     string   `json:"batch_id"`
		Outcome     string   `json:"outcome"` // traded | nothing_left
		ItemsTraded []string `json:"items_traded"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	b, err := s.ReportSender(parts[0], in.BatchID, in.Outcome, in.ItemsTraded)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Store) handleSenderDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/senders/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "disconnect" {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		BatchID string `json:"batch_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	b, err := s.DisconnectSender(parts[0], in.BatchID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// --- batches / senders lists ---

func (s *Store) handleBatches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.ListBatches())
}

func (s *Store) handleSendersList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.ListSenders())
}

// GET /api/v1/whoami?username=X — "am I a sender or a receiver?"
func (s *Store) handleWhoAmI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	if username == "" {
		writeErr(w, http.StatusBadRequest, "username is required")
		return
	}
	writeJSON(w, http.StatusOK, s.WhoAmI(username))
}

// --- tracks ---

// POST /api/v1/tracks — executor posts a scan. Items are stacked by variant
// inside postTrack, so 50+30+19 of the same variant becomes one x99 row.
func (s *Store) handleTracks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in TrackInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Username) == "" {
		writeErr(w, http.StatusBadRequest, "username is required")
		return
	}
	t := s.postTrack(in)
	if t == nil {
		writeErr(w, http.StatusBadRequest, "could not store track")
		return
	}
	_, items := s.latestTrackLocked(in.Username)
	writeJSON(w, http.StatusOK, map[string]any{"track": t, "items": items})
}

// POST /api/v1/trackstat/query — ONE call, N usernames, only those accounts.
// Body: {"usernames": ["DemoFarmer01", "DemoFarmer02"]}
// GET  /api/v1/trackstat?usernames=a,b  — same, for a quick browser check.
func (s *Store) handleTrackstatQuery(w http.ResponseWriter, r *http.Request) {
	var usernames []string
	if r.Method == http.MethodPost {
		var in struct {
			Usernames []string `json:"usernames"`
		}
		if !decodeJSON(w, r, &in) {
			return
		}
		usernames = in.Usernames
	} else if r.Method == http.MethodGet {
		q := r.URL.Query().Get("usernames")
		if q != "" {
			usernames = strings.Split(q, ",")
		}
	} else {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	results := s.QueryTrackstat(usernames)
	writeJSON(w, http.StatusOK, map[string]any{
		"requested": len(usernames),
		"results":   results,
	})
}
