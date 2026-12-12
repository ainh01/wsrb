package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStackItems(t *testing.T) {
	in := []TrackItem{
		{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 50, Value: 120},
		{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 30, Value: 120},
		{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 19, Value: 120},
		{Item: "Wish Dragon", Kind: "pet", Rarity: 6, Quantity: 1, Value: 850},
		// Same name, different meta = different variant, must NOT stack.
		{Item: "Wish Dragon", Kind: "pet", Rarity: 6, Quantity: 2, Value: 850, Meta: map[string]any{"skin": "gold"}},
		// Same name, different rarity = different variant.
		{Item: "Wish Dragon", Kind: "pet", Rarity: 5, Quantity: 3, Value: 900},
	}
	out := stackItems(in)
	if len(out) != 4 {
		t.Fatalf("expected 4 stacked rows, got %d: %+v", len(out), out)
	}
	if out[0].Item != "Silver Assassin" || out[0].Quantity != 99 {
		t.Fatalf("Silver Assassin should stack to x99, got %+v", out[0])
	}
	if out[0].Value != 99*120 {
		t.Fatalf("Silver Assassin total value should be 11880, got %d", out[0].Value)
	}
}

func TestEffectiveCapacity(t *testing.T) {
	cases := []struct{ max, players, want int }{
		{10, 18, 6}, // 24-18 = 6 free
		{10, 0, 10}, // batch cap, not server cap
		{20, 0, 10}, // batch cap still 10 even with max 20
		{20, 20, 4}, // 24-20 = 4
		{10, 24, 0}, // full server -> 0 batch
		{10, 30, 0}, // overfull -> 0, never negative
		{5, 0, 5},   // max_senders binds
	}
	for _, c := range cases {
		if got := effectiveCapacity(c.max, c.players); got != c.want {
			t.Errorf("effectiveCapacity(%d, %d) = %d, want %d", c.max, c.players, got, c.want)
		}
	}
}

func TestUpdateConfigValidation(t *testing.T) {
	s := NewStore()
	base := s.GetConfig()
	for _, bad := range []int{0, 21, -1} {
		c := base
		c.MaxSenders = bad
		if err := s.UpdateConfig(c); err == nil {
			t.Errorf("max_senders=%d should be rejected", bad)
		}
	}
	c := base
	c.MaxSenders = 20
	if err := s.UpdateConfig(c); err != nil {
		t.Errorf("max_senders=20 should be accepted: %v", err)
	}
	c = base
	c.MainReceiver = ""
	if err := s.UpdateConfig(c); err != nil {
		t.Errorf("empty main_receiver should be accepted: %v", err)
	}
}

func TestPostTrackStacksAndDerives(t *testing.T) {
	s := NewStore()
	tr := s.postTrack(TrackInput{
		Username: "TestStack", JobID: "job-9", CurrentPlayer: 10, MaxPlayer: 24,
		Items: []TrackItem{
			{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 50, Value: 120, Tradeable: true},
			{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 49, Value: 120, Tradeable: true},
			{Item: "Wish Dragon", Kind: "pet", Rarity: 6, Quantity: 1, Value: 850, Tradeable: true},
			{Item: "Cursed Queen", Kind: "pet", Rarity: 5, Quantity: 1, Value: 2500, Tradeable: true},
		},
	})
	if tr.TotalItems != 101 {
		t.Errorf("total_items = %d, want 101", tr.TotalItems)
	}
	if !tr.HasDivine || !tr.HasSecret {
		t.Errorf("has_divine=%v has_secret=%v, want true/true", tr.HasDivine, tr.HasSecret)
	}
	if !tr.Tradeable {
		t.Errorf("track should be tradeable")
	}
	_, items := s.latestTrackLocked("TestStack")
	if len(items) != 3 {
		t.Fatalf("expected 3 stacked items, got %d", len(items))
	}
	if items[0].Quantity != 99 {
		t.Errorf("Silver Assassin should be x99, got x%d", items[0].Quantity)
	}
}

