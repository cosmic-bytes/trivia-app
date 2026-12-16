package game

import (
	"fmt"
	"math"
	"sort"
	"strings"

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

	for _, p := range h.players {
		if p.PendingRoll != nil {
			if len(p.Hand) < cards.MaxHandSize {
				p.Hand = append(p.Hand, *p.PendingRoll)
			}
			p.PendingRoll = nil
			p.RollResolved = true
		}

		eff := cards.ResolveForRound(p.NextRoundEffects, h.choices, h.correctIndex, h.rng)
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
	if card.TargetType == cards.TargetSelf {
		return actor, ""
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

	// Step D: Pickpocket settlement (steal 40% of victim's positive earned points, capped at 100% total).
	for _, pid := range h.playerOrder {
		v := h.players[pid]
		if v == nil {
			continue
		}
		thieves := v.ActiveEffects.PickpocketBy
		victimEarned := earned[v.ID]
		if len(thieves) == 0 || victimEarned <= 0 {
			continue
		}
		eachRate := cards.PickpocketRate
		if float64(len(thieves))*eachRate > 1.0 {
			eachRate = 1.0 / float64(len(thieves))
		}
		totalStolen := 0
		for _, ref := range thieves {
			thief := h.players[ref.PlayerID]
			if thief == nil || thief.ID == v.ID {
				continue
			}
			steal := int(math.Round(float64(victimEarned) * eachRate))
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
	}

	return events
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
