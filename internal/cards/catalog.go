package cards

const (
	MaxHandSize             = 3
	BreakMinSec             = 25
	ButtonShuffleIntervalMs = 200
	TimeFreezeSec           = 5.0
	TimeFreezeMs            = 5000
	LockoutSec              = 4.0
	LockoutDurationMs       = 4000
	EMPLockoutSec           = 2.5
	EMPLockoutDurationMs    = 2500
	StickyTapsRequired      = 3
	HighRollerMultiplier    = 3.0
	HighRollerPenalty       = 500
	PickpocketRate          = 0.40
	TaxCollectorRate        = 0.15
	RansomwareCost          = 200
	PiggybackRate           = 0.75
	BlitzDurationScale      = 0.5
	BlitzMinRoundSec        = 5.0
	DDoSPopupCount          = 4
	BruteForceIntervalMs    = 3000
	FrozenScreenShakesRequired = 8
	TurkeyDoubleBonus          = 500
	TurkeyTripleBonus          = 1500
	MoneybagsPointsPerTap      = 50
	MoneybagsMinTapIntervalMs  = 80
	BombFuseSec                = 6.0
	BombFuseMs                 = 6000
	BombPostBlastGraceSec      = 2.2

	IDDoublePoints  = "double_points"
	IDRemoveTwo     = "remove_two"
	IDShield        = "shield"
	IDTimeFreeze    = "time_freeze"
	IDReflect       = "reflect"
	IDSecondChance  = "second_chance"
	IDHighRoller    = "high_roller"
	IDPiggyback     = "piggyback"
	IDHalfPoints    = "half_points"
	IDScramble      = "scramble"
	IDButtonShuffle = "button_shuffle"
	IDLockout       = "lockout"
	IDUpsideDown    = "upside_down"
	IDStickyButtons = "sticky_buttons"
	IDPickpocket    = "pickpocket"
	IDFrozenScreen  = "frozen_screen"
	IDQuicksand     = "quicksand"
	IDTaxCollector  = "tax_collector"
	IDEMP           = "emp"
	IDBlitzRound    = "blitz_round"
	IDSlideToAnswer = "slide_to_answer"
	IDNightVision   = "night_vision"
	IDRansomware    = "ransomware"
	IDBruteForce    = "brute_force"
	IDSpyware       = "spyware"
	IDDDoS          = "ddos"
	IDTurkey        = "turkey"
	IDMoneybags     = "moneybags"
	IDBomb          = "bomb"

	IconDoublePoints  = "⚡"
	IconRemoveTwo     = "✂️"
	IconShield        = "🛡️"
	IconTimeFreeze    = "❄️"
	IconReflect       = "🪞"
	IconSecondChance  = "🛟"
	IconHighRoller    = "🎲"
	IconPiggyback     = "🦜"
	IconHalfPoints    = "📉"
	IconScramble      = "🔀"
	IconButtonShuffle = "🌪️"
	IconLockout       = "🔒"
	IconUpsideDown    = "🙃"
	IconStickyButtons = "👆"
	IconPickpocket    = "🦝"
	IconFrozenScreen  = "🧊"
	IconQuicksand     = "⏳"
	IconTaxCollector  = "🏴‍☠️"
	IconEMP           = "🌩️"
	IconBlitzRound    = "🔥"
	IconSlideToAnswer = "🛝"
	IconNightVision   = "🕶️"
	IconBlackout      = "🌑"
	IconRansomware    = "🦠"
	IconBruteForce    = "💻"
	IconSpyware       = "🕵️"
	IconDDoS          = "💥"
	IconTurkey        = "🦃"
	IconMoneybags     = "💰"
	IconBomb          = "💣"

	CategoryBuff   = "buff"
	CategoryDebuff = "debuff"

	TargetSelf         = "self"
	TargetOpponent     = "opponent"
	TargetAllOpponents = "all_opponents"
	TargetAll          = "all"

	EventKindRoll = "roll"
	EventKindPlay = "play"
)

