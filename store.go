package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Constants — no .env, everything is in code. Port is in main.go (3032).
// ---------------------------------------------------------------------------

const (
	ServerLimit    = 24 // Roblox server player limit
	DefaultBatch   = 10 // batch queue size
	MaxPollGap     = 90 * time.Second
	MaxTracksKept  = 20 // per user, in RAM, to bound growth
	MaxServerPolls = 10000
)

// ---------------------------------------------------------------------------
// Config — Trade to Main (from the wsr b.org screenshots, minus the removed
// fields: no private_server_links, no trade_server_retry_minutes)
// ---------------------------------------------------------------------------

// Config — Trade to Main. Every selectable name must exist in ItemCatalog()
// and be Tradeable (validated in UpdateConfig). No free-text item names.
// Unknown JSON fields are ignored by the decoder; an empty list = send nothing.
// No level gate: "Level 25" is only an achievement, never a requirement.
type Config struct {
	MainReceiver            string   `json:"main_receiver"`
	ExtraReceivers          []string `json:"extra_receivers"`
	UnitsToSend             []string `json:"units_to_send"`         // char names, e.g. ["Silver Assassin"]
	PetsToSend              []string `json:"pets_to_send"`          // pet names, e.g. ["Wish Dragon"]
	GearRaritiesToSend      []int    `json:"gear_rarities_to_send"` // 4..8 (Legendary..Divine)
	StacksToSend            []string `json:"stacks_to_send"`        // e.g. ["BEAST EGG"]
	MaxSenders              int      `json:"max_senders"`           // 1-20, default 10
	LeaveWhenNothingToTrade bool     `json:"leave_when_nothing_to_trade"`
}

func defaultConfig() Config {
	return Config{
		MainReceiver:            "YoOliviaMiller66061",
		ExtraReceivers:          []string{"ItsWilliamMiller424"},
		UnitsToSend:             []string{},
		PetsToSend:              []string{},
		GearRaritiesToSend:      []int{7, 8}, // Secret, Divine — the only legal seeded defaults
		StacksToSend:            []string{"BEAST EGG"},
		MaxSenders:              10,
		LeaveWhenNothingToTrade: true,
	}
}

// ---------------------------------------------------------------------------
// Trade batching — receivers, senders, batches (RAM only)
// ---------------------------------------------------------------------------

type Receiver struct {
	Username       string    `json:"username"`
	JobID          string    `json:"job_id"`
	PlayerCount    int       `json:"player_count"`
	FreeSlots      int       `json:"free_slots"`
	Status         string    `json:"status"` // idle | waiting | doing | offline
	CurrentBatchID *string   `json:"current_batch_id,omitempty"`
	LastSeen       time.Time `json:"last_seen"`
}

type Sender struct {
	Username         string    `json:"username"`
	Status           string    `json:"status"` // queued | trading | done | disconnected
	BatchID          string    `json:"batch_id,omitempty"`
	ReceiverUsername string    `json:"receiver_username,omitempty"`
	LastPollAt       time.Time `json:"last_poll_at"`
}

type BatchSender struct {
	Username    string   `json:"username"`
	Status      string   `json:"status"`            // pending | trading | done | disconnected
	Outcome     string   `json:"outcome,omitempty"` // traded | nothing_left | disconnected
	ItemsTraded []string `json:"items_traded,omitempty"`
}

type Batch struct {
	ID               string        `json:"id"`
	ReceiverUsername string        `json:"receiver_username"`
	Status           string        `json:"status"` // waiting | doing | done
	Capacity         int           `json:"capacity"`
	Senders          []BatchSender `json:"senders"`
	CreatedAt        time.Time     `json:"created_at"`
	StartedAt        *time.Time    `json:"started_at,omitempty"`
	CompletedAt      *time.Time    `json:"completed_at,omitempty"`
}

// ---------------------------------------------------------------------------
// Game data — users / servers / tracks / track_items / server_polls
// Same field names as the Postgres tables, so they map 1:1 later.
// No IDs from the game are stored: same variant stacks, see variantKey.
// ---------------------------------------------------------------------------

