package cards

import (
	"math"
	"math/rand"
	"sort"
	"unicode"
)

// PlayerRef identifies a player involved in a card effect (e.g., Pickpocket thief).
type PlayerRef struct {
	PlayerID   string `json:"player_id"`
	PlayerName string `json:"player_name"`
}

// RoundEffects stores queued or active card modifiers for a player's round.
type RoundEffects struct {
	DoubleCount         int
	HalfCount           int
	Multiplier          float64
	RemoveTwo           bool
	Shield              bool
	TimeFreeze          bool
	Reflect             bool
	ReflectRevealed     bool
	SecondChance        bool
	SecondChanceUsed    bool
	WrongAttempts       []int
	HighRoller          bool
	PiggybackTargetID   string
	PiggybackTargetName string
	Scramble            bool
	ButtonShuffle       bool
	Lockout             bool
	EMP                 bool
	UpsideDown          bool
	StickyButtons       bool
	FrozenScreen        bool
	Quicksand           bool
	PickpocketBy        []PlayerRef
	TaxedBy             []PlayerRef
	NightVision         bool
	Blackout            bool
	RansomwareBy        string
	RansomwareFrom      string
	RansomPaid          bool
	EncryptedChoices    []string
	BruteForce          bool
	BruteForceOrder     []int
	SpywareTargetID     string
	SpywareTargetName   string
	DDoS                bool
	Turkey              bool
	Bomb                bool
	EliminatedIndices   []int
	ScrambledChoices    []string
	DisplayOrder        []int
	HideLetters         bool
	Sources             []EffectSource
}

// EffectsView is the JSON-safe projection of RoundEffects sent to a player.
type EffectsView struct {
	Multiplier          float64        `json:"multiplier"`
	DoubleCount         int            `json:"double_count,omitempty"`
	HalfCount           int            `json:"half_count,omitempty"`
	RemoveTwo           bool           `json:"remove_two,omitempty"`
	Shield              bool           `json:"shield,omitempty"`
	TimeFreeze          bool           `json:"time_freeze,omitempty"`
	TimeFreezeMs        int            `json:"time_freeze_ms,omitempty"`
	Reflect             bool           `json:"reflect,omitempty"`
	SecondChance        bool           `json:"second_chance,omitempty"`
	SecondChanceUsed    bool           `json:"second_chance_used,omitempty"`
	WrongAttempts       []int          `json:"wrong_attempts,omitempty"`
	HighRoller          bool           `json:"high_roller,omitempty"`
	HighRollerPenalty   int            `json:"high_roller_penalty,omitempty"`
	PiggybackTargetName string         `json:"piggyback_target_name,omitempty"`
	Scramble            bool           `json:"scramble,omitempty"`
	ButtonShuffle       bool           `json:"button_shuffle,omitempty"`
	ButtonShuffleMs     int            `json:"button_shuffle_ms,omitempty"`
	Lockout             bool           `json:"lockout,omitempty"`
	EMP                 bool           `json:"emp,omitempty"`
	LockoutMs           int            `json:"lockout_ms,omitempty"`
	UpsideDown          bool           `json:"upside_down,omitempty"`
	StickyButtons       bool           `json:"sticky_buttons,omitempty"`
	StickyTaps          int            `json:"sticky_taps,omitempty"`
	FrozenScreen        bool           `json:"frozen_screen,omitempty"`
	FrozenShakes        int            `json:"frozen_shakes,omitempty"`
	Quicksand           bool           `json:"quicksand,omitempty"`
	Pickpocketed        bool           `json:"pickpocketed,omitempty"`
	Taxed               bool           `json:"taxed,omitempty"`
	NightVision         bool           `json:"night_vision,omitempty"`
	Blackout            bool           `json:"blackout,omitempty"`
	Ransomware          bool           `json:"ransomware,omitempty"`
	RansomPaid          bool           `json:"ransom_paid,omitempty"`
	RansomwareFrom      string         `json:"ransomware_from,omitempty"`
	RansomCost          int            `json:"ransom_cost,omitempty"`
	BruteForce          bool           `json:"brute_force,omitempty"`
	BruteForceMs        int            `json:"brute_force_ms,omitempty"`
	BruteForceOrder     []int          `json:"brute_force_order,omitempty"`
	SpywareTargetName   string         `json:"spyware_target_name,omitempty"`
	SpywareChoice       *int           `json:"spyware_choice,omitempty"`
	DDoS                bool           `json:"ddos,omitempty"`
	DDoSPopups          int            `json:"ddos_popups,omitempty"`
	Turkey              bool           `json:"turkey,omitempty"`
	Bomb                bool           `json:"bomb,omitempty"`
	BombMs              int            `json:"bomb_ms,omitempty"`
	EliminatedIndices   []int          `json:"eliminated_indices,omitempty"`
	DisplayOrder        []int          `json:"display_order,omitempty"`
	HideLetters         bool           `json:"hide_letters,omitempty"`
	Sources             []EffectSource `json:"sources,omitempty"`
}

