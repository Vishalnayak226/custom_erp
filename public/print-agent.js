/*
 * Print agent client (Stage 31.1) - silent, one-click printing to a named OS printer
 * through PrintBridge, which speaks the QZ Tray protocol.
 *
 * Why this file exists rather than the vendored qz-tray.js: that library is
 * ~150KB and carries its own promise shim, its own SHA-256, and remote-host
 * ("qz.surf") relay logic this deployment does not use. CLAUDE.md's first
 * principle is no new JS dependency where plain code will do, and the part we
 * actually need is a WebSocket, a hash and a signature.
 *
 * THE ONE THING THAT MUST NOT DRIFT
 * --------------------------------
 * QZ Tray verifies every privileged call like this (qz/auth/Certificate.java):
 *
 *     verifier.update(StringUtils.getBytesUtf8(DigestUtils.sha256Hex(data)));
 *     verifier.verify(Base64.decodeBase64(signature));      // SHA512withRSA
 *
 * where `data` is (qz/ws/PrintSocketClient.java):
 *
 *     new JSONObject(message, new String[] {"call", "params", "timestamp"}).toString()
 *
 * So the signed bytes are the UTF-8 bytes of the LOWERCASE HEX SHA-256 of the
 * JSON {"call":..,"params":..,"timestamp":..} - in that key order. We build
 * that string byte-for-byte the way the official client does, hash it here,
 * and the server signs the hex digest (engines/print_agent.go). Reordering those
 * three keys, or signing the raw digest bytes instead of the hex string,
 * produces a signature the tray rejects with no useful error - it just falls
 * back to prompting the operator on every single label.
 */
