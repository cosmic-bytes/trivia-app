package game

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"music-trivia/internal/cards"
)

func (h *Hub) nextCardInstanceIDLocked() string {
	h.cardSeq++
	return fmt.Sprintf("card-%d-%d", h.roundSeq, h.cardSeq)
}

func (h *Hub) nextCardEventIDLocked() int64 {
	h.cardSeq++
	return h.cardSeq
}

func (h *Hub) resetAllCardsLocked() {
	h.roundCardEvents = nil
	h.nextRoundBlitz = false
	h.activeRoundBlitz = false
	h.nextRoundSlide = false
	h.activeRoundSlide = false
	h.nextRoundBlackout = false
	h.activeRoundBlackout = false
	h.nextRoundMoneybags = false
	h.activeRoundMoneybags = false
	h.lastMoneybagsBroadcastAt = time.Time{}
	for _, p := range h.players {
		p.resetCards()
	}
}

func (h *Hub) isCardBreakActiveLocked() bool {
	return h.cardsEnabled && h.phase == PhaseReveal && h.roundNumber < len(h.queue)
}

func (h *Hub) startCardBreakLocked() {
	h.roundCardEvents = nil

	connected := make([]*Player, 0, len(h.players))
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil {
			continue
		}
		p.PendingRoll = nil
		p.RollResolved = true
		p.CardPlayedThisBreak = false
		p.CardBreakReady = false
		if p.Connected {
			connected = append(connected, p)
		}
	}

	if len(connected) == 0 {
		return
	}

	// Sort worst-to-best for this round so the bottom 50% get a card roll.
	sort.SliceStable(connected, func(i, j int) bool {
		a, b := connected[i], connected[j]
		if a.RoundPoints != b.RoundPoints {
			return a.RoundPoints < b.RoundPoints
		}
		// Unanswered players count behind answered players on 0 points.
		if a.RoundAnswered != b.RoundAnswered {
			return !a.RoundAnswered && b.RoundAnswered
		}
		if a.RoundElapsedSec != b.RoundElapsedSec {
			return a.RoundElapsedSec > b.RoundElapsedSec
		}
		if a.Score != b.Score {
			return a.Score < b.Score
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	rollCount := len(connected) / 2
	if h.cardRollMode == CardRollEveryone {
		rollCount = len(connected)
	}
	pool := cards.Catalog()
	if len(connected) == 1 {
		rollCount = 1
		pool = cards.SelfBuffCatalog()
	}

	for i := 0; i < rollCount; i++ {
		p := connected[i]
		rolled := pool[h.rng.Intn(len(pool))]
		rolled.InstanceID = h.nextCardInstanceIDLocked()
		p.PendingRoll = &rolled
		p.RollResolved = false

		h.roundCardEvents = append(h.roundCardEvents, cards.Event{
			ID:        h.nextCardEventIDLocked(),
			Kind:      cards.EventKindRoll,
			ActorID:   p.ID,
			ActorName: p.Name,
			Text:      fmt.Sprintf("%s earned a card roll!", p.Name),
		})
	}
}

func (h *Hub) promoteCardsForRoundLocked() {
	h.roundCardEvents = nil
	h.activeRoundBlitz = h.nextRoundBlitz
	h.nextRoundBlitz = false
	h.activeRoundSlide = h.nextRoundSlide
	h.nextRoundSlide = false
	h.activeRoundBlackout = h.nextRoundBlackout
	h.nextRoundBlackout = false
	h.activeRoundMoneybags = h.nextRoundMoneybags
	h.nextRoundMoneybags = false
	h.lastMoneybagsBroadcastAt = time.Time{}

	for _, p := range h.players {
		if p.PendingRoll != nil {
			if len(p.Hand) < cards.MaxHandSize {
				p.Hand = append(p.Hand, *p.PendingRoll)
			}
			p.PendingRoll = nil
			p.RollResolved = true
		}

		eff := cards.ResolveForRound(p.NextRoundEffects, h.choices, h.correctIndex, h.rng)
		if eff.Turkey {
			p.TurkeyActive = true
			p.TurkeyStreak = 0
		} else if p.TurkeyActive {
			eff.Turkey = true
		}
		p.NextRoundEffects = cards.RoundEffects{}
		p.ActiveEffects = eff
		p.CardPlayedThisBreak = false
		p.CardBreakReady = false
		if h.cardsEnabled {
			p.RoundMultiplier = eff.Multiplier
		} else {
			p.RoundMultiplier = 1.0
		}
	}
}

func (h *Hub) allConnectedCardReadyLocked() bool {
	connected := 0
	for _, p := range h.players {
		if p.Connected {
			connected++
			if !p.RollResolved || !p.CardBreakReady {
				return false
			}
		}
	}
	return connected > 0
}

func normalizeCardRollMode(mode string) string {
	if mode == CardRollEveryone {
		return CardRollEveryone
	}
	return CardRollBottomHalf
}

func (h *Hub) handleSetCardsMode(enabled *bool, rollMode string) {
	h.mu.Lock()
	if h.phase != PhaseLobby {
		h.mu.Unlock()
		return
	}
	if enabled != nil {
		h.cardsEnabled = *enabled
	}
	if rollMode != "" {
		h.cardRollMode = normalizeCardRollMode(rollMode)
	}
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleResolveRoll(c *Client, action, replaceInstanceID string) {
	if c.playerID == "" {
		return
	}

	h.mu.Lock()
	if !h.isCardBreakActiveLocked() {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok || p.PendingRoll == nil {
		h.mu.Unlock()
		return
	}

	switch action {
	case "keep":
		if len(p.Hand) >= cards.MaxHandSize {
			h.mu.Unlock()
			h.sendError(c, "Hand is full (3/3). Choose a card to swap or discard.")
			return
		}
		p.Hand = append(p.Hand, *p.PendingRoll)
	case "swap":
		idx := p.findCardIndex(replaceInstanceID)
		if idx == -1 {
			h.mu.Unlock()
			h.sendError(c, "Select a card in your hand to replace.")
			return
		}
		p.Hand[idx] = *p.PendingRoll
	case "discard":
		// Drop pending roll without changing hand.
	default:
		h.mu.Unlock()
		h.sendError(c, "Invalid roll action.")
		return
	}

	p.PendingRoll = nil
	p.RollResolved = true

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) resolveCardTargetLocked(actor *Player, card cards.Card, targetPlayerID string) (*Player, string) {
	if card.TargetType == cards.TargetSelf || card.TargetType == cards.TargetAll {
		return actor, ""
	}
	if card.TargetType == cards.TargetAllOpponents {
		for _, pid := range h.playerOrder {
			if cand := h.players[pid]; cand != nil && cand.Connected && cand.ID != actor.ID {
				return nil, ""
			}
		}
		return nil, "No connected rivals available to target."
	}
	if targetPlayerID == "" || targetPlayerID == actor.ID {
		return nil, "Choose another connected player to target."
	}
	cand, exists := h.players[targetPlayerID]
	if !exists || !cand.Connected {
		return nil, "Target player is not connected."
	}
	return cand, ""
}

func (h *Hub) handlePlayCard(c *Client, cardInstanceID, targetPlayerID string) {
	if c.playerID == "" {
		return
	}

	h.mu.Lock()
	if !h.isCardBreakActiveLocked() {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok {
		h.mu.Unlock()
		return
	}
	if !p.RollResolved {
		h.mu.Unlock()
		h.sendError(c, "Finish resolving your rolled card first.")
		return
	}
	if p.CardPlayedThisBreak {
		h.mu.Unlock()
		h.sendError(c, "You already played a card this break.")
		return
	}

	cardIdx := p.findCardIndex(cardInstanceID)
	if cardIdx == -1 {
		h.mu.Unlock()
		h.sendError(c, "Card not found in your hand.")
		return
	}
	card := p.Hand[cardIdx]

	target, errMsg := h.resolveCardTargetLocked(p, card, targetPlayerID)
	if errMsg != "" {
		h.mu.Unlock()
		h.sendError(c, errMsg)
		return
	}

	if card.ID == cards.IDTurkey && (p.TurkeyActive || p.NextRoundEffects.Turkey) {
		h.mu.Unlock()
		h.sendError(c, "Turkey is already active.")
		return
	}

	// Remove card from hand & mark player ready for the next round.
	p.Hand = append(p.Hand[:cardIdx], p.Hand[cardIdx+1:]...)
	p.CardPlayedThisBreak = true
	p.CardBreakReady = true

	h.applyPlayedCardLocked(p, target, card)

	if h.allConnectedCardReadyLocked() {
		h.stopRevealTimerLocked()
		h.startRoundLocked()
	}

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) appendCardPlayEventLocked(actor, target *Player, cardID, cardName, cardIcon, category, text string) {
	ev := cards.Event{
		ID:        h.nextCardEventIDLocked(),
		Kind:      cards.EventKindPlay,
		ActorID:   actor.ID,
		ActorName: actor.Name,
		CardID:    cardID,
		CardName:  cardName,
		CardIcon:  cardIcon,
		Category:  category,
		Text:      text,
	}
	if target != nil {
		ev.TargetID = target.ID
		ev.TargetName = target.Name
	}
	h.roundCardEvents = append(h.roundCardEvents, ev)
}

func (h *Hub) applyPlayedCardLocked(p, target *Player, card cards.Card) {
	switch {
	case card.ID == cards.IDShield:
		cleared := cards.ClearDebuffs(&target.NextRoundEffects)
		cards.ApplyEffect(&target.NextRoundEffects, card, p.ID, p.Name)
		eventText := fmt.Sprintf("%s %s played %s!", card.Icon, p.Name, card.Name)
		if len(cleared) == 1 {
			eventText = fmt.Sprintf("%s %s played %s and cleared 1 debuff!", card.Icon, p.Name, card.Name)
		} else if len(cleared) > 1 {
			eventText = fmt.Sprintf("%s %s played %s and cleared %d debuffs!", card.Icon, p.Name, card.Name, len(cleared))
		}
		h.appendCardPlayEventLocked(p, target, card.ID, card.Name, card.Icon, card.Category, eventText)

	case card.ID == cards.IDReflect:
		bounced := cards.ClearDebuffs(&target.NextRoundEffects)
		cards.ApplyEffect(&target.NextRoundEffects, card, p.ID, p.Name)
		if len(bounced) > 0 {
			target.NextRoundEffects.ReflectRevealed = true
			for _, src := range bounced {
				bCard, ok := cards.ByID(src.CardID)
				if !ok {
					bCard = cards.Card{
						ID:         src.CardID,
						Name:       src.CardName,
						Icon:       src.Icon,
						Category:   cards.CategoryDebuff,
						TargetType: cards.TargetOpponent,
					}
				}
				sender := h.players[src.FromPlayerID]
				if sender == nil || sender.ID == p.ID {
					continue
				}
				if sender.NextRoundEffects.Shield {
					h.appendCardPlayEventLocked(
						p, sender, bCard.ID, bCard.Name, cards.IconShield, cards.CategoryBuff,
						fmt.Sprintf("%s %s's Shield blocked %s's reflected %s!", cards.IconShield, sender.Name, p.Name, bCard.Name),
					)
				} else {
					cards.ApplyEffect(&sender.NextRoundEffects, bCard, p.ID, p.Name)
					h.appendCardPlayEventLocked(
						p, sender, bCard.ID, bCard.Name, card.Icon, cards.CategoryBuff,
						fmt.Sprintf("%s %s's Reverse bounced %s back onto %s!", card.Icon, p.Name, bCard.Name, sender.Name),
					)
				}
			}
		}

	case card.ID == cards.IDBlitzRound:
		h.nextRoundBlitz = true
		h.appendCardPlayEventLocked(
			p, nil, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s triggered %s (½ timer for everyone)!", card.Icon, p.Name, card.Name),
		)

	case card.ID == cards.IDSlideToAnswer:
		h.nextRoundSlide = true
		h.appendCardPlayEventLocked(
			p, nil, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s triggered %s (everyone must slide to answer)!", card.Icon, p.Name, card.Name),
		)

	case card.ID == cards.IDMoneybags:
		h.nextRoundMoneybags = true
		h.appendCardPlayEventLocked(
			p, nil, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s triggered %s (+%d pts/tap for everyone — wrong tap wipes!)!", card.Icon, p.Name, card.Name, cards.MoneybagsPointsPerTap),
		)

	case card.TargetType == cards.TargetAllOpponents:
		if card.ID == cards.IDNightVision {
			p.NextRoundEffects.NightVision = true
			p.NextRoundEffects.Sources = append(p.NextRoundEffects.Sources, cards.EffectSource{
				CardID:         card.ID,
				CardName:       card.Name,
				Icon:           card.Icon,
				Category:       cards.CategoryBuff,
				FromPlayerID:   p.ID,
				FromPlayerName: p.Name,
			})
			h.nextRoundBlackout = true
		}
		hitCount := 0
		shieldedCount := 0
		for _, pid := range h.playerOrder {
			rival := h.players[pid]
			if rival == nil || !rival.Connected || rival.ID == p.ID {
				continue
			}
			if rival.NextRoundEffects.Reflect {
				rival.NextRoundEffects.ReflectRevealed = true
				if p.NextRoundEffects.Shield {
					h.appendCardPlayEventLocked(
						rival, p, card.ID, card.Name, cards.IconShield, cards.CategoryBuff,
						fmt.Sprintf("%s %s's Reverse bounced %s, but %s's Shield blocked it!", cards.IconReflect, rival.Name, card.Name, p.Name),
					)
				} else {
					cards.ApplyEffect(&p.NextRoundEffects, card, rival.ID, rival.Name)
					h.appendCardPlayEventLocked(
						rival, p, card.ID, card.Name, cards.IconReflect, cards.CategoryBuff,
						fmt.Sprintf("%s %s's Reverse bounced %s back onto %s!", cards.IconReflect, rival.Name, card.Name, p.Name),
					)
				}
			} else if rival.NextRoundEffects.Shield {
				shieldedCount++
			} else {
				cards.ApplyEffect(&rival.NextRoundEffects, card, p.ID, p.Name)
				hitCount++
			}
		}
		if hitCount > 0 {
			noun := "rivals"
			if hitCount == 1 {
				noun = "rival"
			}
			text := fmt.Sprintf("%s %s unleashed %s on %d %s!", card.Icon, p.Name, card.Name, hitCount, noun)
			if shieldedCount > 0 {
				text = fmt.Sprintf("%s %s hit %d %s with %s (%d shielded)!", card.Icon, p.Name, hitCount, noun, card.Name, shieldedCount)
			}
			h.appendCardPlayEventLocked(p, nil, card.ID, card.Name, card.Icon, card.Category, text)
		} else if shieldedCount > 0 {
			h.appendCardPlayEventLocked(
				p, nil, card.ID, card.Name, cards.IconShield, cards.CategoryBuff,
				fmt.Sprintf("%s %s's %s was blocked by Shields!", cards.IconShield, p.Name, card.Name),
			)
		}

	case card.Category == cards.CategoryDebuff:
		if target.NextRoundEffects.Reflect {
			target.NextRoundEffects.ReflectRevealed = true
			if p.NextRoundEffects.Shield {
				h.appendCardPlayEventLocked(
					target, p, card.ID, card.Name, cards.IconShield, cards.CategoryBuff,
					fmt.Sprintf("%s %s's Reverse bounced %s, but %s's Shield blocked it!", cards.IconReflect, target.Name, card.Name, p.Name),
				)
			} else {
				cards.ApplyEffect(&p.NextRoundEffects, card, target.ID, target.Name)
				h.appendCardPlayEventLocked(
					target, p, card.ID, card.Name, cards.IconReflect, cards.CategoryBuff,
					fmt.Sprintf("%s %s's Reverse bounced %s back onto %s!", cards.IconReflect, target.Name, card.Name, p.Name),
				)
			}
		} else if target.NextRoundEffects.Shield {
			h.appendCardPlayEventLocked(
				p, target, card.ID, card.Name, cards.IconShield, cards.CategoryBuff,
				fmt.Sprintf("%s %s's Shield blocked %s's %s!", cards.IconShield, target.Name, p.Name, card.Name),
			)
		} else {
			cards.ApplyEffect(&target.NextRoundEffects, card, p.ID, p.Name)
			h.appendCardPlayEventLocked(
				p, target, card.ID, card.Name, card.Icon, card.Category,
				fmt.Sprintf("%s %s hit %s with %s!", card.Icon, p.Name, target.Name, card.Name),
			)
		}

	case card.ID == cards.IDPiggyback:
		cards.ApplyPiggyback(&p.NextRoundEffects, card, p.ID, p.Name, target.ID, target.Name)
		h.appendCardPlayEventLocked(
			p, target, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s is piggybacking on %s!", card.Icon, p.Name, target.Name),
		)

	case card.ID == cards.IDSpyware:
		cards.ApplySpyware(&p.NextRoundEffects, card, p.ID, p.Name, target.ID, target.Name)
		h.appendCardPlayEventLocked(
			p, target, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s planted Spyware on %s!", card.Icon, p.Name, target.Name),
		)

	default:
		cards.ApplyEffect(&target.NextRoundEffects, card, p.ID, p.Name)
		h.appendCardPlayEventLocked(
			p, target, card.ID, card.Name, card.Icon, card.Category,
			fmt.Sprintf("%s %s played %s!", card.Icon, p.Name, card.Name),
		)
	}
}

func (h *Hub) settleRoundCardsLocked() []cards.Event {
	var events []cards.Event

	// Step A: High Roller timeout penalty.
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil {
			continue
		}
		if p.ActiveEffects.HighRoller && !p.RoundAnswered {
			p.RoundPoints = -cards.HighRollerPenalty
			p.Score += p.RoundPoints
			p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s High Roller timeout (-%d pts)", cards.IconHighRoller, cards.HighRollerPenalty))
			events = append(events, cards.Event{
				ID:        h.nextCardEventIDLocked(),
				Kind:      cards.EventKindPlay,
				ActorID:   p.ID,
				ActorName: p.Name,
				CardID:    cards.IDHighRoller,
				CardName:  "High Roller",
				CardIcon:  cards.IconHighRoller,
				Category:  cards.CategoryDebuff,
				Text:      fmt.Sprintf("%s %s timed out on High Roller (-%d pts)!", cards.IconHighRoller, p.Name, cards.HighRollerPenalty),
			})
		}
	}

	// Step B: Snapshot earned points before Piggyback/Pickpocket settlement.
	earned := make(map[string]int, len(h.players))
	for pid, p := range h.players {
		if p != nil {
			earned[pid] = p.RoundPoints
		}
	}

	// Step C: Piggyback settlement (+75% of target's positive earned points).
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil || p.ActiveEffects.PiggybackTargetID == "" {
			continue
		}
		targetEarned := earned[p.ActiveEffects.PiggybackTargetID]
		if targetEarned <= 0 {
			continue
		}
		bonus := int(math.Round(float64(targetEarned) * cards.PiggybackRate))
		if bonus <= 0 {
			continue
		}
		p.RoundPoints += bonus
		p.Score += bonus
		p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s Piggybacked +%d pts from %s", cards.IconPiggyback, bonus, p.ActiveEffects.PiggybackTargetName))
		events = append(events, cards.Event{
			ID:         h.nextCardEventIDLocked(),
			Kind:       cards.EventKindPlay,
			ActorID:    p.ID,
			ActorName:  p.Name,
			TargetID:   p.ActiveEffects.PiggybackTargetID,
			TargetName: p.ActiveEffects.PiggybackTargetName,
			CardID:     cards.IDPiggyback,
			CardName:   "Piggyback",
			CardIcon:   cards.IconPiggyback,
			Category:   cards.CategoryBuff,
			Text:       fmt.Sprintf("%s %s piggybacked +%d pts from %s!", cards.IconPiggyback, p.Name, bonus, p.ActiveEffects.PiggybackTargetName),
		})
	}

	// Step D: Pickpocket (40%) & Tax Collector (15%) settlement, scaled proportionally if combined rate > 100%.
	taxTotal := make(map[string]int)
	taxCount := make(map[string]int)

	for _, pid := range h.playerOrder {
		v := h.players[pid]
		if v == nil {
			continue
		}
		thieves := v.ActiveEffects.PickpocketBy
		taxers := v.ActiveEffects.TaxedBy
		victimEarned := earned[v.ID]
		if (len(thieves) == 0 && len(taxers) == 0) || victimEarned <= 0 {
			continue
		}
		thiefRate := cards.PickpocketRate
		taxRate := cards.TaxCollectorRate
		totalRate := float64(len(thieves))*thiefRate + float64(len(taxers))*taxRate
		if totalRate > 1.0 {
			scale := 1.0 / totalRate
			thiefRate *= scale
			taxRate *= scale
		}
		totalStolen := 0
		for _, ref := range thieves {
			thief := h.players[ref.PlayerID]
			if thief == nil || thief.ID == v.ID {
				continue
			}
			steal := int(math.Round(float64(victimEarned) * thiefRate))
			if totalStolen+steal > victimEarned {
				steal = victimEarned - totalStolen
			}
			if steal <= 0 {
				continue
			}
			totalStolen += steal
			thief.RoundPoints += steal
			thief.Score += steal
			v.RoundPoints -= steal
			v.Score -= steal
			thief.RoundCardNotes = append(thief.RoundCardNotes, fmt.Sprintf("%s Stole +%d pts from %s", cards.IconPickpocket, steal, v.Name))
			v.RoundCardNotes = append(v.RoundCardNotes, fmt.Sprintf("%s %s stole -%d pts", cards.IconPickpocket, thief.Name, steal))
			events = append(events, cards.Event{
				ID:         h.nextCardEventIDLocked(),
				Kind:       cards.EventKindPlay,
				ActorID:    thief.ID,
				ActorName:  thief.Name,
				TargetID:   v.ID,
				TargetName: v.Name,
				CardID:     cards.IDPickpocket,
				CardName:   "Pickpocket",
				CardIcon:   cards.IconPickpocket,
				Category:   cards.CategoryDebuff,
				Text:       fmt.Sprintf("%s %s pickpocketed %d pts from %s!", cards.IconPickpocket, thief.Name, steal, v.Name),
			})
		}
		for _, ref := range taxers {
			collector := h.players[ref.PlayerID]
			if collector == nil || collector.ID == v.ID {
				continue
			}
			tax := int(math.Round(float64(victimEarned) * taxRate))
			if totalStolen+tax > victimEarned {
				tax = victimEarned - totalStolen
			}
			if tax <= 0 {
				continue
			}
			totalStolen += tax
			collector.RoundPoints += tax
			collector.Score += tax
			v.RoundPoints -= tax
			v.Score -= tax
			v.RoundCardNotes = append(v.RoundCardNotes, fmt.Sprintf("%s %s taxed -%d pts", cards.IconTaxCollector, collector.Name, tax))
			taxTotal[collector.ID] += tax
			taxCount[collector.ID]++
		}
	}

	for _, pid := range h.playerOrder {
		total := taxTotal[pid]
		count := taxCount[pid]
		if total <= 0 || count <= 0 {
			continue
		}
		collector := h.players[pid]
		if collector == nil {
			continue
		}
		noun := "rivals"
		if count == 1 {
			noun = "rival"
		}
		collector.RoundCardNotes = append(collector.RoundCardNotes, fmt.Sprintf("%s Taxed +%d pts from %d %s", cards.IconTaxCollector, total, count, noun))
		events = append(events, cards.Event{
			ID:        h.nextCardEventIDLocked(),
			Kind:      cards.EventKindPlay,
			ActorID:   collector.ID,
			ActorName: collector.Name,
			CardID:    cards.IDTaxCollector,
			CardName:  "Tax Collector",
			CardIcon:  cards.IconTaxCollector,
			Category:  cards.CategoryDebuff,
			Text:      fmt.Sprintf("%s %s taxed %d pts from %d %s!", cards.IconTaxCollector, collector.Name, total, count, noun),
		})
	}

	// Step E: Reconcile Ransomware payments into RoundPoints (Score already transferred live in handlePayRansom).
	ransomTotal := make(map[string]int)
	ransomCount := make(map[string]int)
	for _, pid := range h.playerOrder {
		v := h.players[pid]
		if v == nil || !v.ActiveEffects.RansomPaid || v.ActiveEffects.RansomwareBy == "" {
			continue
		}
		v.RoundPoints -= cards.RansomwareCost
		if hacker := h.players[v.ActiveEffects.RansomwareBy]; hacker != nil && hacker.ID != v.ID {
			hacker.RoundPoints += cards.RansomwareCost
			ransomTotal[hacker.ID] += cards.RansomwareCost
			ransomCount[hacker.ID]++
		}
	}
	for _, pid := range h.playerOrder {
		total := ransomTotal[pid]
		count := ransomCount[pid]
		if total <= 0 || count <= 0 {
			continue
		}
		hacker := h.players[pid]
		if hacker == nil {
			continue
		}
		noun := "rivals"
		if count == 1 {
			noun = "rival"
		}
		hacker.RoundCardNotes = append(hacker.RoundCardNotes, fmt.Sprintf("%s Collected +%d pts ransom from %d %s", cards.IconRansomware, total, count, noun))
		events = append(events, cards.Event{
			ID:        h.nextCardEventIDLocked(),
			Kind:      cards.EventKindPlay,
			ActorID:   hacker.ID,
			ActorName: hacker.Name,
			CardID:    cards.IDRansomware,
			CardName:  "Ransomware",
			CardIcon:  cards.IconRansomware,
			Category:  cards.CategoryDebuff,
			Text:      fmt.Sprintf("%s %s collected %d pts in ransom from %d %s!", cards.IconRansomware, hacker.Name, total, count, noun),
		})
	}

	// Step F: Turkey multi-round streak bonuses (+500 at 2 in a row, +1500 at 3 in a row).
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil || !p.TurkeyActive {
			continue
		}
		if p.RoundAnswered && p.RoundCorrect {
			p.TurkeyStreak++
			switch p.TurkeyStreak {
			case 2:
				p.RoundPoints += cards.TurkeyDoubleBonus
				p.Score += cards.TurkeyDoubleBonus
				p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s Turkey 2 in a row (+%d pts)", cards.IconTurkey, cards.TurkeyDoubleBonus))
				events = append(events, cards.Event{
					ID:        h.nextCardEventIDLocked(),
					Kind:      cards.EventKindPlay,
					ActorID:   p.ID,
					ActorName: p.Name,
					CardID:    cards.IDTurkey,
					CardName:  "Turkey",
					CardIcon:  cards.IconTurkey,
					Category:  cards.CategoryBuff,
					Text:      fmt.Sprintf("%s %s hit 2 in a row with Turkey (+%d pts)!", cards.IconTurkey, p.Name, cards.TurkeyDoubleBonus),
				})
			case 3:
				p.RoundPoints += cards.TurkeyTripleBonus
				p.Score += cards.TurkeyTripleBonus
				p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s TURKEY! 3 in a row (+%d pts)", cards.IconTurkey, cards.TurkeyTripleBonus))
				events = append(events, cards.Event{
					ID:        h.nextCardEventIDLocked(),
					Kind:      cards.EventKindPlay,
					ActorID:   p.ID,
					ActorName: p.Name,
					CardID:    cards.IDTurkey,
					CardName:  "Turkey",
					CardIcon:  cards.IconTurkey,
					Category:  cards.CategoryBuff,
					Text:      fmt.Sprintf("%s %s bowled a TURKEY! 3 in a row (+%d pts)!", cards.IconTurkey, p.Name, cards.TurkeyTripleBonus),
				})
				p.TurkeyActive = false
				p.TurkeyStreak = 0
			}
		} else {
			p.TurkeyActive = false
			p.TurkeyStreak = 0
		}
	}

	// Step G: Bomb detonation notes for victims who didn't beat the fuse.
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil || !p.ActiveEffects.Bomb || p.RoundAnswered {
			continue
		}
		p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s Options blown up by Bomb!", cards.IconBomb))
	}

	return events
}

func (h *Hub) handlePayRansom(c *Client, round int) {
	if c.playerID == "" {
		return
	}

	h.mu.Lock()
	if !h.cardsEnabled || h.phase != PhasePlaying || h.audioPending || round != h.roundNumber {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok || p.RoundAnswered || p.ActiveEffects.RansomwareBy == "" || p.ActiveEffects.RansomPaid {
		h.mu.Unlock()
		return
	}

	p.ActiveEffects.RansomPaid = true
	p.Score -= cards.RansomwareCost
	if hacker := h.players[p.ActiveEffects.RansomwareBy]; hacker != nil && hacker.ID != p.ID {
		hacker.Score += cards.RansomwareCost
	}
	p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s Paid -%d pts ransom to %s", cards.IconRansomware, cards.RansomwareCost, p.ActiveEffects.RansomwareFrom))

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleCardReady(c *Client) {
	if c.playerID == "" {
		return
	}

	h.mu.Lock()
	if !h.isCardBreakActiveLocked() {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok {
		h.mu.Unlock()
		return
	}
	if !p.RollResolved {
		h.mu.Unlock()
		h.sendError(c, "Finish resolving your rolled card first.")
		return
	}
	p.CardBreakReady = true

	if h.allConnectedCardReadyLocked() {
		h.stopRevealTimerLocked()
		h.startRoundLocked()
	}

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}
