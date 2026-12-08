package cards

import (
	"math/rand"
	"sort"
	"testing"
)

func TestCatalogAndSelfBuffCatalog(t *testing.T) {
	all := Catalog()
	if len(all) != 15 {
		t.Fatalf("expected 15 cards in catalog, got %d", len(all))
	}
	self := SelfBuffCatalog()
	if len(self) != 7 {
		t.Fatalf("expected 7 self-buff cards, got %d", len(self))
	}
	for _, c := range self {
		if c.TargetType != TargetSelf {
			t.Fatalf("SelfBuffCatalog returned non-self card: %+v", c)
		}
	}
	for _, c := range all {
		got, ok := ByID(c.ID)
		if !ok || got.ID != c.ID {
			t.Fatalf("ByID(%q) failed: ok=%v got=%+v", c.ID, ok, got)
		}
	}
	if _, ok := ByID("nonexistent_card"); ok {
		t.Fatalf("expected ByID to return false for unknown card")
	}
}

func TestScrambleText(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	inputs := []string{
		"Mr. Brightside",
		"Somebody Told Me",
		"1979",
		"A-B-C",
		"Bohemian Rhapsody!",
	}
	for _, in := range inputs {
		got := ScrambleText(rng, in)
		if len([]rune(got)) != len([]rune(in)) {
			t.Fatalf("ScrambleText(%q) changed rune length: got %q", in, got)
		}
		// Punctuation and spaces must stay in exact positions.
		inRunes := []rune(in)
		gotRunes := []rune(got)
		for i, r := range inRunes {
			if (r == ' ' || r == '.' || r == '-' || r == '!' || (r >= '0' && r <= '9')) && gotRunes[i] != r {
				t.Fatalf("ScrambleText(%q) moved non-letter at %d: got %q", in, i, got)
			}
		}
		if in == "Mr. Brightside" && got == in {
			t.Fatalf("expected multi-letter phrase %q to change when scrambled", in)
		}
		// Letters sorted must match original letters.
		sortRunes := func(s string) string {
			rs := []rune(s)
			sort.Slice(rs, func(i, j int) bool { return rs[i] < rs[j] })
			return string(rs)
		}
		if sortRunes(got) != sortRunes(in) {
			t.Fatalf("ScrambleText(%q) lost/changed characters: got %q", in, got)
		}
	}
}

func TestRandomDerangement(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	if got := RandomDerangement(rng, 0); got != nil {
		t.Fatalf("expected nil for n=0, got %v", got)
	}
	if got := RandomDerangement(rng, 1); len(got) != 1 || got[0] != 0 {
		t.Fatalf("expected [0] for n=1, got %v", got)
	}
	for i := 0; i < 20; i++ {
		perm := RandomDerangement(rng, 4)
		if len(perm) != 4 {
			t.Fatalf("expected len 4, got %v", perm)
		}
		identity := true
		seen := map[int]bool{}
		for idx, v := range perm {
			seen[v] = true
			if v != idx {
				identity = false
			}
		}
		if len(seen) != 4 {
			t.Fatalf("expected all 4 indices in permutation, got %v", perm)
		}
		if identity {
			t.Fatalf("expected non-identity derangement, got %v", perm)
		}
	}
}

func TestComputeAndApplyScoreMultiplier(t *testing.T) {
	if got := ComputeMultiplier(1, 2); got != 0.5 {
		t.Fatalf("ComputeMultiplier(1, 2) = %v, want 0.5", got)
	}
	if got := ApplyScoreMultiplier(0, 2.0); got != 0 {
		t.Fatalf("expected 0 for basePoints=0, got %d", got)
	}
	if got := ApplyScoreMultiplier(500, 1.0); got != 500 {
		t.Fatalf("expected 500 for multiplier=1.0, got %d", got)
	}
	if got := ApplyScoreMultiplier(1, 0.25); got != 1 {
		t.Fatalf("expected minimum 1 point for positive scaled score, got %d", got)
	}
	if got := ApplyScoreMultiplier(800, 0.5); got != 400 {
		t.Fatalf("expected 400, got %d", got)
	}
}