func TestQueryTrackstatOnlyRequested(t *testing.T) {
	s := NewStore() // seeds DemoFarmer01, DemoFarmer02
	res := s.QueryTrackstat([]string{"DemoFarmer01"})
	if len(res) != 1 || !res[0].Found {
		t.Fatalf("expected 1 found result, got %+v", res)
	}
	if len(res[0].Items) != 4 {
		t.Errorf("DemoFarmer01 should have 4 stacked items, got %d", len(res[0].Items))
	}
	res = s.QueryTrackstat([]string{"DemoFarmer01", "Nobody123", "DemoFarmer01"})
	if len(res) != 2 {
		t.Fatalf("repeat + unknown should give 2 results, got %d", len(res))
	}
	if res[1].Found {
		t.Errorf("Nobody123 should be found=false")
	}
	res = s.QueryTrackstat(nil)
	if len(res) != 0 {
		t.Errorf("0 usernames should give 0 results, got %d", len(res))
	}
}

func setReceivers(t *testing.T, s *Store, main string, extras ...string) {
	t.Helper()
	c := s.GetConfig()
	c.MainReceiver = main
	c.ExtraReceivers = extras
	if err := s.UpdateConfig(c); err != nil {
		t.Fatalf("set receivers: %v", err)
	}
}

func TestBatchFullThenNextReceiver(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "YoOliviaMiller66061", "ItsWilliamMiller424")
	s.ReceiverHeartbeat("YoOliviaMiller66061", "job-main", 18) // cap 6
	var first, seventh *Batch
	for i := 1; i <= 7; i++ {
		b, _, _ := s.RegisterSender("S" + string(rune('0'+i)))
		if i == 1 {
			first = b
		}
		if i == 7 {
			seventh = b
		}
	}
	if len(first.Senders) != 6 || first.Capacity != 6 {
		t.Fatalf("first batch should be 6/6, got %d/%d", len(first.Senders), first.Capacity)
	}
	if seventh.ID == first.ID {
		t.Fatalf("7th sender should go to a new batch, got same %s", first.ID)
	}
	if seventh.ReceiverUsername == first.ReceiverUsername {
		t.Fatalf("7th sender should go to the next receiver, got same %s", seventh.ReceiverUsername)
	}
}

func TestDisconnectReRegistersNewBatch(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "YoOliviaMiller66061")
	b, _, _ := s.RegisterSender("S1")
	if _, err := s.StartBatch(b.ReceiverUsername, b.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := s.DisconnectSender("S1", b.ID); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	b2, _, _ := s.RegisterSender("S1")
	if b2.ID == b.ID {
		t.Fatalf("disconnected sender re-registered into the same batch %s", b.ID)
	}
}

func TestRegisterSenderNoReceiver(t *testing.T) {
	s := NewStore() // default config has no receiver
	b, _, errStr := s.RegisterSender("S1")
	if b != nil || errStr == "" {
		t.Fatalf("register with no receiver should fail, got batch=%v err=%q", b, errStr)
	}
}

func TestResetClearsAll(t *testing.T) {
	s := NewStore() // seeds DemoFarmer01 / DemoFarmer02
	setReceivers(t, s, "YoOliviaMiller66061")
	s.ReceiverHeartbeat("YoOliviaMiller66061", "job-main", 18)
	s.RegisterSender("S1")
	if len(s.ListBatches()) == 0 {
		t.Fatalf("expected a batch before reset")
	}
	if len(s.QueryTrackstat([]string{"DemoFarmer01"})) == 0 {
		t.Fatalf("expected demo track before reset")
	}
	c := s.GetConfig()
	c.MaxSenders = 20
	if err := s.UpdateConfig(c); err != nil {
		t.Fatalf("update config: %v", err)
	}
	s.Reset()
	if got := s.GetConfig().MaxSenders; got != 10 {
		t.Errorf("config after reset: max_senders=%d, want 10", got)
	}
	if len(s.ListBatches()) != 0 || len(s.ListSenders()) != 0 {
		t.Errorf("batches/senders should be empty after reset")
	}
	res := s.QueryTrackstat([]string{"DemoFarmer01", "DemoFarmer02"})
	for _, r := range res {
		if r.Found {
			t.Errorf("%s should not be found after reset (demo seed must not come back)", r.Username)
		}
	}
}

