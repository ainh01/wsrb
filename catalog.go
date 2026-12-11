package main

import "sort"

// Real game catalog, copied from mygame/ReplicatedStorage — values in code,
// never fetched, never free text. Every item in here is sendable.
//   char rarity: 1 Rare, 2 Epic, 3 Legendary, 4 Mythic (limited only)
//   pet rarity:  1 Rare, 2 Epic, 3 Legendary, 4 Mythic, 5 Secret, 6 Divine
//   gear rarity: 4 Legendary, 5 Mythic, 6 Limited, 7 Secret, 8 Divine
//   stack rarity: 0, tier "Item"

type CatalogItem struct {
	Kind   string `json:"kind"` // char | pet | gear | stack
	Name   string `json:"name"`
	Rarity int    `json:"rarity"`
	Tier   string `json:"tier"` // Divine | Secret | Mythic | Limited | Legendary | Epic | Rare | Item
}

func charItem(name string, rarity int) CatalogItem {
	tier := map[int]string{1: "Rare", 2: "Epic", 3: "Legendary", 4: "Mythic", 8: "Secret", 9: "Divine"}[rarity]
	return CatalogItem{Kind: "char", Name: name, Rarity: rarity, Tier: tier}
}

func petItem(name string, rarity int) CatalogItem {
	tier := map[int]string{1: "Rare", 2: "Epic", 3: "Legendary", 4: "Mythic", 5: "Secret", 6: "Divine"}[rarity]
	return CatalogItem{Kind: "pet", Name: name, Rarity: rarity, Tier: tier}
}

func stackItem(name string) CatalogItem {
	return CatalogItem{Kind: "stack", Name: name, Rarity: 0, Tier: "Item"}
}

func gearItem(name string, rarity int) CatalogItem {
	tier := map[int]string{4: "Legendary", 5: "Mythic", 6: "Limited", 7: "Secret", 8: "Divine"}[rarity]
	return CatalogItem{Kind: "gear", Name: name, Rarity: rarity, Tier: tier}
}

// ItemCatalog returns the picker data sorted: kind char, pet, gear, stack,
// then rarity descending (rarest first), then name A-Z.
func ItemCatalog() []CatalogItem {
	items := []CatalogItem{}
	add := func(list ...CatalogItem) { items = append(items, list...) }

	add(
		charItem("Goggle Slinger", 1),
		charItem("Azure Archer", 2),
		charItem("Teal Sniper", 2),
		charItem("Scarlet Sharpshooter", 1),
		charItem("Red Gunslinger", 3),
		charItem("Golden Marksman", 1),
		charItem("Checker Gunner", 1),
		charItem("Rocket Punk", 2),
		charItem("Crimson Witch", 3),
		charItem("Frost Maiden", 2),
		charItem("Tide Witch", 1),
		charItem("Snap Flame", 3),
		charItem("Spirit Finger", 2),
		charItem("Clay Bomber", 2),
		charItem("Light Admiral", 3),
		charItem("White Wolf", 3),
		charItem("Orange Ninja", 3),
		charItem("Lightning Avenger", 3),
		charItem("Rubber Pirate", 3),
		charItem("Three-Sword Swordsman", 2),
		charItem("Spiky Martial Artist", 3),
		charItem("Proud Prince", 2),
		charItem("Orange Reaper", 2),
		charItem("Blindfold Sorcerer", 3),
		charItem("Checkered Swordsman", 1),
		charItem("Bamboo Demon Girl", 1),
		charItem("Scout Rebel", 2),
		charItem("Scout Captain", 2),
		charItem("Bald Hero", 3),
		charItem("Silver Assassin", 2),
		charItem("Masked Ninja", 2),
		charItem("Crow Ninja", 2),
		charItem("Ghost Warlord", 3),
		charItem("Sand Ninja", 1),
		charItem("Black Leg Cook", 1),
		charItem("Flame Pirate", 2),
		charItem("Surgeon Pirate", 2),
		charItem("Red-Haired Captain", 3),
		charItem("Flame Pillar", 2),
		charItem("Thunder Swordsman", 1),
		charItem("Boar Swordsman", 1),
		charItem("Butterfly Swordswoman", 1),
		charItem("Cursed King", 3),
		charItem("Pink Brawler", 1),
		charItem("Jungle Boy", 1),
		charItem("Cherry Blossom Medic", 2),
		charItem("Reverse Cursed Doctor", 1),
		charItem("Hairpin Healer", 3),
		charItem("Braided Captain", 3),
		charItem("Sky Dragon Slayer", 2),
		charItem("Silver Princess", 3),
		charItem("Reindeer Doctor", 2),
		charItem("Flower Mage", 1),
		charItem("Seal Mage", 2),
		charItem("Twilight Nun", 1),
		charItem("Cleaver Doctor", 2),
		charItem("Namekian Healer", 1),
		charItem("Gem Hunter Master", 2),
		charItem("Golden Gangstar", 3),
		charItem("Diamond Pompadour", 2),
		charItem("Goblin Hunter", 2),
		charItem("Dragon Saint", 3),
		charItem("Shield Hero", 3),
		charItem("Crusader Knight", 2),
		charItem("White Hawk", 4),
		charItem("Black Swordsman", 4),
		charItem("Anti-Magic Swordsman", 4),
		charItem("Wind Spirit Mage", 4),
		charItem("True Vampire", 3),
		charItem("Arch-Devil", 3),
		charItem("Stone World Scientist", 3),
		charItem("Water Goddess", 3),
		charItem("Sleigh Beggy", 3),
		charItem("Gilded Vampire", 3),
		charItem("Absolute Despair", 8),
		charItem("Final Moon Fang", 8),
		charItem("Number One Hero", 8),
		charItem("Crimson Lioness", 8),
		charItem("Soul King", 9),
	)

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

	add(
		gearItem("Legendary", 4),
		gearItem("Mythic", 5),
		gearItem("Limited", 6),
		gearItem("Secret", 7),
		gearItem("Divine", 8),
	)

	kindOrder := map[string]int{"char": 0, "pet": 1, "gear": 2, "stack": 3}
	sort.Slice(items, func(i, j int) bool {
		if kindOrder[items[i].Kind] != kindOrder[items[j].Kind] {
			return kindOrder[items[i].Kind] < kindOrder[items[j].Kind]
		}
		if items[i].Rarity != items[j].Rarity {
			return items[i].Rarity > items[j].Rarity
		}
		return items[i].Name < items[j].Name
	})
	return items
}

func catalogByName() map[string]CatalogItem {
	m := map[string]CatalogItem{}
	for _, it := range ItemCatalog() {
		m[it.Name] = it
	}
	return m
}

func catalogContains(kind, name string) bool {
	for _, it := range ItemCatalog() {
		if it.Kind == kind && it.Name == name {
			return true
		}
	}
	return false
}
