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
    const modeGroup = document.getElementById("mode-group");
    const shuffleCheckbox = document.getElementById("shuffle-tracks");
    const btnStartGame = document.getElementById("btn-start-game");
    const joinUrlDisplay = document.getElementById("join-url-display");
    const lobbyPlayerCount = document.getElementById("lobby-player-count");
    const lobbyPlayers = document.getElementById("lobby-players");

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

    const finalPodium = document.getElementById("final-podium");
    const finalLeaderboard = document.getElementById("final-leaderboard");
    const btnBackLobby = document.getElementById("btn-back-lobby");

    const audioEl = document.getElementById("host-audio");
    const hostTimer = createTimerAnimator(
      document.getElementById("host-timer-fill"),
      document.getElementById("host-timer-text")
    );

    let selectedMode = "mix";
    let isMuted = false;
    let lastAudioRoundSeq = -1;
    let playlistsLoaded = false;
    let playlistTrackCounts = {};
    let autoAdvanceEnabled = false;
    let autoAdvanceSec = 15;
    let autoNextInterval = null;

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
          populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0);
        }
        playlistsLoaded = true;
      } catch (err) {
        console.error("Failed loading playlists:", err);
      }
    }
    loadPlaylists();

    playlistSelect.addEventListener("change", () => {
      populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0);
    });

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

    function renderLeaderboard(container, players, showRoundDelta) {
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
              : `<span class="lb-delta zero">+0</span>`
            : "";
          return `
            <div class="lb-row ${rankClass}">
              <div class="lb-left">
                <span class="lb-rank">${p.rank}</span>
                <span class="lb-name">${escapeHTML(p.name)}${p.connected ? "" : " (offline)"}</span>
              </div>
              <div class="lb-right">
                ${deltaHTML}
                <span class="lb-score">${p.score}</span>
              </div>
            </div>`;
        })
        .join("");
    }

    function renderHostState(state) {
      syncAutoAdvanceControls(state);
      const phase = state.phase || "LOBBY";
      viewLobby.classList.toggle("hidden", phase !== "LOBBY");
      viewPlaying.classList.toggle("hidden", phase !== "PLAYING");
      viewReveal.classList.toggle("hidden", phase !== "REVEAL");
      viewFinished.classList.toggle("hidden", phase !== "FINISHED");
      btnEndGame.classList.toggle("hidden", phase === "LOBBY" || phase === "FINISHED");

      if (phase !== "REVEAL") {
        stopAutoNextCountdown();
      }

      if (phase === "LOBBY") {
        hostSubline.textContent = "Lobby";
        hostTimer.stop();
        stopHostAudio();
        lastAudioRoundSeq = -1;

        if (playlistsLoaded && state.playlist_id && playlistSelect.querySelector(`option[value="${CSS.escape(state.playlist_id)}"]`)) {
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
          .map((p) => `
            <span class="player-chip ${p.round_answered ? "answered" : ""}">
              <span class="status-dot"></span>
              <span>${escapeHTML(p.name)}</span>
            </span>`)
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

        renderLeaderboard(revealLeaderboard, state.players || [], true);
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

        renderLeaderboard(finalLeaderboard, players, false);
      }
    }

    const client = createWSClient(
      "host",
      () => {},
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

    autoAdvanceDelay.addEventListener("change", () => {
      const chosenSec = parseInt(autoAdvanceDelay.value, 10) || 15;
      client.send({
        type: "SET_AUTO_ADVANCE",
        auto_advance: true,
        auto_advance_sec: chosenSec,
      });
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
  const playChoices = document.getElementById("play-choices");
  const playFeedback = document.getElementById("play-feedback");

  const playRevealBadge = document.getElementById("play-reveal-badge");
  const playRevealArt = document.getElementById("play-reveal-art");
  const playRevealTitle = document.getElementById("play-reveal-title");
  const playRevealArtist = document.getElementById("play-reveal-artist");
  const playRevealRank = document.getElementById("play-reveal-rank");

  const playFinalRank = document.getElementById("play-final-rank");
  const playFinalScore = document.getElementById("play-final-score");
  const playFinalTop3 = document.getElementById("play-final-top3");

  const playTimer = createTimerAnimator(document.getElementById("play-timer-fill"), null);

  let joined = false;
  let currentRound = 0;
  let renderedRoundSeq = -1;
  let localSelectedIdx = -1;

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

  function applyLockState(selectedIdx, result) {
    const buttons = playChoices.querySelectorAll(".choice-btn");
    buttons.forEach((btn, idx) => {
      btn.disabled = true;
      btn.classList.remove("selected", "dimmed", "correct", "wrong");
      if (result) {
        if (idx === selectedIdx) {
          btn.classList.add(result.correct ? "correct" : "wrong");
        } else {
          btn.classList.add("dimmed");
        }
      } else {
        btn.classList.add(idx === selectedIdx ? "selected" : "dimmed");
      }
    });

    if (result) {
      playFeedback.classList.remove("hidden", "correct", "wrong");
      if (result.correct) {
        playFeedback.classList.add("correct");
        playFeedback.textContent = `Correct! +${result.points} pts (${result.elapsed_sec.toFixed(2)}s)`;
      } else {
        playFeedback.classList.add("wrong");
        playFeedback.textContent = `Wrong! +0 pts`;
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

    if (phase === "LOBBY") {
      playTimer.stop();
      hudRound.textContent = "Lobby";
      waitingMsg.textContent = "Watch the host screen. The game will start soon!";
      showOnlyPlayerView(viewWaiting);
      renderedRoundSeq = -1;
      localSelectedIdx = -1;
    } else if (phase === "PLAYING") {
      hudRound.textContent = `Round ${state.round}/${state.total_rounds}`;
      showOnlyPlayerView(viewPlayPlaying);
      playTimer.start(state.remaining_ms);

      const rd = state.round_data || {};
      playPrompt.textContent = rd.prompt || "Listen & Tap!";

      if (state.round_seq !== renderedRoundSeq) {
        renderedRoundSeq = state.round_seq;
        localSelectedIdx = me.answered ? me.choice_index : -1;
        playFeedback.classList.add("hidden");
        playFeedback.classList.remove("correct", "wrong");

        playChoices.innerHTML = (rd.choices || [])
          .map((c, idx) => `
            <button type="button" class="choice-btn opt-${idx}" data-choice="${idx}">
              <span class="choice-letter">${LETTERS[idx]}</span>
              <span>${escapeHTML(c)}</span>
            </button>`)
          .join("");
      }

      if (me.answered) {
        applyLockState(me.choice_index, {
          correct: me.correct,
          points: me.points,
          elapsed_sec: me.elapsed_sec,
          total_score: me.score,
        });
      } else if (localSelectedIdx >= 0) {
        applyLockState(localSelectedIdx, null);
      }
    } else if (phase === "REVEAL") {
      playTimer.stop();
      hudRound.textContent = `Round ${state.round}/${state.total_rounds}`;
      showOnlyPlayerView(viewPlayReveal);
      const rd = state.round_data || {};

      playRevealBadge.classList.remove("correct", "wrong");
      if (!me.answered) {
        playRevealBadge.classList.add("wrong");
        playRevealBadge.textContent = "Time's Up! +0 pts";
      } else if (me.correct) {
        playRevealBadge.classList.add("correct");
        playRevealBadge.textContent = `Correct! +${me.points} pts (${me.elapsed_sec.toFixed(2)}s)`;
      } else {
        playRevealBadge.classList.add("wrong");
        playRevealBadge.textContent = "Missed! +0 pts";
      }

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
    }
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
          localSelectedIdx = msg.choice_index;
          applyLockState(msg.choice_index, msg);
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

  playChoices.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-choice]");
    if (!btn || btn.disabled || localSelectedIdx >= 0) return;
    const idx = parseInt(btn.dataset.choice, 10);
    if (Number.isNaN(idx)) return;
    localSelectedIdx = idx;
    applyLockState(idx, null);
    client.send({
      type: "SUBMIT_ANSWER",
      round: currentRound,
      choice_index: idx,
    });
  });
})();
