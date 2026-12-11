package main

import "strconv"

// Real game catalog, copied from mygame/ReplicatedStorage — values in code,
// never fetched, never free text.
//   char rarity: 1 Rare, 2 Epic, 3 Legendary, 4 Mythic (+8 Secret, 9 Divine for born)
//   pet rarity:  1..6, 5 Secret, 6 Divine
//   gear rarity: 1 Common, 2 Rare, 3 Epic, 4 Legendary, 5 Mythic, 6 Limited, 7 Secret, 8 Divine
//   stack rarity: 0
// Trade rules baked in (see README):
//   gear: tradeable iff rarity >= 4 (Meta.TradeGearMin), not worn, no smithPending
//   char: tradeable iff rarity < 4 OR limited; born Secret/Divine chars are NOT tradeable
//   pet:  tradeable iff unequipped
//   char: also needs a duplicate (count >= 2) — enforced live in tradeManifest, not here

type CatalogItem struct {
	Kind      string `json:"kind"` // char | pet | gear | stack
	Name      string `json:"name"`
	Rarity    int    `json:"rarity"`
	Tradeable bool   `json:"tradeable"`
	Group     string `json:"group,omitempty"` // Roster 1..8, Healer, Tank, Limited, Born
	Note      string `json:"note,omitempty"`  // "born", "limited", "needs duplicate", "salvage 1500"
}

func charItem(name string, rarity int, group string) CatalogItem {
	tradeable := rarity < 4
	note := "needs duplicate"
	if group == "Limited" {
		tradeable = true
		note = "limited — needs duplicate"
	}
	if rarity == 4 && !tradeable {
		note = "Mythic, not limited — not tradeable"
	}
	return CatalogItem{Kind: "char", Name: name, Rarity: rarity, Tradeable: tradeable, Group: group, Note: note}
}

func bornItem(name string, rarity int) CatalogItem {
	return CatalogItem{Kind: "char", Name: name, Rarity: rarity, Tradeable: false, Group: "Born", Note: "born — not tradeable"}
}

func petItem(name string, rarity int) CatalogItem {
	note := "unequipped to trade"
	if rarity == 5 {
		note = "Secret — unequipped to trade"
	}
	if rarity == 6 {
		note = "Divine — unequipped to trade"
	}
	return CatalogItem{Kind: "pet", Name: name, Rarity: rarity, Tradeable: true, Group: "Pet", Note: note}
}

func stackItem(name string) CatalogItem {
	return CatalogItem{Kind: "stack", Name: name, Rarity: 0, Tradeable: true, Group: "Stack"}
}

func gearItem(name string, rarity, salvage int) CatalogItem {
	tradeable := rarity >= 4
	note := ""
	if tradeable {
		note = "salvage " + strconv.Itoa(salvage)
	} else {
		note = "salvage " + strconv.Itoa(salvage) + " — below Legendary, not tradeable"
	}
	return CatalogItem{Kind: "gear", Name: name, Rarity: rarity, Tradeable: tradeable, Group: "Gear", Note: note}
}