(function (global) {
  'use strict';

  // Verified against qz-tray.js `port: { secure: [...], insecure: [...] }`.
  var SECURE_PORTS = [8181, 8282, 8383, 8484];
  var INSECURE_PORTS = [8182, 8283, 8384, 8485];

  // localhost.qz.io is a public DNS name that resolves to 127.0.0.1, which is
  // how QZ ships a *valid* TLS certificate for a loopback connection - a
  // self-signed cert for "localhost" would make the browser refuse the socket
  // from an https:// page.
  var SECURE_HOST = 'localhost.qz.io';
  // 203.2: the agent listens on 127.0.0.1 only; naming it skips a ::1 try.
  var INSECURE_HOST = '127.0.0.1';

  var CONNECT_TIMEOUT_MS = 2000;
  // 203.1: after a page's sockets have failed a few times (PrintBridge down,
  // a wake, the install wait) the browser holds each new try back by up to
  // ~5 s before it starts. A 2 s cut-off then drops the try - another failure
  // - and in Edge a connect kept failing with PrintBridge running. The plain
  // loopback socket is refused at once when nothing listens, so its only slow
  // case is that hold: it gets long enough to outlast it.
  var FIRST_TRY_TIMEOUT_MS = 6000;
  var CALL_TIMEOUT_MS = 30000;

  // Mirrors qz-tray.js `_qz.printing.defaultConfig`. Sent in full rather than
  // as a partial object because the tray reads these keys directly; omitting
  // one makes it fall back to a driver default that differs per machine,
  // which is exactly the inconsistency this feature exists to remove.
  var DEFAULT_OPTIONS = {
    bounds: null, colorType: 'color', copies: 1, density: 0, duplex: false,
    fallbackDensity: null, interpolation: 'bicubic', jobName: null, legacy: false,
    margins: 0, orientation: null, paperThickness: null, printerTray: null,
    rasterize: false, rotation: 0, scaleContent: true, size: null, units: 'in',
    forceRaw: false, encoding: null, spool: null
  };

  /* ---------------------------------------------------------------- SHA-256
   * crypto.subtle is only exposed in a secure context. A packing bench on
   * http://192.168.x.x - the normal way this app is reached on a shop LAN -
   * has no crypto.subtle at all, so a pure-JS fallback is not optional here.
   */
  var K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2
  ]);

  function utf8Bytes(str) {
    if (typeof TextEncoder !== 'undefined') return new TextEncoder().encode(str);
    var out = [], i, c;
    for (i = 0; i < str.length; i++) {
      c = str.charCodeAt(i);
      if (c < 0x80) out.push(c);
      else if (c < 0x800) out.push(0xc0 | (c >> 6), 0x80 | (c & 63));
      else if (c < 0xd800 || c >= 0xe000) out.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
      else {
        i++;
        c = 0x10000 + (((c & 0x3ff) << 10) | (str.charCodeAt(i) & 0x3ff));
        out.push(0xf0 | (c >> 18), 0x80 | ((c >> 12) & 63), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
      }
    }
    return new Uint8Array(out);
  }

  function sha256HexSync(str) {
    var msg = utf8Bytes(str);
    var bitLen = msg.length * 8;
    // Pad to a multiple of 64 bytes: 0x80, zeros, then a 64-bit big-endian length.
    var withPad = new Uint8Array((((msg.length + 8) >> 6) + 1) << 6);
    withPad.set(msg);
    withPad[msg.length] = 0x80;
    var dv = new DataView(withPad.buffer);
    dv.setUint32(withPad.length - 4, bitLen >>> 0, false);
    dv.setUint32(withPad.length - 8, Math.floor(bitLen / 0x100000000), false);

    var H = new Uint32Array([
      0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19
    ]);
    var w = new Uint32Array(64);

    for (var off = 0; off < withPad.length; off += 64) {
      var i;
      for (i = 0; i < 16; i++) w[i] = dv.getUint32(off + i * 4, false);
      for (i = 16; i < 64; i++) {
        var g0 = w[i - 15], g1 = w[i - 2];
        var s0 = ((g0 >>> 7) | (g0 << 25)) ^ ((g0 >>> 18) | (g0 << 14)) ^ (g0 >>> 3);
        var s1 = ((g1 >>> 17) | (g1 << 15)) ^ ((g1 >>> 19) | (g1 << 13)) ^ (g1 >>> 10);
        w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0;
      }
      var a = H[0], b = H[1], c = H[2], d = H[3], e = H[4], f = H[5], g = H[6], h = H[7];
      for (i = 0; i < 64; i++) {
        var S1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
        var ch = (e & f) ^ (~e & g);
        var t1 = (h + S1 + ch + K[i] + w[i]) >>> 0;
        var S0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
        var maj = (a & b) ^ (a & c) ^ (b & c);
        var t2 = (S0 + maj) >>> 0;
        h = g; g = f; f = e; e = (d + t1) >>> 0;
        d = c; c = b; b = a; a = (t1 + t2) >>> 0;
      }
      H[0] = (H[0] + a) >>> 0; H[1] = (H[1] + b) >>> 0; H[2] = (H[2] + c) >>> 0; H[3] = (H[3] + d) >>> 0;
      H[4] = (H[4] + e) >>> 0; H[5] = (H[5] + f) >>> 0; H[6] = (H[6] + g) >>> 0; H[7] = (H[7] + h) >>> 0;
    }

    var hex = '';
    for (var j = 0; j < 8; j++) hex += ('00000000' + H[j].toString(16)).slice(-8);
    return hex;
  }

  function sha256Hex(str) {
    if (global.crypto && global.crypto.subtle && global.crypto.subtle.digest) {
      return global.crypto.subtle.digest('SHA-256', utf8Bytes(str)).then(function (buf) {
        var bytes = new Uint8Array(buf), hex = '';
        for (var i = 0; i < bytes.length; i++) hex += ('0' + bytes[i].toString(16)).slice(-2);
        return hex;
      }).catch(function () {
        return sha256HexSync(str);
      });
    }
    return Promise.resolve(sha256HexSync(str));
  }

  /* ------------------------------------------------------------- connection */

  var socket = null;
  var connecting = null;
  var pending = {};          // uid -> {resolve, reject, timer}
  var certificatePEM = null;
  var trayVersion = null;

  function newUID() {
    // Same 6-char base36 shape qz-tray.js uses; only needs to be unique
    // among this page's in-flight calls.
    return (Math.random().toString(36) + '000000').slice(2, 8);
  }

  function candidates() {
    var secure = SECURE_PORTS.map(function (p) { return 'wss://' + SECURE_HOST + ':' + p; });
    var insecure = INSECURE_PORTS.map(function (p) { return 'ws://' + INSECURE_HOST + ':' + p; });

    // Every page tries the plain socket first: it skips a TLS handshake and a
    // DNS lookup of localhost.qz.io, the difference between a print starting
    // at once and after ~2s. 203.2: an https:// page may open ws:// to
    // 127.0.0.1 too - browsers treat loopback as secure, so it is not mixed
    // content - and that is what lets PrintBridge install with no certificate
    // question. A browser that refuses it fails that try at once and the
    // secure socket is tried next, as before.
    var list = insecure.concat(secure);
    // 212.1: the address that answered last time goes first.
    var last = lastUrl();
    return list.indexOf(last) > 0 ? [last].concat(list.filter(function (u) { return u !== last; })) : list;
  }
  var URL_KEY = 'erp_printbridge_url';
  function lastUrl(v) { try { if (v) localStorage.setItem(URL_KEY, v); return localStorage.getItem(URL_KEY) || ''; } catch (e) { return ''; } }

  function openSocket(url, ms) {
    return new Promise(function (resolve, reject) {
      var ws;
      try { ws = new WebSocket(url); } catch (e) { reject(e); return; }
      var settled = false;
      var timer = setTimeout(function () {
        if (settled) return;
        settled = true;
        try { ws.close(); } catch (e) { /* already gone */ }
        reject(new Error('timeout'));
      }, ms || CONNECT_TIMEOUT_MS);

      ws.onopen = function () {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        ws.pbUrl = url; // ws.url adds a trailing slash
        resolve(ws);
      };
      ws.onerror = function () {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        reject(new Error('unreachable'));
      };
    });
  }

  /* 258.5: QZ Tray, the print program of a marketplace panel such as Myntra,
   * uses the same ports. Whichever starts second takes the next port, so the
   * first socket that opens may be QZ Tray's. getVersion with details tells
   * them apart: PrintBridge answers its protocol version as text, QZ Tray 2.1
   * and later its product details as an object. A socket that is not
   * PrintBridge is closed before the certificate is sent, since a certificate
   * raises QZ Tray's "connect" prompt, and the next port is tried. The
   * version answered is the handshake's getVersion. */
  var IDENTIFY_TIMEOUT_MS = 5000;
  function openAgent(url, ms) {
    return openSocket(url, ms).then(function (ws) {
      return new Promise(function (resolve, reject) {
        var uid = newUID(), settled = false;
        function done(err, version) {
          if (settled) return;
          settled = true;
          clearTimeout(timer);
          ws.onmessage = null;
          ws.onclose = null;
          if (!err) { ws.pbVersion = version; resolve(ws); return; }
          try { ws.close(); } catch (e) { /* already gone */ }
          if (err.notPrintBridge) {
            try { if (localStorage.getItem(URL_KEY) === url) localStorage.removeItem(URL_KEY); } catch (e) { /* no storage */ }
          }
          reject(err);
        }
        var timer = setTimeout(function () { done(new Error('no answer')); }, IDENTIFY_TIMEOUT_MS);
        ws.onmessage = function (evt) {
          var msg;
          try { msg = JSON.parse(evt.data); } catch (e) { return; }
          if (!msg || msg.uid !== uid) return;
          if (typeof msg.result === 'string') { done(null, msg.result); return; }
          var err = new Error('another print program answers on ' + url);
          err.notPrintBridge = true;
          done(err);
        };
        ws.onclose = function () { done(new Error('closed')); };
        try {
          ws.send(JSON.stringify({ call: 'getVersion', params: { details: true }, timestamp: Date.now(), uid: uid }));
        } catch (e) { done(e); }
      });
    });
  }

  function attachHandlers(ws) {
    ws.onmessage = function (evt) {
      var msg;
      try { msg = JSON.parse(evt.data); } catch (e) { return; }
      if (!msg.uid) return;                       // stream/event callback, unused here
      var entry = pending[msg.uid];
      if (!entry) return;
      delete pending[msg.uid];
      clearTimeout(entry.timer);
      if (msg.error) entry.reject(new Error(msg.error));
      else entry.resolve(msg.result);
    };
    ws.onclose = function () {
      socket = null;
      // 203.3: the agent stops to reinstall itself; the window starts now.
      if (lastUpdate && lastUpdate.status === 'updating') updating(true);
      Object.keys(pending).forEach(function (uid) {
        clearTimeout(pending[uid].timer);
        pending[uid].reject(new Error('PrintBridge connection closed.'));
        delete pending[uid];
      });
    };
    ws.onerror = function () { /* surfaced through onclose / call timeouts */ };
  }

  // Calls that the tray accepts unsigned. Mirrors qz-tray.js
  // `_qz.security.needsSigned`, which excludes getVersion and a handful of
  // teardown calls that never raise a dialog.
  var UNSIGNED_CALLS = {
    'getVersion': true, 'printers.getStatus': true, 'printers.stopListening': true,
    'usb.isClaimed': true, 'usb.closeStream': true, 'usb.releaseDevice': true,
    'hid.stopListening': true, 'hid.isClaimed': true, 'hid.closeStream': true,
    'hid.releaseDevice': true, 'file.stopListening': true
  };

  function fetchSignature(toSign) {
    return sha256Hex(toSign).then(function (hashHex) {
      // Only the 64-char digest leaves the browser - never the payload. A
      // 5MB marketplace label PDF is hashed locally and never re-uploaded
      // just to be signed.
      return apiFetch('/api/v1/print/agent/sign', {
        method: 'POST',
        body: JSON.stringify({ request: hashHex })
      });
    }).then(function (res) {
      if (!res || !res.ok) throw new Error('Could not sign the print request.');
      return res.json();
    });
  }

  function send(call, params) {
    if (!socket || socket.readyState !== 1) {
      return Promise.reject(new Error('PrintBridge is not connected.'));
    }

    var msg = {
      call: call,
      params: params === undefined ? null : params,
      timestamp: Date.now()
    };

    var prepared;
    if (UNSIGNED_CALLS[call]) {
      prepared = Promise.resolve(msg);
    } else {
      // Build the signed string from exactly these three keys, in exactly
      // this order - see the header comment.
      var toSign = JSON.stringify({ call: msg.call, params: msg.params, timestamp: msg.timestamp });
      prepared = fetchSignature(toSign).then(function (signed) {
        msg.signature = signed.signature;
        msg.signAlgorithm = signed.algorithm;
        return msg;
      });
    }

    return prepared.then(function (finalMsg) {
      return dispatch(finalMsg);
    });
  }

  function dispatch(msg) {
    return new Promise(function (resolve, reject) {
      msg.uid = newUID();
      // The tray records which monitor asked, so any dialog it does raise
      // appears on the operator's screen rather than on monitor 1.
      msg.position = {
        x: typeof screen !== 'undefined' ? ((screen.availWidth || screen.width) / 2) : 0,
        y: typeof screen !== 'undefined' ? ((screen.availHeight || screen.height) / 2) : 0
      };
      pending[msg.uid] = {
        resolve: resolve,
        reject: reject,
        timer: setTimeout(function () {
          delete pending[msg.uid];
          reject(new Error('PrintBridge did not respond in time.'));
        }, CALL_TIMEOUT_MS)
      };
      try {
        socket.send(JSON.stringify(msg));
      } catch (e) {
        clearTimeout(pending[msg.uid].timer);
        delete pending[msg.uid];
        reject(e);
      }
    });
  }

  function sendCertificate() {
    return new Promise(function (resolve, reject) {
      var msg = { certificate: certificatePEM, timestamp: Date.now() };
      msg.uid = newUID();
      pending[msg.uid] = {
        resolve: resolve,
        reject: reject,
        timer: setTimeout(function () {
          delete pending[msg.uid];
          // The tray acknowledges the certificate; if it never does, the
          // handshake is still usable but every call will prompt.
          resolve(null);
        }, CALL_TIMEOUT_MS)
      };
      socket.send(JSON.stringify(msg));
    });
  }

  function loadCertificate() {
    if (certificatePEM) return Promise.resolve(certificatePEM);
    return apiFetch('/api/v1/print/agent/certificate').then(function (res) {
      if (!res || !res.ok) throw new Error('Could not load the print certificate.');
      return res.json();
    }).then(function (data) {
      certificatePEM = data.certificate;
      return certificatePEM;
    });
  }

  // 212.1: `until` (a time) ends the round early - a browser holding tries
  // back made the eight of them take up to 20 s.
  function openAny(until) {
    return candidates().reduce(function (chain, url, i) {
      return chain.catch(function (err) {
        var left = until ? until - Date.now() : Infinity;
        if (left <= 0) throw err;
        return openAgent(url, Math.min(i === 0 ? FIRST_TRY_TIMEOUT_MS : CONNECT_TIMEOUT_MS, left));
      });
    }, Promise.reject(new Error('start')));
  }

  /* 212.1: wait for a PrintBridge that was just woken or is reinstalling -
   * one socket a second to the address that answered last time, never past
   * `until`. Full rounds here (24 tries) are what made "did not print" take
   * up to a minute. */
  function waitUp(until) {
    var url = lastUrl() || candidates()[0];
    function poll() {
      var left = until - Date.now();
      if (left <= 0) return Promise.reject(new Error('not answering'));
      return openAgent(url, left).catch(function (err) {
        if (until - Date.now() <= 1000) throw err;
        return later(1000).then(poll);
      });
    }
    return later(1000).then(poll);
  }

  /* 203.1: is PrintBridge answering? One try - the plain socket, or with
   * secure the first secure one, for a browser that refuses the plain one -
   * left to finish. A page waiting for PrintBridge (the install box) asks this
   * every few seconds instead of connect(), whose eight tries a round are what
   * make the browser start holding tries back. */
  function listening(secure) {
    var urls = secure
      ? SECURE_PORTS.map(function (p) { return 'wss://' + SECURE_HOST + ':' + p; })
      : INSECURE_PORTS.map(function (p) { return 'ws://' + INSECURE_HOST + ':' + p; });
    // 258.5: a port QZ Tray holds answers but is not PrintBridge, which is
    // then on a later port. Only that case tries the next one.
    function from(i) {
      return openAgent(urls[i], FIRST_TRY_TIMEOUT_MS).then(function (ws) {
        try { ws.close(); } catch (e) { /* already gone */ }
        return true;
      }, function (err) {
        return err && err.notPrintBridge && i + 1 < urls.length ? from(i + 1) : false;
      });
    }
    return from(0);
  }
  function later(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }

  /* Stage 137.5: PrintBridge wakes with the ERP. Its installer (and each
   * start) registers a printbridge: link. On a PC that has had PrintBridge,
   * a page that finds it not answering opens that link inside a click - the
   * sign-in, the first click after a reload, or Print - so a Quit from the
   * tray or a crash is undone. Never on a PC that has not had it (Windows
   * would only ask which app opens the link), and three wakes with no answer
   * stop the waking, for a PC where it was removed. */
  var SEEN = 'erp_printbridge_seen', wokeAt = 0, firstClick = true, failedAt = 0;
  function seen(v) { try { if (v) localStorage.setItem(SEEN, v); return parseInt(localStorage.getItem(SEEN), 10) || 0; } catch (e) { return 0; } }

  /* 203.3: PrintBridge replaces itself. Once per page load, a few seconds
   * after it connects, the page asks it to look for a newer signed release on
   * this site (/downloads/printbridge-update.json); the agent checks at most
   * every 10 minutes however many tabs ask. While it reinstalls (a few
   * seconds) every tab leaves it alone - waking it then would start the old
   * program mid-copy - and a print waits for the new one. An agent before
   * 0.3.0 refuses the call; the Print Setup panel offers it the download. */
  var UPDATING = 'erp_printbridge_updating', updateAsked = false, lastUpdate = null;
  function updating(v) {
    try {
      if (v) localStorage.setItem(UPDATING, String(Date.now()));
      return Date.now() - (parseInt(localStorage.getItem(UPDATING), 10) || 0) < 120000;
    } catch (e) { return false; }
  }
  function askUpdate() {
    if (updateAsked) return;
    updateAsked = true;
    setTimeout(function () {
      if (!socket || socket.readyState !== 1) return;
      send('printbridge.update', null).then(function (r) {
        lastUpdate = r || null;
        if (r && r.status === 'updating') updating(true);
      }, function () { /* an agent before 0.3.0 */ });
    }, 5000);
  }

  /* 441.2: a connect within 5 s of a click (Print, opening Sticker Printing)
   * always wakes it - the cap is for the passive first click. A browser opens
   * the link only inside a click anyway, and one with no printbridge: handler
   * ignores it. */
  var clickedAt = 0;
  global.addEventListener('pointerdown', function () { clickedAt = Date.now(); }, true);
  global.addEventListener('keydown', function (e) { if (e.key === 'Enter' || e.key === ' ') clickedAt = Date.now(); }, true);
  function wake() {
    var n = seen();
    var asked = Date.now() - clickedAt < 5000;
    if (!n || (n > 3 && !asked) || Date.now() - wokeAt < 30000 || updating()) return false;
    wokeAt = Date.now();
    seen(String(n + 1));
    var f = document.createElement('iframe');
    f.hidden = true;
    f.src = 'printbridge://wake';
    document.body.appendChild(f);
    setTimeout(function () { f.remove(); }, 5000);
    return true;
  }
  global.addEventListener('pointerdown', function () {
    if (!firstClick || socket) return;
    firstClick = false;
    if (seen()) openAny().then(function (ws) { ws.close(); }, wake);
  }, true);

  function connect() {
    if (socket && socket.readyState === 1) return Promise.resolve(true);
    if (connecting) return connecting;

    connecting = loadCertificate().then(function () {
      // 212.1: soon after a failed connect the browser is holding tries back,
      // so one try to the address that answered last time stands for the
      // round; otherwise a round, cut off at 6 s.
      var last = lastUrl();
      var first = last && Date.now() - failedAt < 120000
        ? openAgent(last, FIRST_TRY_TIMEOUT_MS)
        : openAny(Date.now() + FIRST_TRY_TIMEOUT_MS);
      return first.catch(function (err) {
        // Reinstalling: up to 25 s. Woken now or a moment ago: until 10 s
        // after that wake - the first click after a Quit from the tray wakes
        // it (above), so a Print that click makes lands here; a started
        // PrintBridge answers in about a second. Otherwise PrintBridge is not
        // coming - say so now.
        if (updating()) return waitUp(Date.now() + 25000);
        if (wake() || Date.now() - wokeAt < 10000) return waitUp(wokeAt + 10000);
        throw err;
      });
    }).then(function (ws) {
      socket = ws;
      seen('1');
      lastUrl(ws.pbUrl);
      attachHandlers(ws);
      // Handshake order matters and matches the official client: an
      // unsigned getVersion first (openAgent asked it), then the certificate.
      return ws.pbVersion;
    }).then(function (version) {
      trayVersion = version;
      return sendCertificate();
    }).then(function () {
      connecting = null;
      askUpdate();
      return true;
    }).catch(function (err) {
      connecting = null;
      failedAt = Date.now();
      if (socket) { try { socket.close(); } catch (e) { /* noop */ } socket = null; }
      throw new Error('PrintBridge is not running or not reachable on this computer.');
    });

    return connecting;
  }

  function disconnect() {
    if (socket) { try { socket.close(); } catch (e) { /* noop */ } }
    socket = null;
  }

  /* ------------------------------------------------------------------- API */

  function listOSPrinters() {
    return connect().then(function () { return send('printers.find', { query: undefined }); });
  }

  function getDefaultPrinter() {
    return connect().then(function () { return send('printers.getDefault', null); });
  }

  /**
   * Sends an already-built data array to a named OS printer.
   * @param printerName exact OS name, as printers.find reports it
   * @param items       print agent data items (see engines/print_agent_payload.go)
   * @param copies      passed through as the driver's copy count
   */
  function printItems(printerName, items, copies) {
    if (!printerName) return Promise.reject(new Error('No printer selected.'));
    var options = Object.assign({}, DEFAULT_OPTIONS, { copies: copies > 0 ? copies : 1 });
    return connect().then(function () {
      return send('print', {
        printer: { name: printerName },
        options: options,
        data: items
      });
    });
  }

  global.PrintAgent = {
    connect: connect,
    disconnect: disconnect,
    isConnected: function () { return !!socket && socket.readyState === 1; },
    listening: listening,
    version: function () { return trayVersion; },
    listOSPrinters: listOSPrinters,
    getDefaultPrinter: getDefaultPrinter,
    // Stage 98.4: the computer's name, which keeps its printer choices.
    hostname: function () { return connect().then(function () { return send('networking.hostname', null); }); },
    // Stage 137.4: PrintBridge's own release; an agent before 0.2.0 refuses the call.
    agentVersion: function () { return connect().then(function () { return send('printbridge.version', null); }); },
    // 203.3: what the last update check found ({current, latest, status}), or null.
    updateStatus: function () { return lastUpdate; },
    printItems: printItems,
    // Exposed for the self-test in the Configure Printers screen, which
    // proves the signing chain end-to-end before an operator relies on it.
    _sha256Hex: sha256Hex
  };
})(window);