// ScrambleText shuffles letters within each contiguous Unicode letter run while
// preserving spaces, numbers, and punctuation in place.
func ScrambleText(rng *rand.Rand, s string) string {
	runes := []rune(s)
	out := make([]rune, len(runes))
	copy(out, runes)

	i := 0
	for i < len(out) {
		if !unicode.IsLetter(out[i]) {
			i++
			continue
		}
		start := i
		for i < len(out) && unicode.IsLetter(out[i]) {
			i++
		}
		wordLen := i - start
		if wordLen < 2 {
			continue
		}

		// Check whether at least 2 distinct runes exist; otherwise shuffling is a no-op.
		hasDistinct := false
		for j := start + 1; j < i; j++ {
			if out[j] != out[start] {
				hasDistinct = true
				break
			}
		}
		if !hasDistinct {
			continue
		}

		if wordLen == 2 {
			out[start], out[start+1] = out[start+1], out[start]
			continue
		}

		orig := string(out[start:i])
		buf := make([]rune, wordLen)
		for attempt := 0; attempt < 12; attempt++ {
			copy(buf, out[start:i])
			rng.Shuffle(wordLen, func(a, b int) {
				buf[a], buf[b] = buf[b], buf[a]
			})
			if string(buf) != orig {
				copy(out[start:i], buf)
				break
			}
		}
		if string(out[start:i]) == orig {
			// Deterministic fallback rotation to guarantee a visible change.
			first := out[start]
			copy(out[start:i-1], out[start+1:i])
			out[i-1] = first
		}
	}

	return string(out)
}

var cipherGlyphs = []rune("#$%@&*!?0123456789ABCDEF")

// EncryptText replaces every non-whitespace rune in s with a random cipher glyph.
func EncryptText(rng *rand.Rand, s string) string {
	runes := []rune(s)
	out := make([]rune, len(runes))
	for i, r := range runes {
		if unicode.IsSpace(r) {
			out[i] = r
		} else {
			out[i] = cipherGlyphs[rng.Intn(len(cipherGlyphs))]
		}
	}
	return string(out)
}

// RandomDerangement returns a permutation of [0..n-1] guaranteed not to equal [0..n-1] for n >= 2.
func RandomDerangement(rng *rand.Rand, n int) []int {
	if n <= 0 {
		return nil
	}
	perm := make([]int, n)
	for i := 0; i < n; i++ {
		perm[i] = i
	}
	if n == 1 {
		return perm
	}

	isIdentity := func(p []int) bool {
		for i, v := range p {
			if v != i {
				return false
			}
		}
		return true
	}

	for attempt := 0; attempt < 12; attempt++ {
		rng.Shuffle(n, func(i, j int) {
			perm[i], perm[j] = perm[j], perm[i]
		})
		if !isIdentity(perm) {
			return perm
		}
	}
	perm[0], perm[1] = perm[1], perm[0]
	return perm
}

// ComputeMultiplier computes the stacked score multiplier from double and half card counts.
func ComputeMultiplier(doubleCount, halfCount int) float64 {
	return math.Pow(2.0, float64(doubleCount)) * math.Pow(0.5, float64(halfCount))
}

// ComputeRoundMultiplier computes the total score multiplier for eff, including High Roller.
func ComputeRoundMultiplier(eff RoundEffects) float64 {
	mult := ComputeMultiplier(eff.DoubleCount, eff.HalfCount)
	if eff.HighRoller {
		mult *= HighRollerMultiplier
	}
	return mult
}

