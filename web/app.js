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
        } catch (_) { }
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

    function start(remainingMs, durationMs) {
      stop();
      const totalMs = Math.max(1, durationMs || ROUND_DURATION_MS);
      const clamped = Math.max(0, remainingMs || 0);
      deadlinePerf = performance.now() + clamped;

      function tick() {
        const leftMs = Math.max(0, deadlinePerf - performance.now());
        const pct = Math.max(0, Math.min(1, leftMs / totalMs));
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

    function hold(remainingMs, durationMs) {
      stop();
      const totalMs = Math.max(1, durationMs || ROUND_DURATION_MS);
      const clamped = Math.max(0, remainingMs || 0);
      const pct = Math.max(0, Math.min(1, clamped / totalMs));
      if (fillEl) {
        fillEl.style.transform = `scaleX(${pct})`;
      }
      if (textEl) {
        textEl.textContent = (clamped / 1000).toFixed(1) + "s";
      }
    }

    return { start, stop, hold };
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

  function createAudioEngine(opts) {
    const audioEl = opts.audioEl;
    const onStatus = opts.onStatus || (() => { });
    const onNeedsUnlock = opts.onNeedsUnlock || (() => { });
    const onUnlocked = opts.onUnlocked || (() => { });
    const onAudioStarted = opts.onAudioStarted || (() => { });

    const isIOS =
      /iPad|iPhone|iPod/.test(navigator.userAgent || "") ||
      (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    // On iOS/iPadOS, Web Audio plays on the Ambient session (muted by the physical Silent switch and
    // inconsistent over AirPlay/Bluetooth). Use native <audio> on iOS so it plays on the Media session.
    const useWebAudio = !isIOS && Boolean(window.AudioContext || window.webkitAudioContext);
    const AudioCtxClass = useWebAudio ? window.AudioContext || window.webkitAudioContext : null;
    if (navigator.audioSession && "type" in navigator.audioSession) {
      try {
        navigator.audioSession.type = "playback";
      } catch (_) { }
    }

    const SILENT_WAV_DATA_URI =
      "data:audio/wav;base64,UklGRiQAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQAAAAA=";

    let audioCtx = null;
    let gainNode = null;
    let activeBufferSource = null;
    let isMuted = false;
    let webAudioUnlocked = false;
    let fallbackAudioUnlocked = false;
    let lastNotifiedAudioRoundSeq = -1;
    let audioLoadToken = 0;
    let audioRetryTimer = null;
    let audioRetryScheduledForAttempt = -1;
    let currentAudioOriginalUrl = "";
    let currentAudioRoundSeq = -1;
    let currentAudioRetryCount = 0;
    let currentStartOffsetSec = 0;
    let pendingSeekHandler = null;
    const decodedAudioCache = new Map();
    const decodingAudioInFlight = new Map();

    let wakeLockDesired = false;
    let wakeLockSentinel = null;

    function applyGenericMediaSession() {
      if (!("mediaSession" in navigator) || typeof MediaMetadata !== "function") {
        return;
      }
      try {
        navigator.mediaSession.metadata = new MediaMetadata({
          title: "Party Trivia",
          artist: "Listen & Guess!",
        });
      } catch (_) { }
    }

    async function acquireWakeLock() {
      if (!wakeLockDesired || wakeLockSentinel || document.hidden) return;
      if (!navigator.wakeLock || typeof navigator.wakeLock.request !== "function") return;
      try {
        const sentinel = await navigator.wakeLock.request("screen");
        if (!wakeLockDesired) {
          sentinel.release().catch(() => { });
          return;
        }
        wakeLockSentinel = sentinel;
        sentinel.addEventListener("release", () => {
          if (wakeLockSentinel === sentinel) {
            wakeLockSentinel = null;
          }
        });
      } catch (_) { }
    }

    function releaseWakeLock() {
      if (wakeLockSentinel) {
        const sentinel = wakeLockSentinel;
        wakeLockSentinel = null;
        sentinel.release().catch(() => { });
      }
    }

    function setWakeLock(active) {
      const next = Boolean(active);
      if (wakeLockDesired === next) {
        if (next && !wakeLockSentinel) {
          acquireWakeLock();
        }
        return;
      }
      wakeLockDesired = next;
      if (next) {
        acquireWakeLock();
      } else {
        releaseWakeLock();
      }
    }

    document.addEventListener("visibilitychange", () => {
      if (!document.hidden && wakeLockDesired) {
        acquireWakeLock();
      }
    });

    function isUnlocked() {
      if (AudioCtxClass) {
        return (audioCtx && audioCtx.state === "running") || webAudioUnlocked || fallbackAudioUnlocked;
      }
      return fallbackAudioUnlocked;
    }

    function ensureAudioContext() {
      if (!AudioCtxClass) {
        return null;
      }
      if (!audioCtx) {
        try {
          audioCtx = new AudioCtxClass();
          gainNode = audioCtx.createGain();
          gainNode.gain.value = isMuted ? 0 : 1;
          gainNode.connect(audioCtx.destination);
        } catch (err) {
          console.warn("Web Audio API unavailable, falling back to <audio>:", err && err.message);
          audioCtx = null;
          gainNode = null;
        }
      }
      return audioCtx;
    }

    function clearAudioRetryTimer() {
      if (audioRetryTimer !== null) {
        clearTimeout(audioRetryTimer);
        audioRetryTimer = null;
      }
    }

    function clearPendingSeekHandler() {
      if (pendingSeekHandler && audioEl) {
        audioEl.removeEventListener("loadedmetadata", pendingSeekHandler);
        pendingSeekHandler = null;
      }
    }

    function stopWebAudioSource() {
      if (activeBufferSource) {
        try {
          activeBufferSource.onended = null;
          activeBufferSource.stop(0);
        } catch (_) { }
        try {
          activeBufferSource.disconnect();
        } catch (_) { }
        activeBufferSource = null;
      }
    }

    function resetFallbackAudio() {
      clearPendingSeekHandler();
      if (!audioEl) return;
      audioEl.pause();
      audioEl.removeAttribute("src");
      delete audioEl.dataset.realUrl;
      audioEl.load();
    }

    function notifyAudioStarted(roundSeq) {
      if (!roundSeq || roundSeq === lastNotifiedAudioRoundSeq) {
        return;
      }
      lastNotifiedAudioRoundSeq = roundSeq;
      onAudioStarted(roundSeq);
    }

    function pruneDecodedAudio(keepUrls) {
      const keep = new Set((keepUrls || []).filter(Boolean));
      for (const [url, entry] of decodingAudioInFlight.entries()) {
        if (!keep.has(url)) {
          try {
            if (entry.controller) entry.controller.abort();
          } catch (_) { }
          decodingAudioInFlight.delete(url);
        }
      }
      // Best-practice memory cap: keep only active + next AudioBuffer (~20MB max).
      for (const url of Array.from(decodedAudioCache.keys())) {
        if (!keep.has(url)) {
          decodedAudioCache.delete(url);
        }
      }
    }

    function decodeArrayBuffer(ctx, arrayBuffer) {
      return new Promise((resolve, reject) => {
        try {
          ctx.decodeAudioData(arrayBuffer, resolve, reject);
        } catch (err) {
          reject(err);
        }
      });
    }

    function fetchAndDecodeAudio(url) {
      if (!url) {
        return Promise.reject(new Error("Empty audio URL"));
      }
      if (decodedAudioCache.has(url)) {
        return Promise.resolve(decodedAudioCache.get(url));
      }
      const existing = decodingAudioInFlight.get(url);
      if (existing) {
        return existing.promise;
      }
      const ctx = ensureAudioContext();
      if (!ctx) {
        return Promise.reject(new Error("Web Audio unavailable"));
      }
      const controller = typeof AbortController === "function" ? new AbortController() : null;
      const fetchOpts = controller
        ? { signal: controller.signal, credentials: "same-origin" }
        : { credentials: "same-origin" };

      const promise = fetch(url, fetchOpts)
        .then((res) => {
          if (!res.ok) {
            throw new Error(`HTTP ${res.status}`);
          }
          return res.arrayBuffer();
        })
        .then((ab) => decodeArrayBuffer(ctx, ab))
        .then((audioBuffer) => {
          const cur = decodingAudioInFlight.get(url);
          if (cur && cur.controller === controller) {
            decodingAudioInFlight.delete(url);
          }
          decodedAudioCache.set(url, audioBuffer);
          return audioBuffer;
        })
        .catch((err) => {
          const cur = decodingAudioInFlight.get(url);
          if (cur && cur.controller === controller) {
            decodingAudioInFlight.delete(url);
          }
          throw err;
        });

      decodingAudioInFlight.set(url, { controller, promise });
      return promise;
    }

    function preloadNext(nextAudioUrl) {
      if (!nextAudioUrl || nextAudioUrl === currentAudioOriginalUrl) {
        return;
      }
      pruneDecodedAudio([currentAudioOriginalUrl, nextAudioUrl]);
      if (AudioCtxClass) {
        if (!decodedAudioCache.has(nextAudioUrl) && !decodingAudioInFlight.has(nextAudioUrl)) {
          fetchAndDecodeAudio(nextAudioUrl).catch((err) => {
            if (!err || err.name !== "AbortError") {
              console.warn("Pre-decode next audio failed:", nextAudioUrl, err && err.message);
            }
          });
        }
      } else if (!decodingAudioInFlight.has(nextAudioUrl)) {
        // On iOS (<audio> mode), warm the browser HTTP cache for the next clip without creating a blob URL.
        const controller = typeof AbortController === "function" ? new AbortController() : null;
        const fetchOpts = controller
          ? { signal: controller.signal, credentials: "same-origin" }
          : { credentials: "same-origin" };
        const p = fetch(nextAudioUrl, fetchOpts)
          .then((res) => (res.ok ? res.arrayBuffer() : null))
          .catch(() => null)
          .finally(() => {
            const cur = decodingAudioInFlight.get(nextAudioUrl);
            if (cur && cur.controller === controller) {
              decodingAudioInFlight.delete(nextAudioUrl);
            }
          });
        decodingAudioInFlight.set(nextAudioUrl, { controller, promise: p });
      }
    }

    function unlock() {
      const ctx = ensureAudioContext();
      if (ctx) {
        const markRunning = () => {
          if (ctx.state === "running") {
            const wasUnlocked = webAudioUnlocked;
            webAudioUnlocked = true;
            if (!wasUnlocked) {
              onUnlocked();
            }
          }
        };
        if (ctx.state === "suspended") {
          ctx.resume().then(markRunning).catch(() => { });
        } else {
          markRunning();
        }
        try {
          const silentBuf = ctx.createBuffer(1, 1, 22050);
          const silentSrc = ctx.createBufferSource();
          silentSrc.buffer = silentBuf;
          silentSrc.connect(ctx.destination);
          silentSrc.start(0);
        } catch (_) { }
      }
      // Prime <audio> unmuted with a silent WAV inside user click so iOS unlocks unmuted playback across rounds.
      if (audioEl && !fallbackAudioUnlocked && !audioEl.dataset.realUrl) {
        const primeToken = audioLoadToken;
        audioEl.muted = isMuted;
        audioEl.src = SILENT_WAV_DATA_URI;
        const p = audioEl.play();
        if (p && typeof p.then === "function") {
          p.then(() => {
            const wasUnlocked = fallbackAudioUnlocked;
            fallbackAudioUnlocked = true;
            if (primeToken === audioLoadToken && !audioEl.dataset.realUrl) {
              audioEl.pause();
              audioEl.removeAttribute("src");
              audioEl.load();
              audioEl.muted = isMuted;
            }
            if (!wasUnlocked) {
              onUnlocked();
            }
          }).catch(() => {
            if (primeToken === audioLoadToken && !audioEl.dataset.realUrl) {
              audioEl.muted = isMuted;
            }
          });
        }
      }
    }

    function stop() {
      audioLoadToken++;
      clearAudioRetryTimer();
      audioRetryScheduledForAttempt = -1;
      currentAudioOriginalUrl = "";
      currentAudioRoundSeq = -1;
      currentAudioRetryCount = 0;
      currentStartOffsetSec = 0;
      lastNotifiedAudioRoundSeq = -1;
      stopWebAudioSource();
      resetFallbackAudio();
      pruneDecodedAudio([]);
      onNeedsUnlock(false);
    }

    function scheduleFallbackRetry(originalUrl, roundSeq, token, attempt, startOffsetSec) {
      if (token !== audioLoadToken || !originalUrl) {
        return;
      }
      if (audioRetryScheduledForAttempt >= attempt) {
        return;
      }
      audioRetryScheduledForAttempt = attempt;

      if (attempt >= 2) {
        onNeedsUnlock(true);
        onStatus("Tap 'Play Audio'");
        return;
      }
      const nextAttempt = attempt + 1;
      currentAudioRetryCount = nextAttempt;
      clearAudioRetryTimer();
      onStatus("Retrying Audio...");
      const sep = originalUrl.includes("?") ? "&" : "?";
      const retryUrl = nextAttempt >= 2 ? `${originalUrl}${sep}retry=${nextAttempt}` : originalUrl;
      const delayMs = nextAttempt === 1 ? 150 : 450;
      audioRetryTimer = setTimeout(() => {
        audioRetryTimer = null;
        startFallbackAudio(retryUrl, originalUrl, roundSeq, token, nextAttempt, startOffsetSec);
      }, delayMs);
    }

    function startFallbackAudio(sourceUrl, originalUrl, roundSeq, token, attempt, startOffsetSec) {
      if (token !== audioLoadToken || !sourceUrl || !audioEl) {
        return;
      }
      clearAudioRetryTimer();
      clearPendingSeekHandler();
      stopWebAudioSource();
      audioEl.pause();
      audioEl.muted = isMuted;
      audioEl.dataset.realUrl = originalUrl;
      audioEl.src = sourceUrl;

      const offset = startOffsetSec > 0.5 ? startOffsetSec : 0;
      if (offset > 0) {
        const applySeek = () => {
          clearPendingSeekHandler();
          if (token !== audioLoadToken) return;
          try {
            if (isFinite(audioEl.duration) && audioEl.duration > 0.5) {
              audioEl.currentTime = Math.min(offset, Math.max(0, audioEl.duration - 0.5));
            } else {
              audioEl.currentTime = offset;
            }
          } catch (_) { }
        };
        if (audioEl.readyState >= 1) {
          applySeek();
        } else {
          pendingSeekHandler = applySeek;
          audioEl.addEventListener("loadedmetadata", pendingSeekHandler, { once: true });
        }
      }

      audioEl.load();
      onStatus("Loading Clip...");
      const onPlaying = () => {
        if (token !== audioLoadToken) return;
        const wasUnlocked = fallbackAudioUnlocked;
        fallbackAudioUnlocked = true;
        applyGenericMediaSession();
        onNeedsUnlock(false);
        onStatus("Playing 30s Clip");
        if (!wasUnlocked) {
          onUnlocked();
        }
        notifyAudioStarted(roundSeq);
      };
      audioEl.addEventListener("playing", onPlaying, { once: true });
      const playPromise = audioEl.play();
      if (playPromise && typeof playPromise.then === "function") {
        playPromise.catch((err) => {
          audioEl.removeEventListener("playing", onPlaying);
          if (token !== audioLoadToken) return;
          console.warn("Fallback <audio> play() rejected:", err && err.name, err && err.message, originalUrl);
          if (err && err.name === "NotAllowedError") {
            onNeedsUnlock(true);
            onStatus("Tap 'Play Audio'");
            return;
          }
          scheduleFallbackRetry(originalUrl, roundSeq, token, attempt, offset);
        });
      }
    }

    if (audioEl) {
      audioEl.addEventListener("error", () => {
        if (!audioEl.dataset.realUrl || !audioEl.getAttribute("src") || !currentAudioOriginalUrl) {
          return;
        }
        const mediaErr = audioEl.error;
        console.error(
          "Fallback <audio> error:",
          mediaErr ? mediaErr.code : "unknown",
          mediaErr ? mediaErr.message : "",
          currentAudioOriginalUrl
        );
        scheduleFallbackRetry(
          currentAudioOriginalUrl,
          currentAudioRoundSeq,
          audioLoadToken,
          currentAudioRetryCount,
          currentStartOffsetSec
        );
      });
    }

    async function play(audioUrl, roundSeq, startOffsetSec) {
      if (!audioUrl) return;
      const offset = typeof startOffsetSec === "number" && startOffsetSec > 0.5 ? startOffsetSec : 0;
      const token = ++audioLoadToken;
      clearAudioRetryTimer();
      audioRetryScheduledForAttempt = -1;
      currentAudioOriginalUrl = audioUrl;
      currentAudioRoundSeq = roundSeq;
      currentAudioRetryCount = 0;
      currentStartOffsetSec = offset;
      stopWebAudioSource();
      pruneDecodedAudio([audioUrl]);

      const ctx = ensureAudioContext();
      if (!ctx) {
        startFallbackAudio(audioUrl, audioUrl, roundSeq, token, 0, offset);
        return;
      }
      resetFallbackAudio();

      if (!decodedAudioCache.has(audioUrl)) {
        onStatus("Loading Clip...");
      }

      try {
        if (ctx.state === "suspended") {
          await ctx.resume();
        }
      } catch (_) { }

      if (token !== audioLoadToken) {
        return;
      }

      if (ctx.state !== "running") {
        // Autoplay policy blocked resume without a user gesture; warm decode cache and show Play button.
        onNeedsUnlock(true);
        onStatus("Tap 'Play Audio'");
        fetchAndDecodeAudio(audioUrl).catch(() => { });
        return;
      }

      try {
        const buffer = await fetchAndDecodeAudio(audioUrl);
        if (token !== audioLoadToken) {
          return;
        }
        if (ctx.state === "suspended") {
          await ctx.resume();
        }
        if (token !== audioLoadToken) {
          return;
        }
        if (ctx.state !== "running") {
          onNeedsUnlock(true);
          onStatus("Tap 'Play Audio'");
          return;
        }

        const src = ctx.createBufferSource();
        src.buffer = buffer;
        gainNode.gain.setValueAtTime(isMuted ? 0 : 1, ctx.currentTime);
        src.connect(gainNode);
        activeBufferSource = src;
        src.onended = () => {
          if (activeBufferSource === src) {
            activeBufferSource = null;
          }
        };
        const safeOffset =
          offset > 0 && buffer.duration > 0.5 ? Math.min(offset, Math.max(0, buffer.duration - 0.25)) : 0;
        src.start(0, safeOffset);
        const wasUnlocked = webAudioUnlocked;
        webAudioUnlocked = true;
        applyGenericMediaSession();
        onNeedsUnlock(false);
        onStatus("Playing 30s Clip");
        if (!wasUnlocked) {
          onUnlocked();
        }
        notifyAudioStarted(roundSeq);
      } catch (err) {
        if (token !== audioLoadToken) {
          return;
        }
        console.warn("Web Audio playback failed, falling back to <audio>:", err && err.message, audioUrl);
        decodedAudioCache.delete(audioUrl);
        startFallbackAudio(audioUrl, audioUrl, roundSeq, token, 0, offset);
      }
    }

    function replayCurrent() {
      if (currentAudioOriginalUrl) {
        play(currentAudioOriginalUrl, currentAudioRoundSeq, currentStartOffsetSec);
        return true;
      }
      if (audioEl && audioEl.dataset.realUrl) {
        audioEl.muted = isMuted;
        audioEl.play().then(() => {
          const wasUnlocked = fallbackAudioUnlocked;
          fallbackAudioUnlocked = true;
          applyGenericMediaSession();
          onNeedsUnlock(false);
          onStatus("Playing 30s Clip");
          if (!wasUnlocked) {
            onUnlocked();
          }
        }).catch((err) => {
          console.warn("Manual Play Audio failed:", err && err.name, err && err.message);
        });
        return true;
      }
      return false;
    }

    function setMuted(muted) {
      isMuted = Boolean(muted);
      if (gainNode && audioCtx) {
        gainNode.gain.setValueAtTime(isMuted ? 0 : 1, audioCtx.currentTime);
      }
      if (audioEl) {
        audioEl.muted = isMuted;
      }
    }

    return {
      unlock,
      play,
      stop,
      preloadNext,
      setMuted,
      isMuted: () => isMuted,
      isUnlocked,
      hasActiveUrl: () => Boolean(currentAudioOriginalUrl),
      replayCurrent,
      setWakeLock,
    };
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
    const audioHostSelect = document.getElementById("audio-host-select");
    const audioHostReadyPill = document.getElementById("audio-host-ready-pill");
    const btnAudioUnlock = document.getElementById("btn-audio-unlock");
    const btnMute = document.getElementById("btn-mute");
    const btnEndGame = document.getElementById("btn-end-game");

    const playlistSelect = document.getElementById("playlist-select");
    const itemCountLabel = document.getElementById("item-count-label");
    const songCountSelect = document.getElementById("song-count-select");
    const playlistMediaBox = document.getElementById("playlist-media-box");
    const playlistMediaStatus = document.getElementById("playlist-media-status");
    const playlistMediaBadge = document.getElementById("playlist-media-badge");
    const playlistMediaActions = document.getElementById("playlist-media-actions");
    const btnDownloadPlaylist = document.getElementById("btn-download-playlist");
    const btnDownloadAll = document.getElementById("btn-download-all");
    const playlistDownloadProgress = document.getElementById("playlist-download-progress");
    const downloadProgressTitle = document.getElementById("download-progress-title");
    const downloadProgressCount = document.getElementById("download-progress-count");
    const downloadProgressFill = document.getElementById("download-progress-fill");
    const downloadProgressDetail = document.getElementById("download-progress-detail");
    const btnDownloadCancel = document.getElementById("btn-download-cancel");
    const playlistMediaFeedback = document.getElementById("playlist-media-feedback");
    const lobbyHint = document.getElementById("lobby-hint");
    const hostPinOverlay = document.getElementById("host-pin-overlay");
    const hostPinForm = document.getElementById("host-pin-form");
    const hostPinInput = document.getElementById("host-pin-input");
    const btnHostPinSubmit = document.getElementById("btn-host-pin-submit");
    const hostPinError = document.getElementById("host-pin-error");
    const gameModeGroup = document.getElementById("game-mode-group");
    const cardRollModeField = document.getElementById("card-roll-mode-field");
    const cardRollModeGroup = document.getElementById("card-roll-mode-group");
    const cardRollModeHint = document.getElementById("card-roll-mode-hint");
    const questionModeField = document.getElementById("question-mode-field");
    const modeGroup = document.getElementById("mode-group");
    const shuffleCheckbox = document.getElementById("shuffle-tracks");
    const shuffleLabel = document.getElementById("shuffle-label");
    const btnStartGame = document.getElementById("btn-start-game");
    const joinUrlDisplay = document.getElementById("join-url-display");
    const lobbyPlayerCount = document.getElementById("lobby-player-count");
    const lobbyPlayers = document.getElementById("lobby-players");
    const sessionGamesPill = document.getElementById("session-games-pill");
    const btnResetScoreboard = document.getElementById("btn-reset-scoreboard");
    const lobbyScoreboard = document.getElementById("lobby-scoreboard");

    const playingKicker = document.getElementById("playing-kicker");
    const playingPrompt = document.getElementById("playing-prompt");
    const playingEqBadge = document.getElementById("playing-eq-badge");
    const playingImageWrap = document.getElementById("playing-image-wrap");
    const playingImage = document.getElementById("playing-image");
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
    const revealExplanation = document.getElementById("reveal-explanation");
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

    const fallbackAudioEl = document.getElementById("host-audio");
    const hostTimer = createTimerAnimator(
      document.getElementById("host-timer-fill"),
      document.getElementById("host-timer-text")
    );

    let selectedMode = "mix";
    let cardsEnabled = false;
    let pendingCardsEnabled = null;
    let cardRollMode = "bottom_50";
    let pendingCardRollMode = null;
    let lastAudioRoundSeq = -1;
    let lastPreloadedArtUrl = "";
    let preloadArtImg = null;
    let lastPreloadedQuestionUrl = "";
    let preloadQuestionImg = null;
    let playlistsLoaded = false;
    let playlistMap = {};
    let playlistTrackCounts = {};
    let lastServerPlaylistID = "";
    let pendingPlaylistID = null;
    let downloadState = { active: false, status: "idle" };
    let downloadPollTimer = null;
    let lastDownloadPlaylistRefreshAt = 0;
    let downloadFeedbackMsg = "";
    let downloadFeedbackIsError = false;
    let downloadsEnabled = true;
    let hostSessionStarted = false;
    let client = null;
    let autoAdvanceEnabled = true;
    let autoAdvanceSec = 15;
    let autoNextInterval = null;
    let lastHostPhase = null;

    function sendHost(obj) {
      if (client) {
        return client.send(obj);
      }
      return false;
    }

    function showHostPinOverlay(message) {
      if (!hostPinOverlay) return;
      hostPinOverlay.classList.remove("hidden");
      if (hostPinError) {
        if (message) {
          hostPinError.textContent = message;
          hostPinError.classList.remove("hidden");
        } else {
          hostPinError.textContent = "";
          hostPinError.classList.add("hidden");
        }
      }
      if (hostPinInput) {
        hostPinInput.value = "";
        setTimeout(() => hostPinInput.focus(), 20);
      }
    }

    function hideHostPinOverlay() {
      if (hostPinOverlay) {
        hostPinOverlay.classList.add("hidden");
      }
      if (hostPinError) {
        hostPinError.textContent = "";
        hostPinError.classList.add("hidden");
      }
    }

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

    function syncLobbyPackUI() {
      const pl = playlistMap[playlistSelect.value] || null;
      const isTrivia = Boolean(pl && pl.kind === "trivia");
      if (questionModeField) {
        questionModeField.classList.toggle("hidden", isTrivia);
      }
      if (itemCountLabel) {
        itemCountLabel.textContent = isTrivia ? "Number of Questions" : "Number of Songs";
      }
      if (shuffleLabel) {
        shuffleLabel.textContent = isTrivia ? "Shuffle question order" : "Shuffle track order";
      }
    }

    function populateSongCountOptions(itemCount, isTrivia) {
      const prevVal = parseInt(songCountSelect.value, 10);
      const unitPlural = isTrivia ? "questions" : "songs";
      songCountSelect.innerHTML = "";
      if (!itemCount || itemCount <= 0) {
        const opt = document.createElement("option");
        opt.value = "0";
        opt.textContent = `0 ${unitPlural}`;
        songCountSelect.appendChild(opt);
        return;
      }
      const counts = [];
      for (let n = 5; n < itemCount; n += 5) {
        counts.push(n);
      }
      counts.forEach((n) => {
        const opt = document.createElement("option");
        opt.value = String(n);
        opt.textContent = `${n} ${unitPlural}`;
        songCountSelect.appendChild(opt);
      });
      const allOpt = document.createElement("option");
      allOpt.value = String(itemCount);
      allOpt.textContent = `All (${itemCount} ${unitPlural})`;
      songCountSelect.appendChild(allOpt);

      if (prevVal && (counts.includes(prevVal) || prevVal === itemCount)) {
        songCountSelect.value = String(prevVal);
      } else if (itemCount >= 10) {
        songCountSelect.value = "10";
      } else {
        songCountSelect.value = String(itemCount);
      }
    }

    function formatPlaylistOptionLabel(pl) {
      const total = pl.track_count || 0;
      const ready = typeof pl.ready_tracks === "number" ? pl.ready_tracks : total;
      if (pl.kind === "trivia") {
        if (pl.ready || (total > 0 && ready >= total)) {
          return `${pl.title} (${total} questions)`;
        }
        return `${pl.title} (${ready}/${total} ready)`;
      }
      if (pl.ready || (total > 0 && ready >= total)) {
        return `${pl.title} (${total} tracks)`;
      }
      if (ready > 0) {
        return `${pl.title} (${ready}/${total} ready)`;
      }
      return `${pl.title} (not downloaded — ${total} tracks)`;
    }

    function updateStartButtonReadiness() {
      const selectedID = playlistSelect.value;
      const pl = playlistMap[selectedID];
      if (!pl || !pl.track_count) {
        btnStartGame.disabled = true;
        if (lobbyHint) {
          lobbyHint.textContent = "Add a pack or playlist under ./playlists/ to get started.";
        }
        return;
      }
      const ready = typeof pl.ready_tracks === "number" ? pl.ready_tracks : pl.track_count;
      if (ready <= 0) {
        btnStartGame.disabled = true;
        if (lobbyHint) {
          lobbyHint.textContent =
            pl.kind === "trivia"
              ? "Ensure local media files for this trivia pack are present before starting."
              : "Download audio & artwork for this playlist while online before starting.";
        }
        return;
      }
      btnStartGame.disabled = false;
      if (lobbyHint) {
        lobbyHint.textContent = "Players can scan the QR code to join before or during the game.";
      }
    }

    function renderPlaylistMediaBox() {
      syncLobbyPackUI();
      if (!playlistMediaBox) return;

      const selectedID = playlistSelect.value;
      const selectedPL = playlistMap[selectedID] || null;
      const isTrivia = Boolean(selectedPL && selectedPL.kind === "trivia");
      const allPlaylists = Object.values(playlistMap);
      const missingPlaylists = allPlaylists.filter(
        (pl) => pl.needs_download !== false && pl.kind !== "trivia" && (pl.missing_tracks || 0) > 0
      );
      const isDownloading = Boolean(downloadState && downloadState.active);

      playlistMediaBox.classList.remove("needs-download", "ready");

      if ((!selectedPL || (isTrivia && (selectedPL.missing_tracks || 0) === 0)) && !isDownloading && !downloadFeedbackMsg) {
        playlistMediaBox.classList.add("hidden");
        updateStartButtonReadiness();
        return;
      }

      const missing = selectedPL ? selectedPL.missing_tracks || 0 : 0;
      const ready = selectedPL ? selectedPL.ready_tracks || 0 : 0;
      const total = selectedPL ? selectedPL.track_count || 0 : 0;

      playlistMediaBox.classList.remove("hidden");

      if (selectedPL) {
        playlistMediaBadge.textContent = `${ready} / ${total} ready`;
        if (isTrivia) {
          if (missing > 0) {
            playlistMediaBox.classList.add("needs-download");
            playlistMediaStatus.textContent = `Missing ${missing} of ${total} question media file(s)`;
          } else {
            playlistMediaBox.classList.add("ready");
            playlistMediaStatus.textContent = `Ready for offline play (${total} questions)`;
          }
        } else if (missing > 0) {
          playlistMediaBox.classList.add("needs-download");
          playlistMediaStatus.textContent =
            ready === 0
              ? `Audio & artwork not downloaded (${total} tracks)`
              : `Missing ${missing} of ${total} tracks`;
        } else {
          playlistMediaBox.classList.add("ready");
          playlistMediaStatus.textContent = `Ready for offline play (${total} tracks)`;
        }
      } else {
        playlistMediaBadge.textContent = "0 / 0";
        playlistMediaStatus.textContent = "Playlist Media";
      }

      if (isDownloading) {
        playlistMediaActions.classList.add("hidden");
        playlistDownloadProgress.classList.remove("hidden");

        const doneCount = downloadState.completed_tracks || 0;
        const totalCount = downloadState.total_tracks || 0;
        const pct = totalCount > 0 ? Math.min(100, Math.round((doneCount / totalCount) * 100)) : 0;
        downloadProgressTitle.textContent = downloadState.current_title
          ? `Downloading ${downloadState.current_title}...`
          : "Downloading media...";
        downloadProgressCount.textContent = `${doneCount} / ${totalCount}`;
        downloadProgressFill.style.width = `${pct}%`;
        downloadProgressDetail.textContent = downloadState.current_track || "Contacting iTunes...";
        btnDownloadCancel.disabled = false;
      } else {
        playlistDownloadProgress.classList.add("hidden");
        playlistMediaActions.classList.remove("hidden");

        if (!downloadsEnabled) {
          btnDownloadPlaylist.classList.add("hidden");
          btnDownloadAll.classList.add("hidden");
        } else {
          if (selectedPL && !isTrivia && missing > 0) {
            btnDownloadPlaylist.classList.remove("hidden");
            btnDownloadPlaylist.disabled = false;
            btnDownloadPlaylist.textContent =
              ready === 0 ? "Download Playlist" : `Download Missing (${missing})`;
          } else if (selectedPL && !isTrivia) {
            btnDownloadPlaylist.classList.remove("hidden");
            btnDownloadPlaylist.disabled = false;
            btnDownloadPlaylist.textContent = "Re-download";
          } else {
            btnDownloadPlaylist.classList.add("hidden");
          }

          if (missingPlaylists.length > 1 || (!isTrivia && missing === 0 && missingPlaylists.length > 0)) {
            btnDownloadAll.classList.remove("hidden");
            btnDownloadAll.disabled = false;
            btnDownloadAll.textContent = `Download All (${missingPlaylists.length} playlists)`;
          } else {
            btnDownloadAll.classList.add("hidden");
          }
        }
      }

      const effectiveFeedback =
        downloadFeedbackMsg ||
        (!downloadsEnabled && !isTrivia && missing > 0
          ? 'HTTP downloads disabled (-no-downloads). Run "./music-trivia fetch" on the host.'
          : "");
      const effectiveIsError = downloadFeedbackMsg ? downloadFeedbackIsError : false;

      if (effectiveFeedback && !isDownloading) {
        playlistMediaFeedback.textContent = effectiveFeedback;
        playlistMediaFeedback.classList.remove("hidden", "ok", "err");
        playlistMediaFeedback.classList.add(effectiveIsError ? "err" : "ok");
      } else {
        playlistMediaFeedback.classList.add("hidden");
      }

      updateStartButtonReadiness();
    }

    function stopDownloadPolling() {
      if (downloadPollTimer !== null) {
        clearTimeout(downloadPollTimer);
        downloadPollTimer = null;
      }
    }

    function scheduleDownloadPoll() {
      stopDownloadPolling();
      downloadPollTimer = setTimeout(pollDownloadStatus, 500);
    }

    async function pollDownloadStatus() {
      if (!downloadsEnabled) return;
      try {
        const res = await fetch("/api/downloads");
        if (res.status === 401) {
          stopDownloadPolling();
          showHostPinOverlay("Host session expired — enter PIN again.");
          return;
        }
        if (res.status === 403) {
          downloadsEnabled = false;
          stopDownloadPolling();
          renderPlaylistMediaBox();
          return;
        }
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const nextState = await res.json();
        const wasActive = Boolean(downloadState && downloadState.active);
        downloadState = nextState || { active: false, status: "idle" };

        if (downloadState.active) {
          const now = Date.now();
          if (now - lastDownloadPlaylistRefreshAt >= 2000) {
            lastDownloadPlaylistRefreshAt = now;
            loadPlaylists();
          }
          renderPlaylistMediaBox();
          scheduleDownloadPoll();
          return;
        }

        stopDownloadPolling();
        if (wasActive) {
          if (downloadState.status === "cancelled") {
            downloadFeedbackMsg = "Download cancelled.";
            downloadFeedbackIsError = false;
          } else if (downloadState.status === "failed" || (downloadState.failed_tracks || 0) > 0) {
            const okCount = (downloadState.downloaded_tracks || 0) + (downloadState.cached_tracks || 0);
            downloadFeedbackMsg = downloadState.error
              ? `${downloadState.error} (${okCount} ready).`
              : `${downloadState.failed_tracks} track(s) failed.`;
            downloadFeedbackIsError = true;
          } else if (downloadState.status === "completed") {
            downloadFeedbackMsg = `Downloaded ${downloadState.downloaded_tracks || 0} track(s) (${downloadState.cached_tracks || 0} cached).`;
            downloadFeedbackIsError = false;
          }
          await loadPlaylists();
        } else {
          renderPlaylistMediaBox();
        }
      } catch (err) {
        console.warn("Download status poll failed:", err);
        if (downloadState && downloadState.active) {
          scheduleDownloadPoll();
        }
      }
    }

    async function startDownload(playlistIDs, force) {
      downloadFeedbackMsg = "";
      downloadFeedbackIsError = false;
      try {
        const res = await fetch("/api/downloads", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ playlist_ids: playlistIDs || [], force: Boolean(force) }),
        });
        const data = await res.json().catch(() => ({}));
        if (res.status === 401) {
          stopDownloadPolling();
          showHostPinOverlay("Host session expired — enter PIN again.");
          return;
        }
        if (res.status === 403) {
          downloadsEnabled = false;
          renderPlaylistMediaBox();
          return;
        }
        if (!res.ok) {
          downloadFeedbackMsg = data.error || `Download failed (HTTP ${res.status}).`;
          downloadFeedbackIsError = true;
          renderPlaylistMediaBox();
          return;
        }
        downloadState = data || { active: false, status: "idle" };
        lastDownloadPlaylistRefreshAt = Date.now();
        if (downloadState.active) {
          renderPlaylistMediaBox();
          scheduleDownloadPoll();
        } else {
          downloadFeedbackMsg = "All selected playlists are already downloaded.";
          downloadFeedbackIsError = false;
          await loadPlaylists();
        }
      } catch (err) {
        downloadFeedbackMsg = "Could not reach server to start download.";
        downloadFeedbackIsError = true;
        renderPlaylistMediaBox();
      }
    }

    async function cancelDownload() {
      btnDownloadCancel.disabled = true;
      try {
        const res = await fetch("/api/downloads/cancel", { method: "POST" });
        if (res.ok) {
          const data = await res.json();
          downloadState = data;
          renderPlaylistMediaBox();
        }
      } catch (err) {
        console.warn("Failed cancelling download:", err);
      }
    }

    async function loadPlaylists() {
      try {
        const previousSelection = playlistSelect.value;
        const res = await fetch("/api/playlists");
        const list = await res.json();
        playlistSelect.innerHTML = "";
        playlistMap = {};
        playlistTrackCounts = {};
        if (!Array.isArray(list) || list.length === 0) {
          const opt = document.createElement("option");
          opt.value = "";
          opt.textContent = "No packs found in ./playlists/";
          playlistSelect.appendChild(opt);
          btnStartGame.disabled = true;
          populateSongCountOptions(0, false);
        } else {
          const triviaList = [];
          const musicList = [];
          list.forEach((pl) => {
            playlistMap[pl.id] = pl;
            playlistTrackCounts[pl.id] = pl.track_count || 0;
            if (pl.kind === "trivia") {
              triviaList.push(pl);
            } else {
              musicList.push(pl);
            }
          });
          const appendGroup = (label, items) => {
            if (!items.length) return;
            const grp = document.createElement("optgroup");
            grp.label = label;
            items.forEach((pl) => {
              const opt = document.createElement("option");
              opt.value = pl.id;
              opt.textContent = formatPlaylistOptionLabel(pl);
              grp.appendChild(opt);
            });
            playlistSelect.appendChild(grp);
          };
          if (triviaList.length > 0 && musicList.length > 0) {
            appendGroup("Trivia Packs", triviaList);
            appendGroup("Music Playlists", musicList);
          } else {
            list.forEach((pl) => {
              const opt = document.createElement("option");
              opt.value = pl.id;
              opt.textContent = formatPlaylistOptionLabel(pl);
              playlistSelect.appendChild(opt);
            });
          }
          playlistsLoaded = true;
          const targetPlaylistID =
            pendingPlaylistID ||
            (previousSelection && Object.prototype.hasOwnProperty.call(playlistTrackCounts, previousSelection)
              ? previousSelection
              : lastServerPlaylistID);
          if (targetPlaylistID && Object.prototype.hasOwnProperty.call(playlistTrackCounts, targetPlaylistID)) {
            playlistSelect.value = targetPlaylistID;
          }
          const selPL = playlistMap[playlistSelect.value] || null;
          populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0, Boolean(selPL && selPL.kind === "trivia"));
        }
        playlistsLoaded = true;
        renderPlaylistMediaBox();
      } catch (err) {
        console.error("Failed loading playlists:", err);
      }
    }
    function startHostSession() {
      if (hostSessionStarted) return;
      hostSessionStarted = true;
      connectHostWS();
      loadPlaylists();
      if (downloadsEnabled) {
        pollDownloadStatus();
      }
    }

    async function initHostAuth() {
      try {
        const res = await fetch("/api/host-auth", { cache: "no-store" });
        if (!res.ok) {
          startHostSession();
          return;
        }
        const data = await res.json();
        if (typeof data.downloads_enabled === "boolean") {
          downloadsEnabled = data.downloads_enabled;
        }
        if (data.pin_required && !data.authenticated) {
          showHostPinOverlay("");
          return;
        }
        hideHostPinOverlay();
        startHostSession();
      } catch (err) {
        console.warn("Host auth check failed:", err);
        startHostSession();
      }
    }

    if (hostPinForm) {
      hostPinForm.addEventListener("submit", async (e) => {
        e.preventDefault();
        const pin = hostPinInput ? hostPinInput.value.trim() : "";
        if (!pin) return;
        if (btnHostPinSubmit) btnHostPinSubmit.disabled = true;
        if (hostPinError) hostPinError.classList.add("hidden");
        try {
          const res = await fetch("/api/host-auth", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ pin }),
          });
          const data = await res.json().catch(() => ({}));
          if (!res.ok) {
            showHostPinOverlay(data.error || "Invalid host PIN.");
            return;
          }
          if (typeof data.downloads_enabled === "boolean") {
            downloadsEnabled = data.downloads_enabled;
          }
          hideHostPinOverlay();
          startHostSession();
        } catch (err) {
          showHostPinOverlay("Could not verify PIN. Check connection.");
        } finally {
          if (btnHostPinSubmit) btnHostPinSubmit.disabled = false;
        }
      });
    }

    initHostAuth();

    function syncGameModeButtons(enabled) {
      if (!gameModeGroup) return;
      gameModeGroup.querySelectorAll(".mode-btn").forEach((b) => {
        b.classList.toggle("active", (b.dataset.cards === "true") === Boolean(enabled));
      });
      if (cardRollModeField) {
        cardRollModeField.classList.toggle("hidden", !enabled);
      }
    }

    function syncCardRollModeButtons(mode) {
      const normalized = mode === "everyone" ? "everyone" : "bottom_50";
      if (cardRollModeGroup) {
        cardRollModeGroup.querySelectorAll(".mode-btn").forEach((b) => {
          b.classList.toggle("active", b.dataset.cardRoll === normalized);
        });
      }
      if (cardRollModeHint) {
        cardRollModeHint.textContent =
          normalized === "everyone"
            ? "Every player rolls a random power card after each round."
            : "Bottom half of each round rolls a random power card.";
      }
    }

    if (gameModeGroup) {
      gameModeGroup.addEventListener("click", (e) => {
        const btn = e.target.closest("[data-cards]");
        if (!btn) return;
        cardsEnabled = btn.dataset.cards === "true";
        pendingCardsEnabled = cardsEnabled;
        syncGameModeButtons(cardsEnabled);
        sendHost({ type: "SET_CARDS_MODE", cards_enabled: cardsEnabled, card_roll_mode: cardRollMode });
      });
    }

    if (cardRollModeGroup) {
      cardRollModeGroup.addEventListener("click", (e) => {
        const btn = e.target.closest("[data-card-roll]");
        if (!btn) return;
        cardRollMode = btn.dataset.cardRoll === "everyone" ? "everyone" : "bottom_50";
        pendingCardRollMode = cardRollMode;
        syncCardRollModeButtons(cardRollMode);
        sendHost({ type: "SET_CARDS_MODE", cards_enabled: cardsEnabled, card_roll_mode: cardRollMode });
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

    const hostAudio = createAudioEngine({
      audioEl: fallbackAudioEl,
      onStatus(text) {
        if (audioStatusLabel && (!lastHostStateRef || lastHostStateRef.is_audio_host)) {
          audioStatusLabel.textContent = text;
        }
      },
      onNeedsUnlock(needs) {
        const isHostAudio = !lastHostStateRef || lastHostStateRef.is_audio_host;
        btnAudioUnlock.classList.toggle("hidden", !needs || !isHostAudio);
      },
      onAudioStarted(roundSeq) {
        sendHost({ type: "AUDIO_STARTED", round_seq: roundSeq });
      },
    });
    let lastHostStateRef = null;

    btnMute.addEventListener("click", () => {
      const nextMuted = !hostAudio.isMuted();
      hostAudio.setMuted(nextMuted);
      btnMute.textContent = nextMuted ? "Sound: Muted" : "Sound: On";
    });

    btnAudioUnlock.addEventListener("click", () => {
      hostAudio.unlock();
      hostAudio.replayCurrent();
    });

    if (audioHostSelect) {
      audioHostSelect.addEventListener("change", () => {
        const nextID = audioHostSelect.value || "";
        if (!nextID) {
          hostAudio.unlock();
        }
        sendHost({ type: "SET_AUDIO_HOST", player_id: nextID });
      });
    }

    function syncAudioHostControls(state) {
      if (!audioHostSelect) return;
      const selectedID = state.audio_host_player_id || "";
      const players = Array.isArray(state.players) ? state.players : [];
      const options = [{ value: "", label: "Host Screen" }];
      let selectedPlayer = null;
      players.forEach((p) => {
        if (p.player_id === selectedID) {
          selectedPlayer = p;
        }
        if (p.connected) {
          options.push({ value: p.player_id, label: p.name });
        }
      });
      if (selectedID && (!selectedPlayer || !selectedPlayer.connected)) {
        const offName = selectedPlayer ? selectedPlayer.name : state.audio_host_name || "Player";
        options.push({ value: selectedID, label: `${offName} (offline)` });
      }

      const prevSig = Array.from(audioHostSelect.options)
        .map((o) => `${o.value}\u0000${o.textContent}`)
        .join("\u0001");
      const nextSig = options.map((o) => `${o.value}\u0000${o.label}`).join("\u0001");
      if (prevSig !== nextSig) {
        audioHostSelect.innerHTML = "";
        options.forEach((o) => {
          const opt = document.createElement("option");
          opt.value = o.value;
          opt.textContent = o.label;
          audioHostSelect.appendChild(opt);
        });
      }
      if (audioHostSelect.value !== selectedID) {
        audioHostSelect.value = selectedID;
      }

      if (audioHostReadyPill) {
        if (!selectedID) {
          audioHostReadyPill.classList.add("hidden");
          audioHostReadyPill.classList.remove("live", "offline");
        } else {
          audioHostReadyPill.classList.remove("hidden", "live", "offline");
          if (selectedPlayer && !selectedPlayer.connected) {
            audioHostReadyPill.textContent = "Offline";
            audioHostReadyPill.classList.add("offline");
          } else if (state.audio_host_ready) {
            audioHostReadyPill.textContent = "Audio Ready";
            audioHostReadyPill.classList.add("live");
          } else {
            audioHostReadyPill.textContent = "Tap Enable on phone";
          }
        }
      }

      const hostIsAudio = state.is_audio_host !== false;
      btnMute.classList.toggle("hidden", !hostIsAudio);
      if (!hostIsAudio) {
        btnAudioUnlock.classList.add("hidden");
      }
    }

    function preloadNextMedia(nextAudioUrl, nextArtUrl, nextImageUrl) {
      if (nextAudioUrl) {
        hostAudio.preloadNext(nextAudioUrl);
      }
      if (nextArtUrl && nextArtUrl !== lastPreloadedArtUrl) {
        lastPreloadedArtUrl = nextArtUrl;
        preloadArtImg = new Image();
        preloadArtImg.src = nextArtUrl;
      }
      if (nextImageUrl && nextImageUrl !== lastPreloadedQuestionUrl) {
        lastPreloadedQuestionUrl = nextImageUrl;
        preloadQuestionImg = new Image();
        preloadQuestionImg.src = nextImageUrl;
      }
    }

    function stopHostAudio() {
      hostAudio.stop();
      lastPreloadedArtUrl = "";
      preloadArtImg = null;
      lastPreloadedQuestionUrl = "";
      preloadQuestionImg = null;
    }

    revealArt.addEventListener("error", () => {
      const origUrl = revealArt.dataset.artUrl || "";
      if (!origUrl || revealArt.dataset.retried === "1") {
        return;
      }
      revealArt.dataset.retried = "1";
      const sep = origUrl.includes("?") ? "&" : "?";
      setTimeout(() => {
        if (revealArt.dataset.artUrl === origUrl) {
          revealArt.src = `${origUrl}${sep}retry=1`;
        }
      }, 400);
    });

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
      lastHostStateRef = state;
      syncAutoAdvanceControls(state);
      syncAudioHostControls(state);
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
      if (state.card_roll_mode) {
        if (phase !== "LOBBY" || (pendingCardRollMode !== null && state.card_roll_mode === pendingCardRollMode)) {
          pendingCardRollMode = null;
        }
        if (pendingCardRollMode === null) {
          cardRollMode = state.card_roll_mode;
          syncCardRollModeButtons(cardRollMode);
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

      if (phase !== "PLAYING") {
        hostChoicesGrid.classList.remove("is-blackout");
      }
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
            const selPL = playlistMap[playlistSelect.value] || null;
            populateSongCountOptions(playlistTrackCounts[playlistSelect.value] || 0, Boolean(selPL && selPL.kind === "trivia"));
            renderPlaylistMediaBox();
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
                ${p.is_audio_host ? `<span class="chip-audio-badge" title="Music Host">&#127925;</span>` : ""}
                <button class="kick-x" type="button" data-kick="${escapeHTML(p.player_id)}" title="Remove player">&times;</button>
              </span>`)
            .join("");
        }
      } else if (phase === "PLAYING") {
        const rd = state.round_data || {};
        const roundDurationMs = state.round_duration_ms || ROUND_DURATION_MS;
        const isHostAudio = state.is_audio_host !== false;
        const hasAudio = Boolean(rd.audio_url);
        const isMusicRound = state.playlist_kind !== "trivia" || rd.kind === "music";
        hostSubline.textContent = `${state.playlist_title || "Playing"} — Round ${state.round} / ${state.total_rounds}`;
        playingKicker.textContent = rd.category
          ? `Round ${state.round} of ${state.total_rounds} · ${rd.category}`
          : `Round ${state.round} of ${state.total_rounds}`;
        if (state.blitz_round) {
          playingKicker.textContent += " · 🔥 BLITZ";
        }
        if (state.slide_round) {
          playingKicker.textContent += " · 🛝 SLIDE TO ANSWER";
        }
        if (state.blackout_round) {
          playingKicker.textContent += " · 🕶️ LIGHTS OUT";
        }
        if (state.moneybags_round) {
          playingKicker.textContent += " · 💰 MONEYBAGS";
        }
        playingPrompt.textContent = rd.prompt || "Answer the Question";
        playingPrompt.classList.toggle("is-trivia-prompt", rd.kind === "trivia");
        if (playingEqBadge) {
          playingEqBadge.classList.toggle("hidden", isHostAudio ? !hasAudio : !isMusicRound);
        }

        if (!isHostAudio) {
          hostAudio.stop();
          lastAudioRoundSeq = -1;
          if (audioStatusLabel && isMusicRound) {
            audioStatusLabel.textContent = `Playing on ${state.audio_host_name || "Player"}`;
          }
        } else if (state.round_seq !== lastAudioRoundSeq) {
          lastAudioRoundSeq = state.round_seq;
          if (hasAudio) {
            const elapsedSec = state.audio_pending
              ? 0
              : Math.max(0, (roundDurationMs - (state.remaining_ms || 0)) / 1000);
            hostAudio.play(rd.audio_url, state.round_seq, elapsedSec > 0.75 ? elapsedSec : 0);
          } else {
            stopHostAudio();
          }
        }
        if (playingImageWrap && playingImage) {
          if (rd.image_url && !state.audio_pending) {
            if (playingImage.dataset.imgUrl !== rd.image_url) {
              playingImage.dataset.imgUrl = rd.image_url;
              playingImage.src = rd.image_url;
            }
            playingImageWrap.classList.remove("hidden");
          } else {
            playingImage.dataset.imgUrl = "";
            playingImageWrap.classList.add("hidden");
          }
        }
        preloadNextMedia(rd.next_audio_url, rd.next_art_url, rd.next_image_url);
        if (state.audio_pending) {
          hostTimer.hold(state.remaining_ms, roundDurationMs);
        } else {
          hostTimer.start(state.remaining_ms, roundDurationMs);
        }

        const choices = rd.choices || [];
        hostChoicesGrid.classList.toggle("is-blackout", Boolean(state.blackout_round && !state.audio_pending));
        hostChoicesGrid.innerHTML = choices
          .map((c, idx) => `
            <div class="host-choice-card opt-${idx}">
              <span class="choice-letter">${LETTERS[idx]}</span>
              <span>${escapeHTML(c)}</span>
            </div>`)
          .join("");

        const players = state.players || [];
        const connectedPlayers = players.filter((p) => p.connected);
        if (state.moneybags_round) {
          const bustedCount = connectedPlayers.filter(
            (p) => p.round_answered && !p.round_correct
          ).length;
          const ptsPerTap = state.moneybags_pts_per_tap || 50;
          answeredProgress.textContent =
            bustedCount > 0
              ? `💰 +${ptsPerTap}/tap · wrong tap wipes! · ${bustedCount} busted`
              : `💰 +${ptsPerTap}/tap · wrong tap wipes!`;
        } else {
          answeredProgress.textContent = `${state.answered_count} / ${state.connected_count} answered`;
        }
        playingPlayers.innerHTML = connectedPlayers
          .map((p) => {
            const icons =
              Array.isArray(p.active_effect_icons) && p.active_effect_icons.length > 0
                ? `<span class="chip-effects">${escapeHTML(p.active_effect_icons.join(""))}</span>`
                : "";
            let chipCls = p.round_answered ? "answered" : "";
            let moneybagsBadge = "";
            if (state.moneybags_round) {
              if (p.round_answered && !p.round_correct) {
                chipCls = "busted";
                moneybagsBadge = `<span class="chip-moneybags-bust">💥 BUST</span>`;
              } else if (p.moneybags_taps > 0) {
                chipCls = "mashing";
                moneybagsBadge = `<span class="chip-moneybags-pts">💰 +${p.round_points || 0}</span>`;
              }
            }
            return `
              <span class="player-chip ${chipCls}">
                <span class="status-dot"></span>
                <span>${escapeHTML(p.name)}</span>
                ${p.is_audio_host ? `<span class="chip-audio-badge" title="Music Host">&#127925;</span>` : ""}
                ${moneybagsBadge}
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
        revealArtist.classList.toggle("hidden", !rd.artist);
        const badgeText = rd.year ? String(rd.year) : rd.badge || "";
        revealYear.textContent = badgeText;
        revealYear.classList.toggle("hidden", !badgeText);
        if (revealExplanation) {
          revealExplanation.textContent = rd.explanation || "";
          revealExplanation.classList.toggle("hidden", !rd.explanation);
        }
        if (rd.art_url) {
          if (revealArt.dataset.artUrl !== rd.art_url) {
            revealArt.dataset.artUrl = rd.art_url;
            revealArt.dataset.retried = "";
            revealArt.src = rd.art_url;
          }
          revealArt.classList.remove("hidden");
        } else {
          revealArt.dataset.artUrl = "";
          revealArt.classList.add("hidden");
        }
        preloadNextMedia(rd.next_audio_url, rd.next_art_url, rd.next_image_url);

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

    function connectHostWS() {
      if (client) return;
      client = createWSClient(
        "host",
        () => {
          if (pendingPlaylistID) {
            sendHost({ type: "SET_PLAYLIST", playlist_id: pendingPlaylistID });
          }
          if (pendingCardsEnabled !== null || pendingCardRollMode !== null) {
            sendHost({
              type: "SET_CARDS_MODE",
              cards_enabled: cardsEnabled,
              card_roll_mode: cardRollMode,
            });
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
    }

    lobbyPlayers.addEventListener("click", (e) => {
      const kickBtn = e.target.closest("[data-kick]");
      if (!kickBtn) return;
      sendHost({ type: "KICK_PLAYER", player_id: kickBtn.dataset.kick });
    });

    btnStartGame.addEventListener("click", () => {
      if (!audioHostSelect || !audioHostSelect.value) {
        hostAudio.unlock();
      }
      sendHost({
        type: "START_GAME",
        playlist_id: playlistSelect.value,
        mode: selectedMode,
        shuffle: shuffleCheckbox.checked,
        song_count: parseInt(songCountSelect.value, 10) || 0,
        cards_enabled: cardsEnabled,
        card_roll_mode: cardRollMode,
        audio_sync: true,
      });
    });

    btnRevealNow.addEventListener("click", () => {
      sendHost({ type: "REVEAL_NOW" });
    });

    btnNextRound.addEventListener("click", () => {
      if (!audioHostSelect || !audioHostSelect.value) {
        hostAudio.unlock();
      }
      sendHost({ type: "NEXT_ROUND" });
    });

    btnEndGame.addEventListener("click", () => {
      sendHost({ type: "END_GAME" });
    });

    btnBackLobby.addEventListener("click", () => {
      sendHost({ type: "BACK_TO_LOBBY" });
    });

    btnAutoAdvance.addEventListener("click", () => {
      const nextEnabled = !autoAdvanceEnabled;
      const chosenSec = parseInt(autoAdvanceDelay.value, 10) || autoAdvanceSec || 15;
      sendHost({
        type: "SET_AUTO_ADVANCE",
        auto_advance: nextEnabled,
        auto_advance_sec: chosenSec,
      });
    });

    playlistSelect.addEventListener("change", () => {
      const nextPlaylistID = playlistSelect.value;
      downloadFeedbackMsg = "";
      downloadFeedbackIsError = false;
      const selPL = playlistMap[nextPlaylistID] || null;
      populateSongCountOptions(playlistTrackCounts[nextPlaylistID] || 0, Boolean(selPL && selPL.kind === "trivia"));
      renderPlaylistMediaBox();
      if (nextPlaylistID) {
        pendingPlaylistID = nextPlaylistID;
        sendHost({ type: "SET_PLAYLIST", playlist_id: nextPlaylistID });
      }
    });

    if (btnDownloadPlaylist) {
      btnDownloadPlaylist.addEventListener("click", () => {
        const id = playlistSelect.value;
        if (id) {
          const pl = playlistMap[id];
          const force = Boolean(pl && (pl.missing_tracks || 0) === 0);
          startDownload([id], force);
        }
      });
    }

    if (btnDownloadAll) {
      btnDownloadAll.addEventListener("click", () => {
        startDownload([]);
      });
    }

    if (btnDownloadCancel) {
      btnDownloadCancel.addEventListener("click", () => {
        cancelDownload();
      });
    }

    autoAdvanceDelay.addEventListener("change", () => {
      const chosenSec = parseInt(autoAdvanceDelay.value, 10) || 15;
      sendHost({
        type: "SET_AUTO_ADVANCE",
        auto_advance: true,
        auto_advance_sec: chosenSec,
      });
    });

    btnResetScoreboard.addEventListener("click", () => {
      if (window.confirm("Reset the session scoreboard?")) {
        sendHost({ type: "RESET_SCOREBOARD" });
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

  const playAudioBar = document.getElementById("play-audio-bar");
  const playAudioStatus = document.getElementById("play-audio-status");
  const btnPlayAudioUnlock = document.getElementById("btn-play-audio-unlock");
  const btnPlayMute = document.getElementById("btn-play-mute");
  const playerAudioEl = document.getElementById("player-audio");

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

  const playCategory = document.getElementById("play-category");
  const playPrompt = document.getElementById("play-prompt");
  const playQuestionImage = document.getElementById("play-question-image");
  const playActiveEffects = document.getElementById("play-active-effects");
  const playLockoutBanner = document.getElementById("play-lockout-banner");
  const playBombBanner = document.getElementById("play-bomb-banner");
  const playRansomBanner = document.getElementById("play-ransom-banner");
  const playRansomText = document.getElementById("play-ransom-text");
  const btnPayRansom = document.getElementById("btn-pay-ransom");
  const playChoicesStage = document.getElementById("play-choices-stage");
  const playChoices = document.getElementById("play-choices");
  const iosHapticLabel = document.getElementById("ios-haptic-label");
  const playSandOverlay = document.getElementById("play-sand-overlay");
  const playFreezeOverlay = document.getElementById("play-freeze-overlay");
  const playDDoSLayer = document.getElementById("play-ddos-layer");
  const playBombOverlay = document.getElementById("play-bomb-overlay");
  const playFeedback = document.getElementById("play-feedback");

  const playRevealClassic = document.getElementById("play-reveal-classic");
  const playRevealBadge = document.getElementById("play-reveal-badge");
  const playRevealArt = document.getElementById("play-reveal-art");
  const playRevealTitle = document.getElementById("play-reveal-title");
  const playRevealArtist = document.getElementById("play-reveal-artist");
  const playRevealExplanation = document.getElementById("play-reveal-explanation");
  const playRevealRank = document.getElementById("play-reveal-rank");
  const playRevealNotes = document.getElementById("play-reveal-notes");

  const playCardBreak = document.getElementById("play-card-break");
  const cardBreakBadge = document.getElementById("card-break-badge");
  const cardBreakTimer = document.getElementById("card-break-timer");
  const cardBreakSong = document.getElementById("card-break-song");
  const cardBreakNotes = document.getElementById("card-break-notes");
  const cardRollStage = document.getElementById("card-roll-stage");
  const cardRollKicker = document.getElementById("card-roll-kicker");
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
  const motionManager = Cards.createMotionManager();
  const freezeController = Cards.createFreezeController(playFreezeOverlay, playChoices, motionManager);
  const sandController = Cards.createSandController(playSandOverlay);
  const ddosController = Cards.createDDoSController(playDDoSLayer);
  const bombController = Cards.createBombController(
    playBombBanner,
    playBombOverlay,
    playChoices,
    playChoicesStage
  );
  const slideController = Cards.createSlideController(playChoices, {
    canInteract() {
      return (
        !isLockoutActive &&
        !freezeController.isActive() &&
        !ddosController.isActive() &&
        !bombController.isExploded() &&
        !awaitingSecondChance &&
        localSelectedIdx < 0
      );
    },
    onComplete(btn) {
      submitChoiceButton(btn);
    },
    onNudge() {
      if (localSelectedIdx < 0 && !awaitingSecondChance && playFeedback) {
        playFeedback.classList.remove("hidden", "correct", "wrong");
        playFeedback.textContent = "🛝 Drag the circle across the button to answer!";
      }
    },
  });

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
  let suppressClickTimer = null;
  let localMoneybagsTaps = 0;
  let localMoneybagsPoints = 0;
  let awaitingSecondChance = false;
  let renderedRansomEncrypted = false;
  let bruteForceTimers = [];
  let cardBreakCountdownTimer = null;
  let activeRollKey = "";
  let rollAnimationDone = false;
  let selectedCardInstanceID = null;
  let cardBreakRoundSeq = -1;
  let lastRenderedState = null;
  let lastKnownCatalog = [];
  let lastPlayerAudioRoundSeq = -1;
  let playerAudioReadySent = false;

  const playerAudio = createAudioEngine({
    audioEl: playerAudioEl,
    onStatus(text) {
      if (playAudioStatus && lastRenderedState && lastRenderedState.is_audio_host) {
        playAudioStatus.textContent = text;
      }
    },
    onNeedsUnlock(needs) {
      if (!btnPlayAudioUnlock) return;
      const isMusicHost = Boolean(lastRenderedState && lastRenderedState.is_audio_host);
      if (!isMusicHost) {
        btnPlayAudioUnlock.classList.add("hidden");
        return;
      }
      if (needs) {
        const hasPlayingAudio =
          lastRenderedState.phase === "PLAYING" &&
          Boolean(lastRenderedState.round_data && lastRenderedState.round_data.audio_url);
        btnPlayAudioUnlock.textContent = hasPlayingAudio ? "Play Audio" : "Enable Music";
        btnPlayAudioUnlock.classList.remove("hidden");
      } else if (playerAudio.isUnlocked()) {
        btnPlayAudioUnlock.classList.add("hidden");
      }
    },
    onUnlocked() {
      if (lastRenderedState && lastRenderedState.is_audio_host) {
        playerAudioReadySent = true;
        client.send({ type: "AUDIO_READY" });
        if (btnPlayAudioUnlock) {
          btnPlayAudioUnlock.classList.add("hidden");
        }
        if (
          playAudioStatus &&
          (lastRenderedState.phase === "LOBBY" || lastRenderedState.phase === "FINISHED")
        ) {
          playAudioStatus.textContent = "Music Host · Ready";
        }
      }
    },
    onAudioStarted(roundSeq) {
      client.send({ type: "AUDIO_STARTED", round_seq: roundSeq });
    },
  });

  function syncPlayerAudio(state) {
    const isMusicHost = Boolean(state.is_audio_host);
    if (playAudioBar) {
      playAudioBar.classList.toggle("hidden", !isMusicHost);
    }
    playerAudio.setWakeLock(isMusicHost);

    if (!isMusicHost) {
      playerAudio.stop();
      lastPlayerAudioRoundSeq = -1;
      playerAudioReadySent = false;
      if (btnPlayAudioUnlock) {
        btnPlayAudioUnlock.classList.add("hidden");
      }
      return;
    }

    const phase = state.phase || "LOBBY";
    const rd = state.round_data || {};
    const roundDurationMs = state.round_duration_ms || ROUND_DURATION_MS;
    const unlocked = playerAudio.isUnlocked();

    if (unlocked && !state.audio_host_ready && !playerAudioReadySent) {
      playerAudioReadySent = true;
      client.send({ type: "AUDIO_READY" });
    } else if (!state.audio_host_ready && !unlocked) {
      playerAudioReadySent = false;
    }

    if (btnPlayAudioUnlock) {
      if (!unlocked) {
        const hasPlayingAudio = phase === "PLAYING" && Boolean(rd.audio_url);
        btnPlayAudioUnlock.textContent = hasPlayingAudio ? "Play Audio" : "Enable Music";
        btnPlayAudioUnlock.classList.remove("hidden");
      } else if (!playerAudio.hasActiveUrl()) {
        btnPlayAudioUnlock.classList.add("hidden");
      }
    }

    if (phase === "LOBBY" || phase === "FINISHED") {
      playerAudio.stop();
      lastPlayerAudioRoundSeq = -1;
      if (playAudioStatus) {
        playAudioStatus.textContent = unlocked ? "Music Host · Ready" : "Music Host — tap to enable";
      }
      return;
    }

    if (phase === "PLAYING") {
      if (rd.audio_url) {
        if (state.round_seq !== lastPlayerAudioRoundSeq) {
          lastPlayerAudioRoundSeq = state.round_seq;
          const elapsedSec = state.audio_pending
            ? 0
            : Math.max(0, (roundDurationMs - (state.remaining_ms || 0)) / 1000);
          playerAudio.play(rd.audio_url, state.round_seq, elapsedSec > 0.75 ? elapsedSec : 0);
        }
      } else {
        playerAudio.stop();
        lastPlayerAudioRoundSeq = -1;
        if (playAudioStatus) {
          playAudioStatus.textContent = unlocked ? "Music Host · No clip" : "Music Host — tap to enable";
        }
      }
      if (rd.next_audio_url) {
        playerAudio.preloadNext(rd.next_audio_url);
      }
      return;
    }

    if (phase === "REVEAL") {
      if (rd.next_audio_url) {
        playerAudio.preloadNext(rd.next_audio_url);
      }
      if (!unlocked && playAudioStatus) {
        playAudioStatus.textContent = "Music Host — tap to enable";
      }
    }
  }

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

    const incomingParts = [];
    if (state.next_round_blitz) {
      incomingParts.push("🔥 Blitz Round (½ timer)");
    }
    if (state.next_round_slide) {
      incomingParts.push("🛝 Slide to Answer");
    }
    if (state.next_round_moneybags) {
      incomingParts.push("💰 Moneybags (+50/tap)");
    }
    const incomingSummary = Cards.renderIncomingEffectsSummary(me.incoming_effects);
    if (incomingSummary) {
      incomingParts.push(incomingSummary);
    }
    if (incomingParts.length > 0) {
      cardIncomingWarning.textContent = `Next round effects on you: ${incomingParts.join(" · ")}`;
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
      cardHandList.innerHTML =
        state.card_roll_mode === "everyone"
          ? `<p class="card-empty-hint">No cards in deck yet. Everyone rolls a card after each round!</p>`
          : `<p class="card-empty-hint">No cards in deck yet. Bottom 50% each round roll a card!</p>`;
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
      if (
        selectedCard.target_type === "self" ||
        selectedCard.target_type === "all_opponents" ||
        selectedCard.target_type === "all"
      ) {
        cardSelfConfirm.classList.remove("hidden");
        cardTargetPicker.classList.add("hidden");
        const rivals = (state.players || []).filter((p) => p.connected && p.player_id !== me.id);
        if (selectedCard.target_type === "all_opponents") {
          btnPlaySelfCard.textContent =
            rivals.length > 0 ? "Hit All Rivals Next Round" : "No Rivals Available";
          btnPlaySelfCard.disabled = rivals.length === 0;
        } else if (selectedCard.target_type === "all") {
          btnPlaySelfCard.textContent = "Activate for Whole Room";
          btnPlaySelfCard.disabled = false;
        } else {
          btnPlaySelfCard.textContent = "Activate for Next Round";
          btnPlaySelfCard.disabled = false;
        }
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

  function triggerChoiceHaptic() {
    if (navigator && typeof navigator.vibrate === "function") {
      try {
        navigator.vibrate(10);
      } catch (_err) {
        // ignore vibrate errors
      }
    }
    if (iosHapticLabel) {
      try {
        iosHapticLabel.click();
      } catch (_err) {
        // ignore haptic errors
      }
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

  function startLockout(remainingLockMs, expectedRoundSeq, isEMP) {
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
      const prefix = isEMP ? "🌩️ EMP hit!" : "🔒 Locked out!";
      playLockoutBanner.textContent = `${prefix} Buttons unlock in ${(leftMs / 1000).toFixed(1)}s`;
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
        if (!freezeController.isActive() && !ddosController.isActive() && !bombController.isExploded()) {
          playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
            if (!btn.classList.contains("eliminated") && !btn.classList.contains("wrong-attempt")) {
              btn.disabled = false;
            }
          });
        }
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

  function clearBruteForceTimers() {
    bruteForceTimers.forEach((id) => clearTimeout(id));
    bruteForceTimers = [];
  }

  function applyBruteForceElim(choiceIdx, isFinal) {
    if (!playChoices) return;
    const btn = playChoices.querySelector(`.choice-btn[data-choice="${choiceIdx}"]`);
    if (btn && !btn.classList.contains("eliminated")) {
      btn.classList.add("eliminated");
      btn.disabled = true;
    }
    if (playFeedback) {
      playFeedback.classList.remove("hidden", "correct", "wrong");
      playFeedback.textContent = isFinal
        ? "💻 Answer cracked! Tap now!"
        : "💻 Brute Force eliminated a wrong option!";
    }
  }

  function startBruteForce(order, intervalMs, elapsedMs, expectedRoundSeq) {
    clearBruteForceTimers();
    if (!Array.isArray(order) || order.length === 0) return;
    const stepMs = Math.max(500, intervalMs || 3000);
    const doneCount = Math.floor(Math.max(0, elapsedMs) / stepMs);

    order.forEach((choiceIdx, i) => {
      const isFinal = i === order.length - 1;
      if (i + 1 <= doneCount) {
        applyBruteForceElim(choiceIdx, isFinal);
        return;
      }
      const delayMs = Math.max(0, (i + 1) * stepMs - elapsedMs);
      const tid = setTimeout(() => {
        if (
          renderedRoundSeq !== expectedRoundSeq ||
          lastPlayerPhase !== "PLAYING" ||
          localSelectedIdx >= 0
        ) {
          return;
        }
        applyBruteForceElim(choiceIdx, isFinal);
      }, delayMs);
      bruteForceTimers.push(tid);
    });
  }

  function clearSpywarePick() {
    if (!playChoices) return;
    playChoices.querySelectorAll(".spyware-pick-badge").forEach((el) => el.remove());
    playChoices.querySelectorAll(".is-spyware-pick").forEach((el) => el.classList.remove("is-spyware-pick"));
  }

  function applySpywarePick(eff) {
    if (!playChoices) return;
    if (!eff || typeof eff.spyware_choice !== "number" || eff.spyware_choice < 0) {
      clearSpywarePick();
      return;
    }
    const targetBtn = playChoices.querySelector(`.choice-btn[data-choice="${eff.spyware_choice}"]`);
    if (!targetBtn) return;
    if (targetBtn.classList.contains("is-spyware-pick") && targetBtn.querySelector(".spyware-pick-badge")) {
      return;
    }
    clearSpywarePick();
    targetBtn.classList.add("is-spyware-pick");
    const badge = document.createElement("span");
    badge.className = "spyware-pick-badge";
    badge.textContent = `🕵️ ${eff.spyware_target_name || "Target"}`;
    targetBtn.appendChild(badge);
  }

  function clearRansomBanner() {
    renderedRansomEncrypted = false;
    if (playChoices) {
      playChoices.classList.remove("is-encrypted");
    }
    if (playRansomBanner) {
      playRansomBanner.classList.add("hidden");
    }
    if (btnPayRansom) {
      btnPayRansom.disabled = false;
    }
  }

  function applyLockState(selectedIdx, result) {
    buttonShuffler.stop();
    isButtonShuffleActive = false;
    freezeController.stop();
    sandController.stop();
    ddosController.stop();
    bombController.stop();
    slideController.stop();
    clearBruteForceTimers();
    clearSpywarePick();
    clearRansomBanner();
    clearLockout();
    resetStickyState();
    awaitingSecondChance = false;
    playChoices.classList.remove("is-upside-down", "is-blackout", "is-night-vision", "is-moneybags-mode");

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
      } else if (result.busted) {
        playFeedback.classList.add("wrong");
        if (result.wiped_points > 0) {
          playFeedback.textContent =
            result.points < 0
              ? `💥 BUSTED! Wiped ${result.wiped_points} pts & ${result.points} pts (🎲 High Roller)`
              : `💥 BUSTED! Wiped ${result.wiped_points} banked pts (+0 pts)`;
        } else {
          playFeedback.textContent =
            result.points < 0
              ? `💥 BUSTED! ${result.points} pts (🎲 High Roller)`
              : "💥 BUSTED! Wrong answer (+0 pts)";
        }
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
    const phase = state.phase || "LOBBY";
    if (phase === "PLAYING" && state.moneybags_round && !me.answered) {
      const displayPts =
        state.round_seq === renderedRoundSeq
          ? Math.max(me.points || 0, localMoneybagsPoints)
          : me.points || 0;
      hudScore.textContent = `${me.score + displayPts} pts`;
    } else {
      hudScore.textContent = `${me.score} pts`;
    }
    syncPlayerAudio(state);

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
      freezeController.stop();
      sandController.stop();
      ddosController.stop();
      bombController.stop();
      slideController.stop();
      clearBruteForceTimers();
      clearSpywarePick();
      clearRansomBanner();
      clearLockout();
      resetStickyState();
      localWrongAttempts.clear();
      localMoneybagsTaps = 0;
      localMoneybagsPoints = 0;
      awaitingSecondChance = false;
      playChoices.classList.remove("is-upside-down", "is-blackout", "is-night-vision", "is-slide-mode", "is-moneybags-mode");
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

      const rd = state.round_data || {};
      const roundDurationMs = state.round_duration_ms || ROUND_DURATION_MS;
      if (playCategory) {
        if (rd.category && !state.audio_pending) {
          playCategory.textContent = rd.category;
          playCategory.classList.remove("hidden");
        } else {
          playCategory.textContent = "";
          playCategory.classList.add("hidden");
        }
      }
      playPrompt.textContent = rd.prompt || "Listen & Tap!";
      playPrompt.classList.toggle("is-trivia-prompt", rd.kind === "trivia");
      if (playQuestionImage) {
        if (rd.image_url && !state.audio_pending) {
          if (playQuestionImage.dataset.imgUrl !== rd.image_url) {
            playQuestionImage.dataset.imgUrl = rd.image_url;
            playQuestionImage.src = rd.image_url;
          }
          playQuestionImage.classList.remove("hidden");
        } else {
          playQuestionImage.dataset.imgUrl = "";
          playQuestionImage.classList.add("hidden");
        }
      }

      const blitzBadge = state.blitz_round
        ? `<span class="effect-pill debuff">🔥 Blitz Round</span>`
        : "";
      const slideBadge = state.slide_round
        ? `<span class="effect-pill debuff">🛝 Slide to Answer</span>`
        : "";
      const moneybagsBadge = state.moneybags_round
        ? `<span class="effect-pill buff">💰 Moneybags (+${state.moneybags_pts_per_tap || 50}/tap)</span>`
        : "";
      const badgesHTML = blitzBadge + slideBadge + moneybagsBadge + Cards.renderActiveEffectBadges(me.active_effects);
      if (badgesHTML) {
        playActiveEffects.innerHTML = badgesHTML;
        playActiveEffects.classList.remove("hidden");
      } else {
        playActiveEffects.innerHTML = "";
        playActiveEffects.classList.add("hidden");
      }

      if (state.audio_pending) {
        playTimer.hold(state.remaining_ms, roundDurationMs);
        buttonShuffler.stop();
        isButtonShuffleActive = false;
        freezeController.stop();
        sandController.stop();
        ddosController.stop();
        bombController.stop();
        slideController.stop();
        clearBruteForceTimers();
        clearSpywarePick();
        clearRansomBanner();
        clearLockout();
        resetStickyState();
        playChoices.classList.remove("is-upside-down", "is-blackout", "is-night-vision", "is-slide-mode", "is-moneybags-mode");
        playChoices.innerHTML = "";
        playFeedback.classList.add("hidden");
        playFeedback.classList.remove("correct", "wrong");
        lastPlayerPhase = phase;
        return;
      }

      playTimer.start(state.remaining_ms, roundDurationMs);

      if (state.round_seq !== renderedRoundSeq) {
        renderedRoundSeq = state.round_seq;
        localSelectedIdx = me.answered ? me.choice_index : -1;
        buttonShuffler.stop();
        isButtonShuffleActive = false;
        freezeController.stop();
        sandController.stop();
        ddosController.stop();
        bombController.stop();
        slideController.stop();
        clearBruteForceTimers();
        clearSpywarePick();
        clearRansomBanner();
        clearLockout();
        resetStickyState();
        localMoneybagsTaps = 0;
        localMoneybagsPoints = 0;
        awaitingSecondChance = false;
        playFeedback.classList.add("hidden");
        playFeedback.classList.remove("correct", "wrong");

        const rawChoices = rd.choices || [];
        const eff = me.active_effects || {};
        localWrongAttempts = new Set(Array.isArray(eff.wrong_attempts) ? eff.wrong_attempts : []);
        const isBlackout = !me.answered && Boolean(eff.blackout);
        const isNightVision = !me.answered && !isBlackout && Boolean(eff.night_vision);
        const isMoneybagsRound = Boolean(state.moneybags_round);
        const isSlideRound = Boolean(state.slide_round && !isMoneybagsRound);
        playChoices.classList.toggle("is-upside-down", !me.answered && Boolean(eff.upside_down));
        playChoices.classList.toggle("is-blackout", isBlackout);
        playChoices.classList.toggle("is-night-vision", isNightVision);
        playChoices.classList.toggle("is-slide-mode", isSlideRound && !me.answered);
        playChoices.classList.toggle("is-moneybags-mode", isMoneybagsRound && !me.answered);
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
            if (isSlideRound) {
              return `
                <button type="button" class="choice-btn opt-${colorIdx} is-slide-choice${extraCls}" data-choice="${canonicalIdx}" style="order: ${visualIdx}"${isDisabled ? " disabled" : ""}>
                  <span class="slide-track-fill" aria-hidden="true"></span>
                  <span class="slide-knob" aria-hidden="true">
                    <span class="choice-letter">${letter}</span>
                  </span>
                  <span class="choice-text">${escapeHTML(c)}</span>
                  <span class="slide-target-zone" aria-hidden="true">››</span>
                </button>`;
            }
            return `
              <button type="button" class="choice-btn opt-${colorIdx}${extraCls}" data-choice="${canonicalIdx}" style="order: ${visualIdx}"${isDisabled ? " disabled" : ""}>
                <span class="choice-letter">${letter}</span>
                <span class="choice-text">${escapeHTML(c)}</span>
              </button>`;
          })
          .join("");

        if (isSlideRound && !me.answered) {
          slideController.start();
        }

        if (!me.answered && eff.ransomware) {
          renderedRansomEncrypted = true;
          playChoices.classList.add("is-encrypted");
          if (playRansomText) {
            playRansomText.textContent = `🦠 Encrypted by ${eff.ransomware_from || "a rival"}!`;
          }
          if (btnPayRansom) {
            btnPayRansom.textContent = `💸 Pay ${eff.ransom_cost || 200} pts to Decrypt`;
            btnPayRansom.disabled = false;
          }
          if (playRansomBanner) {
            playRansomBanner.classList.remove("hidden");
          }
        }

        if (!me.answered && eff.frozen_screen) {
          playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
            btn.disabled = true;
          });
          const frozenRoundSeq = state.round_seq;
          freezeController.start(eff.frozen_shakes || 8, () => {
            if (
              renderedRoundSeq === frozenRoundSeq &&
              lastPlayerPhase === "PLAYING" &&
              localSelectedIdx < 0 &&
              !isLockoutActive &&
              !ddosController.isActive() &&
              !bombController.isExploded() &&
              !awaitingSecondChance
            ) {
              playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
                if (!btn.classList.contains("eliminated") && !btn.classList.contains("wrong-attempt")) {
                  btn.disabled = false;
                }
              });
            }
          });
        }

        if (!me.answered && eff.ddos) {
          playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
            btn.disabled = true;
          });
          const ddosRoundSeq = state.round_seq;
          ddosController.start(eff.ddos_popups || 4, () => {
            if (
              renderedRoundSeq === ddosRoundSeq &&
              lastPlayerPhase === "PLAYING" &&
              localSelectedIdx < 0 &&
              !isLockoutActive &&
              !freezeController.isActive() &&
              !bombController.isExploded() &&
              !awaitingSecondChance
            ) {
              playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
                if (!btn.classList.contains("eliminated") && !btn.classList.contains("wrong-attempt")) {
                  btn.disabled = false;
                }
              });
            }
          });
        }

        if (!me.answered && eff.brute_force && Array.isArray(eff.brute_force_order) && eff.brute_force_order.length > 0) {
          const elapsedMs = Math.max(0, roundDurationMs - (state.remaining_ms || 0));
          startBruteForce(eff.brute_force_order, eff.brute_force_ms || 3000, elapsedMs, state.round_seq);
        }

        if (!me.answered && (eff.lockout || eff.emp)) {
          const elapsedMs = Math.max(0, roundDurationMs - (state.remaining_ms || 0));
          const lockDurMs = eff.lockout_ms || (eff.lockout ? 4000 : 2500);
          const lockoutLeftMs = Math.max(0, lockDurMs - elapsedMs);
          if (lockoutLeftMs > 0) {
            startLockout(lockoutLeftMs + 80, state.round_seq, Boolean(eff.emp && !eff.lockout));
          }
        }

        if (!me.answered && eff.bomb) {
          const elapsedMs = Math.max(0, roundDurationMs - (state.remaining_ms || 0));
          const totalFuseMs = eff.bomb_ms || 6000;
          const bombLeftMs = Math.max(0, totalFuseMs - elapsedMs);
          const bombRoundSeq = state.round_seq;
          bombController.start(bombLeftMs, totalFuseMs, () => {
            if (renderedRoundSeq !== bombRoundSeq || lastPlayerPhase !== "PLAYING" || localSelectedIdx >= 0) {
              return;
            }
            buttonShuffler.stop();
            isButtonShuffleActive = false;
            freezeController.stop();
            sandController.stop();
            ddosController.stop();
            slideController.stop();
            clearBruteForceTimers();
            clearRansomBanner();
            clearLockout();
            resetStickyState();
            awaitingSecondChance = false;
            if (playFeedback) {
              playFeedback.classList.remove("hidden", "correct");
              playFeedback.classList.add("wrong");
              playFeedback.textContent = "💥 BOOM! The bomb destroyed your options!";
            }
          });
        }
      }

      if (me.answered) {
        applyLockState(me.choice_index, {
          correct: me.correct,
          multiplier: me.round_multiplier || 1,
          points: me.points,
          elapsed_sec: me.elapsed_sec,
          total_score: me.score,
          busted: Boolean(me.moneybags_busted),
        });
      } else if (localSelectedIdx >= 0) {
        applyLockState(localSelectedIdx, null);
      } else {
        const eff = me.active_effects || {};
        if (state.moneybags_round) {
          playChoices.classList.add("is-moneybags-mode");
          localMoneybagsTaps = Math.max(localMoneybagsTaps, me.moneybags_taps || 0);
          localMoneybagsPoints = Math.max(localMoneybagsPoints, me.points || 0);
          if (localMoneybagsTaps > 0) {
            playFeedback.classList.remove("hidden", "wrong");
            playFeedback.classList.add("correct");
            playFeedback.textContent = `💰 +${localMoneybagsPoints} pts (${localMoneybagsTaps} tap${localMoneybagsTaps === 1 ? "" : "s"}! Keep tapping — don't miss!)`;
          } else if (playFeedback.classList.contains("hidden")) {
            playFeedback.classList.remove("hidden", "correct", "wrong");
            playFeedback.textContent = `💰 Tap the right answer fast! +${state.moneybags_pts_per_tap || 50}/tap — wrong tap wipes!`;
          }
        }
        if (renderedRansomEncrypted && !eff.ransomware) {
          clearRansomBanner();
          const rawChoices = rd.choices || [];
          const displayOrder =
            Array.isArray(eff.display_order) && eff.display_order.length === rawChoices.length
              ? eff.display_order
              : rawChoices.map((_, i) => i);
          const hideLetters = Boolean(eff.hide_letters);
          const orderPosByCanonical = new Map();
          displayOrder.forEach((canonicalIdx, visualIdx) => {
            orderPosByCanonical.set(canonicalIdx, visualIdx);
          });
          playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
            const canonicalIdx = parseInt(btn.dataset.choice, 10);
            if (Number.isNaN(canonicalIdx)) return;
            const visualIdx = orderPosByCanonical.has(canonicalIdx)
              ? orderPosByCanonical.get(canonicalIdx)
              : canonicalIdx;
            const colorIdx = hideLetters ? visualIdx : canonicalIdx;
            btn.classList.remove("opt-0", "opt-1", "opt-2", "opt-3");
            btn.classList.add(`opt-${colorIdx}`);
            const letterEl = btn.querySelector(".choice-letter");
            if (letterEl) {
              letterEl.textContent = hideLetters ? "?" : LETTERS[canonicalIdx];
            }
            const textEl = btn.querySelector(".choice-text");
            if (textEl) {
              textEl.textContent = rawChoices[canonicalIdx] || "";
            }
            if (!isButtonShuffleActive) {
              btn.style.order = String(visualIdx);
            }
          });
          playFeedback.classList.remove("hidden", "correct", "wrong");
          playFeedback.textContent = `🔓 Decrypted! (-${eff.ransom_cost || 200} pts paid to ${eff.ransomware_from || "rival"})`;
        }
        if (me.active_effects && me.active_effects.quicksand) {
          sandController.start(state.remaining_ms, roundDurationMs);
        } else {
          sandController.stop();
        }
        applySpywarePick(me.active_effects);
        if (me.active_effects && me.active_effects.button_shuffle) {
          if (!isButtonShuffleActive) {
            isButtonShuffleActive = true;
            buttonShuffler.start(me.active_effects.button_shuffle_ms || 200);
          }
        } else {
          buttonShuffler.stop();
          isButtonShuffleActive = false;
        }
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

        cardBreakSong.textContent =
          rd.kind === "trivia"
            ? `Answer: ${rd.title || ""}${rd.artist ? " (" + rd.artist + ")" : ""}`
            : `${rd.title || ""}${rd.artist ? " — " + rd.artist : ""}`;
        renderCardNotesBanner(cardBreakNotes, me.card_notes);
        startCardBreakCountdown(state.auto_advance, state.auto_next_remaining_ms);

        if (me.pending_roll && !me.roll_resolved) {
          cardRollStage.classList.remove("hidden");
          cardPlayStage.classList.add("hidden");
          if (cardRollKicker) {
            cardRollKicker.textContent =
              state.card_roll_mode === "everyone" ? "Round Card Roll" : "Bottom 50% Bonus";
          }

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
        const subText = `${rd.artist || ""}${rd.year ? " (" + rd.year + ")" : ""}`;
        playRevealArtist.textContent = subText;
        playRevealArtist.classList.toggle("hidden", !subText);
        if (playRevealExplanation) {
          playRevealExplanation.textContent = rd.explanation || "";
          playRevealExplanation.classList.toggle("hidden", !rd.explanation);
        }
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
          if (msg.moneybags_active) {
            localMoneybagsTaps = Math.max(localMoneybagsTaps, msg.moneybags_taps || 0);
            localMoneybagsPoints = Math.max(localMoneybagsPoints, msg.points || 0);
            const multText = msg.multiplier && msg.multiplier !== 1 ? ` (${msg.multiplier}×)` : "";
            playFeedback.classList.remove("hidden", "wrong");
            playFeedback.classList.add("correct");
            playFeedback.textContent = `💰 +${localMoneybagsPoints} pts${multText} (${localMoneybagsTaps} tap${localMoneybagsTaps === 1 ? "" : "s"}! Keep tapping — don't miss!)`;
            hudScore.textContent = `${msg.total_score} pts`;
            const btn = playChoices.querySelector(`.choice-btn[data-choice="${msg.choice_index}"]`);
            if (btn) {
              const pop = document.createElement("span");
              pop.className = "moneybags-float-pop";
              pop.textContent = `+${msg.delta_points || 50}`;
              btn.appendChild(pop);
              setTimeout(() => pop.remove(), 500);
            }
          } else if (msg.retry_allowed) {
            localSelectedIdx = -1;
            resetStickyState();
            localWrongAttempts.add(msg.choice_index);
            playChoices.querySelectorAll(".choice-btn").forEach((btn) => {
              const cIdx = parseInt(btn.dataset.choice, 10);
              btn.classList.remove("selected", "dimmed", "wrong");
              if (cIdx === msg.choice_index) {
                btn.classList.add("wrong-attempt");
                btn.disabled = true;
                slideController.resetButton(btn);
              } else {
                const keepDisabled =
                  bombController.isExploded() ||
                  btn.classList.contains("eliminated") ||
                  btn.classList.contains("wrong-attempt");
                btn.disabled = keepDisabled;
              }
            });
            playFeedback.classList.remove("hidden", "correct");
            playFeedback.classList.add("wrong");
            playFeedback.textContent =
              msg.moneybags_taps > 0
                ? `🛟 Close call! Second Chance saved your +${msg.points} pts — keep tapping!`
                : "🛟 Missed! Second Chance active — pick another answer!";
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
    motionManager.requestPermission();
    sendJoin();
  });

  btnChangeName.addEventListener("click", () => {
    playHud.classList.add("hidden");
    showOnlyPlayerView(viewJoin);
    nicknameInput.focus();
  });

  function maybeUnlockPlayerAudio() {
    if (lastRenderedState && lastRenderedState.is_audio_host && !playerAudio.isUnlocked()) {
      playerAudio.unlock();
      if (!playerAudioReadySent) {
        playerAudioReadySent = true;
        client.send({ type: "AUDIO_READY" });
      }
    }
  }

  function submitChoiceButton(btn) {
    maybeUnlockPlayerAudio();
    if (isLockoutActive || freezeController.isActive() || ddosController.isActive() || bombController.isExploded() || awaitingSecondChance || !btn || btn.disabled || localSelectedIdx >= 0) return;
    const idx = parseInt(btn.dataset.choice, 10);
    if (Number.isNaN(idx)) return;
    triggerChoiceHaptic();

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
        if (slideController.isActive()) {
          slideController.resetButton(btn);
          playFeedback.classList.remove("hidden", "correct", "wrong");
          playFeedback.textContent = `👆 Sticky! Slide ${remaining} more time${remaining === 1 ? "" : "s"} to lock in`;
        } else {
          playFeedback.classList.remove("hidden", "correct", "wrong");
          playFeedback.textContent = `👆 Sticky! Tap ${remaining} more time${remaining === 1 ? "" : "s"} to lock in`;
        }
        return;
      }
      resetStickyState();
    }

    const isMoneybagsRound = Boolean(lastRenderedState && lastRenderedState.moneybags_round);
    if (isMoneybagsRound) {
      btn.classList.remove("is-moneybags-pop");
      void btn.offsetWidth;
      btn.classList.add("is-moneybags-pop");
      client.send({
        type: "SUBMIT_ANSWER",
        round: currentRound,
        choice_index: idx,
      });
      return;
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
    const isMoneybagsRound = Boolean(lastRenderedState && lastRenderedState.moneybags_round);
    if ((!isButtonShuffleActive && !isMoneybagsRound) || slideController.isActive()) return;
    if (typeof e.button === "number" && e.button !== 0) return;
    const btn = e.target.closest("[data-choice]");
    if (!btn || btn.disabled || localSelectedIdx >= 0 || isLockoutActive || freezeController.isActive() || ddosController.isActive() || bombController.isExploded() || awaitingSecondChance) return;
    e.preventDefault();
    suppressNextClick = true;
    if (suppressClickTimer !== null) {
      clearTimeout(suppressClickTimer);
    }
    suppressClickTimer = setTimeout(() => {
      suppressNextClick = false;
      suppressClickTimer = null;
    }, 400);
    submitChoiceButton(btn);
  });

  playChoices.addEventListener("click", (e) => {
    if (slideController.isActive()) return;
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

  if (btnPayRansom) {
    btnPayRansom.addEventListener("click", () => {
      maybeUnlockPlayerAudio();
      if (btnPayRansom.disabled || !renderedRansomEncrypted || localSelectedIdx >= 0 || bombController.isExploded()) return;
      btnPayRansom.disabled = true;
      client.send({ type: "PAY_RANSOM", round: currentRound });
    });
  }

  if (btnPlayAudioUnlock) {
    btnPlayAudioUnlock.addEventListener("click", () => {
      playerAudioReadySent = true;
      client.send({ type: "AUDIO_READY" });
      if (playerAudio.hasActiveUrl()) {
        playerAudio.replayCurrent();
        return;
      }
      if (
        lastRenderedState &&
        lastRenderedState.is_audio_host &&
        lastRenderedState.phase === "PLAYING" &&
        lastRenderedState.round_data &&
        lastRenderedState.round_data.audio_url
      ) {
        const rd = lastRenderedState.round_data;
        const roundDurationMs = lastRenderedState.round_duration_ms || ROUND_DURATION_MS;
        const elapsedSec = lastRenderedState.audio_pending
          ? 0
          : Math.max(0, (roundDurationMs - (lastRenderedState.remaining_ms || 0)) / 1000);
        lastPlayerAudioRoundSeq = lastRenderedState.round_seq;
        playerAudio.play(rd.audio_url, lastRenderedState.round_seq, elapsedSec > 0.75 ? elapsedSec : 0);
        return;
      }
      playerAudio.unlock();
      btnPlayAudioUnlock.classList.add("hidden");
      if (playAudioStatus) {
        playAudioStatus.textContent = "Music Host · Ready";
      }
    });
  }

  if (btnPlayMute) {
    btnPlayMute.addEventListener("click", () => {
      const nextMuted = !playerAudio.isMuted();
      playerAudio.setMuted(nextMuted);
      btnPlayMute.textContent = nextMuted ? "Sound: Muted" : "Sound: On";
    });
  }
})();
