// ER diagram: lays out tables with ELK, draws column-to-column foreign keys,
// supports pan/zoom, focusing a table's neighbourhood and SVG export.
(function () {
  'use strict';

  var NS = 'http://www.w3.org/2000/svg';
  var ROW = 20, HEAD = 34, PAD = 12, CHAR = 7.2;

  function svg(tag, attrs, parent) {
    var el = document.createElementNS(NS, tag);
    for (var k in attrs) el.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(el);
    return el;
  }

  function colors() {
    var css = getComputedStyle(document.documentElement);
    function v(name) { return css.getPropertyValue(name).trim(); }
    return {
      bg: v('--color-base-100'), panel: v('--color-base-200'), line: v('--color-base-300'),
      fg: v('--color-base-content'), primary: v('--color-primary'), secondary: v('--color-secondary'),
      info: v('--color-info'), warning: v('--color-warning'),
    };
  }

  function compactRows(n) {
    if (n == null || n < 0) return '';
    if (n >= 1e6) return (n / 1e6).toFixed(1).replace(/\.0$/, '') + 'M rows';
    if (n >= 1e4) return Math.round(n / 1e3) + 'k rows';
    return n.toLocaleString() + ' rows';
  }

  document.addEventListener('alpine:init', function () {
    window.Alpine.data('erd', function () {
      return {
        slug: '', graph: null, mode: 'keys', showViews: false, search: '', selected: '',
        loading: false, error: '', tableNames: [],
        view: { x: 40, y: 40, k: 1 }, nodes: {}, edges: [], bounds: null,

        init: function () {
          this.slug = this.$el.dataset.slug;
          this.selected = this.$el.dataset.focus || '';
          try { this.mode = localStorage.getItem('vision-erd-mode') || 'keys'; } catch (e) { /* ignore */ }
          this.bindPanZoom();
          var self = this;
          document.addEventListener('vision:theme', function () { self.draw(); });
          var wait = function () { window.ELK ? self.load(false) : setTimeout(wait, 30); };
          wait();
        },

        statusText: function () {
          if (!this.graph) return '';
          var t = this.visibleTables().length;
          return t + ' tables · ' + this.graph.relations.length + ' relations';
        },

        load: async function (refresh) {
          this.loading = true;
          this.error = '';
          try {
            var res = await fetch('/connections/' + this.slug + '/schema.json' + (refresh ? '?refresh=1' : ''));
            var data = await res.json();
            if (!res.ok) throw new Error(data.error || 'Failed to load schema');
            this.graph = data;
            this.tableNames = data.tables.map(function (t) { return t.name; });
            await this.layout();
            if (this.selected) this.focusTable(this.selected); else this.fit();
          } catch (e) {
            this.error = String(e.message || e);
          } finally {
            this.loading = false;
          }
        },

        setMode: function (m) {
          this.mode = m;
          try { localStorage.setItem('vision-erd-mode', m); } catch (e) { /* ignore */ }
          var self = this;
          this.layout().then(function () { self.selected ? self.focusTable(self.selected) : self.fit(); });
        },

        visibleTables: function () {
          var self = this;
          return (this.graph ? this.graph.tables : []).filter(function (t) { return self.showViews || t.kind !== 'view'; });
        },

        shownColumns: function (t) {
          if (this.mode === 'names') return [];
          if (this.mode === 'all') return t.columns || [];
          var keys = (t.columns || []).filter(function (c) { return c.pk || c.fk; });
          return keys;
        },

        layout: async function () {
          if (!this.graph) return;
          var self = this;
          var tables = this.visibleTables();
          var present = {};
          tables.forEach(function (t) { present[t.name] = true; });

          var children = tables.map(function (t) {
            var cols = self.shownColumns(t);
            var longest = Math.max(t.name.length + 10, 16);
            cols.forEach(function (c) { longest = Math.max(longest, c.name.length + (c.type || '').length + 6); });
            var width = Math.min(Math.max(longest * CHAR + PAD * 2, 170), 380);
            var height = HEAD + cols.length * ROW + (cols.length ? 8 : 0);
            var ports = [{ id: t.name + '::head:W', x: 0, y: HEAD / 2, width: 1, height: 1 }, { id: t.name + '::head:E', x: width, y: HEAD / 2, width: 1, height: 1 }];
            cols.forEach(function (c, i) {
              var y = HEAD + i * ROW + ROW / 2 + 4;
              ports.push({ id: t.name + '::' + c.name + ':W', x: 0, y: y, width: 1, height: 1 });
              ports.push({ id: t.name + '::' + c.name + ':E', x: width, y: y, width: 1, height: 1 });
            });
            return {
              id: t.name, width: width, height: height, ports: ports, table: t, cols: cols,
              layoutOptions: { 'elk.portConstraints': 'FIXED_POS' },
            };
          });

          var portIds = {};
          children.forEach(function (n) { n.ports.forEach(function (p) { portIds[p.id] = true; }); });
          function port(table, col, side) {
            var id = table + '::' + col + ':' + side;
            return portIds[id] ? id : table + '::head:' + side;
          }

          var edges = [];
          var seen = {};
          this.graph.relations.forEach(function (r, i) {
            if (!present[r.fromTable] || !present[r.toTable]) return;
            var key = r.fromTable + '.' + r.fromColumn + '>' + r.toTable + '.' + r.toColumn;
            if (seen[key]) return;
            seen[key] = true;
            edges.push({ id: 'e' + i, sources: [port(r.fromTable, r.fromColumn, 'E')], targets: [port(r.toTable, r.toColumn, 'W')], rel: r });
          });

          var elk = new window.ELK();
          var res = await elk.layout({
            id: 'root',
            layoutOptions: {
              'elk.algorithm': 'layered',
              'elk.direction': 'RIGHT',
              'elk.edgeRouting': 'ORTHOGONAL',
              'elk.layered.spacing.nodeNodeBetweenLayers': '90',
              'elk.spacing.nodeNode': '36',
              'elk.spacing.edgeNode': '18',
              'elk.spacing.edgeEdge': '8',
              'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX',
              'elk.layered.crossingMinimization.strategy': 'LAYER_SWEEP',
              'elk.separateConnectedComponents': 'true',
              'elk.spacing.componentComponent': '70',
              'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
            },
            children: children,
            edges: edges,
          });

          this.nodes = {};
          var self2 = this;
          res.children.forEach(function (n) {
            var orig = children.find(function (c) { return c.id === n.id; });
            self2.nodes[n.id] = { x: n.x, y: n.y, w: n.width, h: n.height, table: orig.table, cols: orig.cols };
          });
          this.edges = res.edges.map(function (e) {
            var orig = edges.find(function (x) { return x.id === e.id; });
            return { sections: e.sections || [], rel: orig.rel };
          });
          this.bounds = { w: res.width, h: res.height };
          this.draw();
        },

        draw: function () {
          var root = this.$refs.svg;
          if (!root || !this.bounds) return;
          var c = colors();
          root.textContent = '';
          var defs = svg('defs', {}, root);
          [['arrow', c.fg], ['arrow-hi', c.primary]].forEach(function (m) {
            var mk = svg('marker', { id: m[0], viewBox: '0 0 10 10', refX: '9', refY: '5', markerWidth: '7', markerHeight: '7', orient: 'auto-start-reverse' }, defs);
            svg('path', { d: 'M0 1 L9 5 L0 9 z', fill: m[1] }, mk);
            var dot = svg('marker', { id: m[0] + '-dot', viewBox: '0 0 10 10', refX: '5', refY: '5', markerWidth: '6', markerHeight: '6' }, defs);
            svg('circle', { cx: '5', cy: '5', r: '3.5', fill: c.bg, stroke: m[1], 'stroke-width': '1.6' }, dot);
          });

          var vp = svg('g', { id: 'erd-viewport' }, root);
          this.vp = vp;
          this.applyView();

          var sel = this.selected;
          var neighbours = {};
          if (sel) {
            neighbours[sel] = true;
            this.edges.forEach(function (e) {
              if (e.rel.fromTable === sel) neighbours[e.rel.toTable] = true;
              if (e.rel.toTable === sel) neighbours[e.rel.fromTable] = true;
            });
          }

          var edgeLayer = svg('g', {}, vp);
          var nodeLayer = svg('g', {}, vp);
          var self = this;

          this.edges.forEach(function (e) {
            var hi = sel && (e.rel.fromTable === sel || e.rel.toTable === sel);
            var dim = sel && !hi;
            e.sections.forEach(function (s) {
              var pts = [s.startPoint].concat(s.bendPoints || [], [s.endPoint]);
              var d = 'M' + pts.map(function (p) { return p.x.toFixed(1) + ' ' + p.y.toFixed(1); }).join(' L');
              var p = svg('path', {
                d: d, fill: 'none', stroke: hi ? c.primary : c.fg, 'stroke-width': hi ? '2' : '1.2',
                opacity: dim ? '0.08' : (hi ? '1' : '0.3'), 'marker-end': 'url(#' + (hi ? 'arrow-hi' : 'arrow') + ')',
                'marker-start': 'url(#' + (hi ? 'arrow-hi' : 'arrow') + '-dot)',
              }, edgeLayer);
              var title = svg('title', {}, p);
              title.textContent = e.rel.fromTable + '.' + e.rel.fromColumn + ' → ' + e.rel.toTable + '.' + e.rel.toColumn;
            });
          });

          Object.keys(this.nodes).forEach(function (name) {
            var n = self.nodes[name];
            var isSel = sel === name;
            var dim = sel && !neighbours[name];
            var g = svg('g', { transform: 'translate(' + n.x + ',' + n.y + ')', opacity: dim ? '0.25' : '1', style: 'cursor:pointer' }, nodeLayer);
            g.dataset.table = name;
            svg('rect', { width: n.w, height: n.h, rx: '9', fill: c.panel, stroke: isSel ? c.primary : c.line, 'stroke-width': isSel ? '2' : '1' }, g);
            svg('rect', { width: n.w, height: HEAD, rx: '9', fill: n.table.kind === 'view' ? c.info : c.primary, opacity: '0.16' }, g);
            if (n.cols.length) svg('line', { x1: 0, x2: n.w, y1: HEAD, y2: HEAD, stroke: c.line }, g);
            var name_ = svg('text', { x: PAD, y: 21, fill: c.fg, 'font-size': '13', 'font-weight': '600', 'font-family': 'JetBrains Mono, monospace' }, g);
            name_.textContent = name;
            var rows = svg('text', { x: n.w - PAD, y: 21, fill: c.fg, opacity: '0.45', 'font-size': '10.5', 'text-anchor': 'end', 'font-family': 'Inter, sans-serif' }, g);
            rows.textContent = n.table.kind === 'view' ? 'view' : compactRows(n.table.rows);
            n.cols.forEach(function (col, i) {
              var y = HEAD + i * ROW + ROW / 2 + 8;
              var mark = col.pk ? '◆' : (col.fk ? '→' : '·');
              var m = svg('text', { x: PAD, y: y, fill: col.pk ? c.warning : (col.fk ? c.info : c.fg), opacity: col.pk || col.fk ? '1' : '0.3', 'font-size': '10.5', 'font-family': 'JetBrains Mono, monospace' }, g);
              m.textContent = mark;
              var t = svg('text', { x: PAD + 16, y: y, fill: c.fg, 'font-size': '12', 'font-family': 'JetBrains Mono, monospace' }, g);
              t.textContent = col.name;
              var ty = svg('text', { x: n.w - PAD, y: y, fill: c.secondary, opacity: '0.75', 'font-size': '10.5', 'text-anchor': 'end', 'font-family': 'JetBrains Mono, monospace' }, g);
              ty.textContent = (col.type || '').replace('character varying', 'varchar').replace('timestamp without time zone', 'timestamp').replace('timestamp with time zone', 'timestamptz').slice(0, 22);
            });
            g.addEventListener('click', function (ev) {
              ev.stopPropagation();
              if (self.dragMoved) return;
              self.selected = self.selected === name ? '' : name;
              self.draw();
            });
            g.addEventListener('dblclick', function (ev) {
              ev.stopPropagation();
              window.location.href = '/connections/' + self.slug + '/tables/' + encodeURIComponent(name);
            });
          });
        },

        applyView: function () {
          if (this.vp) this.vp.setAttribute('transform', 'translate(' + this.view.x + ',' + this.view.y + ') scale(' + this.view.k + ')');
        },

        fit: function () {
          if (!this.bounds) return;
          var box = this.$refs.canvas.getBoundingClientRect();
          var k = Math.min(box.width / (this.bounds.w + 80), box.height / (this.bounds.h + 80), 1.2);
          k = Math.max(k, 0.08);
          this.view = { k: k, x: (box.width - this.bounds.w * k) / 2, y: Math.max((box.height - this.bounds.h * k) / 2, 20) };
          this.applyView();
        },

        focusTable: function (name) {
          var n = this.nodes[name];
          if (!n) { this.selected = ''; this.fit(); return; }
          this.selected = name;
          this.draw();
          var box = this.$refs.canvas.getBoundingClientRect();
          var k = Math.max(this.view.k, 0.8);
          this.view = { k: k, x: box.width / 2 - (n.x + n.w / 2) * k, y: box.height / 2 - (n.y + n.h / 2) * k };
          this.applyView();
        },

        focusSearch: function () {
          var q = this.search.trim().toLowerCase();
          var hit = this.tableNames.find(function (t) { return t.toLowerCase() === q; }) ||
            this.tableNames.find(function (t) { return t.toLowerCase().indexOf(q) >= 0; });
          if (hit) {
            if (!this.nodes[hit]) { this.showViews = true; var self = this; this.layout().then(function () { self.focusTable(hit); }); }
            else this.focusTable(hit);
          }
        },

        clearSelection: function () { this.selected = ''; this.draw(); },

        bindPanZoom: function () {
          var self = this;
          var canvas = this.$refs.canvas;
          var start = null;
          canvas.addEventListener('pointerdown', function (e) {
            if (e.button !== 0) return;
            start = { x: e.clientX, y: e.clientY, vx: self.view.x, vy: self.view.y };
            self.dragMoved = false;
          });
          window.addEventListener('pointermove', function (e) {
            if (!start) return;
            var dx = e.clientX - start.x, dy = e.clientY - start.y;
            if (Math.abs(dx) + Math.abs(dy) > 3) self.dragMoved = true;
            self.view.x = start.vx + dx;
            self.view.y = start.vy + dy;
            self.applyView();
          });
          window.addEventListener('pointerup', function () {
            if (start && !self.dragMoved && self.selected) {
              // click on empty canvas clears the focus (node clicks stop propagation)
            }
            start = null;
            setTimeout(function () { self.dragMoved = false; }, 0);
          });
          canvas.addEventListener('click', function (e) {
            if (e.target === self.$refs.svg && !self.dragMoved && self.selected) self.clearSelection();
          });
          canvas.addEventListener('wheel', function (e) {
            e.preventDefault();
            var rect = canvas.getBoundingClientRect();
            var mx = e.clientX - rect.left, my = e.clientY - rect.top;
            var factor = Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0015));
            var k = Math.min(Math.max(self.view.k * factor, 0.06), 3);
            self.view.x = mx - (mx - self.view.x) * (k / self.view.k);
            self.view.y = my - (my - self.view.y) * (k / self.view.k);
            self.view.k = k;
            self.applyView();
          }, { passive: false });
        },

        downloadSVG: function () {
          if (!this.bounds) return;
          var src = this.$refs.svg.cloneNode(true);
          var vp = src.querySelector('#erd-viewport');
          vp.setAttribute('transform', 'translate(40,40)');
          src.setAttribute('viewBox', '0 0 ' + (this.bounds.w + 80) + ' ' + (this.bounds.h + 80));
          src.setAttribute('width', this.bounds.w + 80);
          src.setAttribute('height', this.bounds.h + 80);
          var bg = document.createElementNS(NS, 'rect');
          bg.setAttribute('width', '100%');
          bg.setAttribute('height', '100%');
          bg.setAttribute('fill', colors().bg);
          src.insertBefore(bg, src.firstChild);
          window.Vision.download(this.slug + '-erd.svg', new XMLSerializer().serializeToString(src), 'image/svg+xml');
        },
      };
    });
  });
})();