func TestApplyEffectResolveAndViews(t *testing.T) {
	var eff RoundEffects
	if ToEffectsView(eff) != nil {
		t.Fatalf("expected nil EffectsView for empty RoundEffects")
	}

	ApplyEffect(&eff, Card{ID: IDDoublePoints, Name: "Double Points", Icon: IconDoublePoints, Category: CategoryBuff}, "p1", "Alice")
	ApplyEffect(&eff, Card{ID: IDRemoveTwo, Name: "50/50 Cut", Icon: IconRemoveTwo, Category: CategoryBuff}, "p1", "Alice")
	ApplyEffect(&eff, Card{ID: IDHalfPoints, Name: "Half Points", Icon: IconHalfPoints, Category: CategoryDebuff}, "p2", "Bob")
	ApplyEffect(&eff, Card{ID: IDScramble, Name: "Word Scramble", Icon: IconScramble, Category: CategoryDebuff}, "p2", "Bob")
	ApplyEffect(&eff, Card{ID: IDButtonShuffle, Name: "Button Chaos", Icon: IconButtonShuffle, Category: CategoryDebuff}, "p3", "Carol")

	if eff.Multiplier != 1.0 {
		t.Fatalf("expected 2 * 0.5 = 1.0 multiplier, got %v", eff.Multiplier)
	}
	if len(eff.Sources) != 5 {
		t.Fatalf("expected 5 effect sources, got %d", len(eff.Sources))
	}

	icons := EffectIcons(eff)
	if len(icons) != 5 {
		t.Fatalf("expected 5 icons, got %v", icons)
	}

	rng := rand.New(rand.NewSource(42))
	choices := []string{"Alpha Song", "Beta Tune", "Gamma Track", "Delta Beat"}
	resolved := ResolveForRound(eff, choices, 1, rng)

	if len(resolved.EliminatedIndices) != 2 {
		t.Fatalf("expected 2 eliminated indices, got %v", resolved.EliminatedIndices)
	}
	if HasEliminatedChoice(resolved, 1) {
		t.Fatalf("correct index 1 must never be eliminated: %v", resolved.EliminatedIndices)
	}
	if !HasEliminatedChoice(resolved, resolved.EliminatedIndices[0]) {
		t.Fatalf("HasEliminatedChoice failed for %d", resolved.EliminatedIndices[0])
	}
	if !resolved.HideLetters || len(resolved.ScrambledChoices) != 4 || len(resolved.DisplayOrder) != 4 {
		t.Fatalf("expected scramble fields populated, got %+v", resolved)
	}

	view := ToEffectsView(resolved)
	if view == nil || view.ButtonShuffleMs != ButtonShuffleIntervalMs || len(view.Sources) != 5 {
		t.Fatalf("unexpected EffectsView: %+v", view)
	}
}

