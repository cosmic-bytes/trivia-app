(function () {
  "use strict";

  const LETTERS = ["A", "B", "C", "D"];
  const ROUND_DURATION_MS = 15000;
  const role = document.body.dataset.role || "player";

  function safeRandomID() {
    if (window.crypto && typeof window.crypto.getRandomValues === "function") {
      const bytes = new Uint8Array(12);
      window.crypto.getRandomValues(bytes);
      return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    }
    return "p-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 10);
  }

  function escapeHTML(str) {
    const div = document.createElement("div");
    div.textContent = str == null ? "" : String(str);
    return div.innerHTML;
  }

  function createWSClient(roleName, onOpen, onMessage, onStatusChange) {
    let ws = null;
    let retryMs = 500;
    let reconnectTimer = null;

    function connect() {
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
      const url = `${proto}//${window.location.host}/ws?role=${encodeURIComponent(roleName)}`;
      ws = new WebSocket(url);

      ws.addEventListener("open", () => {
        retryMs = 500;
        onStatusChange(true);
        onOpen();
      });

      ws.addEventListener("message", (evt) => {
        try {
          const data = JSON.parse(evt.data);
          onMessage(data);
        } catch (err) {
          console.error("Bad WS JSON:", err);
        }
      });

      ws.addEventListener("close", () => {
        onStatusChange(false);
        reconnectTimer = setTimeout(connect, retryMs);
        retryMs = Math.min(retryMs * 1.5, 4000);
      });

      ws.addEventListener("error", () => {
        try {
          ws.close();
        } catch (_) {}
      });
    }

    document.addEventListener("visibilitychange", () => {
      if (!document.hidden && (!ws || ws.readyState === WebSocket.CLOSED)) {
        connect();
      }
    });

    connect();

    return {
      send(obj) {
        if (ws && ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify(obj));
          return true;
        }
        return false;
      },
    };
  }

  // Smooth timer controller shared by host and player
  function createTimerAnimator(fillEl, textEl) {
    let rafId = null;
    let deadlinePerf = 0;

    function stop() {
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
    }

    function start(remainingMs) {
      stop();
      const clamped = Math.max(0, remainingMs || 0);
      deadlinePerf = performance.now() + clamped;

      function tick() {
        const leftMs = Math.max(0, deadlinePerf - performance.now());
        const pct = Math.max(0, Math.min(1, leftMs / ROUND_DURATION_MS));
        if (fillEl) {
          fillEl.style.transform = `scaleX(${pct})`;
        }
        if (textEl) {
          textEl.textContent = (leftMs / 1000).toFixed(1) + "s";
        }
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

  function createConfettiController() {
    const COLORS = ["#fbbf24", "#7c5cff", "#f43f8e", "#10b981", "#38bdf8", "#fb923c", "#facc15", "#ffffff"];
    let canvasEl = null;
    let ctx = null;
    let rafId = null;
    let particles = [];
    let pendingBursts = [];
    let width = 0;
    let height = 0;
    let dpr = 1;
    let lastTime = 0;
    let elapsedSec = 0;
    let resizeHandler = null;

    function randBetween(min, max) {
      return min + Math.random() * (max - min);
    }

    function resizeCanvas() {
      if (!canvasEl) return;
      width = window.innerWidth || document.documentElement.clientWidth || 375;
      height = window.innerHeight || document.documentElement.clientHeight || 667;
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvasEl.width = Math.max(1, Math.floor(width * dpr));
      canvasEl.height = Math.max(1, Math.floor(height * dpr));
    }

    function clear() {
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
      if (resizeHandler) {
        window.removeEventListener("resize", resizeHandler);
        resizeHandler = null;
      }
      particles = [];
      pendingBursts = [];
      lastTime = 0;
      elapsedSec = 0;
      if (canvasEl) {
        canvasEl.remove();
        canvasEl = null;
        ctx = null;
      }
    }

    function spawnBurst(opts) {
      const baseUnit = Math.min(width, height);
      const ox = opts.xRatio * width;
      const oy = opts.yRatio * height;

      for (let i = 0; i < opts.count; i++) {
        const isCircle = Math.random() < 0.2;
        const w = isCircle ? randBetween(6, 10) : randBetween(7, 13);
        const h = isCircle ? w : randBetween(4, 9);
        const angleRad = (randBetween(opts.minAngleDeg, opts.maxAngleDeg) * Math.PI) / 180;
        const speed = randBetween(opts.minSpeedRatio, opts.maxSpeedRatio) * baseUnit;
        const maxLife = randBetween(2.3, 3.4);

        particles.push({
          x: ox,
          y: oy,
          vx: Math.cos(angleRad) * speed,
          vy: Math.sin(angleRad) * speed - (opts.upwardBoostRatio || 0) * height,
          gravity: randBetween(0.75, 1.05) * height,
          drag: randBetween(0.935, 0.96),
          wobblePhase: randBetween(0, Math.PI * 2),
          wobbleSpeed: randBetween(4, 8),
          wobbleAmp: randBetween(18, 46),
          rotation: randBetween(0, Math.PI * 2),
          rotSpeed: randBetween(-6, 6),
          tilt: randBetween(0, Math.PI * 2),
          tiltSpeed: randBetween(6, 12) * (Math.random() < 0.5 ? -1 : 1),
          w,
          h,
          isCircle,
          color: COLORS[Math.floor(Math.random() * COLORS.length)],
          age: 0,
          maxLife,
          fadeStart: maxLife * 0.72,
        });
      }
    }

    function tick(now) {
      if (!canvasEl || !ctx) return;

      let dt;
      if (lastTime === 0) {
        lastTime = now;
        dt = 1 / 60;
      } else {
        dt = Math.min(Math.max((now - lastTime) / 1000, 0), 0.05);
        lastTime = now;
      }
      elapsedSec += dt;

      for (let i = pendingBursts.length - 1; i >= 0; i--) {
        if (pendingBursts[i].delaySec <= elapsedSec) {
          spawnBurst(pendingBursts[i].opts);
          pendingBursts.splice(i, 1);
        }
      }

      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, canvasEl.width, canvasEl.height);

      for (let i = particles.length - 1; i >= 0; i--) {
        const p = particles[i];
        p.age += dt;
        if (p.age >= p.maxLife) {
          particles[i] = particles[particles.length - 1];
          particles.pop();
          continue;
        }

        const dragFactor = Math.pow(p.drag, dt * 60);
        p.vx *= dragFactor;
        p.vy = p.vy * dragFactor + p.gravity * dt;
        p.wobblePhase += p.wobbleSpeed * dt;
        p.x += p.vx * dt + Math.sin(p.wobblePhase) * p.wobbleAmp * dt;
        p.y += p.vy * dt;
        p.rotation += p.rotSpeed * dt;
        p.tilt += p.tiltSpeed * dt;

        if (p.y > height + 30) {
          particles[i] = particles[particles.length - 1];
          particles.pop();
          continue;
        }

        const alpha =
          p.age <= p.fadeStart
            ? 1
            : Math.max(0, 1 - (p.age - p.fadeStart) / (p.maxLife - p.fadeStart));

        const cosR = Math.cos(p.rotation);
        const sinR = Math.sin(p.rotation);
        const scaleY = p.isCircle ? 1 : Math.cos(p.tilt);

        ctx.setTransform(
          cosR * dpr,
          sinR * dpr,
          -sinR * scaleY * dpr,
          cosR * scaleY * dpr,
          p.x * dpr,
          p.y * dpr
        );
        ctx.globalAlpha = alpha;
        ctx.fillStyle = p.color;

        if (p.isCircle) {
          ctx.beginPath();
          ctx.arc(0, 0, p.w * 0.5, 0, Math.PI * 2);
          ctx.fill();
        } else {
          ctx.fillRect(-p.w * 0.5, -p.h * 0.5, p.w, p.h);
        }
      }

      if ((pendingBursts.length === 0 && particles.length === 0) || elapsedSec > 6) {
        clear();
        return;
      }

      rafId = requestAnimationFrame(tick);
    }

    function launch(preset) {
      if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
        return;
      }
      clear();

      const canvas = document.createElement("canvas");
      canvas.className = "confetti-layer";
      canvas.setAttribute("aria-hidden", "true");
      document.body.appendChild(canvas);

      const context = canvas.getContext("2d");
      if (!context) {
        canvas.remove();
        return;
      }

      canvasEl = canvas;
      ctx = context;
      resizeHandler = resizeCanvas;
      window.addEventListener("resize", resizeHandler, { passive: true });
      resizeCanvas();

      if (preset === "host") {
        pendingBursts.push(
          {
            delaySec: 0,
            opts: {
              xRatio: 0.5,
              yRatio: 0.38,
              count: 60,
              minAngleDeg: -180,
              maxAngleDeg: 180,
              minSpeedRatio: 0.55,
              maxSpeedRatio: 1.75,
              upwardBoostRatio: 0.42,
            },
          },
          {
            delaySec: 0.22,
            opts: {
              xRatio: 0.08,
              yRatio: 0.82,
              count: 35,
              minAngleDeg: -78,
              maxAngleDeg: -28,
              minSpeedRatio: 1.45,
              maxSpeedRatio: 2.75,
              upwardBoostRatio: 0.25,
            },
          },
          {
            delaySec: 0.22,
            opts: {
              xRatio: 0.92,
              yRatio: 0.82,
              count: 35,
              minAngleDeg: -152,
              maxAngleDeg: -102,
              minSpeedRatio: 1.45,
              maxSpeedRatio: 2.75,
              upwardBoostRatio: 0.25,
            },
          }
        );
      } else {
        pendingBursts.push(
          {
            delaySec: 0,
            opts: {
              xRatio: 0.5,
              yRatio: 0.34,
              count: 48,
              minAngleDeg: -180,
              maxAngleDeg: 180,
              minSpeedRatio: 0.55,
              maxSpeedRatio: 1.7,
              upwardBoostRatio: 0.38,
            },
          },
          {
            delaySec: 0.24,
            opts: {
              xRatio: 0.5,
              yRatio: 0.26,
              count: 22,
              minAngleDeg: -150,
              maxAngleDeg: -30,
              minSpeedRatio: 0.65,
              maxSpeedRatio: 1.55,
              upwardBoostRatio: 0.25,
            },
          }
        );
      }

      rafId = requestAnimationFrame(tick);
    }

    return { launch, clear };
  }

  const confetti = createConfettiController();

  // ==================== HOST CONTROLLER ====================
  if (role === "host") {
    const viewLobby = document.getElementById("view-lobby");
    const viewPlaying = document.getElementById("view-playing");
    const viewReveal = document.getElementById("view-reveal");
    const viewFinished = document.getElementById("view-finished");

    const hostSubline = document.getElementById("host-subline");
    const hostConnPill = document.getElementById("host-conn-pill");
    const btnAutoAdvance = document.getElementById("btn-auto-advance");
    const autoAdvanceDelay = document.getElementById("auto-advance-delay");
    const btnAudioUnlock = document.getElementById("btn-audio-unlock");
    const btnMute = document.getElementById("btn-mute");
    const btnEndGame = document.getElementById("btn-end-game");

    const playlistSelect = document.getElementById("playlist-select");
    const songCountSelect = document.getElementById("song-count-select");
    const gameModeGroup = document.getElementById("game-mode-group");
    const modeGroup = document.getElementById("mode-group");
    const shuffleCheckbox = document.getElementById("shuffle-tracks");
    const btnStartGame = document.getElementById("btn-start-game");
    const joinUrlDisplay = document.getElementById("join-url-display");
    const lobbyPlayerCount = document.getElementById("lobby-player-count");
    const lobbyPlayers = document.getElementById("lobby-players");
    const sessionGamesPill = document.getElementById("session-games-pill");
    const btnResetScoreboard = document.getElementById("btn-reset-scoreboard");
    const lobbyScoreboard = document.getElementById("lobby-scoreboard");

    const playingKicker = document.getElementById("playing-kicker");
    const playingPrompt = document.getElementById("playing-prompt");
    const audioStatusLabel = document.getElementById("audio-status-label");
    const hostChoicesGrid = document.getElementById("host-choices-grid");
    const answeredProgress = document.getElementById("answered-progress");
    const playingPlayers = document.getElementById("playing-players");
    const btnRevealNow = document.getElementById("btn-reveal-now");

    const revealArt = document.getElementById("reveal-art");
    const revealRoundLabel = document.getElementById("reveal-round-label");
    const revealTitle = document.getElementById("reveal-title");
    const revealArtist = document.getElementById("reveal-artist");
    const revealYear = document.getElementById("reveal-year");
    const revealFastest = document.getElementById("reveal-fastest");
    const revealChoices = document.getElementById("reveal-choices");
    const revealLeaderboard = document.getElementById("reveal-leaderboard");
    const btnNextRound = document.getElementById("btn-next-round");
    const hostCardBreakPanel = document.getElementById("host-card-break-panel");
    const hostCardReadyPill = document.getElementById("host-card-ready-pill");
    const hostCardFeed = document.getElementById("host-card-feed");

    const finalPodium = document.getElementById("final-podium");
    const finalLeaderboard = document.getElementById("final-leaderboard");
    const btnBackLobby = document.getElementById("btn-back-lobby");

    const audioEl = document.getElementById("host-audio");
    const hostTimer = createTimerAnimator(
      document.getElementById("host-timer-fill"),
      document.getElementById("host-timer-text")
    );

    let selectedMode = "mix";
    let cardsEnabled = false;
    let pendingCardsEnabled = null;
    let isMuted = false;
    let lastAudioRoundSeq = -1;
    let playlistsLoaded = false;
    let playlistTrackCounts = {};
    let lastServerPlaylistID = "";
    let pendingPlaylistID = null;
    let autoAdvanceEnabled = true;
    let autoAdvanceSec = 15;
    let autoNextInterval = null;
    let lastHostPhase = null;

    function stopAutoNextCountdown() {
      if (autoNextInterval !== null) {
        clearInterval(autoNextInterval);
        autoNextInterval = null;
      }
    }

    function syncAutoAdvanceControls(state) {
      autoAdvanceEnabled = Boolean(state.auto_advance);
      if (state.auto_advance_sec) {
        autoAdvanceSec = state.auto_advance_sec;
      }
      btnAutoAdvance.textContent = autoAdvanceEnabled ? "Auto-Next: On" : "Auto-Next: Manual";
      btnAutoAdvance.classList.toggle("active", autoAdvanceEnabled);
      btnAutoAdvance.setAttribute("aria-pressed", autoAdvanceEnabled ? "true" : "false");
      autoAdvanceDelay.classList.toggle("hidden", !autoAdvanceEnabled);
      autoAdvanceDelay.value = String(autoAdvanceSec);
    }

    function startAutoNextCountdown(baseLabel, remainingMs) {
      stopAutoNextCountdown();
      const deadline = performance.now() + Math.max(0, remainingMs || 0);
      function updateLabel() {
        const secs = Math.max(0, Math.ceil((deadline - performance.now()) / 1000));
        btnNextRound.textContent = `${baseLabel} (auto in ${secs}s)`;
      }
      updateLabel();
      autoNextInterval = setInterval(updateLabel, 250);
    }

    joinUrlDisplay.textContent = `${window.location.origin}/play`;

    function populateSongCountOptions(trackCount) {
      const prevVal = parseInt(songCountSelect.value, 10);
      songCountSelect.innerHTML = "";
      if (!trackCount || trackCount <= 0) {
        const opt = document.createElement("option");
        opt.value = "0";
        opt.textContent = "0 songs";
        songCountSelect.appendChild(opt);
        return;
      }
      const counts = [];
      for (let n = 5; n < trackCount; n += 5) {
        counts.push(n);
      }
      counts.forEach((n) => {
        const opt = document.createElement("option");
        opt.value = String(n);
        opt.textContent = `${n} songs`;
        songCountSelect.appendChild(opt);
      });
      const allOpt = document.createElement("option");
      allOpt.value = String(trackCount);
      allOpt.textContent = `All (${trackCount} songs)`;
      songCountSelect.appendChild(allOpt);

      if (prevVal && (counts.includes(prevVal) || prevVal === trackCount)) {
        songCountSelect.value = String(prevVal);
      } else if (trackCount >= 10) {
        songCountSelect.value = "10";
      } else {
        songCountSelect.value = String(trackCount);
      }
    }

    async function loadPlaylists() {
      try {
        const res = await fetch("/api/playlists");
        const list = await res.json();
        playlistSelect.innerHTML = "";
        playlistTrackCounts = {};
        if (!Array.isArray(list) || list.length === 0) {
          const opt = document.createElement("option");
          opt.value = "";
          opt.textContent = "No playlists found in ./playlists/";
          playlistSelect.appendChild(opt);
          btnStartGame.disabled = true;
          populateSongCountOptions(0);
        } else {
          list.forEach((pl) => {
            playlistTrackCounts[pl.id] = pl.track_count || 0;
            const opt = document.createElement("option");
            opt.value = pl.id;
            opt.textContent = `${pl.title} (${pl.track_count} tracks)`;
            playlistSelect.appendChild(opt);
          });
          btnStartGame.disabled = false;
          playlistsLoaded = true;
          const targetPlaylistID = pendingPlaylistID || lastServerPlaylistID;
          if (targetPlaylistID && Object.prototype.hasOwnProperty.call(playlistTrackCounts, targetPlaylistID)) {
            playlistSelect.value = targetPlaylistID;
          }
          populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0);
        }
        playlistsLoaded = true;
      } catch (err) {
        console.error("Failed loading playlists:", err);
      }
    }
    loadPlaylists();

    function syncGameModeButtons(enabled) {
      if (!gameModeGroup) return;
      gameModeGroup.querySelectorAll(".mode-btn").forEach((b) => {
        b.classList.toggle("active", (b.dataset.cards === "true") === Boolean(enabled));
      });
    }

    if (gameModeGroup) {
      gameModeGroup.addEventListener("click", (e) => {
        const btn = e.target.closest("[data-cards]");
        if (!btn) return;
        cardsEnabled = btn.dataset.cards === "true";
        pendingCardsEnabled = cardsEnabled;
        syncGameModeButtons(cardsEnabled);
        client.send({ type: "SET_CARDS_MODE", cards_enabled: cardsEnabled });
      });
    }

    modeGroup.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-mode]");
      if (!btn) return;
      selectedMode = btn.dataset.mode;
      modeGroup.querySelectorAll(".mode-btn").forEach((b) => {
        b.classList.toggle("active", b === btn);
      });
    });

    btnMute.addEventListener("click", () => {
      isMuted = !isMuted;
      audioEl.muted = isMuted;
      btnMute.textContent = isMuted ? "Sound: Muted" : "Sound: On";
    });

    btnAudioUnlock.addEventListener("click", () => {
      audioEl.play().then(() => {
        btnAudioUnlock.classList.add("hidden");
        audioStatusLabel.textContent = "Playing 30s Clip";
      }).catch(() => {});
    });

    function unlockAudioGesture() {
      // Prime audio element inside click gesture so subsequent auto-play works reliably.
      if (audioEl.paused && !audioEl.src) {
        audioEl.muted = isMuted;
      }
    }

    function stopHostAudio() {
      audioEl.pause();
      audioEl.removeAttribute("src");
      audioEl.load();
      btnAudioUnlock.classList.add("hidden");
    }

    function startHostAudio(audioUrl) {
      if (!audioUrl) return;
      audioEl.muted = isMuted;
      audioEl.src = audioUrl;
      audioEl.currentTime = 0;
      const playPromise = audioEl.play();
      if (playPromise && typeof playPromise.then === "function") {
        playPromise.then(() => {
          btnAudioUnlock.classList.add("hidden");
          audioStatusLabel.textContent = "Playing 30s Clip";
        }).catch(() => {
          btnAudioUnlock.classList.remove("hidden");
          audioStatusLabel.textContent = "Click 'Play Audio'";
        });
      }
    }

    function renderLeaderboard(container, players, showRoundDelta, showCardBreak) {
      if (!players || players.length === 0) {
        container.innerHTML = `<p style="color: var(--muted);">No players in game.</p>`;
        return;
      }
      container.innerHTML = players
        .map((p) => {
          const rankClass = p.rank === 1 ? "rank-1" : "";
          const deltaHTML = showRoundDelta
            ? p.round_points > 0
              ? `<span class="lb-delta pos">+${p.round_points}</span>`
              : p.round_points < 0
              ? `<span class="lb-delta neg">${p.round_points}</span>`
              : `<span class="lb-delta zero">+0</span>`
            : "";
          const cardIconsHTML =
            showCardBreak && Array.isArray(p.incoming_effect_icons) && p.incoming_effect_icons.length > 0
              ? `<span class="lb-effect-icons">${escapeHTML(p.incoming_effect_icons.join(" "))}</span>`
              : "";
          const readyHTML =
            showCardBreak && p.connected
              ? p.card_break_ready
                ? `<span class="lb-card-status ready">Ready</span>`
                : p.has_pending_roll
                ? `<span class="lb-card-status rolling">Rolling</span>`
                : `<span class="lb-card-status picking">Picking</span>`
              : "";
          return `
            <div class="lb-row ${rankClass}">
              <div class="lb-left">
                <span class="lb-rank">${p.rank}</span>
                <span class="lb-name">${escapeHTML(p.name)}${p.connected ? "" : " (offline)"}</span>
                ${cardIconsHTML}
              </div>
              <div class="lb-right">
                ${readyHTML}
                ${deltaHTML}
                <span class="lb-score">${p.score}</span>
              </div>
            </div>`;
        })
        .join("");
    }

    function renderSessionScoreboard(entries, gamesPlayed) {
      const count = gamesPlayed || 0;
      sessionGamesPill.textContent = count === 1 ? "1 game" : `${count} games`;
      const hasEntries = Array.isArray(entries) && entries.length > 0;
      btnResetScoreboard.classList.toggle("hidden", count === 0 && !hasEntries);

      if (!hasEntries) {
        lobbyScoreboard.innerHTML = `<p class="scoreboard-empty">Finish a game to start tracking session scores.</p>`;
        return;
      }

      lobbyScoreboard.innerHTML = entries
        .map((p) => {
          const rankClass = p.rank === 1 ? "rank-1" : "";
          const gp = p.games_played || 0;
          const gamesText = gp === 1 ? "1 game" : `${gp} games`;
          return `
            <div class="lb-row ${rankClass}">
              <div class="lb-left">
                <span class="lb-rank">${p.rank}</span>
                <div class="lb-name-wrap">
                  <span class="lb-name">${escapeHTML(p.name)}</span>
                  <span class="lb-sub">${gamesText}</span>
                </div>
              </div>
              <div class="lb-right">
                <span class="lb-score">${p.score}</span>
              </div>
            </div>`;
        })
        .join("");
    }

    function renderHostState(state) {
      syncAutoAdvanceControls(state);
      renderSessionScoreboard(state.session_leaderboard || [], state.session_games_played || 0);
      const phase = state.phase || "LOBBY";
      if (typeof state.cards_enabled === "boolean") {
        if (phase !== "LOBBY" || (pendingCardsEnabled !== null && state.cards_enabled === pendingCardsEnabled)) {
          pendingCardsEnabled = null;
        }
        if (pendingCardsEnabled === null) {
          cardsEnabled = state.cards_enabled;
          syncGameModeButtons(cardsEnabled);
        }
      }
      if (state.playlist_id) {
        lastServerPlaylistID = state.playlist_id;
      }
      if (phase !== "LOBBY" || (pendingPlaylistID !== null && state.playlist_id === pendingPlaylistID)) {
        pendingPlaylistID = null;
      }
      viewLobby.classList.toggle("hidden", phase !== "LOBBY");
      viewPlaying.classList.toggle("hidden", phase !== "PLAYING");
      viewReveal.classList.toggle("hidden", phase !== "REVEAL");
      viewFinished.classList.toggle("hidden", phase !== "FINISHED");
      btnEndGame.classList.toggle("hidden", phase === "LOBBY" || phase === "FINISHED");

      if (phase !== "REVEAL") {
        stopAutoNextCountdown();
      }
      if (phase !== "FINISHED") {
        confetti.clear();
      }

      if (phase === "LOBBY") {
        hostSubline.textContent = "Lobby";
        hostTimer.stop();
        stopHostAudio();
        lastAudioRoundSeq = -1;

        if (
          playlistsLoaded &&
          pendingPlaylistID === null &&
          state.playlist_id &&
          Object.prototype.hasOwnProperty.call(playlistTrackCounts, state.playlist_id)
        ) {
          if (playlistSelect.value !== state.playlist_id) {
            playlistSelect.value = state.playlist_id;
            populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0);
          }
        }
        const players = state.players || [];
        const onlineCount = players.filter((p) => p.connected).length;
        lobbyPlayerCount.textContent = `${onlineCount} online`;
        if (players.length === 0) {
          lobbyPlayers.innerHTML = `<span style="color: var(--muted);">Waiting for players to scan the QR code...</span>`;
        } else {
          lobbyPlayers.innerHTML = players
            .map((p) => `
              <span class="player-chip ${p.connected ? "" : "disconnected"}">
                <span class="status-dot"></span>
                <span>${escapeHTML(p.name)}</span>
                <button class="kick-x" type="button" data-kick="${escapeHTML(p.player_id)}" title="Remove player">&times;</button>
              </span>`)
            .join("");
        }
      } else if (phase === "PLAYING") {
        const rd = state.round_data || {};
        hostSubline.textContent = `${state.playlist_title || "Playing"} — Round ${state.round} / ${state.total_rounds}`;
        playingKicker.textContent = `Round ${state.round} of ${state.total_rounds}`;
        playingPrompt.textContent = rd.prompt || "Guess the Track";

        if (state.round_seq !== lastAudioRoundSeq) {
          lastAudioRoundSeq = state.round_seq;
          startHostAudio(rd.audio_url);
        }
        hostTimer.start(state.remaining_ms);

        const choices = rd.choices || [];
        hostChoicesGrid.innerHTML = choices
          .map((c, idx) => `
            <div class="host-choice-card opt-${idx}">
              <span class="choice-letter">${LETTERS[idx]}</span>
              <span>${escapeHTML(c)}</span>
            </div>`)
          .join("");

        answeredProgress.textContent = `${state.answered_count} / ${state.connected_count} answered`;
        const players = state.players || [];
        playingPlayers.innerHTML = players
          .filter((p) => p.connected)
          .map((p) => {
            const icons =
              Array.isArray(p.active_effect_icons) && p.active_effect_icons.length > 0
                ? `<span class="chip-effects">${escapeHTML(p.active_effect_icons.join(""))}</span>`
                : "";
            return `
              <span class="player-chip ${p.round_answered ? "answered" : ""}">
                <span class="status-dot"></span>
                <span>${escapeHTML(p.name)}</span>
                ${icons}
              </span>`;
          })
          .join("");
      } else if (phase === "REVEAL") {
        hostTimer.stop();
        const rd = state.round_data || {};
        hostSubline.textContent = `Reveal — Round ${state.round} / ${state.total_rounds}`;
        revealRoundLabel.textContent = `Round ${state.round} of ${state.total_rounds}`;
        revealTitle.textContent = rd.title || "";
        revealArtist.textContent = rd.artist || "";
        revealYear.textContent = rd.year ? String(rd.year) : "";
        if (rd.art_url) {
          revealArt.src = rd.art_url;
          revealArt.classList.remove("hidden");
        } else {
          revealArt.classList.add("hidden");
        }

        if (rd.fastest) {
          revealFastest.textContent = `Fastest Answer: ${rd.fastest.Name || rd.fastest.name} (${rd.fastest.elapsed_sec.toFixed(2)}s, +${rd.fastest.points} pts)`;
          revealFastest.classList.remove("hidden");
        } else {
          revealFastest.textContent = "Nobody got this one right!";
          revealFastest.classList.remove("hidden");
        }

        const counts = rd.choice_counts || [0, 0, 0, 0];
        const correctIdx = typeof rd.correct_index === "number" ? rd.correct_index : -1;
        revealChoices.innerHTML = (rd.choices || [])
          .map((c, idx) => `
            <div class="reveal-choice-pill ${idx === correctIdx ? "is-correct" : ""}">
              <span><strong>${LETTERS[idx]}.</strong> ${escapeHTML(c)}</span>
              <span>${counts[idx] || 0}</span>
            </div>`)
          .join("");

        renderLeaderboard(revealLeaderboard, state.players || [], true, Boolean(state.card_break_active));
        if (hostCardBreakPanel) {
          hostCardBreakPanel.classList.toggle("hidden", !state.card_break_active);
          if (state.card_break_active) {
            hostCardReadyPill.textContent = `${state.card_ready_count || 0} / ${state.connected_count || 0} ready`;
            const events = Array.isArray(state.card_events) ? state.card_events.slice().reverse() : [];
            if (events.length === 0) {
              hostCardFeed.innerHTML = `<p class="scoreboard-empty">Players are checking their decks...</p>`;
            } else {
              hostCardFeed.innerHTML = events
                .map((ev) => {
                  const cls = ev.kind === "play" ? `play ${ev.category === "buff" ? "buff" : "debuff"}` : "roll";
                  return `<div class="host-feed-item ${cls}">${escapeHTML(ev.text)}</div>`;
                })
                .join("");
            }
          }
        }
        const nextLabel = state.round >= state.total_rounds ? "See Final Results" : "Next Round";
        if (state.auto_advance && state.auto_next_remaining_ms > 0) {
          startAutoNextCountdown(nextLabel, state.auto_next_remaining_ms);
        } else {
          stopAutoNextCountdown();
          btnNextRound.textContent = nextLabel;
        }
      } else if (phase === "FINISHED") {
        hostTimer.stop();
        stopHostAudio();
        lastAudioRoundSeq = -1;
        hostSubline.textContent = "Final Results";

        const players = state.players || [];
        const medals = ["&#129351;", "&#129352;", "&#129353;"];
        const top3 = players.slice(0, 3);
        finalPodium.innerHTML = top3.length
          ? top3
              .map((p, i) => `
                <div class="podium-card place-${i + 1}">
                  <div class="podium-medal">${medals[i]}</div>
                  <div class="podium-name">${escapeHTML(p.name)}</div>
                  <div class="podium-pts">${p.score} pts</div>
                </div>`)
              .join("")
          : `<p style="color: var(--muted);">No players scored.</p>`;

        renderLeaderboard(finalLeaderboard, players, false, false);
        if (lastHostPhase !== "FINISHED" && players.length > 0 && players[0].score > 0) {
          confetti.launch("host");
        }
      }
      lastHostPhase = phase;
    }

    const client = createWSClient(
      "host",
      () => {
        if (pendingPlaylistID) {
          client.send({ type: "SET_PLAYLIST", playlist_id: pendingPlaylistID });
        }
        if (pendingCardsEnabled !== null) {
          client.send({ type: "SET_CARDS_MODE", cards_enabled: pendingCardsEnabled });
        }
      },
      (msg) => {
        if (msg.type === "STATE") {
          renderHostState(msg);
        } else if (msg.type === "ERROR") {
          alert(msg.message || "Action failed");
        }
      },
      (connected) => {
        hostConnPill.textContent = connected ? "Connected" : "Reconnecting...";
        hostConnPill.classList.toggle("live", connected);
        hostConnPill.classList.toggle("offline", !connected);
      }
    );

    lobbyPlayers.addEventListener("click", (e) => {
      const kickBtn = e.target.closest("[data-kick]");
      if (!kickBtn) return;
      client.send({ type: "KICK_PLAYER", player_id: kickBtn.dataset.kick });
    });

    btnStartGame.addEventListener("click", () => {
      unlockAudioGesture();
      client.send({
        type: "START_GAME",
        playlist_id: playlistSelect.value,
        mode: selectedMode,
        shuffle: shuffleCheckbox.checked,
        song_count: parseInt(songCountSelect.value, 10) || 0,
        cards_enabled: cardsEnabled,
      });
    });

    btnRevealNow.addEventListener("click", () => {
      client.send({ type: "REVEAL_NOW" });
    });

    btnNextRound.addEventListener("click", () => {
      unlockAudioGesture();
      client.send({ type: "NEXT_ROUND" });
    });

    btnEndGame.addEventListener("click", () => {
      client.send({ type: "END_GAME" });
    });

    btnBackLobby.addEventListener("click", () => {
      client.send({ type: "BACK_TO_LOBBY" });
    });

    btnAutoAdvance.addEventListener("click", () => {
      const nextEnabled = !autoAdvanceEnabled;
      const chosenSec = parseInt(autoAdvanceDelay.value, 10) || autoAdvanceSec || 15;
      client.send({
        type: "SET_AUTO_ADVANCE",
        auto_advance: nextEnabled,
        auto_advance_sec: chosenSec,
      });
    });

    playlistSelect.addEventListener("change", () => {
      const nextPlaylistID = playlistSelect.value;
      populateSongCountOptions(playlistTrackCounts[nextPlaylistID] || 0);
      if (nextPlaylistID) {
        pendingPlaylistID = nextPlaylistID;
        client.send({ type: "SET_PLAYLIST", playlist_id: nextPlaylistID });
      }
    });

    autoAdvanceDelay.addEventListener("change", () => {
      const chosenSec = parseInt(autoAdvanceDelay.value, 10) || 15;
      client.send({
        type: "SET_AUTO_ADVANCE",
        auto_advance: true,
        auto_advance_sec: chosenSec,
      });
    });

    btnResetScoreboard.addEventListener("click", () => {
      if (window.confirm("Reset the session scoreboard?")) {
        client.send({ type: "RESET_SCOREBOARD" });
      }
    });

    return;
  }

  // ==================== PLAYER CONTROLLER ====================
  const STORAGE_ID_KEY = "trivia_player_id";
  const STORAGE_NAME_KEY = "trivia_nickname";

  let playerID = localStorage.getItem(STORAGE_ID_KEY);
  if (!playerID) {
    playerID = safeRandomID();
    localStorage.setItem(STORAGE_ID_KEY, playerID);
  }
  let nickname = localStorage.getItem(STORAGE_NAME_KEY) || "";

  const connBanner = document.getElementById("play-conn-banner");
  const playHud = document.getElementById("play-hud");
  const hudName = document.getElementById("hud-name");
  const hudRound = document.getElementById("hud-round");
  const hudScore = document.getElementById("hud-score");

  const viewJoin = document.getElementById("view-join");
  const viewWaiting = document.getElementById("view-waiting");
  const viewPlayPlaying = document.getElementById("view-play-playing");
  const viewPlayReveal = document.getElementById("view-play-reveal");
  const viewPlayFinished = document.getElementById("view-play-finished");

  const joinForm = document.getElementById("join-form");
  const nicknameInput = document.getElementById("nickname-input");
  const joinError = document.getElementById("join-error");
  const waitingMsg = document.getElementById("waiting-msg");
  const btnChangeName = document.getElementById("btn-change-name");

  const playPrompt = document.getElementById("play-prompt");
  const playActiveEffects = document.getElementById("play-active-effects");
  const playLockoutBanner = document.getElementById("play-lockout-banner");
  const playChoices = document.getElementById("play-choices");
  const playFeedback = document.getElementById("play-feedback");

  const playRevealClassic = document.getElementById("play-reveal-classic");
  const playRevealBadge = document.getElementById("play-reveal-badge");
  const playRevealArt = document.getElementById("play-reveal-art");
  const playRevealTitle = document.getElementById("play-reveal-title");
  const playRevealArtist = document.getElementById("play-reveal-artist");
  const playRevealRank = document.getElementById("play-reveal-rank");
  const playRevealNotes = document.getElementById("play-reveal-notes");

  const playCardBreak = document.getElementById("play-card-break");
  const cardBreakBadge = document.getElementById("card-break-badge");
  const cardBreakTimer = document.getElementById("card-break-timer");
  const cardBreakSong = document.getElementById("card-break-song");
  const cardBreakNotes = document.getElementById("card-break-notes");
  const cardRollStage = document.getElementById("card-roll-stage");
  const cardRollViewport = document.getElementById("card-roll-viewport");
  const cardRollResult = document.getElementById("card-roll-result");
  const cardRollShowcase = document.getElementById("card-roll-showcase");
  const cardRollKeepWrap = document.getElementById("card-roll-keep-wrap");
  const btnRollKeep = document.getElementById("btn-roll-keep");
  const cardRollSwapWrap = document.getElementById("card-roll-swap-wrap");
  const cardRollSwapHand = document.getElementById("card-roll-swap-hand");
  const btnRollDiscard = document.getElementById("btn-roll-discard");
  const cardPlayStage = document.getElementById("card-play-stage");
  const cardIncomingWarning = document.getElementById("card-incoming-warning");
  const cardPlayedBanner = document.getElementById("card-played-banner");
  const cardHandCount = document.getElementById("card-hand-count");
  const cardHandList = document.getElementById("card-hand-list");
  const cardActionPanel = document.getElementById("card-action-panel");
  const cardSelectedSummary = document.getElementById("card-selected-summary");
  const cardSelfConfirm = document.getElementById("card-self-confirm");
  const btnPlaySelfCard = document.getElementById("btn-play-self-card");
  const cardTargetPicker = document.getElementById("card-target-picker");
  const cardTargetList = document.getElementById("card-target-list");
  const btnCancelCardSelect = document.getElementById("btn-cancel-card-select");
  const btnCardReady = document.getElementById("btn-card-ready");
  const cardWaitingStatus = document.getElementById("card-waiting-status");

  const playFinalRank = document.getElementById("play-final-rank");
  const playFinalScore = document.getElementById("play-final-score");
  const playFinalTop3 = document.getElementById("play-final-top3");
  const playFinishedCard = viewPlayFinished ? viewPlayFinished.querySelector(".card") : null;

  const playTimer = createTimerAnimator(document.getElementById("play-timer-fill"), null);
  const Cards = window.TriviaCards;
  const rollAnimator = Cards.createRollAnimator(cardRollViewport);
  const buttonShuffler = Cards.createButtonShuffler(playChoices);

  let joined = false;
  let currentRound = 0;
  let renderedRoundSeq = -1;
  let localSelectedIdx = -1;
  let lastPlayerPhase = null;
  let isButtonShuffleActive = false;
  let lockoutIntervalId = null;
  let lockoutDeadlinePerf = 0;
  let isLockoutActive = false;
  let localWrongAttempts = new Set();
  let stickyChoiceIdx = -1;
  let stickyTapCount = 0;
  let suppressNextClick = false;
  let awaitingSecondChance = false;
  let cardBreakCountdownTimer = null;
  let activeRollKey = "";
  let rollAnimationDone = false;
  let selectedCardInstanceID = null;
  let cardBreakRoundSeq = -1;
  let lastRenderedState = null;
  let lastKnownCatalog = [];

  if (nickname) {
    nicknameInput.value = nickname;
  }

  function showOnlyPlayerView(target) {
    [viewJoin, viewWaiting, viewPlayPlaying, viewPlayReveal, viewPlayFinished].forEach((el) => {
      el.classList.toggle("hidden", el !== target);
    });
  }

  function sendJoin() {
    if (!nickname.trim()) return;
    client.send({
      type: "JOIN",
      player_id: playerID,
      name: nickname.trim(),
    });
  }

  function stopCardBreakCountdown() {
    if (cardBreakCountdownTimer !== null) {
      clearInterval(cardBreakCountdownTimer);
      cardBreakCountdownTimer = null;
    }
  }

  function startCardBreakCountdown(autoAdvance, remainingMs) {
    stopCardBreakCountdown();
    if (!cardBreakTimer) return;
    if (!autoAdvance || !remainingMs || remainingMs <= 0) {
      cardBreakTimer.textContent = autoAdvance ? "0s" : "Manual";
      return;
    }
    const deadline = performance.now() + remainingMs;
    function tick() {
      const secs = Math.max(0, Math.ceil((deadline - performance.now()) / 1000));
      cardBreakTimer.textContent = `${secs}s`;
    }
    tick();
    cardBreakCountdownTimer = setInterval(tick, 250);
  }

  function renderRollOutcome(state) {
    if (!state || !state.me || !state.me.pending_roll) return;
    const me = state.me;
    const rolled = me.pending_roll;
    const hand = Array.isArray(me.hand) ? me.hand : [];

    cardRollResult.classList.remove("hidden");
    cardRollShowcase.innerHTML = Cards.renderCardTileHTML(rolled, { disabled: true });

    if (hand.length < 3) {
      cardRollKeepWrap.classList.remove("hidden");
      cardRollSwapWrap.classList.add("hidden");
    } else {
      cardRollKeepWrap.classList.add("hidden");
      cardRollSwapWrap.classList.remove("hidden");
      cardRollSwapHand.innerHTML = hand
        .map((c) => Cards.renderCardTileHTML(c, { compact: true, dataAttr: `data-swap-id="${escapeHTML(c.instance_id)}"` }))
        .join("");
    }
  }

  function renderCardPlayStage(state) {
    const me = state.me;
    const hand = Array.isArray(me.hand) ? me.hand : [];

    const incomingSummary = Cards.renderIncomingEffectsSummary(me.incoming_effects);
    if (incomingSummary) {
      cardIncomingWarning.textContent = `Next round effects on you: ${incomingSummary}`;
      cardIncomingWarning.classList.remove("hidden");
    } else {
      cardIncomingWarning.classList.add("hidden");
    }

    if (me.card_played_this_break) {
      cardPlayedBanner.textContent = "Card played! Max 1 card per break.";
      cardPlayedBanner.classList.remove("hidden");
    } else {
      cardPlayedBanner.classList.add("hidden");
    }

    cardHandCount.textContent = `${hand.length} / 3`;

    if (
      me.card_played_this_break ||
      me.card_break_ready ||
      !hand.some((c) => c.instance_id === selectedCardInstanceID)
    ) {
      selectedCardInstanceID = null;
    }

    if (hand.length === 0) {
      cardHandList.innerHTML = `<p class="card-empty-hint">No cards in deck yet. Bottom 50% each round roll a card!</p>`;
    } else {
      const canSelect = !me.card_played_this_break && !me.card_break_ready;
      cardHandList.innerHTML = hand
        .map((c) =>
          Cards.renderCardTileHTML(c, {
            selected: c.instance_id === selectedCardInstanceID,
            disabled: !canSelect,
            dataAttr: `data-hand-id="${escapeHTML(c.instance_id)}"`,
          })
        )
        .join("");
    }

    const selectedCard = hand.find((c) => c.instance_id === selectedCardInstanceID) || null;
    if (selectedCard && !me.card_played_this_break && !me.card_break_ready) {
      cardActionPanel.classList.remove("hidden");
      cardSelectedSummary.textContent = `Selected: ${selectedCard.icon} ${selectedCard.name}`;
      if (selectedCard.target_type === "self") {
        cardSelfConfirm.classList.remove("hidden");
        cardTargetPicker.classList.add("hidden");
      } else {
        cardSelfConfirm.classList.add("hidden");
        cardTargetPicker.classList.remove("hidden");
        const rivals = (state.players || []).filter((p) => p.connected && p.player_id !== me.id);
        if (rivals.length === 0) {
          cardTargetList.innerHTML = `<p class="card-empty-hint">No connected rivals available to target.</p>`;
        } else {
          cardTargetList.innerHTML = rivals
            .map((p) => {
              const icons =
                Array.isArray(p.incoming_effect_icons) && p.incoming_effect_icons.length > 0
                  ? `<span class="target-icons">${escapeHTML(p.incoming_effect_icons.join(" "))}</span>`
                  : "";
              return `
                <button type="button" class="target-row-btn" data-target-id="${escapeHTML(p.player_id)}">
                  <span>#${p.rank} ${escapeHTML(p.name)}</span>
                  <span style="display: inline-flex; align-items: center; gap: 0.45rem;">
                    ${icons}
                    <span class="target-score">${p.score} pts</span>
                  </span>
                </button>`;
            })
            .join("");
        }
      }
    } else {
      cardActionPanel.classList.add("hidden");
    }

    if (me.card_break_ready) {
      btnCardReady.classList.add("hidden");
      cardWaitingStatus.classList.remove("hidden");
    } else {
      btnCardReady.classList.remove("hidden");
      cardWaitingStatus.classList.add("hidden");
    }
  }

  function clearLockout() {
    if (lockoutIntervalId !== null) {
      clearInterval(lockoutIntervalId);
      lockoutIntervalId = null;
    }
    lockoutDeadlinePerf = 0;
    isLockoutActive = false;
    if (playChoices) {
      playChoices.classList.remove("is-locked");
    }
    if (playLockoutBanner) {
      playLockoutBanner.classList.add("hidden");
      playLockoutBanner.textContent = "";
    }
  }

  function startLockout(remainingLockMs, expectedRoundSeq) {
    clearLockout();
    if (!playChoices || remainingLockMs <= 0) return;

    isLockoutActive = true;
    lockoutDeadlinePerf = performance.now() + remainingLockMs;
    playChoices.classList.add("is-locked");
    playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
      btn.disabled = true;
    });

    function updateBanner(leftMs) {
      if (!playLockoutBanner) return;
      playLockoutBanner.textContent = `🔒 Locked out! Buttons unlock in ${(leftMs / 1000).toFixed(1)}s`;
      playLockoutBanner.classList.remove("hidden");
    }

    updateBanner(remainingLockMs);
    lockoutIntervalId = setInterval(() => {
      const leftMs = Math.max(0, lockoutDeadlinePerf - performance.now());
      if (
        renderedRoundSeq !== expectedRoundSeq ||
        localSelectedIdx >= 0 ||
        lastPlayerPhase !== "PLAYING"
      ) {
        clearLockout();
        return;
      }
      if (leftMs <= 0) {
        clearLockout();
        playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
          if (!btn.classList.contains("eliminated") && !btn.classList.contains("wrong-attempt")) {
            btn.disabled = false;
          }
        });
        return;
      }
      updateBanner(leftMs);
    }, 80);
  }

  function resetStickyState() {
    stickyChoiceIdx = -1;
    stickyTapCount = 0;
    if (!playChoices) return;
    playChoices.querySelectorAll(".sticky-tap-badge").forEach((el) => el.remove());
    playChoices.querySelectorAll(".is-sticky-tapped").forEach((el) => el.classList.remove("is-sticky-tapped"));
  }

  function hasUnusedSecondChance() {
    const eff =
      lastRenderedState && lastRenderedState.me && lastRenderedState.me.active_effects;
    return Boolean(
      eff && eff.second_chance && !eff.second_chance_used && localWrongAttempts.size === 0
    );
  }

  function renderCardNotesBanner(el, notes) {
    if (!el) return;
    if (Array.isArray(notes) && notes.length > 0) {
      el.textContent = notes.join(" · ");
      el.classList.remove("hidden");
    } else {
      el.textContent = "";
      el.classList.add("hidden");
    }
  }

  function formatRevealRoundBadge(badgeEl, me, multSuffix, includeElapsed) {
    badgeEl.classList.remove("correct", "wrong");
    const pts = me.points || 0;
    if (!me.answered) {
      if (pts > 0) {
        badgeEl.classList.add("correct");
        badgeEl.textContent = `Time's Up! +${pts} pts`;
      } else if (pts < 0) {
        badgeEl.classList.add("wrong");
        badgeEl.textContent = `Time's Up! ${pts} pts`;
      } else {
        badgeEl.classList.add("wrong");
        badgeEl.textContent = "Time's Up! +0 pts";
      }
      return;
    }
    if (me.correct) {
      badgeEl.classList.add("correct");
      const ptsLabel = pts >= 0 ? `+${pts}` : String(pts);
      const extra = includeElapsed
        ? ` (${me.elapsed_sec.toFixed(2)}s)`
        : multSuffix || "";
      badgeEl.textContent = `Correct! ${ptsLabel} pts${extra}`;
      return;
    }
    if (pts > 0) {
      badgeEl.classList.add("correct");
      badgeEl.textContent = `Missed, but +${pts} pts!`;
    } else if (pts < 0) {
      badgeEl.classList.add("wrong");
      badgeEl.textContent = `Missed! ${pts} pts`;
    } else {
      badgeEl.classList.add("wrong");
      badgeEl.textContent = "Missed! +0 pts";
    }
  }

  function applyLockState(selectedIdx, result) {
    buttonShuffler.stop();
    isButtonShuffleActive = false;
    clearLockout();
    resetStickyState();
    awaitingSecondChance = false;
    playChoices.classList.remove("is-upside-down");

    const buttons = playChoices.querySelectorAll(".choice-btn");
    buttons.forEach((btn) => {
      const canonicalIdx = parseInt(btn.dataset.choice, 10);
      btn.disabled = true;
      btn.classList.remove("selected", "dimmed", "correct", "wrong");
      if (result) {
        if (canonicalIdx === selectedIdx) {
          btn.classList.add(result.correct ? "correct" : "wrong");
        } else {
          btn.classList.add("dimmed");
        }
      } else {
        btn.classList.add(canonicalIdx === selectedIdx ? "selected" : "dimmed");
      }
    });

    if (result) {
      playFeedback.classList.remove("hidden", "correct", "wrong");
      if (result.correct) {
        playFeedback.classList.add("correct");
        const multText =
          result.multiplier && result.multiplier !== 1 ? `${result.multiplier}×, ` : "";
        playFeedback.textContent = `Correct! +${result.points} pts (${multText}${result.elapsed_sec.toFixed(2)}s)`;
      } else {
        playFeedback.classList.add("wrong");
        playFeedback.textContent =
          result.points < 0
            ? `Wrong! ${result.points} pts (🎲 High Roller)`
            : "Wrong! +0 pts";
      }
      hudScore.textContent = `${result.total_score} pts`;
    } else if (selectedIdx >= 0) {
      playFeedback.classList.remove("hidden", "correct", "wrong");
      playFeedback.textContent = "Answer locked in!";
    }
  }

  function renderPlayerState(state) {
    if (!state.me) {
      return;
    }
    lastRenderedState = state;
    if (Array.isArray(state.card_catalog) && state.card_catalog.length > 0) {
      lastKnownCatalog = state.card_catalog;
    }
    joined = true;
    joinError.textContent = "";
    const me = state.me;
    nickname = me.name;
    localStorage.setItem(STORAGE_NAME_KEY, nickname);

    playHud.classList.remove("hidden");
    hudName.textContent = me.name;
    hudScore.textContent = `${me.score} pts`;

    const phase = state.phase || "LOBBY";
    currentRound = state.round || 0;

    if (phase !== "FINISHED") {
      confetti.clear();
      if (playFinishedCard) {
        playFinishedCard.classList.remove("winner-card");
      }
    }
    if (phase !== "PLAYING") {
      buttonShuffler.stop();
      isButtonShuffleActive = false;
      clearLockout();
      resetStickyState();
      localWrongAttempts.clear();
      awaitingSecondChance = false;
      playChoices.classList.remove("is-upside-down");
    }
    if (phase !== "REVEAL") {
      stopCardBreakCountdown();
      rollAnimator.reset();
      activeRollKey = "";
      rollAnimationDone = false;
      selectedCardInstanceID = null;
    }

    if (phase === "LOBBY") {
      playTimer.stop();
      hudRound.textContent = "Lobby";
      waitingMsg.textContent = state.cards_enabled
        ? "Power Cards mode active! Watch the host screen."
        : "Watch the host screen. The game will start soon!";
      showOnlyPlayerView(viewWaiting);
      renderedRoundSeq = -1;
      localSelectedIdx = -1;
    } else if (phase === "PLAYING") {
      hudRound.textContent = `Round ${state.round}/${state.total_rounds}`;
      showOnlyPlayerView(viewPlayPlaying);
      playTimer.start(state.remaining_ms);

      const rd = state.round_data || {};
      playPrompt.textContent = rd.prompt || "Listen & Tap!";

      const badgesHTML = Cards.renderActiveEffectBadges(me.active_effects);
      if (badgesHTML) {
        playActiveEffects.innerHTML = badgesHTML;
        playActiveEffects.classList.remove("hidden");
      } else {
        playActiveEffects.innerHTML = "";
        playActiveEffects.classList.add("hidden");
      }

      if (state.round_seq !== renderedRoundSeq) {
        renderedRoundSeq = state.round_seq;
        localSelectedIdx = me.answered ? me.choice_index : -1;
        buttonShuffler.stop();
        isButtonShuffleActive = false;
        clearLockout();
        resetStickyState();
        awaitingSecondChance = false;
        playFeedback.classList.add("hidden");
        playFeedback.classList.remove("correct", "wrong");

        const rawChoices = rd.choices || [];
        const eff = me.active_effects || {};
        localWrongAttempts = new Set(Array.isArray(eff.wrong_attempts) ? eff.wrong_attempts : []);
        playChoices.classList.toggle("is-upside-down", !me.answered && Boolean(eff.upside_down));
        const displayOrder =
          Array.isArray(eff.display_order) && eff.display_order.length === rawChoices.length
            ? eff.display_order
            : rawChoices.map((_, i) => i);
        const hideLetters = Boolean(eff.hide_letters);
        const eliminatedSet = new Set(Array.isArray(eff.eliminated_indices) ? eff.eliminated_indices : []);

        playChoices.innerHTML = displayOrder
          .map((canonicalIdx, visualIdx) => {
            const c = rawChoices[canonicalIdx] || "";
            const isElim = eliminatedSet.has(canonicalIdx);
            const isWrongAttempt = localWrongAttempts.has(canonicalIdx);
            const isDisabled = isElim || isWrongAttempt;
            const colorIdx = hideLetters ? visualIdx : canonicalIdx;
            const letter = hideLetters ? "?" : LETTERS[canonicalIdx];
            const extraCls = `${isElim ? " eliminated" : ""}${isWrongAttempt ? " wrong-attempt" : ""}`;
            return `
              <button type="button" class="choice-btn opt-${colorIdx}${extraCls}" data-choice="${canonicalIdx}" style="order: ${visualIdx}"${isDisabled ? " disabled" : ""}>
                <span class="choice-letter">${letter}</span>
                <span>${escapeHTML(c)}</span>
              </button>`;
          })
          .join("");

        if (!me.answered && eff.lockout) {
          const elapsedMs = Math.max(0, ROUND_DURATION_MS - (state.remaining_ms || 0));
          const lockoutLeftMs = Math.max(0, (eff.lockout_ms || 4000) - elapsedMs);
          if (lockoutLeftMs > 0) {
            startLockout(lockoutLeftMs + 80, state.round_seq);
          }
        }
      }

      if (me.answered) {
        applyLockState(me.choice_index, {
          correct: me.correct,
          multiplier: me.round_multiplier || 1,
          points: me.points,
          elapsed_sec: me.elapsed_sec,
          total_score: me.score,
        });
      } else if (localSelectedIdx >= 0) {
        applyLockState(localSelectedIdx, null);
      } else if (me.active_effects && me.active_effects.button_shuffle) {
        if (!isButtonShuffleActive) {
          isButtonShuffleActive = true;
          buttonShuffler.start(me.active_effects.button_shuffle_ms || 200);
        }
      } else {
        buttonShuffler.stop();
        isButtonShuffleActive = false;
      }
    } else if (phase === "REVEAL") {
      playTimer.stop();
      hudRound.textContent = `Round ${state.round}/${state.total_rounds}`;
      showOnlyPlayerView(viewPlayReveal);
      const rd = state.round_data || {};

      if (state.card_break_active) {
        playRevealClassic.classList.add("hidden");
        playCardBreak.classList.remove("hidden");

        if (state.round_seq !== cardBreakRoundSeq) {
          cardBreakRoundSeq = state.round_seq;
          selectedCardInstanceID = null;
        }

        const multSuffix =
          me.round_multiplier && me.round_multiplier !== 1 ? ` (${me.round_multiplier}×)` : "";
        formatRevealRoundBadge(cardBreakBadge, me, multSuffix, false);

        cardBreakSong.textContent = `${rd.title || ""}${rd.artist ? " — " + rd.artist : ""}`;
        renderCardNotesBanner(cardBreakNotes, me.card_notes);
        startCardBreakCountdown(state.auto_advance, state.auto_next_remaining_ms);

        if (me.pending_roll && !me.roll_resolved) {
          cardRollStage.classList.remove("hidden");
          cardPlayStage.classList.add("hidden");

          const rollKey = `${state.round_seq}:${me.pending_roll.instance_id}`;
          if (rollKey !== activeRollKey) {
            activeRollKey = rollKey;
            rollAnimationDone = false;
            cardRollResult.classList.add("hidden");
            rollAnimator.start(me.pending_roll, state.card_catalog || lastKnownCatalog, () => {
              rollAnimationDone = true;
              renderRollOutcome(lastRenderedState);
            });
          } else if (rollAnimationDone) {
            renderRollOutcome(state);
          }
        } else {
          if (activeRollKey !== "") {
            rollAnimator.reset();
            activeRollKey = "";
            rollAnimationDone = false;
          }
          cardRollStage.classList.add("hidden");
          cardPlayStage.classList.remove("hidden");
          renderCardPlayStage(state);
        }
      } else {
        stopCardBreakCountdown();
        rollAnimator.reset();
        activeRollKey = "";
        rollAnimationDone = false;
        playCardBreak.classList.add("hidden");
        playRevealClassic.classList.remove("hidden");

        formatRevealRoundBadge(playRevealBadge, me, "", true);

        if (rd.art_url) {
          playRevealArt.src = rd.art_url;
          playRevealArt.classList.remove("hidden");
        } else {
          playRevealArt.classList.add("hidden");
        }
        playRevealTitle.textContent = rd.title || "";
        playRevealArtist.textContent = `${rd.artist || ""}${rd.year ? " (" + rd.year + ")" : ""}`;
        const totalPlayers = (state.players || []).length;
        playRevealRank.textContent = me.rank ? `Current Rank: #${me.rank} of ${totalPlayers}` : "";
        renderCardNotesBanner(playRevealNotes, me.card_notes);
      }
    } else if (phase === "FINISHED") {
      playTimer.stop();
      hudRound.textContent = "Final";
      showOnlyPlayerView(viewPlayFinished);
      playFinalRank.textContent = me.rank ? `#${me.rank}` : "-";
      playFinalScore.textContent = `${me.score} pts`;
      const top3 = (state.players || []).slice(0, 3);
      playFinalTop3.innerHTML = top3
        .map((p) => `
          <div class="lb-row ${p.rank === 1 ? "rank-1" : ""}">
            <div class="lb-left">
              <span class="lb-rank">${p.rank}</span>
              <span class="lb-name">${escapeHTML(p.name)}</span>
            </div>
            <span class="lb-score">${p.score}</span>
          </div>`)
        .join("");

      const isWinner = me.rank === 1 && me.score > 0;
      if (playFinishedCard) {
        playFinishedCard.classList.toggle("winner-card", isWinner);
      }
      if (lastPlayerPhase !== "FINISHED" && isWinner) {
        confetti.launch("player");
      }
    }
    lastPlayerPhase = phase;
  }

  const client = createWSClient(
    "player",
    () => {
      if (nickname.trim()) {
        sendJoin();
      }
    },
    (msg) => {
      if (msg.type === "STATE") {
        renderPlayerState(msg);
      } else if (msg.type === "ANSWER_RESULT") {
        if (msg.round === currentRound) {
          awaitingSecondChance = false;
          if (msg.retry_allowed) {
            localSelectedIdx = -1;
            resetStickyState();
            localWrongAttempts.add(msg.choice_index);
            playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
              const cIdx = parseInt(btn.dataset.choice, 10);
              btn.classList.remove("selected", "dimmed", "wrong");
              if (cIdx === msg.choice_index) {
                btn.classList.add("wrong-attempt");
                btn.disabled = true;
              } else {
                const keepDisabled =
                  btn.classList.contains("eliminated") ||
                  btn.classList.contains("wrong-attempt");
                btn.disabled = keepDisabled;
              }
            });
            playFeedback.classList.remove("hidden", "correct");
            playFeedback.classList.add("wrong");
            playFeedback.textContent = "🛟 Missed! Second Chance active — pick another answer!";
          } else {
            localSelectedIdx = msg.choice_index;
            applyLockState(msg.choice_index, msg);
          }
        }
      } else if (msg.type === "ERROR") {
        if (!joined) {
          joinError.textContent = msg.message || "Could not join";
        }
      }
    },
    (connected) => {
      connBanner.classList.toggle("hidden", connected);
    }
  );

  joinForm.addEventListener("submit", (e) => {
    e.preventDefault();
    const val = nicknameInput.value.trim();
    if (!val) return;
    nickname = val;
    localStorage.setItem(STORAGE_NAME_KEY, nickname);
    sendJoin();
  });

  btnChangeName.addEventListener("click", () => {
    playHud.classList.add("hidden");
    showOnlyPlayerView(viewJoin);
    nicknameInput.focus();
  });

  function submitChoiceButton(btn) {
    if (isLockoutActive || awaitingSecondChance || !btn || btn.disabled || localSelectedIdx >= 0) return;
    const idx = parseInt(btn.dataset.choice, 10);
    if (Number.isNaN(idx)) return;

    const eff =
      lastRenderedState && lastRenderedState.me && lastRenderedState.me.active_effects;
    if (eff && eff.sticky_buttons) {
      const req = eff.sticky_taps || 3;
      if (stickyChoiceIdx !== idx) {
        stickyChoiceIdx = idx;
        stickyTapCount = 1;
      } else {
        stickyTapCount++;
      }
      if (stickyTapCount < req) {
        playChoices.querySelectorAll(".sticky-tap-badge").forEach((el) => el.remove());
        const badge = document.createElement("span");
        badge.className = "sticky-tap-badge";
        badge.textContent = `${stickyTapCount}/${req}`;
        btn.appendChild(badge);
        btn.classList.remove("is-sticky-tapped");
        void btn.offsetWidth;
        btn.classList.add("is-sticky-tapped");
        const remaining = req - stickyTapCount;
        playFeedback.classList.remove("hidden", "correct", "wrong");
        playFeedback.textContent = `👆 Sticky! Tap ${remaining} more time${remaining === 1 ? "" : "s"} to lock in`;
        return;
      }
      resetStickyState();
    }

    localSelectedIdx = idx;
    if (hasUnusedSecondChance()) {
      awaitingSecondChance = true;
      playChoices.querySelectorAll(".choice-btn").forEach((b) => {
        b.disabled = true;
      });
    } else {
      applyLockState(idx, null);
    }
    client.send({
      type: "SUBMIT_ANSWER",
      round: currentRound,
      choice_index: idx,
    });
  }

  playChoices.addEventListener("pointerdown", (e) => {
    if (!isButtonShuffleActive) return;
    if (typeof e.button === "number" && e.button !== 0) return;
    const btn = e.target.closest("[data-choice]");
    if (!btn || btn.disabled || localSelectedIdx >= 0 || isLockoutActive || awaitingSecondChance) return;
    e.preventDefault();
    suppressNextClick = true;
    setTimeout(() => {
      suppressNextClick = false;
    }, 400);
    submitChoiceButton(btn);
  });

  playChoices.addEventListener("click", (e) => {
    if (suppressNextClick) {
      suppressNextClick = false;
      return;
    }
    const btn = e.target.closest("[data-choice]");
    submitChoiceButton(btn);
  });

  if (btnRollKeep) {
    btnRollKeep.addEventListener("click", () => {
      client.send({ type: "RESOLVE_ROLL", action: "keep" });
    });
  }

  if (btnRollDiscard) {
    btnRollDiscard.addEventListener("click", () => {
      client.send({ type: "RESOLVE_ROLL", action: "discard" });
    });
  }

  if (cardRollSwapHand) {
    cardRollSwapHand.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-swap-id]");
      if (!btn || btn.disabled) return;
      client.send({
        type: "RESOLVE_ROLL",
        action: "swap",
        replace_instance_id: btn.dataset.swapId,
      });
    });
  }

  if (cardHandList) {
    cardHandList.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-hand-id]");
      if (!btn || btn.disabled) return;
      const id = btn.dataset.handId;
      selectedCardInstanceID = selectedCardInstanceID === id ? null : id;
      if (lastRenderedState) {
        renderCardPlayStage(lastRenderedState);
      }
    });
  }

  if (btnCancelCardSelect) {
    btnCancelCardSelect.addEventListener("click", () => {
      selectedCardInstanceID = null;
      if (lastRenderedState) {
        renderCardPlayStage(lastRenderedState);
      }
    });
  }

  if (btnPlaySelfCard) {
    btnPlaySelfCard.addEventListener("click", () => {
      if (!selectedCardInstanceID) return;
      const id = selectedCardInstanceID;
      selectedCardInstanceID = null;
      client.send({ type: "PLAY_CARD", card_instance_id: id });
    });
  }

  if (cardTargetList) {
    cardTargetList.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-target-id]");
      if (!btn || !selectedCardInstanceID) return;
      const id = selectedCardInstanceID;
      selectedCardInstanceID = null;
      client.send({
        type: "PLAY_CARD",
        card_instance_id: id,
        target_player_id: btn.dataset.targetId,
      });
    });
  }

  if (btnCardReady) {
    btnCardReady.addEventListener("click", () => {
      client.send({ type: "CARD_READY" });
    });
  }
})();