// ApplyScoreMultiplier scales positive basePoints by multiplier, clamping scaled positive scores to at least 1.
func ApplyScoreMultiplier(basePoints int, multiplier float64) int {
	if basePoints <= 0 || multiplier <= 0 || multiplier == 1.0 {
		return basePoints
	}
	pts := int(math.Round(float64(basePoints) * multiplier))
	if pts < 1 {
		return 1
	}
	return pts
}

// ApplyEffect applies a played card's modifier and source attribution onto eff.
func ApplyEffect(eff *RoundEffects, card Card, fromPlayerID, fromPlayerName string) {
	switch card.ID {
	case IDDoublePoints:
		eff.DoubleCount++
	case IDRemoveTwo:
		eff.RemoveTwo = true
	case IDShield:
		eff.Shield = true
	case IDTimeFreeze:
		eff.TimeFreeze = true
	case IDReflect:
		eff.Reflect = true
	case IDSecondChance:
		eff.SecondChance = true
	case IDHighRoller:
		eff.HighRoller = true
	case IDHalfPoints:
		eff.HalfCount++
	case IDScramble:
		eff.Scramble = true
	case IDButtonShuffle:
		eff.ButtonShuffle = true
	case IDLockout:
		eff.Lockout = true
	case IDEMP:
		eff.EMP = true
	case IDUpsideDown:
		eff.UpsideDown = true
	case IDStickyButtons:
		eff.StickyButtons = true
	case IDFrozenScreen:
		eff.FrozenScreen = true
	case IDQuicksand:
		eff.Quicksand = true
	case IDPickpocket:
		eff.PickpocketBy = append(eff.PickpocketBy, PlayerRef{
			PlayerID:   fromPlayerID,
			PlayerName: fromPlayerName,
		})
	case IDTaxCollector:
		eff.TaxedBy = append(eff.TaxedBy, PlayerRef{
			PlayerID:   fromPlayerID,
			PlayerName: fromPlayerName,
		})
	case IDNightVision:
		eff.Blackout = true
	case IDRansomware:
		if eff.RansomwareBy == "" {
			eff.RansomwareBy = fromPlayerID
			eff.RansomwareFrom = fromPlayerName
		}
	case IDBruteForce:
		eff.BruteForce = true
	case IDDDoS:
		eff.DDoS = true
	case IDTurkey:
		eff.Turkey = true
	case IDBomb:
		eff.Bomb = true
	}
	eff.Multiplier = ComputeRoundMultiplier(*eff)
	eff.Sources = append(eff.Sources, EffectSource{
		CardID:         card.ID,
		CardName:       card.Name,
		Icon:           card.Icon,
		Category:       card.Category,
		FromPlayerID:   fromPlayerID,
		FromPlayerName: fromPlayerName,
	})
}

// ApplyPiggyback configures a Piggyback buff on the actor's RoundEffects referencing target.
func ApplyPiggyback(eff *RoundEffects, card Card, actorID, actorName, targetID, targetName string) {
	eff.PiggybackTargetID = targetID
	eff.PiggybackTargetName = targetName
	eff.Multiplier = ComputeRoundMultiplier(*eff)
	eff.Sources = append(eff.Sources, EffectSource{
		CardID:         card.ID,
		CardName:       card.Name,
		Icon:           card.Icon,
		Category:       card.Category,
		FromPlayerID:   actorID,
		FromPlayerName: actorName,
	})
}

// ApplySpyware configures a Spyware buff on the actor's RoundEffects referencing target.
func ApplySpyware(eff *RoundEffects, card Card, actorID, actorName, targetID, targetName string) {
	eff.SpywareTargetID = targetID
	eff.SpywareTargetName = targetName
	eff.Multiplier = ComputeRoundMultiplier(*eff)
	eff.Sources = append(eff.Sources, EffectSource{
		CardID:         card.ID,
		CardName:       card.Name,
		Icon:           card.Icon,
		Category:       card.Category,
		FromPlayerID:   actorID,
		FromPlayerName: actorName,
	})
}