// Card describes a power card definition or a player's owned card instance.
type Card struct {
	InstanceID  string `json:"instance_id,omitempty"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortLabel  string `json:"short_label"`
	Icon        string `json:"icon"`
	Category    string `json:"category"`
	TargetType  string `json:"target_type"`
	Description string `json:"description"`
}

// EffectSource records which card and player applied an effect.
type EffectSource struct {
	CardID         string `json:"card_id"`
	CardName       string `json:"card_name"`
	Icon           string `json:"icon"`
	Category       string `json:"category"`
	FromPlayerID   string `json:"from_player_id"`
	FromPlayerName string `json:"from_player_name"`
}

// Event describes a roll or card play shown in the host TV live feed.
type Event struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"` // "roll" or "play"
	ActorID    string `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	TargetID   string `json:"target_id,omitempty"`
	TargetName string `json:"target_name,omitempty"`
	CardID     string `json:"card_id,omitempty"`
	CardName   string `json:"card_name,omitempty"`
	CardIcon   string `json:"card_icon,omitempty"`
	Category   string `json:"category,omitempty"`
	Text       string `json:"text"`
}

// Catalog returns a fresh copy of all power card definitions.
func Catalog() []Card {
	return []Card{
		{
			ID:          IDDoublePoints,
			Name:        "Double Points",
			ShortLabel:  "2×",
			Icon:        IconDoublePoints,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Double your points on the next round.",
		},
		{
			ID:          IDRemoveTwo,
			Name:        "50/50 Cut",
			ShortLabel:  "50/50",
			Icon:        IconRemoveTwo,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Remove 2 wrong options on the next round.",
		},
		{
			ID:          IDShield,
			Name:        "Shield",
			ShortLabel:  "BLOCK",
			Icon:        IconShield,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Block and clear all debuffs targeting you next round.",
		},
		{
			ID:          IDTimeFreeze,
			Name:        "Time Freeze",
			ShortLabel:  "5s",
			Icon:        IconTimeFreeze,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Freeze your score decay for the first 5s on the next round.",
		},
		{
			ID:          IDReflect,
			Name:        "Reverse",
			ShortLabel:  "REFLECT",
			Icon:        IconReflect,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Secretly bounce any debuffs aimed at you back onto their senders.",
		},
		{
			ID:          IDSecondChance,
			Name:        "Second Chance",
			ShortLabel:  "2 TRIES",
			Icon:        IconSecondChance,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Your first wrong answer crosses out that option instead of locking you out.",
		},
		{
			ID:          IDHighRoller,
			Name:        "High Roller",
			ShortLabel:  "3× / -500",
			Icon:        IconHighRoller,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "3× points if correct next round, but -500 points if wrong or you time out.",
		},
		{
			ID:          IDPiggyback,
			Name:        "Piggyback",
			ShortLabel:  "75%",
			Icon:        IconPiggyback,
			Category:    CategoryBuff,
			TargetType:  TargetOpponent,
			Description: "Choose a rival—also earn 75% of whatever points they score on the next round.",
		},
		{
			ID:          IDHalfPoints,
			Name:        "Half Points",
			ShortLabel:  "½×",
			Icon:        IconHalfPoints,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Halve a rival's points on the next round.",
		},
		{
			ID:          IDScramble,
			Name:        "Word Scramble",
			ShortLabel:  "XYZ",
			Icon:        IconScramble,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Scramble a rival's option letters & hide A–D on the next round.",
		},
		{
			ID:          IDButtonShuffle,
			Name:        "Button Chaos",
			ShortLabel:  "0.2s",
			Icon:        IconButtonShuffle,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Shuffle a rival's answer buttons every 0.2s on the next round.",
		},
		{
			ID:          IDLockout,
			Name:        "Lockout",
			ShortLabel:  "4s",
			Icon:        IconLockout,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Lock a rival's answer buttons for the first 4s on the next round.",
		},
		{
			ID:          IDUpsideDown,
			Name:        "Upside Down",
			ShortLabel:  "180°",
			Icon:        IconUpsideDown,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Flip a rival's answer buttons upside down on the next round.",
		},
		{
			ID:          IDStickyButtons,
			Name:        "Sticky Buttons",
			ShortLabel:  "3× TAP",
			Icon:        IconStickyButtons,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Force a rival to tap an answer 3 times to lock it in on the next round.",
		},
		{
			ID:          IDPickpocket,
			Name:        "Pickpocket",
			ShortLabel:  "40%",
			Icon:        IconPickpocket,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Steal 40% of the points a rival earns on the next round.",
		},
		{
			ID:          IDFrozenScreen,
			Name:        "Frozen Screen",
			ShortLabel:  "SHAKE",
			Icon:        IconFrozenScreen,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Freeze a rival's buttons in ice—shake to thaw on the next round.",
		},
		{
			ID:          IDQuicksand,
			Name:        "Quicksand",
			ShortLabel:  "SAND",
			Icon:        IconQuicksand,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Rising sand buries a rival's answer buttons as the timer runs down.",
		},
		{
			ID:          IDTaxCollector,
			Name:        "Tax Collector",
			ShortLabel:  "15% ALL",
			Icon:        IconTaxCollector,
			Category:    CategoryDebuff,
			TargetType:  TargetAllOpponents,
			Description: "Steal 15% of the points every rival earns on the next round.",
		},
		{
			ID:          IDEMP,
			Name:        "EMP",
			ShortLabel:  "ALL 2.5s",
			Icon:        IconEMP,
			Category:    CategoryDebuff,
			TargetType:  TargetAllOpponents,
			Description: "Lock every rival's answer buttons for the first 2.5s on the next round.",
		},
		{
			ID:          IDBlitzRound,
			Name:        "Blitz Round",
			ShortLabel:  "½ TIME",
			Icon:        IconBlitzRound,
			Category:    CategoryDebuff,
			TargetType:  TargetAll,
			Description: "Cut the next round's timer in half for every player in the room.",
		},
		{
			ID:          IDSlideToAnswer,
			Name:        "Slide to Answer",
			ShortLabel:  "SLIDE",
			Icon:        IconSlideToAnswer,
			Category:    CategoryDebuff,
			TargetType:  TargetAll,
			Description: "Force every player in the room to slide a dot across the button to lock in their answer next round.",
		},
		{
			ID:          IDNightVision,
			Name:        "Night Vision",
			ShortLabel:  "NVG",
			Icon:        IconNightVision,
			Category:    CategoryDebuff,
			TargetType:  TargetAllOpponents,
			Description: "Black out the TV & every rival's choices—only you can see clearly with Night Vision.",
		},
		{
			ID:          IDRansomware,
			Name:        "Ransomware",
			ShortLabel:  "200 PTS",
			Icon:        IconRansomware,
			Category:    CategoryDebuff,
			TargetType:  TargetAllOpponents,
			Description: "Encrypt every rival's choices—they can pay you 200 pts to decrypt or guess blind.",
		},
		{
			ID:          IDBruteForce,
			Name:        "Brute Force",
			ShortLabel:  "3s CRACK",
			Icon:        IconBruteForce,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Auto-eliminate 1 wrong option every 3s until the answer is cracked.",
		},
		{
			ID:          IDSpyware,
			Name:        "Spyware",
			ShortLabel:  "SPY",
			Icon:        IconSpyware,
			Category:    CategoryBuff,
			TargetType:  TargetOpponent,
			Description: "Choose a rival—see which option they pick live during the next round.",
		},
		{
			ID:          IDDDoS,
			Name:        "Popup Flood",
			ShortLabel:  "DDOS",
			Icon:        IconDDoS,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Flood a rival's screen with 4 fake error popups they must close before answering.",
		},
		{
			ID:          IDTurkey,
			Name:        "Turkey",
			ShortLabel:  "+500/+1500",
			Icon:        IconTurkey,
			Category:    CategoryBuff,
			TargetType:  TargetSelf,
			Description: "Get 2 correct in a row for +500 pts, or 3 in a row for +1500 pts.",
		},
		{
			ID:          IDMoneybags,
			Name:        "Moneybags",
			ShortLabel:  "+50/TAP",
			Icon:        IconMoneybags,
			Category:    CategoryBuff,
			TargetType:  TargetAll,
			Description: "No time decay next round—everyone taps the right answer for +50 pts per tap, but a wrong tap wipes your round points!",
		},
		{
			ID:          IDBomb,
			Name:        "Bomb",
			ShortLabel:  "6s BOOM",
			Icon:        IconBomb,
			Category:    CategoryDebuff,
			TargetType:  TargetOpponent,
			Description: "Throw a 6s time bomb at a rival—if it explodes, their options are destroyed!",
		},
	}
}

// ByID returns the power card definition matching id.
func ByID(id string) (Card, bool) {
	for _, c := range Catalog() {
		if c.ID == id {
			return c, true
		}
	}
	return Card{}, false
}

// SelfBuffCatalog returns the subset of power cards that target the player themselves.
func SelfBuffCatalog() []Card {
	all := Catalog()
	out := make([]Card, 0, 7)
	for _, c := range all {
		if c.TargetType == TargetSelf {
			out = append(out, c)
		}
	}
	return out
}