func TestCatalog(t *testing.T) {
	items := ItemCatalog()
	byName := map[string]CatalogItem{}
	kindOrder := map[string]int{"char": 0, "pet": 1, "gear": 2, "stack": 3}
	prevKind, prevRarity, prevName := "", 0, ""
	for _, it := range items {
		if it.Kind == "" || it.Name == "" || it.Tier == "" {
			t.Fatalf("catalog item missing a field: %+v", it)
		}
		if _, dup := byName[it.Name]; dup {
			t.Errorf("repeated catalog name %q", it.Name)
		}
		byName[it.Name] = it
		// Sorted: kind order, rarity desc, name A-Z.
		if kindOrder[it.Kind] < kindOrder[prevKind] {
			t.Errorf("catalog out of kind order at %q", it.Name)
		}
		if it.Kind == prevKind {
			if it.Rarity > prevRarity {
				t.Errorf("catalog rarity not descending at %q", it.Name)
			}
			if it.Rarity == prevRarity && it.Name < prevName {
				t.Errorf("catalog name not A-Z at %q", it.Name)
			}
		}
		prevKind, prevRarity, prevName = it.Kind, it.Rarity, it.Name
	}
	check := func(name string, rarity int, tier string) {
		it, ok := byName[name]
		if !ok {
			t.Fatalf("catalog missing %q", name)
		}
		if it.Rarity != rarity || it.Tier != tier {
			t.Errorf("%s: rarity=%d tier=%s, want %d/%s", name, it.Rarity, it.Tier, rarity, tier)
		}
	}
	check("Soul King", 9, "Divine")
	check("Crimson Lioness", 8, "Secret")
	check("Absolute Despair", 8, "Secret")
	check("White Hawk", 4, "Mythic")
	check("Silver Assassin", 2, "Epic")
	check("Wish Dragon", 6, "Divine")
	check("Cursed Queen", 5, "Secret")
	check("Ten-Tails", 5, "Secret")
	check("Divine", 8, "Divine")
	check("Legendary", 4, "Legendary")
	for _, gone := range []string{"Shadow Hunter", "Phantom Knight", "Common", "Rare", "Epic"} {
		if _, ok := byName[gone]; ok && gone != "Rare" && gone != "Epic" {
			t.Errorf("catalog should not contain %q", gone)
		}
	}
	// Gear must start at Legendary (rarity 4).
	for _, it := range items {
		if it.Kind == "gear" && it.Rarity < 4 {
			t.Errorf("gear %q has rarity %d, want >= 4", it.Name, it.Rarity)
		}
	}
	// First item of each kind is the rarest of that kind.
	first := map[string]int{}
	for _, it := range items {
		if _, ok := first[it.Kind]; !ok {
			first[it.Kind] = it.Rarity
		}
	}
	if first["char"] != 9 || first["pet"] != 6 || first["gear"] != 8 || first["stack"] != 0 {
		t.Errorf("first-of-kind rarities = %+v, want char 9, pet 6, gear 8, stack 0", first)
	}
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Kind]++
	}
	if counts["char"] != 79 || counts["gear"] != 5 || counts["stack"] != 13 || counts["pet"] != 28 {
		t.Errorf("counts = %+v, want char 79, gear 5, stack 13, pet 28", counts)
	}
}

func TestDefaultConfigTicks(t *testing.T) {
	c := defaultConfig()
	if c.MainReceiver != "" || len(c.ExtraReceivers) != 0 {
		t.Errorf("default should have no receivers, got %q %v", c.MainReceiver, c.ExtraReceivers)
	}
	wantUnits := map[string]bool{"Soul King": true, "Absolute Despair": true, "Final Moon Fang": true, "Number One Hero": true, "Crimson Lioness": true}
	if len(c.UnitsToSend) != len(wantUnits) {
		t.Fatalf("default units = %v, want the 5 Divine/Secret fighters", c.UnitsToSend)
	}
	for _, n := range c.UnitsToSend {
		if !wantUnits[n] {
			t.Errorf("default units should only be Divine/Secret fighters, got %q", n)
		}
	}
	wantPets := map[string]bool{"Wish Dragon": true, "Cursed Queen": true, "Ten-Tails": true}
	if len(c.PetsToSend) != len(wantPets) {
		t.Fatalf("default pets = %v, want Wish Dragon/Cursed Queen/Ten-Tails", c.PetsToSend)
	}
	for _, n := range c.PetsToSend {
		if !wantPets[n] {
			t.Errorf("default pets should only be Divine/Secret pets, got %q", n)
		}
	}
	wantGear := map[int]bool{7: true, 8: true}
	if len(c.GearRaritiesToSend) != 2 {
		t.Fatalf("default gear = %v, want [7 8]", c.GearRaritiesToSend)
	}
	for _, r := range c.GearRaritiesToSend {
		if !wantGear[r] {
			t.Errorf("default gear should only be Secret/Divine, got %d", r)
		}
	}
	if len(c.StacksToSend) != 1 || c.StacksToSend[0] != "BEAST EGG" {
		t.Errorf("default stacks = %v, want [BEAST EGG]", c.StacksToSend)
	}
}

