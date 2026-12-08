(function () {
  "use strict";

  function escapeHTML(str) {
    const div = document.createElement("div");
    div.textContent = str == null ? "" : String(str);
    return div.innerHTML;
  }

  function renderActiveEffectBadges(effects) {
    if (!effects) return "";
    const badges = [];
    if (effects.double_count > 0) {
      const label = effects.double_count > 1 ? `2× ×${effects.double_count}` : "2× Points";
      badges.push(`<span class="effect-pill buff">⚡ ${escapeHTML(label)}</span>`);
    }
    if (effects.remove_two) {
      badges.push(`<span class="effect-pill buff">✂️ 50/50 Cut</span>`);
    }
    if (effects.shield) {
      badges.push(`<span class="effect-pill buff">🛡️ Shielded</span>`);
    }
    if (effects.time_freeze) {
      const freezeSec = Math.round((effects.time_freeze_ms || 5000) / 1000);
      badges.push(`<span class="effect-pill buff">❄️ ${freezeSec}s Freeze</span>`);
    }
    if (effects.reflect) {
      badges.push(`<span class="effect-pill buff">🪞 Reverse</span>`);
    }
    if (effects.second_chance) {
      const label = effects.second_chance_used ? "2nd Chance Used" : "Second Chance";
      badges.push(`<span class="effect-pill buff">🛟 ${label}</span>`);
    }
    if (effects.high_roller) {
      badges.push(`<span class="effect-pill buff">🎲 High Roller (3× / -500)</span>`);
    }
    if (effects.piggyback_target_name) {
      badges.push(`<span class="effect-pill buff">🦜 Piggyback (${escapeHTML(effects.piggyback_target_name)})</span>`);
    }
    if (effects.half_count > 0) {
      const label = effects.half_count > 1 ? `½× ×${effects.half_count}` : "½× Points";
      badges.push(`<span class="effect-pill debuff">📉 ${escapeHTML(label)}</span>`);
    }
    if (effects.scramble) {
      badges.push(`<span class="effect-pill debuff">🔀 Scrambled</span>`);
    }
    if (effects.button_shuffle) {
      badges.push(`<span class="effect-pill debuff">🌪️ 0.2s Chaos</span>`);
    }
    if (effects.lockout) {
      const lockSec = Math.round((effects.lockout_ms || 4000) / 1000);
      badges.push(`<span class="effect-pill debuff">🔒 ${lockSec}s Lockout</span>`);
    }
    if (effects.upside_down) {
      badges.push(`<span class="effect-pill debuff">🙃 Upside Down</span>`);
    }
    if (effects.sticky_buttons) {
      badges.push(`<span class="effect-pill debuff">👆 ${effects.sticky_taps || 3}× Tap</span>`);
    }
    if (effects.pickpocketed) {
      badges.push(`<span class="effect-pill debuff">🦝 Pickpocketed</span>`);
    }
    return badges.join("");
  }

  function renderIncomingEffectsSummary(effects) {
    if (!effects) return "";
    const parts = [];
    if (effects.double_count > 0) parts.push(`⚡ ${Math.pow(2, effects.double_count)}× Points`);
    if (effects.remove_two) parts.push("✂️ 50/50 Cut");
    if (effects.shield) parts.push("🛡️ Shield");
    if (effects.time_freeze) parts.push("❄️ Time Freeze");
    if (effects.reflect) parts.push("🪞 Reverse (Hidden Trap)");
    if (effects.second_chance) parts.push("🛟 Second Chance");
    if (effects.high_roller) parts.push("🎲 High Roller");
    if (effects.piggyback_target_name) parts.push(`🦜 Piggyback (${effects.piggyback_target_name})`);
    if (effects.half_count > 0) parts.push(`📉 ${Math.pow(0.5, effects.half_count)}× Points`);
    if (effects.scramble) parts.push("🔀 Word Scramble");
    if (effects.button_shuffle) parts.push("🌪️ Button Chaos");
    if (effects.lockout) parts.push("🔒 Lockout");
    if (effects.upside_down) parts.push("🙃 Upside Down");
    if (effects.sticky_buttons) parts.push("👆 Sticky Buttons");
    if (effects.pickpocketed) parts.push("🦝 Pickpocketed");
    return parts.join(" · ");
  }

  function renderCardTileHTML(card, opts) {
    const o = opts || {};
    const catClass = card.category === "buff" ? "buff" : "debuff";
    const selectedClass = o.selected ? " is-selected" : "";
    const compactClass = o.compact ? " is-compact" : "";
    const disabledAttr = o.disabled ? " disabled" : "";
    const dataAttr = o.dataAttr ? ` ${o.dataAttr}` : "";
    const tagText =
      card.target_type === "self"
        ? "SELF BUFF"
        : card.category === "buff"
        ? "TARGET BUFF"
        : "ATTACK";

    return `
      <button type="button" class="power-card ${catClass}${selectedClass}${compactClass}"${dataAttr}${disabledAttr}>
        <div class="power-card-top">
          <span class="power-card-tag">${tagText}</span>
          <span class="power-card-badge">${escapeHTML(card.short_label || "")}</span>
        </div>
        <div class="power-card-body">
          <span class="power-card-icon">${escapeHTML(card.icon || "🃏")}</span>
          <div class="power-card-text">
            <div class="power-card-name">${escapeHTML(card.name || "")}</div>
            <div class="power-card-desc">${escapeHTML(card.description || "")}</div>
          </div>
        </div>
      </button>
    `;
  }

  function createRollAnimator(viewportEl) {
    let fallbackTimer = null;
    let cancelled = false;

    function reset() {
      cancelled = true;
      if (fallbackTimer !== null) {
        clearTimeout(fallbackTimer);
        fallbackTimer = null;
      }
      if (viewportEl) {
        viewportEl.innerHTML = "";
        viewportEl.classList.remove("is-spinning", "is-landed");
      }
    }

    function start(targetCard, catalog, onDone) {
      reset();
      cancelled = false;
      if (!viewportEl || !targetCard) {
        if (typeof onDone === "function") onDone();
        return;
      }

      const pool = Array.isArray(catalog) && catalog.length > 0 ? catalog : [targetCard];
      const totalSlots = 25;
      const winIndex = 20;

      const track = document.createElement("div");
      track.className = "roll-reel-track";

      for (let i = 0; i < totalSlots; i++) {
        const card = i === winIndex ? targetCard : pool[Math.floor(Math.random() * pool.length)];
        const slot = document.createElement("div");
        slot.className = `roll-reel-slot ${card.category === "buff" ? "buff" : "debuff"}`;
        if (i === winIndex) {
          slot.classList.add("is-winner-slot");
        }
        slot.innerHTML = `
          <div class="roll-slot-icon">${escapeHTML(card.icon || "🃏")}</div>
          <div class="roll-slot-label">${escapeHTML(card.short_label || card.name || "")}</div>
        `;
        track.appendChild(slot);
      }

      const needle = document.createElement("div");
      needle.className = "roll-reel-needle";
      needle.setAttribute("aria-hidden", "true");

      viewportEl.innerHTML = "";
      viewportEl.appendChild(track);
      viewportEl.appendChild(needle);

      const reducedMotion =
        window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

      function computeTargetX() {
        const viewportWidth = viewportEl.clientWidth || 300;
        const winEl = track.children[winIndex];
        const slotWidth = winEl ? winEl.offsetWidth || 88 : 88;
        const slotCenter = winEl ? winEl.offsetLeft + slotWidth / 2 : winIndex * 98 + 44;
        return viewportWidth / 2 - slotCenter;
      }

      let finished = false;
      function finish() {
        if (finished || cancelled) return;
        finished = true;
        if (fallbackTimer !== null) {
          clearTimeout(fallbackTimer);
          fallbackTimer = null;
        }
        viewportEl.classList.remove("is-spinning");
        viewportEl.classList.add("is-landed");
        if (typeof onDone === "function") onDone();
      }

      if (reducedMotion) {
        track.style.transition = "none";
        track.style.transform = `translate3d(${computeTargetX()}px, 0, 0)`;
        finish();
        return;
      }

      viewportEl.classList.add("is-spinning");
      track.style.transition = "none";
      track.style.transform = "translate3d(0px, 0, 0)";
      // Force layout before starting CSS transition
      void track.offsetWidth;

      const targetX = computeTargetX();
      track.style.transition = "transform 1.75s cubic-bezier(0.1, 0.85, 0.16, 1)";
      track.style.transform = `translate3d(${targetX}px, 0, 0)`;

      track.addEventListener(
        "transitionend",
        () => {
          finish();
        },
        { once: true }
      );
      fallbackTimer = setTimeout(finish, 1900);
    }

    return { start, reset };
  }

  function createButtonShuffler(containerEl) {
    let intervalId = null;
    let lastPerm = [0, 1, 2, 3];

    function stop() {
      if (intervalId !== null) {
        clearInterval(intervalId);
        intervalId = null;
      }
    }

    function nextPermutation(n) {
      const next = [];
      for (let i = 0; i < n; i++) next.push(i);

      for (let attempt = 0; attempt < 8; attempt++) {
        for (let i = n - 1; i > 0; i--) {
          const j = Math.floor(Math.random() * (i + 1));
          const tmp = next[i];
          next[i] = next[j];
          next[j] = tmp;
        }
        let changed = false;
        for (let i = 0; i < n; i++) {
          if (next[i] !== lastPerm[i]) {
            changed = true;
            break;
          }
        }
        if (changed) break;
      }
      lastPerm = next;
      return next;
    }

    function applyOrder() {
      if (!containerEl) return;
      const buttons = containerEl.querySelectorAll(".choice-btn");
      if (buttons.length < 2) return;
      const perm = nextPermutation(buttons.length);
      buttons.forEach((btn, idx) => {
        btn.style.order = String(perm[idx]);
      });
    }

    function start(intervalMs) {
      stop();
      const ms = Math.max(120, intervalMs || 200);
      applyOrder();
      intervalId = setInterval(applyOrder, ms);
    }

    return { start, stop };
  }

  window.TriviaCards = {
    renderActiveEffectBadges,
    renderIncomingEffectsSummary,
    renderCardTileHTML,
    createRollAnimator,
    createButtonShuffler,
  };
})();