func TestNewCardsEffectsClearDebuffsAndScoringElapsed(t *testing.T) {
	var eff RoundEffects
	shieldCard, _ := ByID(IDShield)
	freezeCard, _ := ByID(IDTimeFreeze)
	reflectCard, _ := ByID(IDReflect)
	lockoutCard, _ := ByID(IDLockout)
	upsideCard, _ := ByID(IDUpsideDown)
	halfCard, _ := ByID(IDHalfPoints)
	dblCard, _ := ByID(IDDoublePoints)

	ApplyEffect(&eff, dblCard, "p1", "Alice")
	ApplyEffect(&eff, halfCard, "p2", "Bob")
	ApplyEffect(&eff, lockoutCard, "p2", "Bob")
	ApplyEffect(&eff, upsideCard, "p3", "Carol")
	ApplyEffect(&eff, freezeCard, "p1", "Alice")
	ApplyEffect(&eff, reflectCard, "p1", "Alice")

	// Un-triggered Reverse must be hidden from PublicIncomingEffectIcons, but visible in EffectIcons.
	if got := PublicIncomingEffectIcons(eff); containsString(got, IconReflect) {
		t.Fatalf("expected PublicIncomingEffectIcons to hide un-triggered Reflect, got %v", got)
	}
	if got := EffectIcons(eff); !containsString(got, IconReflect) {
		t.Fatalf("expected EffectIcons to include Reflect, got %v", got)
	}
	eff.ReflectRevealed = true
	if got := PublicIncomingEffectIcons(eff); !containsString(got, IconReflect) {
		t.Fatalf("expected PublicIncomingEffectIcons to show revealed Reflect, got %v", got)
	}

	view := ToEffectsView(eff)
	if view == nil || !view.TimeFreeze || view.TimeFreezeMs != TimeFreezeMs || !view.Reflect || !view.Lockout || view.LockoutMs != LockoutDurationMs || !view.UpsideDown {
		t.Fatalf("expected new card fields in EffectsView, got %+v", view)
	}

	// EffectiveScoringElapsed with TimeFreeze
	if got := EffectiveScoringElapsed(3.5, eff); got != 0 {
		t.Fatalf("expected 0s effective elapsed inside 5s freeze, got %v", got)
	}
	if got := EffectiveScoringElapsed(7.5, eff); got != 2.5 {
		t.Fatalf("expected 2.5s effective elapsed at 7.5s, got %v", got)
	}
	if got := EffectiveScoringElapsed(3.5, RoundEffects{}); got != 3.5 {
		t.Fatalf("expected unchanged elapsed without TimeFreeze, got %v", got)
	}

	// ClearDebuffs strips debuffs & recomputes multiplier while keeping buffs.
	removed := ClearDebuffs(&eff)
	if len(removed) != 3 {
		t.Fatalf("expected 3 removed debuffs, got %d (%+v)", len(removed), removed)
	}
	if eff.HalfCount != 0 || eff.Lockout || eff.UpsideDown || eff.Multiplier != 2.0 {
		t.Fatalf("expected debuffs cleared and multiplier restored to 2.0, got %+v", eff)
	}
	if !eff.TimeFreeze || !eff.Reflect || eff.DoubleCount != 1 {
		t.Fatalf("expected buffs preserved after ClearDebuffs, got %+v", eff)
	}

	ApplyEffect(&eff, shieldCard, "p1", "Alice")
	viewAfter := ToEffectsView(eff)
	if viewAfter == nil || !viewAfter.Shield {
		t.Fatalf("expected Shield in EffectsView, got %+v", viewAfter)
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func TestSecondChanceHighRollerPiggybackStickyAndPickpocketEffects(t *testing.T) {
	var eff RoundEffects
	dblCard, _ := ByID(IDDoublePoints)
	halfCard, _ := ByID(IDHalfPoints)
	hrCard, _ := ByID(IDHighRoller)
	scCard, _ := ByID(IDSecondChance)
	pbCard, _ := ByID(IDPiggyback)
	stCard, _ := ByID(IDStickyButtons)
	ppCard, _ := ByID(IDPickpocket)

	ApplyEffect(&eff, dblCard, "p1", "Alice")
	ApplyEffect(&eff, halfCard, "p2", "Bob")
	ApplyEffect(&eff, hrCard, "p1", "Alice")
	// 2 * 0.5 * 3 = 3.0
	if got := ComputeRoundMultiplier(eff); got != 3.0 || eff.Multiplier != 3.0 {
		t.Fatalf("expected ComputeRoundMultiplier=3.0, got %v (eff.Multiplier=%v)", got, eff.Multiplier)
	}

	ApplyEffect(&eff, scCard, "p1", "Alice")
	ApplyPiggyback(&eff, pbCard, "p1", "Alice", "p2", "Bob")
	ApplyEffect(&eff, stCard, "p2", "Bob")
	ApplyEffect(&eff, ppCard, "p3", "Carol")

	eff.WrongAttempts = []int{2}
	if !HasWrongAttempt(eff, 2) || HasWrongAttempt(eff, 1) {
		t.Fatalf("HasWrongAttempt mismatch for WrongAttempts=%v", eff.WrongAttempts)
	}

	icons := EffectIcons(eff)
	for _, want := range []string{IconSecondChance, IconHighRoller, IconPiggyback, IconStickyButtons, IconPickpocket} {
		if !containsString(icons, want) {
			t.Fatalf("expected icon %q in EffectIcons %v", want, icons)
		}
	}

	view := ToEffectsView(eff)
	if view == nil ||
		!view.SecondChance ||
		!view.HighRoller ||
		view.HighRollerPenalty != HighRollerPenalty ||
		view.PiggybackTargetName != "Bob" ||
		!view.StickyButtons ||
		view.StickyTaps != StickyTapsRequired ||
		!view.Pickpocketed ||
		len(view.WrongAttempts) != 1 ||
		view.WrongAttempts[0] != 2 {
		t.Fatalf("unexpected EffectsView for new cards: %+v", view)
	}

	// ClearDebuffs clears StickyButtons and PickpocketBy, keeps buffs and restores 2*3 = 6.0 multiplier.
	removed := ClearDebuffs(&eff)
	if len(removed) != 3 {
		t.Fatalf("expected 3 removed debuffs (HalfPoints, StickyButtons, Pickpocket), got %d", len(removed))
	}
	if eff.StickyButtons || len(eff.PickpocketBy) != 0 || eff.HalfCount != 0 || eff.Multiplier != 6.0 {
		t.Fatalf("expected debuffs cleared and multiplier=6.0, got %+v", eff)
	}
	if !eff.SecondChance || !eff.HighRoller || eff.PiggybackTargetID != "p2" {
		t.Fatalf("expected buffs preserved after ClearDebuffs, got %+v", eff)
	}
}