func TestConfigReady(t *testing.T) {
	if ConfigReady(defaultConfig()) {
		t.Errorf("default config should not be ready (no receiver)")
	}
	c := defaultConfig()
	c.MainReceiver = "Someone"
	if !ConfigReady(c) {
		t.Errorf("receiver + default ticked items should be ready")
	}
	c.UnitsToSend = []string{}
	c.PetsToSend = []string{}
	c.GearRaritiesToSend = []int{}
	c.StacksToSend = []string{}
	if ConfigReady(c) {
		t.Errorf("receiver with no items should not be ready")
	}
	c.UnitsToSend = []string{"Silver Assassin"}
	if !ConfigReady(c) {
		t.Errorf("receiver + one item should be ready")
	}
}

func TestUpdateConfigRejectsCatalog(t *testing.T) {
	s := NewStore()
	base := s.GetConfig()
	bad := []Config{
		{MainReceiver: base.MainReceiver, UnitsToSend: []string{"NotARealChar"}},
		{MainReceiver: base.MainReceiver, UnitsToSend: []string{"Shadow Hunter"}},
		{MainReceiver: base.MainReceiver, PetsToSend: []string{"Phoenix"}},
		{MainReceiver: base.MainReceiver, StacksToSend: []string{"GOLD EGG"}},
		{MainReceiver: base.MainReceiver, GearRaritiesToSend: []int{3}},
		{MainReceiver: base.MainReceiver, GearRaritiesToSend: []int{9}},
	}
	for i, c := range bad {
		if err := s.UpdateConfig(c); err == nil {
			t.Errorf("case %d should be rejected: %+v", i, c)
		}
	}
	// Forged name must name the offender.
	c := base
	c.UnitsToSend = []string{"NotARealChar"}
	if err := s.UpdateConfig(c); err == nil || err.Error() != `char "NotARealChar" is not in the catalog` {
		t.Errorf("forged name error = %v, want char \"NotARealChar\" is not in the catalog", err)
	}
	good := base
	good.UnitsToSend = []string{"Silver Assassin", "Bald Hero", "Soul King"}
	good.PetsToSend = []string{"Wish Dragon"}
	good.StacksToSend = []string{"BEAST EGG"}
	good.GearRaritiesToSend = []int{4, 7, 8}
	if err := s.UpdateConfig(good); err != nil {
		t.Errorf("legal config should be accepted: %v", err)
	}
	// Empty config is legal.
	if err := s.UpdateConfig(defaultConfig()); err != nil {
		t.Errorf("empty config should be accepted: %v", err)
	}
	// Empty strings and repeats in extra_receivers are dropped, not rejected.
	c = base
	c.ExtraReceivers = []string{"", "  ", "A", "a", "B"}
	if err := s.UpdateConfig(c); err != nil {
		t.Errorf("extras with blanks/repeats should be accepted: %v", err)
	}
	if got := s.GetConfig().ExtraReceivers; len(got) != 2 {
		t.Errorf("extras after clean = %v, want 2", got)
	}
}

