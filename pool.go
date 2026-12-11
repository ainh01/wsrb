package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Server pool: every minute the backend asks Roblox for the public servers
// of the place and keeps the 50 least-player ones, so it always knows the
// jobIds a receiver/main can stay on. The main account is a trader too:
// every receiver/main has exactly one jobId to stay on (AssignedJobID).
//
// A server is dirty when 17+ other players are in it — other players are
// everyone except the receiver/main and our senders in that server. When a
// server is dirty the backend only SUGGESTS a better jobId
// (SuggestedJobID); the sender/main polls the whole pool and decides
// locally whether to hop. Nothing changes while a batch is doing.

const (
	PlaceID       = 127888232241302
	PoolSize      = 50
	PoolInterval  = time.Minute
	DirtyOtherMin = 17
)

var robloxServersURL = fmt.Sprintf("https://games.roblox.com/v1/games/%d/servers/Public?sortOrder=Asc&limit=100", PlaceID)

type PoolServer struct {
	JobID      string `json:"job_id"`
	Playing    int    `json:"playing"`
	MaxPlayers int    `json:"max_players"`
	AssignedTo string `json:"assigned_to,omitempty"`
	Dirty      bool   `json:"dirty"`
}

type robloxServersResponse struct {
	Data []struct {
		ID         string `json:"id"`
		Playing    int    `json:"playing"`
		MaxPlayers int    `json:"maxPlayers"`
	} `json:"data"`
}

// parsePoolServers sorts the fetched servers by player count ascending and
// keeps the 50 least-player ones.
func parsePoolServers(body []byte) ([]PoolServer, error) {
	var resp robloxServersResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	out := make([]PoolServer, 0, len(resp.Data))
	for _, s := range resp.Data {
		if s.ID == "" {
			continue
		}
		out = append(out, PoolServer{JobID: s.ID, Playing: s.Playing, MaxPlayers: s.MaxPlayers})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Playing != out[j].Playing {
			return out[i].Playing < out[j].Playing
		}
		return out[i].JobID < out[j].JobID
	})
	if len(out) > PoolSize {
		out = out[:PoolSize]
	}
	return out, nil
}

func fetchPoolServers() ([]PoolServer, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, robloxServersURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "wsrb")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("roblox servers: status %d", resp.StatusCode)
	}
	return parsePoolServers(body)
}

// RefreshPool fetches the 50 least-player servers now. On failure the old
// pool is kept and the error is returned.
func (s *Store) RefreshPool() error {
	servers, err := fetchPoolServers()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pool = servers
	s.poolCheckedAt = time.Now()
	s.poolErr = ""
	return nil
}

// StartPoolRefresher refreshes the pool every minute, in the background.
// It never blocks startup: the first refresh runs in the goroutine too.
func (s *Store) StartPoolRefresher() {
	go func() {
		if err := s.RefreshPool(); err != nil {
			log.Printf("pool refresh: %v", err)
		}
		ticker := time.NewTicker(PoolInterval)
		defer ticker.Stop()
		for range ticker.C {
			if err := s.RefreshPool(); err != nil {
				log.Printf("pool refresh: %v", err)
				s.mu.Lock()
				s.poolErr = err.Error()
				s.mu.Unlock()
			}
		}
	}()
}

// GetPool returns the whole pool, enriched with who is staying on each
// server and whether that server is dirty.
func (s *Store) GetPool() (servers []PoolServer, checkedAt time.Time, errStr string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	servers = make([]PoolServer, 0, len(s.pool))
	for _, p := range s.pool {
		servers = append(servers, p)
	}
	for i := range servers {
		for _, r := range s.receivers {
			if r.AssignedJobID == servers[i].JobID {
				servers[i].AssignedTo = r.Username
				servers[i].Dirty = r.Dirty
			}
		}
	}
	return servers, s.poolCheckedAt, s.poolErr
}