// ClearDebuffs strips all queued debuffs from eff, recomputes its multiplier,
// and returns the removed debuff sources in their original order.
func ClearDebuffs(eff *RoundEffects) []EffectSource {
	eff.HalfCount = 0
	eff.Scramble = false
	eff.ButtonShuffle = false
	eff.Lockout = false
	eff.EMP = false
	eff.UpsideDown = false
	eff.StickyButtons = false
	eff.FrozenScreen = false
	eff.Quicksand = false
	eff.PickpocketBy = nil
	eff.TaxedBy = nil
	eff.Blackout = false
	eff.RansomwareBy = ""
	eff.RansomwareFrom = ""
	eff.RansomPaid = false
	eff.EncryptedChoices = nil
	eff.DDoS = false
	eff.Bomb = false
	eff.ScrambledChoices = nil
	eff.DisplayOrder = nil
	eff.HideLetters = false

	var kept []EffectSource
	var removed []EffectSource
	for _, src := range eff.Sources {
		if src.Category == CategoryDebuff {
			removed = append(removed, src)
		} else {
			kept = append(kept, src)
		}
	}
	eff.Sources = kept
	eff.Multiplier = ComputeRoundMultiplier(*eff)
	return removed
}

// EffectiveLockoutSec returns the lockout duration in seconds for eff (Lockout takes precedence over EMP).
func EffectiveLockoutSec(eff RoundEffects) float64 {
	if eff.Lockout {
		return LockoutSec
	}
	if eff.EMP {
		return EMPLockoutSec
	}
	return 0
}

// EffectiveLockoutMs returns the lockout duration in milliseconds for eff (Lockout takes precedence over EMP).
func EffectiveLockoutMs(eff RoundEffects) int {
	if eff.Lockout {
		return LockoutDurationMs
	}
	if eff.EMP {
		return EMPLockoutDurationMs
	}
	return 0
}

// EffectiveScoringElapsed adjusts elapsedSec when Time Freeze is active.
func EffectiveScoringElapsed(elapsedSec float64, eff RoundEffects) float64 {
	if !eff.TimeFreeze {
		return elapsedSec
	}
	adj := elapsedSec - TimeFreezeSec
	if adj < 0 {
		return 0
	}
	return adj
}

// ResolveForRound resolves queued effects against the round's concrete choices and correctIndex.
func ResolveForRound(eff RoundEffects, choices []string, correctIndex int, rng *rand.Rand) RoundEffects {
	eff.Multiplier = ComputeRoundMultiplier(eff)

	if eff.RemoveTwo && len(choices) >= 3 {
		var wrong []int
		for idx := range choices {
			if idx != correctIndex {
				wrong = append(wrong, idx)
			}
		}
		rng.Shuffle(len(wrong), func(i, j int) {
			wrong[i], wrong[j] = wrong[j], wrong[i]
		})
		if len(wrong) > 2 {
			wrong = wrong[:2]
		}
		sort.Ints(wrong)
		eff.EliminatedIndices = wrong
	}

	if eff.BruteForce && len(choices) >= 2 {
		var remainingWrong []int
		for idx := range choices {
			if idx != correctIndex && !HasEliminatedChoice(eff, idx) {
				remainingWrong = append(remainingWrong, idx)
			}
		}
		rng.Shuffle(len(remainingWrong), func(i, j int) {
			remainingWrong[i], remainingWrong[j] = remainingWrong[j], remainingWrong[i]
		})
		eff.BruteForceOrder = remainingWrong
	}

	if eff.Scramble && len(choices) > 0 {
		scrambled := make([]string, len(choices))
		for i, ch := range choices {
			scrambled[i] = ScrambleText(rng, ch)
		}
		eff.ScrambledChoices = scrambled
		eff.DisplayOrder = RandomDerangement(rng, len(choices))
		eff.HideLetters = true
	}

	if eff.RansomwareBy != "" && len(choices) > 0 {
		encrypted := make([]string, len(choices))
		for i, ch := range choices {
			encrypted[i] = EncryptText(rng, ch)
		}
		eff.EncryptedChoices = encrypted
		if len(eff.DisplayOrder) == 0 {
			eff.DisplayOrder = RandomDerangement(rng, len(choices))
		}
	}

	return eff
}

