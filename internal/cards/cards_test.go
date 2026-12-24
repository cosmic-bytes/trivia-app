package cards

import (
	"math/rand"
	"sort"
	"testing"
)

func TestCatalogAndSelfBuffCatalog(t *testing.T) {
	all := Catalog()
	if len(all) != 29 {
		t.Fatalf("expected 29 cards in catalog, got %d", len(all))
	}
	self := SelfBuffCatalog()
	if len(self) != 9 {
		t.Fatalf("expected 9 self-buff cards, got %d", len(self))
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

func TestFrozenScreenEffect(t *testing.T) {
	var eff RoundEffects
	frozenCard, ok := ByID(IDFrozenScreen)
	if !ok {
		t.Fatalf("expected IDFrozenScreen in catalog")
	}

	ApplyEffect(&eff, frozenCard, "p2", "Bob")
	if !eff.FrozenScreen {
		t.Fatalf("expected FrozenScreen=true after ApplyEffect")
	}
	if !containsString(EffectIcons(eff), IconFrozenScreen) {
		t.Fatalf("expected %q in EffectIcons, got %v", IconFrozenScreen, EffectIcons(eff))
	}

	view := ToEffectsView(eff)
	if view == nil || !view.FrozenScreen || view.FrozenShakes != FrozenScreenShakesRequired {
		t.Fatalf("expected FrozenScreen=true & FrozenShakes=%d in EffectsView, got %+v", FrozenScreenShakesRequired, view)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 1 || eff.FrozenScreen {
		t.Fatalf("expected ClearDebuffs to remove FrozenScreen, got removed=%d eff=%+v", len(removed), eff)
	}
	if ToEffectsView(eff) != nil {
		t.Fatalf("expected nil EffectsView after clearing sole debuff")
	}
}

func TestQuicksandEffect(t *testing.T) {
	var eff RoundEffects
	sandCard, ok := ByID(IDQuicksand)
	if !ok {
		t.Fatalf("expected IDQuicksand in catalog")
	}

	ApplyEffect(&eff, sandCard, "p2", "Bob")
	if !eff.Quicksand {
		t.Fatalf("expected Quicksand=true after ApplyEffect")
	}
	if !containsString(EffectIcons(eff), IconQuicksand) {
		t.Fatalf("expected %q in EffectIcons, got %v", IconQuicksand, EffectIcons(eff))
	}

	view := ToEffectsView(eff)
	if view == nil || !view.Quicksand {
		t.Fatalf("expected Quicksand=true in EffectsView, got %+v", view)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 1 || eff.Quicksand {
		t.Fatalf("expected ClearDebuffs to remove Quicksand, got removed=%d eff=%+v", len(removed), eff)
	}
	if ToEffectsView(eff) != nil {
		t.Fatalf("expected nil EffectsView after clearing sole debuff")
	}
}

func TestTaxCollectorEMPAndBlitzCards(t *testing.T) {
	taxCard, ok := ByID(IDTaxCollector)
	if !ok || taxCard.TargetType != TargetAllOpponents || taxCard.Category != CategoryDebuff {
		t.Fatalf("unexpected Tax Collector card definition: ok=%v card=%+v", ok, taxCard)
	}
	empCard, ok := ByID(IDEMP)
	if !ok || empCard.TargetType != TargetAllOpponents || empCard.Category != CategoryDebuff {
		t.Fatalf("unexpected EMP card definition: ok=%v card=%+v", ok, empCard)
	}
	blitzCard, ok := ByID(IDBlitzRound)
	if !ok || blitzCard.TargetType != TargetAll || blitzCard.Category != CategoryDebuff {
		t.Fatalf("unexpected Blitz Round card definition: ok=%v card=%+v", ok, blitzCard)
	}
	slideCard, ok := ByID(IDSlideToAnswer)
	if !ok || slideCard.TargetType != TargetAll || slideCard.Category != CategoryDebuff || slideCard.Icon != IconSlideToAnswer {
		t.Fatalf("unexpected Slide to Answer card definition: ok=%v card=%+v", ok, slideCard)
	}
	moneybagsCard, ok := ByID(IDMoneybags)
	if !ok || moneybagsCard.TargetType != TargetAll || moneybagsCard.Category != CategoryBuff || moneybagsCard.Icon != IconMoneybags || MoneybagsPointsPerTap != 50 {
		t.Fatalf("unexpected Moneybags card definition: ok=%v card=%+v pts=%d", ok, moneybagsCard, MoneybagsPointsPerTap)
	}

	var eff RoundEffects
	ApplyEffect(&eff, taxCard, "p1", "Alice")
	ApplyEffect(&eff, empCard, "p1", "Alice")

	if got := EffectiveLockoutSec(eff); got != EMPLockoutSec {
		t.Fatalf("expected EffectiveLockoutSec=%v for EMP alone, got %v", EMPLockoutSec, got)
	}
	if got := EffectiveLockoutMs(eff); got != EMPLockoutDurationMs {
		t.Fatalf("expected EffectiveLockoutMs=%d for EMP alone, got %d", EMPLockoutDurationMs, got)
	}

	icons := EffectIcons(eff)
	if !containsString(icons, IconEMP) || !containsString(icons, IconTaxCollector) {
		t.Fatalf("expected EMP and Tax Collector icons in %v", icons)
	}
	view := ToEffectsView(eff)
	if view == nil || !view.EMP || view.LockoutMs != EMPLockoutDurationMs || !view.Taxed {
		t.Fatalf("unexpected EffectsView for EMP + Tax Collector: %+v", view)
	}

	// Stacking Lockout with EMP gives Lockout precedence (4s / 4000ms).
	lockCard, _ := ByID(IDLockout)
	ApplyEffect(&eff, lockCard, "p2", "Bob")
	if got := EffectiveLockoutSec(eff); got != LockoutSec {
		t.Fatalf("expected LockoutSec=%v to take precedence over EMP, got %v", LockoutSec, got)
	}
	if got := EffectiveLockoutMs(eff); got != LockoutDurationMs {
		t.Fatalf("expected LockoutDurationMs=%d to take precedence over EMP, got %d", LockoutDurationMs, got)
	}
	viewStacked := ToEffectsView(eff)
	if viewStacked == nil || !viewStacked.Lockout || !viewStacked.EMP || viewStacked.LockoutMs != LockoutDurationMs {
		t.Fatalf("unexpected stacked EffectsView: %+v", viewStacked)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 3 || eff.EMP || eff.Lockout || len(eff.TaxedBy) != 0 {
		t.Fatalf("expected ClearDebuffs to clear Tax Collector, EMP, and Lockout; removed=%d eff=%+v", len(removed), eff)
	}
	if ToEffectsView(eff) != nil {
		t.Fatalf("expected nil EffectsView after clearing all debuffs")
	}
}

func TestNightVisionAndBlackoutEffects(t *testing.T) {
	nvCard, ok := ByID(IDNightVision)
	if !ok || nvCard.TargetType != TargetAllOpponents || nvCard.Category != CategoryDebuff {
		t.Fatalf("unexpected Night Vision card definition: ok=%v card=%+v", ok, nvCard)
	}

	var eff RoundEffects
	eff.NightVision = true
	if !containsString(EffectIcons(eff), IconNightVision) {
		t.Fatalf("expected %q in EffectIcons when NightVision active, got %v", IconNightVision, EffectIcons(eff))
	}
	viewNV := ToEffectsView(eff)
	if viewNV == nil || !viewNV.NightVision || viewNV.Blackout {
		t.Fatalf("unexpected EffectsView for NightVision alone: %+v", viewNV)
	}

	ApplyEffect(&eff, nvCard, "p2", "Bob")
	if !eff.Blackout {
		t.Fatalf("expected ApplyEffect(IDNightVision) to set Blackout=true")
	}
	icons := EffectIcons(eff)
	if !containsString(icons, IconBlackout) || containsString(icons, IconNightVision) {
		t.Fatalf("expected Blackout to mask NightVision icon, got %v", icons)
	}
	viewBoth := ToEffectsView(eff)
	if viewBoth == nil || !viewBoth.NightVision || !viewBoth.Blackout {
		t.Fatalf("unexpected EffectsView with both NightVision and Blackout: %+v", viewBoth)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 1 || eff.Blackout || !eff.NightVision {
		t.Fatalf("expected ClearDebuffs to clear Blackout while preserving NightVision, removed=%d eff=%+v", len(removed), eff)
	}
	if !containsString(EffectIcons(eff), IconNightVision) {
		t.Fatalf("expected NightVision icon restored after clearing Blackout, got %v", EffectIcons(eff))
	}
}

func TestRansomwareEffectAndEncryptText(t *testing.T) {
	rwCard, ok := ByID(IDRansomware)
	if !ok || rwCard.TargetType != TargetAllOpponents || rwCard.Category != CategoryDebuff {
		t.Fatalf("unexpected Ransomware card definition: ok=%v card=%+v", ok, rwCard)
	}

	rng := rand.New(rand.NewSource(99))
	enc := EncryptText(rng, "Mr Brightside")
	if len([]rune(enc)) != len([]rune("Mr Brightside")) {
		t.Fatalf("EncryptText changed rune length: got %q", enc)
	}
	if []rune(enc)[2] != ' ' {
		t.Fatalf("EncryptText did not preserve space: got %q", enc)
	}
	if enc == "Mr Brightside" {
		t.Fatalf("EncryptText returned plaintext unchanged")
	}

	var eff RoundEffects
	ApplyEffect(&eff, rwCard, "p1", "Alice")
	// Applying a second Ransomware keeps the first attacker (no double billing).
	ApplyEffect(&eff, rwCard, "p3", "Carol")
	if eff.RansomwareBy != "p1" || eff.RansomwareFrom != "Alice" {
		t.Fatalf("expected first attacker kept, got by=%q from=%q", eff.RansomwareBy, eff.RansomwareFrom)
	}

	choices := []string{"Alpha", "Beta", "Gamma", "Delta"}
	eff = ResolveForRound(eff, choices, 0, rng)
	if len(eff.EncryptedChoices) != 4 || len(eff.DisplayOrder) != 4 {
		t.Fatalf("expected EncryptedChoices and DisplayOrder populated, got %+v", eff)
	}
	if !containsString(EffectIcons(eff), IconRansomware) {
		t.Fatalf("expected Ransomware icon before paying, got %v", EffectIcons(eff))
	}
	viewBefore := ToEffectsView(eff)
	if viewBefore == nil || !viewBefore.Ransomware || viewBefore.RansomPaid || !viewBefore.HideLetters || len(viewBefore.DisplayOrder) != 4 || viewBefore.RansomCost != RansomwareCost {
		t.Fatalf("unexpected EffectsView before ransom paid: %+v", viewBefore)
	}

	// Paying ransom decrypts and restores canonical DisplayOrder + letters when Scramble is not active.
	eff.RansomPaid = true
	if containsString(EffectIcons(eff), IconRansomware) {
		t.Fatalf("expected Ransomware icon removed after paying, got %v", EffectIcons(eff))
	}
	viewAfter := ToEffectsView(eff)
	if viewAfter == nil || viewAfter.Ransomware || !viewAfter.RansomPaid || viewAfter.HideLetters || len(viewAfter.DisplayOrder) != 0 {
		t.Fatalf("unexpected EffectsView after ransom paid: %+v", viewAfter)
	}

	// When Scramble is also active, HideLetters and DisplayOrder remain active after paying ransom.
	eff.Scramble = true
	eff.HideLetters = true
	viewWithScramble := ToEffectsView(eff)
	if viewWithScramble == nil || !viewWithScramble.HideLetters || len(viewWithScramble.DisplayOrder) != 4 {
		t.Fatalf("expected Scramble HideLetters/DisplayOrder preserved after paying ransom: %+v", viewWithScramble)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 2 || eff.RansomwareBy != "" || eff.RansomPaid || len(eff.EncryptedChoices) != 0 {
		t.Fatalf("expected ClearDebuffs to clear Ransomware fields, removed=%d eff=%+v", len(removed), eff)
	}
}

func TestDDoSSpywareAndBruteForceEffects(t *testing.T) {
	bfCard, ok := ByID(IDBruteForce)
	if !ok || bfCard.TargetType != TargetSelf || bfCard.Category != CategoryBuff {
		t.Fatalf("unexpected Brute Force definition: ok=%v card=%+v", ok, bfCard)
	}
	spyCard, ok := ByID(IDSpyware)
	if !ok || spyCard.TargetType != TargetOpponent || spyCard.Category != CategoryBuff {
		t.Fatalf("unexpected Spyware definition: ok=%v card=%+v", ok, spyCard)
	}
	ddosCard, ok := ByID(IDDDoS)
	if !ok || ddosCard.TargetType != TargetOpponent || ddosCard.Category != CategoryDebuff {
		t.Fatalf("unexpected DDoS definition: ok=%v card=%+v", ok, ddosCard)
	}
	r2Card, _ := ByID(IDRemoveTwo)

	var eff RoundEffects
	ApplyEffect(&eff, bfCard, "p1", "Alice")
	ApplyEffect(&eff, r2Card, "p1", "Alice")
	ApplySpyware(&eff, spyCard, "p1", "Alice", "p2", "Bob")
	ApplyEffect(&eff, ddosCard, "p3", "Carol")

	rng := rand.New(rand.NewSource(77))
	choices := []string{"Opt A", "Opt B", "Opt C", "Opt D"}
	eff = ResolveForRound(eff, choices, 1, rng)

	if len(eff.EliminatedIndices) != 2 {
		t.Fatalf("expected 2 eliminated indices from 50/50, got %v", eff.EliminatedIndices)
	}
	if len(eff.BruteForceOrder) != 1 {
		t.Fatalf("expected 1 remaining wrong index for Brute Force after 50/50, got %v", eff.BruteForceOrder)
	}
	bfIdx := eff.BruteForceOrder[0]
	if bfIdx == 1 || HasEliminatedChoice(eff, bfIdx) {
		t.Fatalf("Brute Force index %d must not be correct (1) or already eliminated (%v)", bfIdx, eff.EliminatedIndices)
	}

	icons := EffectIcons(eff)
	for _, want := range []string{IconBruteForce, IconSpyware, IconDDoS} {
		if !containsString(icons, want) {
			t.Fatalf("expected icon %q in EffectIcons %v", want, icons)
		}
	}

	view := ToEffectsView(eff)
	if view == nil || !view.BruteForce || view.BruteForceMs != BruteForceIntervalMs || len(view.BruteForceOrder) != 1 || view.SpywareTargetName != "Bob" || !view.DDoS || view.DDoSPopups != DDoSPopupCount {
		t.Fatalf("unexpected EffectsView: %+v", view)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 1 || eff.DDoS {
		t.Fatalf("expected ClearDebuffs to remove only DDoS, removed=%d eff=%+v", len(removed), eff)
	}
	if !eff.BruteForce || eff.SpywareTargetID != "p2" {
		t.Fatalf("expected BruteForce and Spyware buffs preserved after ClearDebuffs, got %+v", eff)
	}
}

func TestTurkeyCardEffect(t *testing.T) {
	turkeyCard, ok := ByID(IDTurkey)
	if !ok || turkeyCard.TargetType != TargetSelf || turkeyCard.Category != CategoryBuff || turkeyCard.Icon != IconTurkey {
		t.Fatalf("unexpected Turkey card definition: ok=%v card=%+v", ok, turkeyCard)
	}

	var eff RoundEffects
	ApplyEffect(&eff, turkeyCard, "p1", "Alice")
	if !eff.Turkey {
		t.Fatalf("expected Turkey=true after ApplyEffect")
	}
	if !containsString(EffectIcons(eff), IconTurkey) {
		t.Fatalf("expected %q in EffectIcons, got %v", IconTurkey, EffectIcons(eff))
	}

	view := ToEffectsView(eff)
	if view == nil || !view.Turkey {
		t.Fatalf("expected Turkey=true in EffectsView, got %+v", view)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 0 || !eff.Turkey {
		t.Fatalf("expected ClearDebuffs to preserve Turkey buff, removed=%d eff=%+v", len(removed), eff)
	}
}

func TestBombEffect(t *testing.T) {
	bombCard, ok := ByID(IDBomb)
	if !ok || bombCard.TargetType != TargetOpponent || bombCard.Category != CategoryDebuff || bombCard.Icon != IconBomb {
		t.Fatalf("unexpected Bomb card definition: ok=%v card=%+v", ok, bombCard)
	}

	var eff RoundEffects
	ApplyEffect(&eff, bombCard, "p2", "Bob")
	if !eff.Bomb {
		t.Fatalf("expected Bomb=true after ApplyEffect")
	}
	if !containsString(EffectIcons(eff), IconBomb) {
		t.Fatalf("expected %q in EffectIcons, got %v", IconBomb, EffectIcons(eff))
	}

	view := ToEffectsView(eff)
	if view == nil || !view.Bomb || view.BombMs != BombFuseMs {
		t.Fatalf("expected Bomb=true & BombMs=%d in EffectsView, got %+v", BombFuseMs, view)
	}

	removed := ClearDebuffs(&eff)
	if len(removed) != 1 || eff.Bomb {
		t.Fatalf("expected ClearDebuffs to remove Bomb, got removed=%d eff=%+v", len(removed), eff)
	}
	if ToEffectsView(eff) != nil {
		t.Fatalf("expected nil EffectsView after clearing sole debuff")
	}
}