func TestTradeManifest(t *testing.T) {
	s := NewStore()
	// Default config is ticked (Divine/Secret + BEAST EGG): DemoFarmer01
	// owns Wish Dragon, BEAST EGG and Divine gear, so those are in `have`.
	wanted, have := s.tradeManifest("DemoFarmer01")
	names := map[string]bool{}
	for _, it := range have {
		names[it.Item] = true
	}
	for _, want := range []string{"Wish Dragon", "BEAST EGG", "Divine"} {
		if !names[want] {
			t.Fatalf("default manifest should include %s, got %+v", want, have)
		}
	}
	// An explicit empty config: nothing wanted, nothing to trade, no error.
	empty := s.GetConfig()
	empty.UnitsToSend = []string{}
	empty.PetsToSend = []string{}
	empty.GearRaritiesToSend = []int{}
	empty.StacksToSend = []string{}
	if err := s.UpdateConfig(empty); err != nil {
		t.Fatalf("empty config: %v", err)
	}
	wanted, have = s.tradeManifest("DemoFarmer01")
	if len(wanted) != 0 || len(have) != 0 {
		t.Fatalf("empty config should give empty manifest, got wanted=%d have=%d", len(wanted), len(have))
	}
	// Select real items.
	c := s.GetConfig()
	c.UnitsToSend = []string{"Silver Assassin"}
	c.PetsToSend = []string{"Wish Dragon"}
	c.GearRaritiesToSend = []int{8}
	c.StacksToSend = []string{"BEAST EGG"}
	if err := s.UpdateConfig(c); err != nil {
		t.Fatalf("update config: %v", err)
	}
	_, have = s.tradeManifest("DemoFarmer01")
	names = map[string]bool{}
	for _, it := range have {
		names[it.Item] = true
	}
	for _, want := range []string{"Silver Assassin", "Wish Dragon", "BEAST EGG", "Divine"} {
		if !names[want] {
			t.Fatalf("manifest should include %s, got %+v", want, have)
		}
	}
	// DemoFarmer02 owns none of the selected items: empty, no error.
	_, have = s.tradeManifest("DemoFarmer02")
	if len(have) != 0 {
		t.Fatalf("unowned selection should give empty manifest, got %+v", have)
	}
	_, have = s.tradeManifest("Nobody123")
	if len(have) != 0 {
		t.Fatalf("sender with no track should have empty manifest, got %d", len(have))
	}
}