type User struct {
	UserID           int64     `json:"user_id"`
	Username         string    `json:"username"`
	AccountTradeable bool      `json:"account_tradeable"`
	TradeBlockReason string    `json:"trade_block_reason,omitempty"`
	LastSeen         time.Time `json:"last_seen"`
}

type Server struct {
	JobID         string    `json:"job_id"`
	CurrentPlayer int       `json:"currentplayer"`
	MaxPlayer     int       `json:"maxplayer"`
	LastSeen      time.Time `json:"last_seen"`
}

type Track struct {
	TrackID       int64     `json:"track_id"`
	UserID        int64     `json:"user_id"`
	Username      string    `json:"username"`
	JobID         string    `json:"jobid"`
	CurrentPlayer int       `json:"currentplayer"`
	MaxPlayer     int       `json:"maxplayer"`
	Tradeable     bool      `json:"tradeable"`
	TotalItems    int       `json:"total_items"`
	TotalValue    int       `json:"total_value"`
	HasSecret     bool      `json:"has_secret"`
	HasDivine     bool      `json:"has_divine"`
	PostTS        time.Time `json:"post_ts"`
	ClientVersion string    `json:"client_version,omitempty"`
	Executor      string    `json:"executor,omitempty"`
}

type TrackItem struct {
	ID        int64          `json:"id"`
	TrackID   int64          `json:"track_id"`
	Item      string         `json:"item"`
	Kind      string         `json:"kind"`   // secret | gear | pet | char
	Rarity    int            `json:"rarity"` // 1..9, Rare 3 -> Divine 9, Secret 8
	StarRank  int            `json:"star_rank"`
	Quantity  int            `json:"quantity"`
	Value     int            `json:"value"` // per unit
	Tradeable bool           `json:"tradeable"`
	Equipped  bool           `json:"equipped"`
	Locked    bool           `json:"locked"`
	Meta      map[string]any `json:"meta,omitempty"` // skin, enchant, mutation, smith_pending
}

type ServerPoll struct {
	JobID         string    `json:"jobid"`
	CurrentPlayer int       `json:"currentplayer"`
	TS            time.Time `json:"ts"`
}

// TrackInput is what an executor posts. Unknown fields (pet id, gear id,
// unit id, …) are ignored by the JSON decoder — they are never stored.
type TrackInput struct {
	UserID        int64       `json:"user_id"`
	Username      string      `json:"username"`
	JobID         string      `json:"jobid"`
	CurrentPlayer int         `json:"currentplayer"`
	MaxPlayer     int         `json:"maxplayer"`
	ClientVersion string      `json:"client_version"`
	Executor      string      `json:"executor"`
	Items         []TrackItem `json:"items"`
}

// variantKey is the stacking key. Same variant = stack up, quantity sums.
// IDs are deliberately NOT part of it.
func variantKey(it TrackItem) string {
	return fmt.Sprintf("%s|%s|%d|%d|%s",
		strings.TrimSpace(it.Item), strings.ToLower(strings.TrimSpace(it.Kind)),
		it.Rarity, it.StarRank, metaCanonical(it.Meta))
}

func metaCanonical(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, m[k]))
	}
	return strings.Join(parts, ",")
}

