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
    if (effects.emp) {
      badges.push(`<span class="effect-pill debuff">🌩️ 2.5s EMP</span>`);
    }
    if (effects.upside_down) {
      badges.push(`<span class="effect-pill debuff">🙃 Upside Down</span>`);
    }
    if (effects.sticky_buttons) {
      badges.push(`<span class="effect-pill debuff">👆 ${effects.sticky_taps || 3}× Tap</span>`);
    }
    if (effects.frozen_screen) {
      badges.push(`<span class="effect-pill debuff">🧊 Frozen</span>`);
    }
    if (effects.quicksand) {
      badges.push(`<span class="effect-pill debuff">⏳ Quicksand</span>`);
    }
    if (effects.pickpocketed) {
      badges.push(`<span class="effect-pill debuff">🦝 Pickpocketed</span>`);
    }
    if (effects.taxed) {
      badges.push(`<span class="effect-pill debuff">🏴‍☠️ Taxed</span>`);
    }
    if (effects.night_vision && !effects.blackout) {
      badges.push(`<span class="effect-pill buff">🕶️ Night Vision</span>`);
    }
    if (effects.blackout) {
      badges.push(`<span class="effect-pill debuff">🌑 Blackout</span>`);
    }
    if (effects.ransomware) {
      badges.push(`<span class="effect-pill debuff">🦠 Encrypted</span>`);
    }
    if (effects.brute_force) {
      badges.push(`<span class="effect-pill buff">💻 3s Crack</span>`);
    }
    if (effects.spyware_target_name) {
      badges.push(`<span class="effect-pill buff">🕵️ Spying (${escapeHTML(effects.spyware_target_name)})</span>`);
    }
    if (effects.ddos) {
      badges.push(`<span class="effect-pill debuff">💥 Popup Flood</span>`);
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
    if (effects.emp) parts.push("🌩️ EMP (2.5s)");
    if (effects.upside_down) parts.push("🙃 Upside Down");
    if (effects.sticky_buttons) parts.push("👆 Sticky Buttons");
    if (effects.frozen_screen) parts.push("🧊 Frozen Screen");
    if (effects.quicksand) parts.push("⏳ Quicksand");
    if (effects.pickpocketed) parts.push("🦝 Pickpocketed");
    if (effects.taxed) parts.push("🏴‍☠️ Taxed (15%)");
    if (effects.night_vision && !effects.blackout) parts.push("🕶️ Night Vision");
    if (effects.blackout) parts.push("🌑 Blackout");
    if (effects.ransomware) parts.push("🦠 Ransomware");
    if (effects.brute_force) parts.push("💻 Brute Force");
    if (effects.spyware_target_name) parts.push(`🕵️ Spyware (${effects.spyware_target_name})`);
    if (effects.ddos) parts.push("💥 Popup Flood");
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
        : card.target_type === "all_opponents"
        ? "ALL RIVALS"
        : card.target_type === "all"
        ? "ALL PLAYERS"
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

  function hasFiniteAccel(e) {
    if (!e) return false;
    const acc = e.acceleration;
    const accG = e.accelerationIncludingGravity;
    const hasAcc =
      acc &&
      (Number.isFinite(acc.x) || Number.isFinite(acc.y) || Number.isFinite(acc.z));
    const hasAccG =
      accG &&
      (Number.isFinite(accG.x) || Number.isFinite(accG.y) || Number.isFinite(accG.z));
    return Boolean(hasAcc || hasAccG);
  }

  function createMotionManager() {
    let state = "unavailable";
    let hasSensorData = false;
    let probed = false;

    if (window.isSecureContext && typeof window.DeviceMotionEvent !== "undefined") {
      if (typeof window.DeviceMotionEvent.requestPermission === "function") {
        state = "needs_permission";
      } else {
        state = "granted";
      }
    }

    function probeOnce() {
      if (state !== "granted" || probed) return;
      probed = true;
      const onProbe = (e) => {
        if (!hasFiniteAccel(e)) return;
        hasSensorData = true;
        window.removeEventListener("devicemotion", onProbe);
      };
      window.addEventListener("devicemotion", onProbe);
    }

    if (state === "granted") {
      probeOnce();
    }

    async function requestPermission() {
      if (state === "granted") {
        probeOnce();
        return true;
      }
      if (state !== "needs_permission") {
        return false;
      }
      try {
        const res = await window.DeviceMotionEvent.requestPermission();
        if (res === "granted") {
          state = "granted";
          probeOnce();
          return true;
        }
        state = "denied";
        return false;
      } catch (_err) {
        return false;
      }
    }

    function markSensorData() {
      hasSensorData = true;
    }

    function getState() {
      return { state, hasSensorData };
    }

    return { requestPermission, probeOnce, markSensorData, getState };
  }

  function createFreezeController(overlayEl, choicesEl, motionManager) {
    let active = false;
    let progress = 0;
    let target = 8;
    let tapOnlyMode = false;
    let lastG = null;
    let lastShakeMs = 0;
    let onThawedCb = null;
    let fallbackTimer = null;
    let shatterTimer = null;
    let crackAnimTimer = null;
    let motionListening = false;

    function clearTimers() {
      if (fallbackTimer !== null) {
        clearTimeout(fallbackTimer);
        fallbackTimer = null;
      }
      if (shatterTimer !== null) {
        clearTimeout(shatterTimer);
        shatterTimer = null;
      }
      if (crackAnimTimer !== null) {
        clearTimeout(crackAnimTimer);
        crackAnimTimer = null;
      }
    }

    function stopMotionListener() {
      if (motionListening) {
        window.removeEventListener("devicemotion", handleMotion);
        motionListening = false;
      }
    }

    function startMotionListener() {
      if (motionListening) return;
      if (motionManager && motionManager.getState().state === "granted") {
        window.addEventListener("devicemotion", handleMotion);
        motionListening = true;
      }
    }

    function getSubtitleText() {
      const mState = motionManager ? motionManager.getState().state : "unavailable";
      if (tapOnlyMode) {
        return "Ice locked! Tap rapidly to shatter!";
      }
      if (mState === "needs_permission") {
        return "Enable shake sensor or tap rapidly to shatter!";
      }
      return "Shake your phone to shatter the ice!";
    }

    function updateUI() {
      if (!overlayEl) return;
      const pct = Math.min(100, Math.round((progress / Math.max(1, target)) * 100));
      let stage = 0;
      if (pct >= 75) stage = 3;
      else if (pct >= 50) stage = 2;
      else if (pct >= 25) stage = 1;
      overlayEl.dataset.crackStage = String(stage);

      const fillEl = overlayEl.querySelector(".freeze-progress-fill");
      const labelEl = overlayEl.querySelector(".freeze-progress-label");
      const subEl = overlayEl.querySelector(".freeze-subtitle");
      const permBtn = overlayEl.querySelector(".freeze-perm-btn");
      const hintEl = overlayEl.querySelector(".freeze-chip-hint");

      if (fillEl) fillEl.style.width = `${pct}%`;
      if (labelEl) labelEl.textContent = `${pct}% thawed`;
      if (subEl) subEl.textContent = getSubtitleText();
      if (permBtn) {
        const mState = motionManager ? motionManager.getState().state : "unavailable";
        permBtn.classList.toggle("hidden", mState !== "needs_permission");
      }
      if (hintEl) {
        hintEl.textContent = tapOnlyMode ? "Keep tapping anywhere on the ice!" : "Or tap ice to chip it";
      }
    }

    function pulseCrack() {
      if (!overlayEl) return;
      overlayEl.classList.remove("is-cracking");
      void overlayEl.offsetWidth;
      overlayEl.classList.add("is-cracking");
      if (crackAnimTimer !== null) {
        clearTimeout(crackAnimTimer);
      }
      crackAnimTimer = setTimeout(() => {
        if (overlayEl) overlayEl.classList.remove("is-cracking");
        crackAnimTimer = null;
      }, 170);
    }

    function addProgress(amount, triggerVibrate) {
      if (!active) return;
      progress = Math.min(target, progress + amount);
      pulseCrack();
      if (triggerVibrate && navigator.vibrate) {
        try {
          navigator.vibrate(25);
        } catch (_err) {
          // ignore vibrate errors
        }
      }
      updateUI();
      if (progress >= target) {
        thaw();
      }
    }

    function handleMotion(e) {
      if (!active || !hasFiniteAccel(e)) return;
      if (motionManager) {
        motionManager.markSensorData();
      }
      if (fallbackTimer !== null) {
        clearTimeout(fallbackTimer);
        fallbackTimer = null;
      }
      if (tapOnlyMode) {
        tapOnlyMode = false;
        updateUI();
      }

      const acc = e.acceleration;
      let linearMag = 0;
      if (
        acc &&
        Number.isFinite(acc.x) &&
        Number.isFinite(acc.y) &&
        Number.isFinite(acc.z)
      ) {
        linearMag = Math.hypot(acc.x, acc.y, acc.z);
      }

      const accG = e.accelerationIncludingGravity;
      let deltaMag = 0;
      if (
        accG &&
        Number.isFinite(accG.x) &&
        Number.isFinite(accG.y) &&
        Number.isFinite(accG.z)
      ) {
        if (lastG) {
          deltaMag = Math.hypot(accG.x - lastG.x, accG.y - lastG.y, accG.z - lastG.z);
        }
        lastG = { x: accG.x, y: accG.y, z: accG.z };
      }

      const now = performance.now();
      if ((linearMag >= 13 || deltaMag >= 15) && now - lastShakeMs >= 140) {
        lastShakeMs = now;
        const boost = Math.max(linearMag, deltaMag) >= 26 ? 1.25 : 1;
        addProgress(boost, true);
      }
    }

    function renderOverlayMarkup() {
      if (!overlayEl) return;
      overlayEl.innerHTML = `
        <svg class="freeze-cracks" viewBox="0 0 300 320" preserveAspectRatio="none" aria-hidden="true">
          <path class="freeze-crack crack-1" d="M150 155 L112 108 L82 95 M112 108 L126 62 M150 155 L196 122 L228 104" />
          <path class="freeze-crack crack-2" d="M150 155 L92 178 L42 164 M92 178 L66 232 M150 155 L210 186 L262 172" />
          <path class="freeze-crack crack-3" d="M150 155 L138 218 L108 278 M138 218 L184 252 L212 302 M196 122 L182 54" />
        </svg>
        <div class="freeze-content">
          <div class="freeze-icon" aria-hidden="true">🧊</div>
          <div class="freeze-title">Frozen Screen!</div>
          <div class="freeze-subtitle"></div>
          <div class="freeze-progress-track" aria-hidden="true">
            <div class="freeze-progress-fill"></div>
          </div>
          <div class="freeze-progress-label">0% thawed</div>
          <button type="button" class="freeze-perm-btn hidden">Enable Shake Sensor</button>
          <div class="freeze-chip-hint"></div>
        </div>
      `;
    }

    function thaw() {
      if (!active) return;
      active = false;
      stopMotionListener();
      if (fallbackTimer !== null) {
        clearTimeout(fallbackTimer);
        fallbackTimer = null;
      }
      if (choicesEl) {
        choicesEl.classList.remove("is-frozen");
      }
      const cb = onThawedCb;
      onThawedCb = null;
      if (overlayEl) {
        overlayEl.classList.remove("is-cracking");
        overlayEl.classList.add("is-shattering");
        shatterTimer = setTimeout(() => {
          if (overlayEl) {
            overlayEl.classList.add("hidden");
            overlayEl.classList.remove("is-shattering");
            overlayEl.innerHTML = "";
          }
          shatterTimer = null;
        }, 220);
      }
      if (typeof cb === "function") cb();
    }

    function stop() {
      active = false;
      stopMotionListener();
      clearTimers();
      onThawedCb = null;
      lastG = null;
      lastShakeMs = 0;
      progress = 0;
      tapOnlyMode = false;
      if (choicesEl) {
        choicesEl.classList.remove("is-frozen");
      }
      if (overlayEl) {
        overlayEl.classList.add("hidden");
        overlayEl.classList.remove("is-shattering", "is-cracking");
        overlayEl.dataset.crackStage = "0";
        overlayEl.innerHTML = "";
      }
    }

    function start(targetShakes, onThawed) {
      stop();
      if (!overlayEl) {
        if (typeof onThawed === "function") onThawed();
        return;
      }
      target = Math.max(1, targetShakes || 8);
      progress = 0;
      lastG = null;
      lastShakeMs = 0;
      onThawedCb = onThawed || null;
      active = true;

      const mInfo = motionManager
        ? motionManager.getState()
        : { state: "unavailable", hasSensorData: false };
      tapOnlyMode = mInfo.state === "unavailable" || mInfo.state === "denied";

      renderOverlayMarkup();
      if (choicesEl) {
        choicesEl.classList.add("is-frozen");
      }
      overlayEl.classList.remove("hidden", "is-shattering", "is-cracking");
      updateUI();

      if (mInfo.state === "granted") {
        startMotionListener();
        if (!mInfo.hasSensorData) {
          fallbackTimer = setTimeout(() => {
            fallbackTimer = null;
            if (!active) return;
            const cur = motionManager ? motionManager.getState() : { hasSensorData: false };
            if (!cur.hasSensorData) {
              tapOnlyMode = true;
              updateUI();
            }
          }, 1200);
        }
      }
    }

    function handleOverlayClick(e) {
      if (!active) return;
      const permBtn = e.target.closest(".freeze-perm-btn");
      if (permBtn && motionManager) {
        e.preventDefault();
        motionManager.requestPermission().then((granted) => {
          if (!active) return;
          if (granted) {
            tapOnlyMode = false;
            startMotionListener();
            const cur = motionManager.getState();
            if (!cur.hasSensorData) {
              if (fallbackTimer !== null) clearTimeout(fallbackTimer);
              fallbackTimer = setTimeout(() => {
                fallbackTimer = null;
                if (!active) return;
                if (!motionManager.getState().hasSensorData) {
                  tapOnlyMode = true;
                  updateUI();
                }
              }, 1200);
            }
          } else {
            tapOnlyMode = true;
          }
          updateUI();
        });
        addProgress(target / 16, false);
        return;
      }
      const chip = tapOnlyMode ? target / 12 : target / 16;
      addProgress(chip, false);
    }

    if (overlayEl) {
      overlayEl.addEventListener("click", handleOverlayClick);
    }

    function isActive() {
      return active;
    }

    return { start, stop, isActive };
  }

  function createSandController(overlayEl) {
    let rafId = null;
    let deadlinePerf = 0;

    function stop() {
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
      if (overlayEl) {
        overlayEl.classList.add("hidden");
        overlayEl.style.height = "0%";
      }
    }

    function start(remainingMs, durationMs) {
      if (!overlayEl) return;
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
      const totalMs = Math.max(1, durationMs || 15000);
      deadlinePerf = performance.now() + Math.max(0, remainingMs || 0);
      overlayEl.classList.remove("hidden");

      function tick() {
        const leftMs = Math.max(0, deadlinePerf - performance.now());
        const pct = Math.max(0, Math.min(100, (1 - leftMs / totalMs) * 100));
        overlayEl.style.height = `${pct.toFixed(2)}%`;
        if (leftMs > 0) {
          rafId = requestAnimationFrame(tick);
        } else {
          rafId = null;
        }
      }
      tick();
    }

    return { start, stop };
  }

  function createDDoSController(layerEl) {
    let active = false;
    let onClearedCb = null;

    const popupDefs = [
      { title: "⚠️ ERROR 404", body: "Brain not found. Close to retry." },
      { title: "🛑 HTTP 429", body: "Too many taps detected!" },
      { title: "🔄 UPDATE REQUIRED", body: "Restarting quiz engine..." },
      { title: "💾 MEMORY FULL", body: "Please clear popup to continue." },
      { title: "⚡ WARNING", body: "Firewall breach in progress!" },
    ];

    const positions = [
      { top: "6%", left: "4%" },
      { top: "24%", left: "16%" },
      { top: "44%", left: "6%" },
      { top: "60%", left: "14%" },
      { top: "34%", left: "10%" },
    ];

    function stop() {
      active = false;
      onClearedCb = null;
      if (layerEl) {
        layerEl.classList.add("hidden");
        layerEl.innerHTML = "";
      }
    }

    function start(count, onCleared) {
      stop();
      if (!layerEl) {
        if (typeof onCleared === "function") onCleared();
        return;
      }
      const total = Math.max(1, Math.min(5, count || 4));
      active = true;
      onClearedCb = onCleared || null;

      let html = "";
      for (let i = 0; i < total; i++) {
        const def = popupDefs[i % popupDefs.length];
        const pos = positions[i % positions.length];
        html += `
          <div class="ddos-popup" style="top: ${pos.top}; left: ${pos.left}; z-index: ${10 + i};">
            <div class="ddos-popup-bar">
              <span class="ddos-popup-title">${escapeHTML(def.title)}</span>
              <button type="button" class="ddos-popup-close" data-ddos-close aria-label="Close alert">&times;</button>
            </div>
            <div class="ddos-popup-body">${escapeHTML(def.body)}</div>
          </div>
        `;
      }
      layerEl.innerHTML = html;
      layerEl.classList.remove("hidden");
    }

    if (layerEl) {
      layerEl.addEventListener("click", (e) => {
        if (!active) return;
        const closeBtn = e.target.closest("[data-ddos-close]");
        if (!closeBtn) return;
        const popup = closeBtn.closest(".ddos-popup");
        if (popup) popup.remove();
        if (layerEl.querySelectorAll(".ddos-popup").length === 0) {
          active = false;
          layerEl.classList.add("hidden");
          layerEl.innerHTML = "";
          const cb = onClearedCb;
          onClearedCb = null;
          if (typeof cb === "function") cb();
        }
      });
    }

    function isActive() {
      return active;
    }

    return { start, stop, isActive };
  }

  window.TriviaCards = {
    renderActiveEffectBadges,
    renderIncomingEffectsSummary,
    renderCardTileHTML,
    createRollAnimator,
    createButtonShuffler,
    createMotionManager,
    createFreezeController,
    createSandController,
    createDDoSController,
  };
})();
