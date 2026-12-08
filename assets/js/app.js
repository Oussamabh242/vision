// Vision app shell: command palette, theme, toasts, shared helpers.
(function () {
  'use strict';

  // ---------- toasts ----------
  function toast(message, kind) {
    var box = document.getElementById('toasts');
    if (!box || !message) return;
    var el = document.createElement('div');
    var tone = { success: 'alert-success', error: 'alert-error', info: 'alert-info', warning: 'alert-warning' }[kind] || 'alert-info';
    el.className = 'alert alert-soft ' + tone + ' text-sm shadow-xl max-w-sm';
    el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    var span = document.createElement('span');
    span.textContent = message;
    el.appendChild(span);
    box.appendChild(el);
    setTimeout(function () {
      el.style.transition = 'opacity .3s';
      el.style.opacity = '0';
      setTimeout(function () { el.remove(); }, 300);
    }, kind === 'error' ? 6000 : 3000);
  }

  // Shared fetch helper for form-encoded POSTs. Shows the server's
  // HX-Trigger toast when present.
  async function post(url, data) {
    var body = new URLSearchParams();
    Object.keys(data || {}).forEach(function (k) {
      var v = data[k];
      if (Array.isArray(v)) v.forEach(function (x) { body.append(k, x == null ? '' : x); });
      else if (v != null) body.append(k, v);
    });
    var res = await fetch(url, { method: 'POST', body: body, headers: { 'Content-Type': 'application/x-www-form-urlencoded' } });
    var trig = res.headers.get('HX-Trigger');
    if (trig) {
      try {
        var t = JSON.parse(trig);
        if (t.toast) toast(t.toast.message, t.toast.kind);
      } catch (e) { /* ignore */ }
    }
    return res;
  }

  async function postJSON(url, data) {
    var res = await post(url, data);
    var out;
    try { out = await res.json(); } catch (e) { out = { error: 'Unexpected response (' + res.status + ')' }; }
    if (!res.ok && !out.error) out.error = 'Request failed (' + res.status + ')';
    return out;
  }

  function copy(text, label) {
    navigator.clipboard.writeText(text).then(function () { toast((label || 'Copied') + ' to clipboard', 'success'); });
  }

  function download(name, text, type) {
    var blob = new Blob([text], { type: type || 'text/plain' });
    var a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = name;
    document.body.appendChild(a);
    a.click();
    setTimeout(function () { URL.revokeObjectURL(a.href); a.remove(); }, 0);
  }

  window.Vision = { toast: toast, post: post, postJSON: postJSON, copy: copy, download: download };

  document.addEventListener('toast', function (e) {
    if (e.detail) toast(e.detail.message, e.detail.kind);
  });
  document.addEventListener('htmx:responseError', function (e) {
    var xhr = e.detail.xhr;
    if (xhr && xhr.getResponseHeader('HX-Trigger')) return; // server already toasted
    toast((xhr && xhr.responseText) || 'Request failed', 'error');
  });
  document.addEventListener('htmx:sendError', function () { toast('Vision server is not reachable', 'error'); });

  // ---------- fuzzy match for the palette ----------
  function score(item, q) {
    if (!q) return 1;
    var hay = (item.label + ' ' + (item.hint || '')).toLowerCase();
    var label = item.label.toLowerCase();
    if (label === q) return 1000;
    if (label.indexOf(q) === 0) return 500 - label.length;
    var idx = hay.indexOf(q);
    if (idx >= 0) return 300 - idx;
    // subsequence
    var i = 0, s = 0, last = -1;
    for (var j = 0; j < hay.length && i < q.length; j++) {
      if (hay[j] === q[i]) { s += last === j - 1 ? 3 : 1; last = j; i++; }
    }
    return i === q.length ? s : -1;
  }

  document.addEventListener('alpine:init', function () {
    var Alpine = window.Alpine;

    Alpine.data('shell', function () {
      return {
        palette: { open: false, q: '', idx: 0, items: [] },
        init: function () {
          try { this.palette.items = JSON.parse(this.$el.dataset.palette || '[]'); } catch (e) { this.palette.items = []; }
        },
        openPalette: function () {
          this.palette.open = true;
          this.palette.q = '';
          this.palette.idx = 0;
          var self = this;
          this.$nextTick(function () { self.$refs.paletteInput && self.$refs.paletteInput.focus(); });
        },
        closePalette: function () { this.palette.open = false; },
        results: function () {
          var q = this.palette.q.trim().toLowerCase();
          var scored = [];
          this.palette.items.forEach(function (it) {
            var s = score(it, q);
            if (s >= 0) scored.push([s, it]);
          });
          if (q) scored.sort(function (a, b) { return b[0] - a[0]; });
          return scored.slice(0, 40).map(function (x) { return x[1]; });
        },
        move: function (d) {
          var n = this.results().length;
          if (!n) return;
          this.palette.idx = (this.palette.idx + d + n) % n;
        },
        go: function () {
          var it = this.results()[this.palette.idx];
          if (it) window.location.href = it.url;
        },
        toggleTheme: function () {
          var cur = document.documentElement.getAttribute('data-theme');
          var next = cur === 'vision-light' ? 'vision' : 'vision-light';
          document.documentElement.setAttribute('data-theme', next);
          try { localStorage.setItem('vision-theme', next); } catch (e) { /* private mode */ }
          document.dispatchEvent(new CustomEvent('vision:theme'));
        },
        onKey: function (e) {
          var tag = (e.target && e.target.tagName) || '';
          var typing = tag === 'INPUT' || tag === 'TEXTAREA' || (e.target && e.target.isContentEditable) ||
            (e.target && e.target.closest && e.target.closest('.CodeMirror'));
          if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
            e.preventDefault();
            this.palette.open ? this.closePalette() : this.openPalette();
          } else if (e.key === '/' && !typing) {
            var s = document.getElementById('table-search');
            if (s) { e.preventDefault(); s.focus(); }
          }
        },
      };
    });

    // Connection form: fill fields from a pasted postgres:// URL.
    Alpine.data('connForm', function (engine) {
      return {
        engine: engine || 'postgresql',
        parseURL: function (raw) {
          var v = (raw || '').trim();
          if (!/^postgres(ql)?:\/\//i.test(v)) return;
          try {
            var u = new URL(v.replace(/^postgres(ql)?:/i, 'http:'));
            var r = this.$refs;
            r.host.value = decodeURIComponent(u.hostname);
            r.port.value = u.port || '5432';
            r.user.value = decodeURIComponent(u.username);
            if (u.password) r.password.value = decodeURIComponent(u.password);
            r.dbname.value = decodeURIComponent(u.pathname.replace(/^\//, ''));
            var ssl = u.searchParams.get('sslmode');
            if (ssl) r.ssl.value = ssl;
            if (!r.name.value) r.name.value = r.dbname.value + ' @ ' + r.host.value;
          } catch (e) { /* not a URL yet */ }
        },
      };
    });
  });
})();