// otherPlayersLocked counts the players in a receiver's server who are not
// the receiver/main and not one of our senders in its current batch.
func (s *Store) otherPlayersLocked(r *Receiver) int {
	other := r.PlayerCount - 1 // minus the receiver/main itself
	for _, b := range s.batches {
		if b.ReceiverUsername == r.Username && (b.Status == "waiting" || b.Status == "doing") {
			other -= len(b.Senders)
			break
		}
	}
	if other < 0 {
		other = 0
	}
	return other
}

func (s *Store) hasDoingBatchLocked(username string) bool {
	for _, b := range s.batches {
		if b.ReceiverUsername == username && b.Status == "doing" {
			return true
		}
	}
	return false
}

// bestPoolJobLocked picks the least-player pool server that no other
// receiver is staying on (or has already been suggested to — two receivers
// must never be sent to the same free job) and that is not dirty on
// arrival (playing < 17, so the other-player count there starts below the
// dirty line). forUsername is the receiver asking: its own stay-on job
// (except) and its own suggestion never block it.
func (s *Store) bestPoolJobLocked(except, forUsername string) string {
	taken := map[string]bool{}
	for _, r := range s.receivers {
		if strings.EqualFold(r.Username, forUsername) {
			continue
		}
		if r.AssignedJobID != "" {
			taken[r.AssignedJobID] = true
		}
		if r.SuggestedJobID != "" {
			taken[r.SuggestedJobID] = true
		}
	}
	for _, p := range s.pool {
		if p.JobID == except || taken[p.JobID] {
			continue
		}
		if p.Playing >= DirtyOtherMin {
			continue
		}
		return p.JobID
	}
	return ""
}

// updateDirtyLocked recomputes a receiver's dirty flag and suggestion.
// It never changes the stay-on job while a batch is doing.
func (s *Store) updateDirtyLocked(r *Receiver) {
	r.Dirty = s.otherPlayersLocked(r) >= DirtyOtherMin
	if !r.Dirty {
		r.SuggestedJobID = ""
		return
	}
	if s.hasDoingBatchLocked(r.Username) {
		r.SuggestedJobID = ""
		return
	}
	r.SuggestedJobID = s.bestPoolJobLocked(r.AssignedJobID, r.Username)
}

// jobTakenByOtherLocked reports whether another receiver is staying on jobID.
func (s *Store) jobTakenByOtherLocked(username, jobID string) bool {
	if jobID == "" {
		return false
	}
	for _, r := range s.receivers {
		if !strings.EqualFold(r.Username, username) && r.AssignedJobID == jobID {
			return true
		}
	}
	return false
}

// updateConflictLocked enforces one receiver = one server. A receiver is
// in conflict when another receiver is staying on its stay-on job or on
// the job it is actually on right now — even when the server is not
// dirty. A conflicted receiver gets a suggestion to a free server to hop
// to. Nothing changes while a batch is doing: the conflict is reported,
// the suggestion waits until the batch finishes.
func (s *Store) updateConflictLocked(r *Receiver) {
	r.Conflict = s.jobTakenByOtherLocked(r.Username, r.AssignedJobID) ||
		s.jobTakenByOtherLocked(r.Username, r.JobID)
	if !r.Conflict {
		return
	}
	if s.hasDoingBatchLocked(r.Username) {
		return
	}
	if r.SuggestedJobID == "" {
		r.SuggestedJobID = s.bestPoolJobLocked(r.AssignedJobID, r.Username)
	}
}

// assignPoolJobLocked gives a receiver its stay-on job: the least-player
// pool server no other receiver is staying on. Empty when the pool is empty.
func (s *Store) assignPoolJobLocked(r *Receiver) {
	r.AssignedJobID = s.bestPoolJobLocked("", r.Username)
}

// ServerAssignment is the stay-on state a sender/main reads from a poll.
func (s *Store) ServerAssignment(username string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.receivers[username]
	out := map[string]any{
		"place_id":   PlaceID,
		"checked_at": s.poolCheckedAt,
		"pool_count": len(s.pool),
	}
	if !ok {
		return out
	}
	out["assigned_job_id"] = r.AssignedJobID
	out["dirty"] = r.Dirty
	out["conflict"] = r.Conflict
	out["suggested_job_id"] = r.SuggestedJobID
	return out
}