func ItemCatalog() []CatalogItem {
	items := []CatalogItem{}
	add := func(list ...CatalogItem) { items = append(items, list...) }

	// --- Fighters, Roster 1 ---
	add(
		charItem("Goggle Slinger", 1, "Roster 1"),
		charItem("Azure Archer", 2, "Roster 1"),
		charItem("Teal Sniper", 2, "Roster 1"),
		charItem("Scarlet Sharpshooter", 1, "Roster 1"),
		charItem("Red Gunslinger", 3, "Roster 1"),
		charItem("Golden Marksman", 1, "Roster 1"),
		charItem("Checker Gunner", 1, "Roster 1"),
		charItem("Rocket Punk", 2, "Roster 1"),
		charItem("Crimson Witch", 3, "Roster 1"),
		charItem("Frost Maiden", 2, "Roster 1"),
		charItem("Tide Witch", 1, "Roster 1"),
		charItem("Snap Flame", 3, "Roster 1"),
		charItem("Spirit Finger", 2, "Roster 1"),
		charItem("Clay Bomber", 2, "Roster 1"),
		charItem("Light Admiral", 3, "Roster 1"),
		charItem("White Wolf", 3, "Roster 1"),
	)
	// --- Roster 2 ---
	add(
		charItem("Orange Ninja", 3, "Roster 2"),
		charItem("Lightning Avenger", 3, "Roster 2"),
		charItem("Rubber Pirate", 3, "Roster 2"),
		charItem("Three-Sword Swordsman", 2, "Roster 2"),
		charItem("Spiky Martial Artist", 3, "Roster 2"),
		charItem("Proud Prince", 2, "Roster 2"),
		charItem("Orange Reaper", 2, "Roster 2"),
		charItem("Blindfold Sorcerer", 3, "Roster 2"),
		charItem("Checkered Swordsman", 1, "Roster 2"),
		charItem("Bamboo Demon Girl", 1, "Roster 2"),
		charItem("Scout Rebel", 2, "Roster 2"),
		charItem("Scout Captain", 2, "Roster 2"),
		charItem("Bald Hero", 3, "Roster 2"),
		charItem("Silver Assassin", 2, "Roster 2"),
		charItem("Masked Ninja", 2, "Roster 2"),
		charItem("Crow Ninja", 2, "Roster 2"),
		charItem("Ghost Warlord", 3, "Roster 2"),
		charItem("Sand Ninja", 1, "Roster 2"),
		charItem("Black Leg Cook", 1, "Roster 2"),
		charItem("Flame Pirate", 2, "Roster 2"),
		charItem("Surgeon Pirate", 2, "Roster 2"),
		charItem("Red-Haired Captain", 3, "Roster 2"),
		charItem("Flame Pillar", 2, "Roster 2"),
		charItem("Thunder Swordsman", 1, "Roster 2"),
		charItem("Boar Swordsman", 1, "Roster 2"),
		charItem("Butterfly Swordswoman", 1, "Roster 2"),
		charItem("Cursed King", 3, "Roster 2"),
		charItem("Pink Brawler", 1, "Roster 2"),
		charItem("Jungle Boy", 1, "Roster 2"),
		charItem("Shadow Hunter", 4, "Roster 2"),
	)
	// --- Roster 3 (healers) ---
	add(
		charItem("Cherry Blossom Medic", 2, "Healer"),
		charItem("Reverse Cursed Doctor", 1, "Healer"),
		charItem("Hairpin Healer", 3, "Healer"),
		charItem("Braided Captain", 3, "Healer"),
		charItem("Sky Dragon Slayer", 2, "Healer"),
		charItem("Silver Princess", 3, "Healer"),
		charItem("Reindeer Doctor", 2, "Healer"),
		charItem("Flower Mage", 1, "Healer"),
		charItem("Seal Mage", 2, "Healer"),
		charItem("Twilight Nun", 1, "Healer"),
		charItem("Cleaver Doctor", 2, "Healer"),
		charItem("Namekian Healer", 1, "Healer"),
		charItem("Gem Hunter Master", 2, "Healer"),
		charItem("Golden Gangstar", 3, "Healer"),
		charItem("Diamond Pompadour", 2, "Healer"),
	)
	// --- Roster 4 (tanks) ---
	add(
		charItem("Goblin Hunter", 2, "Tank"),
		charItem("Dragon Saint", 3, "Tank"),
		charItem("Shield Hero", 3, "Tank"),
		charItem("Crusader Knight", 2, "Tank"),
	)
	// --- Roster 5 ---
	add(
		charItem("White Hawk", 4, "Limited"),
		charItem("Black Swordsman", 4, "Limited"),
		charItem("Anti-Magic Swordsman", 4, "Limited"),
		charItem("Wind Spirit Mage", 4, "Limited"),
		charItem("Phantom Knight", 4, "Roster 5"),
		charItem("Lion of Pride", 4, "Roster 5"),
		charItem("Hero Hunter", 4, "Roster 5"),
	)
	// --- Roster 6 ---
	add(
		charItem("Sorcerer King", 4, "Roster 6"),
		charItem("Pure-White Devil", 4, "Roster 6"),
		charItem("True Vampire", 3, "Roster 6"),
		charItem("Arch-Devil", 3, "Roster 6"),
	)
	// --- Roster 7 ---
	add(
		charItem("Devil's Footprints", 4, "Roster 7"),
		charItem("Ashen Knight Commander", 4, "Roster 7"),
		charItem("Stone World Scientist", 3, "Roster 7"),
		charItem("Water Goddess", 3, "Roster 7"),
		charItem("Thorn Mage", 4, "Roster 7"),
		charItem("Sleigh Beggy", 3, "Roster 7"),
		charItem("Masked Flame Swordswoman", 4, "Roster 7"),
		charItem("Tempest Slime", 4, "Roster 7"),
	)
	// --- Roster 8 ---
	add(charItem("Gilded Vampire", 3, "Roster 8"))
	// --- Born (Secret / Divine) — NOT tradeable ---
	add(
		bornItem("Absolute Despair", 8),
		bornItem("Final Moon Fang", 8),
		bornItem("Number One Hero", 8),
		bornItem("Crimson Lioness", 8),
		bornItem("Soul King", 9),
	)

	// --- Pets (rarity 1..6, 5 Secret, 6 Divine) ---
	add(
		petItem("Sky Cat", 1),
		petItem("Sage Cat", 1),
		petItem("Pilot Duck", 1),
		petItem("Boss Toad", 2),
		petItem("Monkey King", 3),
		petItem("Wheel Guardian", 4),
		petItem("Cursed Queen", 5),
		petItem("Winged Cat", 1),
		petItem("Twin-Tail Cat", 1),
		petItem("Chainsaw Pup", 1),
		petItem("Snow Pup", 1),
		petItem("Ninja Hound", 1),
		petItem("Captain Pig", 2),
		petItem("Moon Cat", 2),
		petItem("Sky Bison", 3),
		petItem("Storm Wolf", 3),
		petItem("Nine-Tailed Fox", 4),
		petItem("One-Tail Tanuki", 4),
		petItem("Two-Tail Cat", 4),
		petItem("Three-Tail Turtle", 4),
		petItem("Four-Tail Ape", 4),
		petItem("Five-Tail Horse", 4),
		petItem("Six-Tail Slug", 4),
		petItem("Seven-Tail Beetle", 4),
		petItem("Eight-Tail Ox", 4),
		petItem("Nine-Tail Chakra Fox", 4),
		petItem("Ten-Tails", 5),
		petItem("Wish Dragon", 6),
	)

	// --- Stacks / eggs / vouchers ---
	add(
		stackItem("PET EGG"),
		stackItem("BEAST EGG"),
		stackItem("GUILD LOOT BAG"),
		stackItem("WORLD BOSS LOOT BAG"),
		stackItem("MYTHIC TOKEN"),
		stackItem("ELEMENTAL KEY"),
		stackItem("VIP VOUCHER"),
		stackItem("SPEED VOUCHER"),
		stackItem("BAG VOUCHER"),
		stackItem("PETBAG VOUCHER"),
		stackItem("AUTOSKIP VOUCHER"),
		stackItem("DROPS VOUCHER"),
		stackItem("INSTANTCREST VOUCHER"),
	)

	// --- Gear rarities (salvage in note) ---
	add(
		gearItem("Common", 1, 10),
		gearItem("Rare", 2, 25),
		gearItem("Epic", 3, 60),
		gearItem("Legendary", 4, 150),
		gearItem("Mythic", 5, 500),
		gearItem("Limited", 6, 500),
		gearItem("Secret", 7, 1500),
		gearItem("Divine", 8, 5000),
	)

	return items
}

func catalogByName() map[string]CatalogItem {
	m := map[string]CatalogItem{}
	for _, it := range ItemCatalog() {
		m[it.Name] = it
	}
	return m
}
