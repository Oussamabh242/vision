// SQL workbench: CodeMirror editor, run/explain, AI helpers, result views.
(function () {
  'use strict';

  var editor = null; // CodeMirror instance, shared with resultView

  function draftKey(slug) { return 'vision-draft:' + slug; }

  // Statement classification mirrors the server's (sqlguard) closely enough
  // for the read/write pill; the server makes the real decision.
  function classify(sql) {
    var s = sql.replace(/--[^\n]*/g, ' ').replace(/\/\*[\s\S]*?\*\//g, ' ')
      .replace(/'(?:[^']|'')*'/g, "''").replace(/"(?:[^"]|"")*"/g, '""').trim();
    if (!s) return '';
    if (/\b(create|alter|drop|truncate|rename|comment)\b/i.test(s)) return 'ddl';
    if (/\b(insert|update|delete|merge|upsert|replace|copy|grant|revoke|vacuum|call|do|lock|refresh)\b/i.test(s)) return 'write';
    return 'read';
  }

  var KEYWORDS = ['SELECT', 'FROM', 'WHERE', 'GROUP BY', 'ORDER BY', 'HAVING', 'LIMIT', 'OFFSET', 'LEFT JOIN', 'RIGHT JOIN',
    'INNER JOIN', 'FULL JOIN', 'CROSS JOIN', 'JOIN', 'UNION ALL', 'UNION', 'VALUES', 'SET', 'RETURNING', 'WITH', 'ON CONFLICT'];

  // A small formatter: one clause per line, uppercase keywords, indented
  // select lists and AND/OR. Strings and quoted identifiers are preserved.
  function format(sql) {
    var parts = [];
    var re = /('(?:[^']|'')*'|"(?:[^"]|"")*"|--[^\n]*|\/\*[\s\S]*?\*\/)/g;
    var last = 0, m;
    while ((m = re.exec(sql))) {
      parts.push({ t: sql.slice(last, m.index), raw: false });
      parts.push({ t: m[0], raw: true });
      last = re.lastIndex;
    }
    parts.push({ t: sql.slice(last), raw: false });
    var out = parts.map(function (p) {
      if (p.raw) return p.t;
      var t = p.t.replace(/\s+/g, ' ');
      KEYWORDS.forEach(function (k) {
        var rx = new RegExp('\\b' + k.replace(' ', '\\s+') + '\\b', 'gi');
        t = t.replace(rx, '\n' + k + '\n  ');
      });
      t = t.replace(/\b(and|or)\b/gi, function (w) { return '\n  ' + w.toUpperCase(); });
      t = t.replace(/\b(as|in|is|not|null|on|asc|desc|distinct|case|when|then|else|end|between|like|ilike|count|sum|avg|min|max|coalesce|over|partition by)\b/gi,
        function (w) { return w.toUpperCase(); });
      t = t.replace(/,\s*/g, ',\n  ');
      return t;
    }).join('');
    // Function call arguments should stay on one line.
    out = out.replace(/\(([^()]*)\)/g, function (all, inner) { return '(' + inner.replace(/,\n\s+/g, ', ').replace(/\n\s*/g, ' ') + ')'; });
    return out.split('\n').map(function (l) { return l.replace(/\s+$/, ''); })
      .filter(function (l, i, arr) { return l.trim() !== '' || (i > 0 && arr[i - 1].trim() !== ''); })
      .join('\n').replace(/^\s+/, '').replace(/\n\s+\n/g, '\n').trim();
  }

  document.addEventListener('alpine:init', function () {
    var Alpine = window.Alpine;

    Alpine.data('sqlWorkbench', function () {
      return {
        slug: '',
        dialect: 'postgres',
        prompt: '',
        busy: { run: false, ai: false },
        kind: '',
        hasSelection: false,
        side: window.innerWidth > 1280,
        sideTab: 'history',
        editorHeight: 260,
        lastQuery: '',

        init: function () {
          var el = this.$el;
          this.slug = el.dataset.slug;
          this.dialect = el.dataset.dialect;
          try { this.editorHeight = parseInt(localStorage.getItem('vision-editor-h'), 10) || 260; } catch (e) { /* ignore */ }
          var initial = el.dataset.initial;
          if (!initial) {
            try { initial = localStorage.getItem(draftKey(this.slug)) || ''; } catch (e) { initial = ''; }
          }
          var hints = {};
          try { hints = JSON.parse(el.dataset.hints || '{}'); } catch (e) { /* ignore */ }
          var self = this;
          var boot = function () {
            if (!window.CodeMirror || !window.CodeMirror.hint || !window.CodeMirror.hint.sql) { setTimeout(boot, 30); return; }
            self.mountEditor(initial, hints);
          };
          boot();
        },

        mountEditor: function (initial, hints) {
          var self = this;
          var ta = document.getElementById('sql-editor');
          editor = window.CodeMirror.fromTextArea(ta, {
            mode: this.dialect === 'sqlite' ? 'text/x-sqlite' : 'text/x-pgsql',
            lineNumbers: true,
            matchBrackets: true,
            autoCloseBrackets: true,
            indentWithTabs: false,
            indentUnit: 2,
            tabSize: 2,
            lineWrapping: false,
            placeholder: 'SELECT * FROM … — ⌘↵ runs, Ctrl+Space completes tables and columns',
            hintOptions: { tables: hints, completeSingle: false },
            extraKeys: {
              'Cmd-Enter': function () { self.run(); },
              'Ctrl-Enter': function () { self.run(); },
              'Ctrl-Space': 'autocomplete',
              'Shift-Alt-F': function () { self.format(); },
              'Cmd-S': function () { self.save(); },
              'Ctrl-S': function () { self.save(); },
            },
          });
          editor.setValue(initial || '');
          editor.on('change', function () {
            var v = editor.getValue();
            self.kind = classify(v);
            try { localStorage.setItem(draftKey(self.slug), v); } catch (e) { /* ignore */ }
          });
          editor.on('cursorActivity', function () { self.hasSelection = editor.somethingSelected(); });
          // Pop completions while typing identifiers.
          editor.on('inputRead', function (cm, change) {
            if (change.origin !== '+input') return;
            if (/[\w.]/.test(change.text[0]) && !cm.state.completionActive) cm.showHint({ completeSingle: false });
          });
          this.kind = classify(editor.getValue());
          editor.focus();
          editor.setCursor(editor.lineCount(), 0);
        },

        query: function () {
          if (!editor) return '';
          return (editor.somethingSelected() ? editor.getSelection() : editor.getValue()).trim();
        },

        results: function () { return document.getElementById('sql-results'); },

        swapResults: function (html) {
          var el = this.results();
          el.innerHTML = html;
          window.htmx && window.htmx.process(el);
        },

        run: async function (mode) {
          var q = this.query();
          if (!q || this.busy.run) return;
          this.busy.run = true;
          this.lastQuery = q;
          try {
            var res = await window.Vision.post('/connections/' + this.slug + '/query', { query: q, mode: mode || '', source: this.source || 'editor' });
            this.swapResults(await res.text());
            document.body.dispatchEvent(new CustomEvent('history:changed'));
          } catch (e) {
            window.Vision.toast('Could not reach Vision: ' + e, 'error');
          } finally {
            this.busy.run = false;
            this.source = '';
          }
        },

        clearResults: function () {
          this.results().innerHTML = '<div class="flex-1 flex items-center justify-center text-sm text-base-content/50">Cancelled.</div>';
        },

        explain: async function (analyze) {
          var q = this.query();
          if (!q) return;
          this.busy.run = true;
          try {
            var res = await window.Vision.post('/connections/' + this.slug + '/query/explain', { query: q, analyze: analyze ? 'true' : 'false' });
            this.swapResults(await res.text());
          } finally {
            this.busy.run = false;
          }
        },

        generate: async function () {
          var p = this.prompt.trim();
          if (!p || this.busy.ai) return;
          this.busy.ai = true;
          try {
            var out = await window.Vision.postJSON('/connections/' + this.slug + '/ai/generate', { prompt: p, current: editor ? editor.getValue() : '' });
            if (out.error) { window.Vision.toast(out.error, 'error'); return; }
            this.replaceEditor(out.sql);
            this.source = 'ai';
            window.Vision.toast(out.kind === 'read' ? 'Draft ready. Review it, then press ⌘↵ to run.' : 'Draft changes data. Review it carefully before running.', out.kind === 'read' ? 'success' : 'warning');
          } finally {
            this.busy.ai = false;
          }
        },

        replaceEditor: function (sql) {
          if (!editor) return;
          // Replace the whole document as one undoable change.
          editor.operation(function () {
            editor.replaceRange(sql, { line: 0, ch: 0 }, { line: editor.lineCount(), ch: 0 });
          });
          editor.focus();
        },

        aiExplain: async function () {
          var q = this.query();
          if (!q || this.busy.ai) return;
          this.busy.ai = true;
          try {
            var out = await window.Vision.postJSON('/connections/' + this.slug + '/ai/explain', { query: q });
            if (out.error) { window.Vision.toast(out.error, 'error'); return; }
            var wrap = document.createElement('div');
            wrap.className = 'p-4 overflow-y-auto';
            var note = document.createElement('div');
            note.className = 'ai-note max-w-3xl';
            note.textContent = out.text;
            wrap.appendChild(note);
            var el = this.results();
            el.innerHTML = '';
            el.appendChild(wrap);
          } finally {
            this.busy.ai = false;
          }
        },

        aiFix: async function (error) {
          var q = this.lastQuery || this.query();
          if (!q || this.busy.ai) return;
          this.busy.ai = true;
          try {
            var out = await window.Vision.postJSON('/connections/' + this.slug + '/ai/fix', { query: q, error: error || '' });
            if (out.error) { window.Vision.toast(out.error, 'error'); return; }
            this.replaceEditor(out.sql);
            window.Vision.toast('Suggested fix is in the editor (⌘Z to undo). Review and run it.', 'success');
          } finally {
            this.busy.ai = false;
          }
        },

        format: function () {
          if (!editor) return;
          var v = editor.getValue();
          if (v.trim()) this.replaceEditor(format(v));
        },

        save: async function () {
          var q = editor ? editor.getValue().trim() : '';
          if (!q) { window.Vision.toast('Nothing to save', 'info'); return; }
          var name = window.prompt('Name this query', q.split('\n')[0].replace(/^--\s*/, '').slice(0, 60));
          if (!name) return;
          var res = await window.Vision.post('/connections/' + this.slug + '/saved', { name: name, query: q });
          if (res.ok) {
            document.getElementById('saved-list').innerHTML = await res.text();
            window.htmx && window.htmx.process(document.getElementById('saved-list'));
            this.side = true;
            this.sideTab = 'saved';
          }
        },

        load: function (sql) {
          this.replaceEditor(sql);
        },

        kindLabel: function () {
          return { read: 'read', write: 'writes data', ddl: 'changes schema' }[this.kind] || '';
        },

        startResize: function (e) {
          var startY = e.clientY, startH = this.editorHeight, self = this;
          function move(ev) {
            self.editorHeight = Math.max(100, Math.min(window.innerHeight - 220, startH + ev.clientY - startY));
            editor && editor.refresh();
          }
          function up() {
            document.removeEventListener('mousemove', move);
            document.removeEventListener('mouseup', up);
            try { localStorage.setItem('vision-editor-h', String(self.editorHeight)); } catch (err) { /* ignore */ }
          }
          document.addEventListener('mousemove', move);
          document.addEventListener('mouseup', up);
        },
      };
    });

    Alpine.data('resultView', function () {
      return {
        tab: 'table',
        columns: [],
        types: [],
        rows: [],
        query: '',
        chart: { type: 'bar', x: '', y: [] },
        chartObj: null,
        question: '',
        answers: [],
        asking: false,

        init: function () {
          var d = JSON.parse(this.$el.dataset.result || '{}');
          this.columns = d.columns || [];
          this.types = d.types || [];
          this.rows = d.rows || [];
          this.query = this.$el.dataset.query || '';
          var nums = this.numericColumns();
          this.chart.x = this.columns.find(function (c) { return nums.indexOf(c) < 0; }) || this.columns[0] || '';
          this.chart.y = nums.filter(function (c) { return c !== this.chart.x; }, this).slice(0, 2);
          var self = this;
          document.addEventListener('vision:theme', function () { if (self.tab === 'chart') self.drawChart(); });
        },

        numericColumns: function () {
          var self = this;
          return this.columns.filter(function (c, i) {
            var t = (self.types[i] || '').toUpperCase();
            if (/INT|NUMERIC|DECIMAL|REAL|DOUBLE|FLOAT|MONEY/.test(t)) return true;
            if (t) return false;
            // untyped (SQLite expressions): numeric if the sample looks numeric
            var sample = self.rows.slice(0, 20).map(function (r) { return r[i]; }).filter(function (v) { return v != null; });
            return sample.length > 0 && sample.every(function (v) { return !isNaN(parseFloat(v)) && isFinite(v); });
          });
        },

        showChart: function () {
          this.tab = 'chart';
          var self = this;
          this.$nextTick(function () { self.drawChart(); });
        },

        drawChart: function () {
          if (!window.Chart) { setTimeout(this.drawChart.bind(this), 50); return; }
          if (this.chartObj) this.chartObj.destroy();
          var xi = this.columns.indexOf(this.chart.x);
          var css = getComputedStyle(document.documentElement);
          var fg = css.getPropertyValue('--color-base-content').trim();
          var grid = css.getPropertyValue('--color-base-300').trim();
          var palette = ['#8b5cf6', '#22d3ee', '#34d399', '#fbbf24', '#f472b6', '#60a5fa', '#f87171', '#a3e635'];
          var rows = this.rows.slice(0, 500);
          var labels = rows.map(function (r) { return r[xi]; });
          var self = this;
          var datasets = this.chart.y.map(function (col, k) {
            var yi = self.columns.indexOf(col);
            var color = palette[k % palette.length];
            return {
              label: col,
              data: self.chart.type === 'scatter'
                ? rows.map(function (r) { return { x: parseFloat(r[xi]), y: parseFloat(r[yi]) }; })
                : rows.map(function (r) { return r[yi] == null ? null : parseFloat(r[yi]); }),
              backgroundColor: self.chart.type === 'pie' ? labels.map(function (_, i) { return palette[i % palette.length]; }) : color + 'cc',
              borderColor: color,
              borderWidth: self.chart.type === 'line' ? 2 : 1,
              tension: 0.25,
              pointRadius: self.chart.type === 'line' ? 1.5 : 3,
              yAxisID: k > 0 && self.chart.type !== 'pie' ? 'y1' : 'y',
            };
          });
          this.chartObj = new window.Chart(this.$refs.canvas, {
            type: this.chart.type,
            data: { labels: labels, datasets: datasets },
            options: {
              responsive: true, maintainAspectRatio: false, animation: { duration: 250 },
              plugins: { legend: { labels: { color: fg } } },
              scales: this.chart.type === 'pie' ? {} : {
                x: { ticks: { color: fg, maxRotation: 45 }, grid: { color: grid } },
                y: { ticks: { color: fg }, grid: { color: grid } },
                // Second and later series get their own axis so a small
                // series is not flattened by a large one.
                y1: { display: datasets.length > 1, position: 'right', ticks: { color: fg }, grid: { drawOnChartArea: false } },
              },
            },
          });
        },

        exportAs: function (format) {
          var form = document.createElement('form');
          form.method = 'POST';
          form.action = '/connections/' + document.querySelector('[data-slug]').dataset.slug + '/query/export';
          [['query', this.query], ['format', format]].forEach(function (kv) {
            var i = document.createElement('input');
            i.type = 'hidden'; i.name = kv[0]; i.value = kv[1];
            form.appendChild(i);
          });
          document.body.appendChild(form);
          form.submit();
          form.remove();
        },

        copyTSV: function () {
          var lines = [this.columns.join('\t')].concat(this.rows.map(function (r) {
            return r.map(function (v) { return v == null ? '' : String(v).replace(/[\t\n]/g, ' '); }).join('\t');
          }));
          window.Vision.copy(lines.join('\n'), this.rows.length + ' rows copied');
        },

        ask: async function () {
          var q = this.question.trim();
          if (!q || this.asking) return;
          this.asking = true;
          var slug = document.querySelector('[data-slug]').dataset.slug;
          try {
            var out = await window.Vision.postJSON('/connections/' + slug + '/ai/insights', { query: this.query, question: q });
            this.answers.unshift({ q: q, a: out.error ? 'Error: ' + out.error : out.text });
            this.question = '';
          } finally {
            this.asking = false;
          }
        },
      };
    });
  });

  window.VisionSQL = { format: format, classify: classify };
})();