// HasEliminatedChoice reports whether choiceIndex was removed by a 50/50 Cut effect.
func HasEliminatedChoice(eff RoundEffects, choiceIndex int) bool {
	for _, elimIdx := range eff.EliminatedIndices {
		if choiceIndex == elimIdx {
			return true
		}
	}
	return false
}

// HasWrongAttempt reports whether choiceIndex was already missed using Second Chance.
func HasWrongAttempt(eff RoundEffects, choiceIndex int) bool {
	for _, wrongIdx := range eff.WrongAttempts {
		if choiceIndex == wrongIdx {
			return true
		}
	}
	return false
}

func effectIcons(eff RoundEffects, includeSecretReflect bool) []string {
	var icons []string
	if eff.DoubleCount > 0 {
		icons = append(icons, IconDoublePoints)
	}
	if eff.RemoveTwo {
		icons = append(icons, IconRemoveTwo)
	}
	if eff.Shield {
		icons = append(icons, IconShield)
	}
	if eff.TimeFreeze {
		icons = append(icons, IconTimeFreeze)
	}
	if eff.Reflect && (includeSecretReflect || eff.ReflectRevealed) {
		icons = append(icons, IconReflect)
	}
	if eff.SecondChance {
		icons = append(icons, IconSecondChance)
	}
	if eff.HighRoller {
		icons = append(icons, IconHighRoller)
	}
	if eff.PiggybackTargetID != "" {
		icons = append(icons, IconPiggyback)
	}
	if eff.HalfCount > 0 {
		icons = append(icons, IconHalfPoints)
	}
	if eff.Scramble {
		icons = append(icons, IconScramble)
	}
	if eff.ButtonShuffle {
		icons = append(icons, IconButtonShuffle)
	}
	if eff.Lockout {
		icons = append(icons, IconLockout)
	}
	if eff.EMP {
		icons = append(icons, IconEMP)
	}
	if eff.UpsideDown {
		icons = append(icons, IconUpsideDown)
	}
	if eff.StickyButtons {
		icons = append(icons, IconStickyButtons)
	}
	if eff.FrozenScreen {
		icons = append(icons, IconFrozenScreen)
	}
	if eff.Quicksand {
		icons = append(icons, IconQuicksand)
	}
	if len(eff.PickpocketBy) > 0 {
		icons = append(icons, IconPickpocket)
	}
	if len(eff.TaxedBy) > 0 {
		icons = append(icons, IconTaxCollector)
	}
	if eff.NightVision && !eff.Blackout {
		icons = append(icons, IconNightVision)
	}
	if eff.Blackout {
		icons = append(icons, IconBlackout)
	}
	if eff.RansomwareBy != "" && !eff.RansomPaid {
		icons = append(icons, IconRansomware)
	}
	if eff.BruteForce {
		icons = append(icons, IconBruteForce)
	}
	if eff.SpywareTargetID != "" {
		icons = append(icons, IconSpyware)
	}
	if eff.DDoS {
		icons = append(icons, IconDDoS)
	}
	if eff.Turkey {
		icons = append(icons, IconTurkey)
	}
	if eff.Bomb {
		icons = append(icons, IconBomb)
	}
	return icons
}

// EffectIcons returns the active/incoming effect icon badges in display order.
func EffectIcons(eff RoundEffects) []string {
	return effectIcons(eff, true)
}

// PublicIncomingEffectIcons returns incoming effect icons visible to other players
// and the host leaderboard during a card break, hiding an un-triggered Reverse trap.
func PublicIncomingEffectIcons(eff RoundEffects) []string {
	return effectIcons(eff, false)
}

