package main

import "testing"

func TestStackItems(t *testing.T) {
	in := []TrackItem{
		{Item: "Hero Of Academa", Kind: "char", Rarity: 7, Quantity: 50, Value: 120},
		{Item: "Hero Of Academa", Kind: "char", Rarity: 7, Quantity: 30, Value: 120},
		{Item: "Hero Of Academa", Kind: "char", Rarity: 7, Quantity: 19, Value: 120},
		{Item: "Phoenix", Kind: "pet", Rarity: 6, Quantity: 1, Value: 850},
		// Same name, different meta = different variant, must NOT stack.
		{Item: "Phoenix", Kind: "pet", Rarity: 6, Quantity: 2, Value: 850, Meta: map[string]any{"skin": "gold"}},
		// Same name, different rarity = different variant.
		{Item: "Phoenix", Kind: "pet", Rarity: 7, Quantity: 3, Value: 900},
	}
	out := stackItems(in)
	if len(out) != 4 {
		t.Fatalf("expected 4 stacked rows, got %d: %+v", len(out), out)
	}
	if out[0].Item != "Hero Of Academa" || out[0].Quantity != 99 {
		t.Fatalf("Hero should stack to x99, got %+v", out[0])
	}
	if out[0].Value != 99*120 {
		t.Fatalf("Hero total value should be 11880, got %d", out[0].Value)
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
	if err := s.UpdateConfig(c); err == nil {
		t.Errorf("empty main_receiver should be rejected")
	}
}

func TestPostTrackStacksAndDerives(t *testing.T) {
	s := NewStore()
	tr := s.postTrack(TrackInput{
		Username: "TestStack", JobID: "job-9", CurrentPlayer: 10, MaxPlayer: 24,
		Items: []TrackItem{
			{Item: "Hero Of Academa", Kind: "char", Rarity: 7, Quantity: 50, Value: 120, Tradeable: true},
			{Item: "Hero Of Academa", Kind: "char", Rarity: 7, Quantity: 49, Value: 120, Tradeable: true},
			{Item: "Phoenix", Kind: "pet", Rarity: 6, Quantity: 1, Value: 850, Tradeable: true},
			{Item: "Soul King", Kind: "char", Rarity: 9, Quantity: 1, Value: 5000, Tradeable: true},
		},
	})
	if tr.TotalItems != 101 {
		t.Errorf("total_items = %d, want 101", tr.TotalItems)
	}
	if !tr.HasDivine || tr.HasSecret {
		t.Errorf("has_divine=%v has_secret=%v, want true/false", tr.HasDivine, tr.HasSecret)
	}
	if !tr.Tradeable {
		t.Errorf("track should be tradeable")
	}
	_, items := s.latestTrackLocked("TestStack")
	if len(items) != 3 {
		t.Fatalf("expected 3 stacked items, got %d", len(items))
	}
	if items[0].Quantity != 99 {
		t.Errorf("Hero should be x99, got x%d", items[0].Quantity)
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
		t.Fatalf("duplicate + unknown should give 2 results, got %d", len(res))
	}
	if res[1].Found {
		t.Errorf("Nobody123 should be found=false")
	}
	res = s.QueryTrackstat(nil)
	if len(res) != 0 {
		t.Errorf("0 usernames should give 0 results, got %d", len(res))
	}
}

func TestBatchFullThenNextReceiver(t *testing.T) {
	s := NewStore()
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

func TestResetClearsAll(t *testing.T) {
	s := NewStore() // seeds DemoFarmer01 / DemoFarmer02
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
	byName := map[string]CatalogItem{}
	for _, it := range ItemCatalog() {
		if _, dup := byName[it.Name]; dup {
			t.Errorf("duplicate catalog name %q", it.Name)
		}
		byName[it.Name] = it
	}
	check := func(name string, rarity int, tradeable bool) {
		it, ok := byName[name]
		if !ok {
			t.Fatalf("catalog missing %q", name)
		}
		if it.Rarity != rarity || it.Tradeable != tradeable {
			t.Errorf("%s: rarity=%d tradeable=%v, want %d/%v", name, it.Rarity, it.Tradeable, rarity, tradeable)
		}
	}
	check("Soul King", 9, false)       // born Divine — NOT tradeable
	check("Crimson Lioness", 8, false) // born Secret
	check("Shadow Hunter", 4, false)   // Mythic, not limited
	check("White Hawk", 4, true)       // Mythic, limited
	check("Silver Assassin", 2, true)
	check("Wish Dragon", 6, true)
	check("Cursed Queen", 5, true)
	check("Ten-Tails", 5, true)
	if len(ItemCatalog()) < 130 {
		t.Errorf("catalog has %d items, expected 130+", len(ItemCatalog()))
	}
}

func TestUpdateConfigRejectsCatalog(t *testing.T) {
	s := NewStore()
	base := s.GetConfig()
	bad := []Config{
		{MainReceiver: base.MainReceiver, UnitsToSend: []string{"Soul King"}},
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
	good := base
	good.UnitsToSend = []string{"Silver Assassin", "Bald Hero"}
	good.PetsToSend = []string{"Wish Dragon"}
	good.StacksToSend = []string{"BEAST EGG"}
	good.GearRaritiesToSend = []int{4, 7, 8}
	if err := s.UpdateConfig(good); err != nil {
		t.Errorf("legal config should be accepted: %v", err)
	}
}

func TestTradeManifest(t *testing.T) {
	s := NewStore()
	// Default config: gear [7,8] + BEAST EGG only.
	_, have := s.tradeManifest("DemoFarmer01")
	names := map[string]bool{}
	for _, it := range have {
		names[it.Item] = true
	}
	if !names["BEAST EGG"] || !names["Gear"] {
		t.Fatalf("default manifest should include BEAST EGG + Gear, got %+v", have)
	}
	if names["Silver Assassin"] || names["Wish Dragon"] {
		t.Fatalf("unselected items should not be in manifest, got %+v", have)
	}
	// Select real, legal items.
	c := s.GetConfig()
	c.UnitsToSend = []string{"Silver Assassin"}
	c.PetsToSend = []string{"Wish Dragon"}
	if err := s.UpdateConfig(c); err != nil {
		t.Fatalf("update config: %v", err)
	}
	_, have = s.tradeManifest("DemoFarmer01")
	names = map[string]bool{}
	for _, it := range have {
		names[it.Item] = true
	}
	if !names["Silver Assassin"] || !names["Wish Dragon"] || !names["BEAST EGG"] || !names["Gear"] {
		t.Fatalf("manifest should include Silver Assassin + Wish Dragon + BEAST EGG + Gear, got %+v", have)
	}
	// Soul King is born and can never be selected or traded.
	_, have = s.tradeManifest("DemoFarmer02")
	names = map[string]bool{}
	for _, it := range have {
		names[it.Item] = true
	}
	if names["Soul King"] {
		t.Fatalf("Soul King must never be in a manifest, got %+v", have)
	}
	// Duplicate rule: a char owned x1 is not tradeable, even if selected.
	s.postTrack(TrackInput{Username: "Solo", JobID: "job-1", Items: []TrackItem{
		{Item: "Silver Assassin", Kind: "char", Rarity: 2, Quantity: 1, Tradeable: true},
	}})
	_, have = s.tradeManifest("Solo")
	if len(have) != 0 {
		t.Fatalf("x1 char should not be in manifest (needs duplicate), got %+v", have)
	}
	// Selected but not owned: fine, produces nothing, no error.
	_, have = s.tradeManifest("Nobody123")
	if len(have) != 0 {
		t.Fatalf("sender with no track should have empty manifest, got %d", len(have))
	}
}