// stackItems groups raw items by variant, summing quantity (and value).
func stackItems(items []TrackItem) []TrackItem {
	byKey := map[string]*TrackItem{}
	order := []string{}
	for _, it := range items {
		if it.Quantity <= 0 {
			it.Quantity = 1
		}
		k := variantKey(it)
		if ex, ok := byKey[k]; ok {
			ex.Quantity += it.Quantity
			ex.Value += it.Value * it.Quantity // keep total value, see below
			// Value on the stacked row is stored as total; fix up at the end
			// by keeping per-unit in a separate pass is overkill — callers
			// use TotalValue from the track, not the row value.
			continue
		}
		cp := it
		cp.Value = it.Value * it.Quantity // total value for this stacked row
		byKey[k] = &cp
		order = append(order, k)
	}
	out := make([]TrackItem, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

// ---------------------------------------------------------------------------
// Store — everything in RAM, one mutex, no DB, no file.
// ---------------------------------------------------------------------------

type Store struct {
	mu        sync.RWMutex
	config    Config
	receivers map[string]*Receiver
	batches   map[string]*Batch
	senders   map[string]*Sender
	nextBatch int

	users        map[int64]*User
	usersByName  map[string]int64
	nextUserID   int64
	servers      map[string]*Server
	tracks       map[int64]*Track
	trackItems   map[int64]*TrackItem
	tracksByUser map[int64][]int64
	itemsByTrack map[int64][]int64
	itemsByName  map[string][]int64
	tracksByJob  map[string][]int64
	serverPolls  []ServerPoll
	nextTrackID  int64
	nextItemID   int64
}

func NewStore() *Store {
	s := &Store{
		config:       defaultConfig(),
		receivers:    map[string]*Receiver{},
		batches:      map[string]*Batch{},
		senders:      map[string]*Sender{},
		users:        map[int64]*User{},
		usersByName:  map[string]int64{},
		servers:      map[string]*Server{},
		tracks:       map[int64]*Track{},
		trackItems:   map[int64]*TrackItem{},
		tracksByUser: map[int64][]int64{},
		itemsByTrack: map[int64][]int64{},
		itemsByName:  map[string][]int64{},
		tracksByJob:  map[string][]int64{},
		nextUserID:   1,
		nextTrackID:  1,
		nextItemID:   1,
	}
	s.seedDemo()
	return s
}

// seedDemo posts a few raw (unstacked) tracks through the real stacking
// path, so the UI has something to show before any executor posts.
// All names are real catalog items. Silver Assassin arrives as 1+1 and is
// stored / shown as x2 — a duplicate, so it is tradeable.
func (s *Store) seedDemo() {
	s.postTrack(TrackInput{
		Username: "DemoFarmer01", JobID: "demo-job-01", CurrentPlayer: 12, MaxPlayer: 24,
		ClientVersion: "demo", Executor: "demo-seed",
		Items: []TrackItem{
			{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 1, Value: 100, Tradeable: true},
			{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 1, Value: 100, Tradeable: true},
			{Item: "Wish Dragon", Kind: "pet", Rarity: 6, Quantity: 1, Value: 4200, Tradeable: true},
			{Item: "BEAST EGG", Kind: "stack", Rarity: 0, Quantity: 3, Value: 50, Tradeable: true},
			{Item: "Gear", Kind: "gear", Rarity: 7, Quantity: 1, Value: 1500, Tradeable: true},
		},
	})
	s.postTrack(TrackInput{
		Username: "DemoFarmer02", JobID: "demo-job-02", CurrentPlayer: 18, MaxPlayer: 24,
		ClientVersion: "demo", Executor: "demo-seed",
		Items: []TrackItem{
			{Item: "Cursed Queen", Kind: "pet", Rarity: 5, Quantity: 2, Value: 2500, Tradeable: true},
			{Item: "Ten-Tails", Kind: "pet", Rarity: 5, Quantity: 3, Value: 1800, Tradeable: true},
			{Item: "Bald Hero", Kind: "char", Rarity: 3, Quantity: 4, Value: 200, Tradeable: true},
			{Item: "Soul King", Kind: "char", Rarity: 9, Quantity: 1, Value: 5000, Tradeable: true},
		},
	})
}

// Reset clears ALL data in RAM: config back to defaults, receivers,
// batches, senders, users, servers, tracks, track items and server polls.
// Unlike NewStore it does NOT re-seed the demo tracks — after a reset the
// server is truly empty until an executor posts a track.
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = defaultConfig()
	s.receivers = map[string]*Receiver{}
	s.batches = map[string]*Batch{}
	s.senders = map[string]*Sender{}
	s.nextBatch = 0
	s.users = map[int64]*User{}
	s.usersByName = map[string]int64{}
	s.nextUserID = 1
	s.servers = map[string]*Server{}
	s.tracks = map[int64]*Track{}
	s.trackItems = map[int64]*TrackItem{}
	s.tracksByUser = map[int64][]int64{}
	s.itemsByTrack = map[int64][]int64{}
	s.itemsByName = map[string][]int64{}
	s.tracksByJob = map[string][]int64{}
	s.serverPolls = nil
	s.nextTrackID = 1
	s.nextItemID = 1
}

// --- config ---

func (s *Store) GetConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

// validateConfig: every selected name must exist in the catalog and be
// Tradeable, else the error names the offender. Gear rarities must be 4..8.
func validateConfig(c Config) error {
	if c.MaxSenders < 1 || c.MaxSenders > 20 {
		return fmt.Errorf("max_senders must be 1-20")
	}
	if strings.TrimSpace(c.MainReceiver) == "" {
		return fmt.Errorf("main_receiver is required")
	}
	byKind := map[string]CatalogItem{}
	for _, it := range ItemCatalog() {
		byKind[it.Kind+"|"+strings.ToLower(it.Name)] = it
	}
	check := func(kind string, names []string) error {
		for _, n := range names {
			it, ok := byKind[kind+"|"+strings.ToLower(strings.TrimSpace(n))]
			if !ok {
				return fmt.Errorf("%s %q is not in the catalog", kind, n)
			}
			if !it.Tradeable {
				return fmt.Errorf("%s %q is not tradeable (%s)", kind, n, it.Note)
			}
		}
		return nil
	}
	if err := check("char", c.UnitsToSend); err != nil {
		return err
	}
	if err := check("pet", c.PetsToSend); err != nil {
		return err
	}
	if err := check("stack", c.StacksToSend); err != nil {
		return err
	}
	for _, r := range c.GearRaritiesToSend {
		if r < 4 || r > 8 {
			return fmt.Errorf("gear rarity %d is outside 4..8 (Legendary..Divine)", r)
		}
	}
	return nil
}

func (s *Store) UpdateConfig(c Config) error {
	if err := validateConfig(c); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = c
	// Recalculate capacity of waiting batches only; doing batches are fixed.
	for _, b := range s.batches {
		if b.Status != "waiting" {
			continue
		}
		if r, ok := s.receivers[b.ReceiverUsername]; ok {
			b.Capacity = effectiveCapacity(c.MaxSenders, r.PlayerCount)
		} else {
			b.Capacity = min(DefaultBatch, c.MaxSenders)
		}
	}
	return nil
}

// --- capacity ---

// effectiveCapacity = min(10, MaxSenders, max(0, 24 - playerCount))
func effectiveCapacity(maxSenders, playerCount int) int {
	free := ServerLimit - playerCount
	if free < 0 {
		free = 0
	}
	c := min(DefaultBatch, maxSenders)
	if free < c {
		c = free
	}
	return c
}

func (s *Store) allReceivers() []string {
	out := []string{}
	if s.config.MainReceiver != "" {
		out = append(out, s.config.MainReceiver)
	}
	out = append(out, s.config.ExtraReceivers...)
	return out
}

// --- receivers / heartbeat ---

func (s *Store) ReceiverHeartbeat(username, jobID string, playerCount int) *Receiver {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.receivers[username]
	if !ok {
		r = &Receiver{Username: username, Status: "idle"}
		s.receivers[username] = r
	}
	r.JobID = jobID
	r.PlayerCount = playerCount
	r.FreeSlots = ServerLimit - playerCount
	if r.FreeSlots < 0 {
		r.FreeSlots = 0
	}
	r.LastSeen = time.Now()
	if r.Status == "offline" || r.Status == "" {
		r.Status = "idle"
	}
	// Server + poll, same data as a track would carry.
	s.servers[jobID] = &Server{JobID: jobID, CurrentPlayer: playerCount, MaxPlayer: ServerLimit, LastSeen: time.Now()}
	s.appendPoll(ServerPoll{JobID: jobID, CurrentPlayer: playerCount, TS: time.Now()})
	// Recalc waiting batches for this receiver.
	for _, b := range s.batches {
		if b.ReceiverUsername == username && b.Status == "waiting" {
			b.Capacity = effectiveCapacity(s.config.MaxSenders, playerCount)
		}
	}
	return r
}

func (s *Store) appendPoll(p ServerPoll) {
	s.serverPolls = append(s.serverPolls, p)
	if len(s.serverPolls) > MaxServerPolls {
		s.serverPolls = s.serverPolls[len(s.serverPolls)-MaxServerPolls:]
	}
}

// --- batches ---

func (s *Store) newBatch(receiver string) *Batch {
	s.nextBatch++
	id := fmt.Sprintf("b_%03d", s.nextBatch)
	capacity := min(DefaultBatch, s.config.MaxSenders)
	if r, ok := s.receivers[receiver]; ok {
		capacity = effectiveCapacity(s.config.MaxSenders, r.PlayerCount)
	}
	b := &Batch{
		ID: id, ReceiverUsername: receiver, Status: "waiting",
		Capacity: capacity, Senders: []BatchSender{}, CreatedAt: time.Now(),
	}
	s.batches[id] = b
	return b
}

// RegisterSender implements: fill oldest waiting batch with space first;
// when full, next receiver; if all full, create a 0 batch, then add.
// At most one 0-sender waiting batch per receiver holds because a 0 batch
// gets a sender immediately, so it stops being 0.
func (s *Store) RegisterSender(username string) (*Batch, *Sender, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()

	sender, ok := s.senders[username]
	if !ok {
		sender = &Sender{Username: username, Status: "queued", LastPollAt: time.Now()}
		s.senders[username] = sender
	}
	// Idempotent: already in a live batch.
	if sender.BatchID != "" {
		if b, ok := s.batches[sender.BatchID]; ok && (b.Status == "waiting" || b.Status == "doing") {
			sender.LastPollAt = time.Now()
			return b, sender, ""
		}
	}

	receivers := s.allReceivers()
	// 1. Oldest waiting batch with space, main receiver first.
	var best *Batch
	for _, recv := range receivers {
		for _, b := range s.batches {
			if b.ReceiverUsername != recv || b.Status != "waiting" {
				continue
			}
			if len(b.Senders) < b.Capacity {
				if best == nil || b.CreatedAt.Before(best.CreatedAt) {
					best = b
				}
			}
		}
		if best != nil {
			break
		}
	}
	// 2. No space anywhere: create a 0 batch for the receiver with the
	// fewest waiting senders (or no waiting batch at all).
	if best == nil {
		recv := receivers[0]
		fewest := -1
		for _, r := range receivers {
			n := 0
			hasWaiting := false
			for _, b := range s.batches {
				if b.ReceiverUsername == r && b.Status == "waiting" {
					hasWaiting = true
					n += len(b.Senders)
				}
			}
			if !hasWaiting {
				recv = r
				fewest = -1
				break
			}
			if fewest == -1 || n < fewest {
				fewest = n
				recv = r
			}
		}
		best = s.newBatch(recv)
	}

	best.Senders = append(best.Senders, BatchSender{Username: username, Status: "pending"})
	sender.BatchID = best.ID
	sender.ReceiverUsername = best.ReceiverUsername
	sender.Status = "queued"
	sender.LastPollAt = time.Now()
	if r, ok := s.receivers[best.ReceiverUsername]; ok && r.Status == "idle" {
		r.Status = "waiting"
	}
	return best, sender, ""
}

func (s *Store) StartBatch(receiver, batchID string) (*Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.batches[batchID]
	if !ok {
		return nil, fmt.Errorf("batch not found")
	}
	if b.ReceiverUsername != receiver {
		return nil, fmt.Errorf("batch belongs to another receiver")
	}
	if b.Status != "waiting" {
		return nil, fmt.Errorf("batch is %s, not waiting", b.Status)
	}
	now := time.Now()
	b.Status = "doing"
	b.StartedAt = &now
	for i := range b.Senders {
		if b.Senders[i].Status == "pending" {
			b.Senders[i].Status = "trading"
		}
	}
	if r, ok := s.receivers[receiver]; ok {
		r.Status = "doing"
		r.CurrentBatchID = &batchID
	}
	return b, nil
}

func (s *Store) finishBatchIfDoneLocked(b *Batch) {
	for _, bs := range b.Senders {
		if bs.Status != "done" && bs.Status != "disconnected" {
			return
		}
	}
	if len(b.Senders) == 0 {
		return
	}
	now := time.Now()
	b.Status = "done"
	b.CompletedAt = &now
	if r, ok := s.receivers[b.ReceiverUsername]; ok {
		r.Status = "idle"
		r.CurrentBatchID = nil
	}
}

func (s *Store) ReportSender(username, batchID, outcome string, items []string) (*Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if outcome != "traded" && outcome != "nothing_left" {
		return nil, fmt.Errorf("outcome must be traded or nothing_left")
	}
	b, ok := s.batches[batchID]
	if !ok {
		return nil, fmt.Errorf("batch not found")
	}
	for i := range b.Senders {
		if b.Senders[i].Username == username {
			b.Senders[i].Status = "done"
			b.Senders[i].Outcome = outcome
			b.Senders[i].ItemsTraded = items
		}
	}
	if snd, ok := s.senders[username]; ok {
		snd.Status = "done"
		snd.LastPollAt = time.Now()
	}
	s.finishBatchIfDoneLocked(b)
	return b, nil
}

// DisconnectSender marks the slot done so the batch is not blocked.
// The sender may register again, into a NEW batch, never the same one.
func (s *Store) DisconnectSender(username, batchID string) (*Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.batches[batchID]
	if !ok {
		return nil, fmt.Errorf("batch not found")
	}
	for i := range b.Senders {
		if b.Senders[i].Username == username {
			b.Senders[i].Status = "disconnected"
			b.Senders[i].Outcome = "disconnected"
		}
	}
	if snd, ok := s.senders[username]; ok {
		snd.Status = "disconnected"
		snd.BatchID = "" // free to re-register into a new batch
		snd.ReceiverUsername = ""
	}
	s.finishBatchIfDoneLocked(b)
	return b, nil
}

// sweepLocked marks senders that stopped polling a doing batch as disconnected.
func (s *Store) sweepLocked() {
	now := time.Now()
	for _, snd := range s.senders {
		if snd.BatchID == "" || snd.Status == "done" || snd.Status == "disconnected" {
			continue
		}
		if now.Sub(snd.LastPollAt) < MaxPollGap {
			continue
		}
		if b, ok := s.batches[snd.BatchID]; ok && b.Status == "doing" {
			for i := range b.Senders {
				if b.Senders[i].Username == snd.Username {
					b.Senders[i].Status = "disconnected"
					b.Senders[i].Outcome = "disconnected"
				}
			}
			snd.Status = "disconnected"
			snd.BatchID = ""
			snd.ReceiverUsername = ""
			s.finishBatchIfDoneLocked(b)
		}
	}
}

// --- trade manifest: what this sender should trade, from its latest track ---

func (s *Store) latestTrackLocked(username string) (*Track, []TrackItem) {
	uid, ok := s.usersByName[username]
	if !ok {
		return nil, nil
	}
	ids := s.tracksByUser[uid]
	if len(ids) == 0 {
		return nil, nil
	}
	t := s.tracks[ids[len(ids)-1]]
	items := []TrackItem{}
	for _, iid := range s.itemsByTrack[t.TrackID] {
		if it, ok := s.trackItems[iid]; ok {
			items = append(items, *it)
		}
	}
	return t, items
}

// tradeManifest matches kind+name against the selection, then applies the
// live trade rules. A selected item the sender does not own is fine —
// it just produces nothing, never an error.
func (s *Store) tradeManifest(username string) (wanted []CatalogItem, have []TrackItem) {
	cfg := s.config
	byKind := map[string]CatalogItem{}
	for _, it := range ItemCatalog() {
		byKind[it.Kind+"|"+strings.ToLower(it.Name)] = it
	}
	for _, n := range cfg.UnitsToSend {
		if it, ok := byKind["char|"+strings.ToLower(n)]; ok {
			wanted = append(wanted, it)
		}
	}
	for _, n := range cfg.PetsToSend {
		if it, ok := byKind["pet|"+strings.ToLower(n)]; ok {
			wanted = append(wanted, it)
		}
	}
	for _, n := range cfg.StacksToSend {
		if it, ok := byKind["stack|"+strings.ToLower(n)]; ok {
			wanted = append(wanted, it)
		}
	}
	for _, r := range cfg.GearRaritiesToSend {
		for _, it := range ItemCatalog() {
			if it.Kind == "gear" && it.Rarity == r {
				wanted = append(wanted, it)
			}
		}
	}

	_, items := s.latestTrackLocked(username)
	if len(items) == 0 {
		return wanted, nil
	}
	// Duplicate count per char name (TradeUI requires count >= 2 per char).
	dupes := map[string]int{}
	for _, it := range items {
		if it.Kind == "char" || it.Kind == "secret" {
			dupes[strings.ToLower(it.Item)] += it.Quantity
		}
	}
	gearWanted := map[int]bool{}
	for _, r := range cfg.GearRaritiesToSend {
		gearWanted[r] = true
	}
	selected := func(kind, name string) bool {
		var list []string
		switch kind {
		case "char", "secret":
			list = cfg.UnitsToSend
		case "pet":
			list = cfg.PetsToSend
		case "stack":
			list = cfg.StacksToSend
		default:
			return false
		}
		for _, n := range list {
			if strings.EqualFold(n, name) {
				return true
			}
		}
		return false
	}
	for _, it := range items {
		if it.Equipped || it.Locked {
			continue
		}
		if it.Meta != nil {
			if v, ok := it.Meta["smith_pending"]; ok && v == true {
				continue
			}
		}
		switch it.Kind {
		case "char", "secret":
			cat, ok := byKind["char|"+strings.ToLower(it.Item)]
			if !ok || !cat.Tradeable {
				continue // born / Mythic non-limited / unknown — game refuses
			}
			if !selected("char", it.Item) {
				continue
			}
			if dupes[strings.ToLower(it.Item)] < 2 {
				continue // TradeUI needs a duplicate
			}
		case "pet":
			cat, ok := byKind["pet|"+strings.ToLower(it.Item)]
			if !ok || !cat.Tradeable {
				continue
			}
			if !selected("pet", it.Item) {
				continue
			}
		case "gear":
			if it.Rarity < 4 || !gearWanted[it.Rarity] {
				continue
			}
		case "stack":
			if !selected("stack", it.Item) {
				continue
			}
		default:
			continue
		}
		have = append(have, it)
	}
	return wanted, have
}

// --- tracks ---

func (s *Store) getOrCreateUserLocked(username string) *User {
	if id, ok := s.usersByName[username]; ok {
		return s.users[id]
	}
	u := &User{UserID: s.nextUserID, Username: username, LastSeen: time.Now()}
	s.nextUserID++
	s.users[u.UserID] = u
	s.usersByName[username] = u.UserID
	return u
}

func (s *Store) postTrack(in TrackInput) *Track {
	s.mu.Lock()
	defer s.mu.Unlock()
	username := strings.TrimSpace(in.Username)
	if username == "" {
		return nil
	}
	u := s.getOrCreateUserLocked(username)
	if in.UserID != 0 {
		u.UserID = in.UserID
	}
	stacked := stackItems(in.Items)
	maxPlayer := in.MaxPlayer
	if maxPlayer == 0 {
		maxPlayer = ServerLimit
	}
	t := &Track{
		TrackID: s.nextTrackID, UserID: u.UserID, Username: username,
		JobID: in.JobID, CurrentPlayer: in.CurrentPlayer, MaxPlayer: maxPlayer,
		PostTS: time.Now(), ClientVersion: in.ClientVersion, Executor: in.Executor,
	}
	s.nextTrackID++
	accountTradeable := false
	blockReason := "no_pass"
	for _, it := range stacked {
		// TrackItem.Value was set to total value by stackItems.
		t.TotalItems += it.Quantity
		t.TotalValue += it.Value
		// Secret / Divine depend on kind: char 8/9, pet 5/6, gear 7/8.
		switch it.Kind {
		case "char", "secret":
			if it.Rarity == 8 {
				t.HasSecret = true
			}
			if it.Rarity == 9 {
				t.HasDivine = true
			}
		case "pet":
			if it.Rarity == 5 {
				t.HasSecret = true
			}
			if it.Rarity == 6 {
				t.HasDivine = true
			}
		case "gear":
			if it.Rarity == 7 {
				t.HasSecret = true
			}
			if it.Rarity == 8 {
				t.HasDivine = true
			}
		}
		// Per-item tradeable: rarity >= 4 for gear, char tradeable, not worn/locked/smith.
		tradeable := it.Tradeable
		if it.Equipped || it.Locked {
			tradeable = false
		}
		if it.Meta != nil {
			if v, ok := it.Meta["smith_pending"]; ok && v == true {
				tradeable = false
			}
		}
		if it.Kind == "gear" && it.Rarity < 4 {
			tradeable = false
		}
		// Catalog gate: born / Mythic non-limited chars are not tradeable,
		// whatever the client claimed.
		if it.Kind == "char" || it.Kind == "pet" {
			for _, cat := range ItemCatalog() {
				if cat.Kind == it.Kind && strings.EqualFold(cat.Name, it.Item) && !cat.Tradeable {
					tradeable = false
				}
			}
		}
		if tradeable {
			accountTradeable = true
			blockReason = ""
		}
		// Store a copy with per-unit value restored for display.
		stored := it
		if it.Quantity > 0 {
			stored.Value = it.Value / it.Quantity
		}
		stored.ID = s.nextItemID
		s.nextItemID++
		stored.TrackID = t.TrackID
		stored.Tradeable = tradeable
		s.trackItems[stored.ID] = &stored
		s.itemsByTrack[t.TrackID] = append(s.itemsByTrack[t.TrackID], stored.ID)
		s.itemsByName[strings.ToLower(stored.Item)] = append(s.itemsByName[strings.ToLower(stored.Item)], stored.ID)
	}
	t.Tradeable = accountTradeable
	u.AccountTradeable = accountTradeable
	u.TradeBlockReason = blockReason
	u.LastSeen = time.Now()
	s.tracks[t.TrackID] = t
	s.tracksByUser[u.UserID] = append(s.tracksByUser[u.UserID], t.TrackID)
	if in.JobID != "" {
		s.tracksByJob[in.JobID] = append(s.tracksByJob[in.JobID], t.TrackID)
		s.servers[in.JobID] = &Server{JobID: in.JobID, CurrentPlayer: in.CurrentPlayer, MaxPlayer: maxPlayer, LastSeen: time.Now()}
		s.appendPoll(ServerPoll{JobID: in.JobID, CurrentPlayer: in.CurrentPlayer, TS: time.Now()})
	}
	// Bound RAM: keep only the newest MaxTracksKept tracks per user.
	ids := s.tracksByUser[u.UserID]
	if len(ids) > MaxTracksKept {
		old := ids[:len(ids)-MaxTracksKept]
		s.tracksByUser[u.UserID] = ids[len(ids)-MaxTracksKept:]
		for _, oid := range old {
			for _, iid := range s.itemsByTrack[oid] {
				delete(s.trackItems, iid)
			}
			delete(s.itemsByTrack, oid)
			delete(s.tracks, oid)
		}
	}
	return t
}

// TrackstatResult is one account in the single trackstat query response.
type TrackstatResult struct {
	Username string      `json:"username"`
	Found    bool        `json:"found"`
	Track    *Track      `json:"track,omitempty"`
	Items    []TrackItem `json:"items,omitempty"`
}

// QueryTrackstat: ONE call, N usernames, only those accounts are returned.
// Nothing is fetched for accounts the frontend did not ask for.
func (s *Store) QueryTrackstat(usernames []string) []TrackstatResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	out := []TrackstatResult{}
	for _, raw := range usernames {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		t, items := s.latestTrackLocked(name)
		if t == nil {
			out = append(out, TrackstatResult{Username: name, Found: false})
			continue
		}
		out = append(out, TrackstatResult{Username: name, Found: true, Track: t, Items: items})
	}
	return out
}

func (s *Store) ListReceivers() []*Receiver {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []*Receiver{}
	for _, name := range s.allReceivers() {
		if r, ok := s.receivers[name]; ok {
			out = append(out, r)
		} else {
			out = append(out, &Receiver{Username: name, Status: "offline", FreeSlots: ServerLimit})
		}
	}
	return out
}

func (s *Store) ListBatches() []*Batch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []*Batch{}
	for _, b := range s.batches {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (s *Store) ListSenders() []*Sender {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []*Sender{}
	for _, snd := range s.senders {
		out = append(out, snd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}