func TestParsePoolServers(t *testing.T) {
	// 60 servers, playing 60..1 in shuffled order; keep the 50 least.
	body := `{"data":[`
	for i := 60; i >= 1; i-- {
		if i < 60 {
			body += ","
		}
		body += `{"id":"job-` + string(rune('a'+i%26)) + `","playing":` + itoaTest(i) + `,"maxPlayers":24}`
	}
	body += `]}`
	servers, err := parsePoolServers([]byte(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(servers) != 50 {
		t.Fatalf("expected 50 servers, got %d", len(servers))
	}
	if servers[0].Playing != 1 || servers[49].Playing != 50 {
		t.Fatalf("first=%d last=%d, want 1/50", servers[0].Playing, servers[49].Playing)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestPoolRefreshWithTestServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"job-low","playing":2,"maxPlayers":24},{"id":"job-high","playing":20,"maxPlayers":24}]}`))
	}))
	defer srv.Close()
	old := robloxServersURL
	robloxServersURL = srv.URL
	defer func() { robloxServersURL = old }()
	s := NewStore()
	if err := s.RefreshPool(); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	servers, _, _ := s.GetPool()
	if len(servers) != 2 || servers[0].JobID != "job-low" {
		t.Fatalf("pool = %+v, want job-low first", servers)
	}
}

func setPool(t *testing.T, s *Store) {
	t.Helper()
	s.pool = []PoolServer{
		{JobID: "job-a", Playing: 3, MaxPlayers: 24},
		{JobID: "job-b", Playing: 5, MaxPlayers: 24},
		{JobID: "job-c", Playing: 20, MaxPlayers: 24},
	}
	s.poolCheckedAt = time.Now()
}

func TestDirtyAndSuggest(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1")
	setPool(t, s)
	// Main1 is on job-a with 20 players and 2 senders in its batch:
	// other = 20 - 1 - 2 = 17 >= 12 -> dirty, suggest the least-player free job.
	s.ReceiverHeartbeat("Main1", "job-a", 20)
	s.RegisterSender("S1")
	s.RegisterSender("S2")
	s.ReceiverHeartbeat("Main1", "job-a", 20)
	r := s.receivers["Main1"]
	if !r.Dirty {
		t.Fatalf("expected dirty, got %+v", r)
	}
	if r.SuggestedJobID != "job-b" {
		t.Fatalf("suggested = %q, want job-b", r.SuggestedJobID)
	}
	if r.AssignedJobID != "job-a" {
		t.Fatalf("stay-on job should not change by itself, got %q", r.AssignedJobID)
	}
	// Client hops to the suggestion: heartbeat with the new job clears it.
	s.ReceiverHeartbeat("Main1", "job-b", 5)
	r = s.receivers["Main1"]
	if r.Dirty || r.SuggestedJobID != "" || r.AssignedJobID != "job-b" {
		t.Fatalf("after hop: %+v", r)
	}
}

func TestDirtyNotWhileDoing(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1")
	setPool(t, s)
	s.ReceiverHeartbeat("Main1", "job-a", 20)
	b, _, _ := s.RegisterSender("S1")
	if _, err := s.StartBatch(b.ReceiverUsername, b.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	s.ReceiverHeartbeat("Main1", "job-a", 20)
	r := s.receivers["Main1"]
	if !r.Dirty {
		t.Fatalf("expected dirty")
	}
	if r.SuggestedJobID != "" {
		t.Fatalf("no suggestion while doing, got %q", r.SuggestedJobID)
	}
}

func TestNotDirtyBelowThreshold(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1")
	setPool(t, s)
	s.ReceiverHeartbeat("Main1", "job-a", 13)
	s.RegisterSender("S1")
	s.RegisterSender("S2")
	s.ReceiverHeartbeat("Main1", "job-a", 13)
	if r := s.receivers["Main1"]; r.Dirty {
		t.Fatalf("other = 13-1-2 = 10, should not be dirty: %+v", r)
	}
}

func TestWhoAmI(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1")
	if got := s.WhoAmI("Main1"); got.Role != "receiver" || !got.IsReceiver || got.IsSender {
		t.Fatalf("Main1 = %+v, want receiver", got)
	}
	if got := s.WhoAmI("extra1"); got.Role != "receiver" {
		t.Fatalf("extra1 (case-insensitive) = %+v, want receiver", got)
	}
	// Binary: anyone who is not a receiver is a sender, even unknown.
	if got := s.WhoAmI("Nobody"); got.Role != "sender" || !got.IsSender || got.IsReceiver {
		t.Fatalf("Nobody = %+v, want sender", got)
	}
	if _, _, errStr := s.RegisterSender("S1"); errStr != "" {
		t.Fatalf("register: %s", errStr)
	}
	if got := s.WhoAmI("S1"); got.Role != "sender" || !got.IsSender || got.Batch == nil {
		t.Fatalf("S1 = %+v, want sender with a batch", got)
	}
	// A receiver stays a receiver even if it also registers as a sender.
	if _, _, errStr := s.RegisterSender("Main1"); errStr != "" {
		t.Fatalf("register main: %s", errStr)
	}
	if got := s.WhoAmI("Main1"); got.Role != "receiver" || !got.IsReceiver || got.IsSender {
		t.Fatalf("Main1 after registering = %+v, want receiver", got)
	}
}

func TestReceiverConflictSameServer(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1")
	setPool(t, s)
	// Both receivers land in the same server, non-dirty (2 players).
	s.ReceiverHeartbeat("Main1", "job-shared", 2)
	r := s.receivers["Main1"]
	if r.Conflict || r.SuggestedJobID != "" || r.AssignedJobID != "job-shared" {
		t.Fatalf("Main1 first on the server: %+v", r)
	}
	s.ReceiverHeartbeat("Extra1", "job-shared", 2)
	r = s.receivers["Extra1"]
	if !r.Conflict {
		t.Fatalf("Extra1 on Main1's server should be in conflict, got %+v", r)
	}
	if r.SuggestedJobID == "" || r.SuggestedJobID == "job-shared" {
		t.Fatalf("Extra1 should be suggested a different free server, got %q", r.SuggestedJobID)
	}
	if r.AssignedJobID == "job-shared" {
		t.Fatalf("taken job must never be pinned, got %+v", r)
	}
	// Main1 is untouched: still on the server, no suggestion.
	if r := s.receivers["Main1"]; r.Conflict || r.SuggestedJobID != "" {
		t.Fatalf("Main1 should keep the server, got %+v", r)
	}
	// Extra1 hops to the suggestion: conflict clears, it pins there.
	suggested := s.receivers["Extra1"].SuggestedJobID
	s.ReceiverHeartbeat("Extra1", suggested, 2)
	r = s.receivers["Extra1"]
	if r.Conflict || r.SuggestedJobID != "" || r.AssignedJobID != suggested {
		t.Fatalf("after hop: %+v", r)
	}
}

func TestConflictDifferentSuggestions(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1", "Extra2")
	setPool(t, s)
	s.ReceiverHeartbeat("Main1", "job-shared", 2)
	s.ReceiverHeartbeat("Extra1", "job-shared", 2)
	s.ReceiverHeartbeat("Extra2", "job-shared", 2)
	s1 := s.receivers["Extra1"].SuggestedJobID
	s2 := s.receivers["Extra2"].SuggestedJobID
	if s1 == "" || s2 == "" || s1 == s2 {
		t.Fatalf("conflicted receivers need different free suggestions, got %q and %q", s1, s2)
	}
}

func TestConflictAlreadyPinned(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1")
	setPool(t, s)
	s.ReceiverHeartbeat("Main1", "job-shared", 2)
	// A collision that already happened before this fix: Extra1 pinned
	// to the same job. The next heartbeat must still separate them.
	s.receivers["Extra1"] = &Receiver{Username: "Extra1", Status: "idle", AssignedJobID: "job-shared"}
	s.ReceiverHeartbeat("Extra1", "job-shared", 2)
	r := s.receivers["Extra1"]
	if !r.Conflict || r.SuggestedJobID == "" || r.SuggestedJobID == "job-shared" {
		t.Fatalf("already-pinned collision should suggest a free server, got %+v", r)
	}
}

func TestConflictNotWhileDoing(t *testing.T) {
	s := NewStore()
	setReceivers(t, s, "Main1", "Extra1")
	setPool(t, s)
	s.pool = append(s.pool, PoolServer{JobID: "job-d", Playing: 7, MaxPlayers: 24})
	// Main1 at 23 players: its batch capacity is 1, so S1 fills it and
	// S2 lands on Extra1's batch.
	s.ReceiverHeartbeat("Main1", "job-a", 23)
	if _, _, errStr := s.RegisterSender("S1"); errStr != "" {
		t.Fatalf("register S1: %s", errStr)
	}
	b2, _, errStr := s.RegisterSender("S2")
	if errStr != "" {
		t.Fatalf("register S2: %s", errStr)
	}
	if b2.ReceiverUsername != "Extra1" {
		t.Fatalf("S2 should go to Extra1, got %s", b2.ReceiverUsername)
	}
	if _, err := s.StartBatch(b2.ReceiverUsername, b2.ID); err != nil {
		t.Fatalf("start extra batch: %v", err)
	}
	// Extra1 is doing and lands on Main1's server: conflict is reported,
	// but no suggestion while the batch is doing.
	s.ReceiverHeartbeat("Extra1", "job-a", 2)
	r := s.receivers["Extra1"]
	if !r.Conflict {
		t.Fatalf("expected conflict, got %+v", r)
	}
	if r.SuggestedJobID != "" {
		t.Fatalf("no suggestion while doing, got %q", r.SuggestedJobID)
	}
	// Batch finishes: the next heartbeat suggests a free server.
	if _, err := s.ReportSender("S2", b2.ID, "traded", nil); err != nil {
		t.Fatalf("report: %v", err)
	}
	s.ReceiverHeartbeat("Extra1", "job-a", 2)
	r = s.receivers["Extra1"]
	if !r.Conflict || r.SuggestedJobID == "" || r.SuggestedJobID == "job-a" {
		t.Fatalf("after batch, conflict should suggest a free server, got %+v", r)
	}
}