// ToEffectsView converts RoundEffects to its JSON-safe client projection, or nil when no effect is active.
func ToEffectsView(eff RoundEffects) *EffectsView {
	if eff.DoubleCount == 0 &&
		eff.HalfCount == 0 &&
		!eff.RemoveTwo &&
		!eff.Shield &&
		!eff.TimeFreeze &&
		!eff.Reflect &&
		!eff.SecondChance &&
		!eff.HighRoller &&
		eff.PiggybackTargetID == "" &&
		!eff.Scramble &&
		!eff.ButtonShuffle &&
		!eff.Lockout &&
		!eff.EMP &&
		!eff.UpsideDown &&
		!eff.StickyButtons &&
		!eff.FrozenScreen &&
		!eff.Quicksand &&
		len(eff.PickpocketBy) == 0 &&
		len(eff.TaxedBy) == 0 &&
		!eff.NightVision &&
		!eff.Blackout &&
		eff.RansomwareBy == "" &&
		!eff.BruteForce &&
		eff.SpywareTargetID == "" &&
		!eff.DDoS &&
		!eff.Turkey &&
		!eff.Bomb {
		return nil
	}
	mult := eff.Multiplier
	if mult == 0 {
		mult = ComputeRoundMultiplier(eff)
	}
	isEncrypted := eff.RansomwareBy != "" && !eff.RansomPaid
	view := &EffectsView{
		Multiplier:          mult,
		DoubleCount:         eff.DoubleCount,
		HalfCount:           eff.HalfCount,
		RemoveTwo:           eff.RemoveTwo,
		Shield:              eff.Shield,
		TimeFreeze:          eff.TimeFreeze,
		Reflect:             eff.Reflect,
		SecondChance:        eff.SecondChance,
		SecondChanceUsed:    eff.SecondChanceUsed,
		HighRoller:          eff.HighRoller,
		PiggybackTargetName: eff.PiggybackTargetName,
		Scramble:            eff.Scramble,
		ButtonShuffle:       eff.ButtonShuffle,
		Lockout:             eff.Lockout,
		EMP:                 eff.EMP,
		UpsideDown:          eff.UpsideDown,
		StickyButtons:       eff.StickyButtons,
		FrozenScreen:        eff.FrozenScreen,
		Quicksand:           eff.Quicksand,
		Pickpocketed:        len(eff.PickpocketBy) > 0,
		Taxed:               len(eff.TaxedBy) > 0,
		NightVision:         eff.NightVision,
		Blackout:            eff.Blackout,
		Ransomware:          isEncrypted,
		RansomPaid:          eff.RansomPaid,
		RansomwareFrom:      eff.RansomwareFrom,
		BruteForce:          eff.BruteForce,
		SpywareTargetName:   eff.SpywareTargetName,
		DDoS:                eff.DDoS,
		Turkey:              eff.Turkey,
		Bomb:                eff.Bomb,
		HideLetters:         eff.HideLetters || isEncrypted,
	}
	if eff.RansomwareBy != "" {
		view.RansomCost = RansomwareCost
	}
	if eff.BruteForce {
		view.BruteForceMs = BruteForceIntervalMs
		if len(eff.BruteForceOrder) > 0 {
			view.BruteForceOrder = append([]int(nil), eff.BruteForceOrder...)
		}
	}
	if eff.DDoS {
		view.DDoSPopups = DDoSPopupCount
	}
	if eff.Bomb {
		view.BombMs = BombFuseMs
	}
	if eff.TimeFreeze {
		view.TimeFreezeMs = TimeFreezeMs
	}
	if eff.HighRoller {
		view.HighRollerPenalty = HighRollerPenalty
	}
	if eff.ButtonShuffle {
		view.ButtonShuffleMs = ButtonShuffleIntervalMs
	}
	if lockMs := EffectiveLockoutMs(eff); lockMs > 0 {
		view.LockoutMs = lockMs
	}
	if eff.StickyButtons {
		view.StickyTaps = StickyTapsRequired
	}
	if eff.FrozenScreen {
		view.FrozenShakes = FrozenScreenShakesRequired
	}
	if len(eff.WrongAttempts) > 0 {
		view.WrongAttempts = append([]int(nil), eff.WrongAttempts...)
	}
	if len(eff.EliminatedIndices) > 0 {
		view.EliminatedIndices = append([]int(nil), eff.EliminatedIndices...)
	}
	if len(eff.DisplayOrder) > 0 && (eff.Scramble || isEncrypted) {
		view.DisplayOrder = append([]int(nil), eff.DisplayOrder...)
	}
	if len(eff.Sources) > 0 {
		view.Sources = append([]EffectSource(nil), eff.Sources...)
	}
	return view
}
