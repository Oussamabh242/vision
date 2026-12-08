// Data grid: filters, column visibility, paging, and the row editor drawer.
(function () {
  'use strict';

  function gridData() {
    var el = document.getElementById('grid-data');
    if (!el) return null;
    try { return JSON.parse(el.dataset.json); } catch (e) { return null; }
  }

  function currentURL() {
    return window.location.pathname + window.location.search;
  }

  function loadGrid(url, push) {
    var target = document.getElementById('grid');
    if (!target || !window.htmx) { window.location.href = url; return; }
    window.htmx.ajax('GET', url, { target: '#grid', swap: 'outerHTML', headers: { 'HX-Target': 'grid' } }).then(function () {
      if (push !== false && url !== currentURL()) history.pushState({}, '', url);
    });
  }

  document.addEventListener('alpine:init', function () {
    var Alpine = window.Alpine;

    Alpine.data('grid', function () {
      return {
        panel: '',
        base: '',
        sort: '',
        dir: 'asc',
        size: 50,
        filters: [],
        columns: [],
        hidden: [],
        table: '',
        init: function () {
          var s = JSON.parse(this.$el.dataset.state || '{}');
          this.base = s.base;
          this.sort = s.sort || '';
          this.dir = s.dir || 'asc';
          this.size = s.size || 50;
          this.columns = s.columns || [];
          this.table = s.table;
          this.filters = (s.filters || []).map(function (f, i) {
            return { join: i === 0 ? 'and' : (f.join || 'and'), col: f.col, op: f.op, value: f.value };
          });
          try { this.hidden = JSON.parse(localStorage.getItem('vision-hidden:' + this.base) || '[]'); } catch (e) { this.hidden = []; }
        },
        toggle: function (p) {
          this.panel = this.panel === p ? '' : p;
          if (p === 'filter' && this.panel === 'filter' && this.filters.length === 0) this.addFilter();
        },
        addFilter: function () {
          var first = this.columns[0] ? this.columns[0].name : '';
          this.filters.push({ join: 'and', col: first, op: 'equals', value: '' });
        },
        removeFilter: function (i) {
          this.filters.splice(i, 1);
          this.apply();
        },
        url: function (overrides) {
          var p = new URLSearchParams();
          var o = overrides || {};
          var sort = 'sort' in o ? o.sort : this.sort;
          if (sort) { p.set('sort', sort); p.set('dir', 'dir' in o ? o.dir : this.dir); }
          var size = 'size' in o ? o.size : this.size;
          if (String(size) !== '50') p.set('size', size);
          if (o.page && o.page > 1) p.set('page', o.page);
          this.filters.forEach(function (f, i) {
            if (!f.col) return;
            var needsValue = f.op !== 'is_null' && f.op !== 'not_null';
            if (needsValue && String(f.value).trim() === '' && f.op !== 'equals') return;
            p.append('f', JSON.stringify({ join: i === 0 ? 'where' : f.join, col: f.col, op: f.op, value: needsValue ? String(f.value) : '' }));
          });
          var qs = p.toString();
          return this.base + (qs ? '?' + qs : '');
        },
        apply: function () {
          this.panel = '';
          loadGrid(this.url({ page: 1 }));
        },
        setSize: function (n) { loadGrid(this.url({ size: n, page: 1 })); },
        reload: function () { loadGrid(currentURL(), false); },
        toggleColumn: function (name) {
          var i = this.hidden.indexOf(name);
          if (i >= 0) this.hidden.splice(i, 1); else this.hidden.push(name);
          this.saveHidden();
        },
        saveHidden: function () {
          try { localStorage.setItem('vision-hidden:' + this.base, JSON.stringify(this.hidden)); } catch (e) { /* ignore */ }
        },
      };
    });

    // Row drawer state lives in a store so it survives grid swaps.
    Alpine.store('row', {
      isOpen: false,
      mode: 'edit',
      title: '',
      fields: [],
      original: [],
      identity: null,
      writable: false,
      canAdd: false,
      busy: false,
      error: '',
      notice: '',
      data: null,

      open: function (index) {
        var d = gridData();
        if (!d || !d.rows[index]) return;
        this.data = d;
        var row = d.rows[index];
        this.mode = 'edit';
        this.error = '';
        this.writable = !!d.editable;
        this.canAdd = !!d.canAdd;
        this.notice = d.canAdd && !d.editable ? 'This table has no primary key, so rows can be viewed but not edited.' : '';
        var pk = [];
        this.fields = d.columns.map(function (c, i) {
          var v = row[i];
          if (c.pk) pk.push({ col: c.name, val: v == null ? '' : String(v) });
          return field(c, v, v == null ? 'null' : 'value');
        });
        this.identity = pk;
        this.original = JSON.stringify(this.fields);
        var pkLabel = pk.map(function (p) { return p.val; }).join(', ');
        this.title = d.table + (pkLabel ? ' · ' + pkLabel : ' · row ' + (index + 1));
        this.isOpen = true;
      },

      openCreate: function (prefill) {
        var d = gridData();
        if (!d) return;
        this.data = d;
        this.mode = 'create';
        this.error = '';
        this.notice = '';
        this.writable = true;
        this.canAdd = !!d.canAdd;
        this.identity = null;
        this.fields = d.columns.map(function (c, i) {
          var v = prefill ? prefill[i] : null;
          if (prefill && !c.pk && v != null) return field(c, v, 'value');
          if (c.default || c.pk) return field(c, '', 'default');
          return field(c, '', c.nullable ? 'null' : 'value');
        });
        this.original = JSON.stringify(this.fields);
        this.title = d.table;
        this.isOpen = true;
      },

      duplicate: function () {
        var vals = this.fields.map(function (f) { return f.kind === 'null' ? null : f.value; });
        this.openCreate(vals);
      },

      close: function () {
        if (this.isOpen && this.writable && this.dirty() && !window.confirm('Discard unsaved changes?')) return;
        this.isOpen = false;
      },

      dirty: function () { return this.isOpen && JSON.stringify(this.fields) !== this.original; },

      fkHref: function (f) {
        var filter = JSON.stringify({ col: f.fkColumn, op: 'equals', value: f.value });
        return '/connections/' + this.data.slug + '/tables/' + encodeURIComponent(f.fkTable) + '?f=' + encodeURIComponent(filter);
      },

      copyJSON: function () {
        var obj = {};
        this.fields.forEach(function (f) { obj[f.name] = f.kind === 'null' ? null : f.value; });
        window.Vision.copy(JSON.stringify(obj, null, 2), 'Row JSON copied');
      },

      endpoint: function (suffix) {
        return '/connections/' + this.data.slug + '/tables/' + encodeURIComponent(this.data.table) + '/rows' + suffix;
      },

      payload: function () {
        var p = { 'col[]': [], 'val[]': [], 'kind[]': [], 'pk_col[]': [], 'pk_val[]': [] };
        var orig = JSON.parse(this.original);
        var self = this;
        this.fields.forEach(function (f, i) {
          // On update only send changed columns, so concurrent edits to
          // other columns are not overwritten.
          if (self.mode === 'edit' && orig[i] && orig[i].value === f.value && orig[i].kind === f.kind) return;
          p['col[]'].push(f.name);
          p['val[]'].push(f.value);
          p['kind[]'].push(f.kind);
        });
        (this.identity || []).forEach(function (k) { p['pk_col[]'].push(k.col); p['pk_val[]'].push(k.val); });
        return p;
      },

      save: async function () {
        if (this.busy || !this.writable) return;
        var p = this.payload();
        if (this.mode === 'edit' && p['col[]'].length === 0) { this.isOpen = false; return; }
        this.busy = true;
        this.error = '';
        try {
          var res = await window.Vision.post(this.endpoint(this.mode === 'create' ? '' : '/update'), p);
          if (!res.ok) { this.error = (await res.text()).trim(); return; }
          this.original = JSON.stringify(this.fields);
          this.isOpen = false;
          loadGrid(currentURL(), false);
        } catch (e) {
          this.error = String(e);
        } finally {
          this.busy = false;
        }
      },

      remove: async function () {
        if (this.busy) return;
        if (!window.confirm('Delete this row? This cannot be undone.')) return;
        this.busy = true;
        this.error = '';
        try {
          var res = await window.Vision.post(this.endpoint('/delete'), this.payload());
          if (!res.ok) { this.error = (await res.text()).trim(); return; }
          this.original = JSON.stringify(this.fields);
          this.isOpen = false;
          loadGrid(currentURL(), false);
        } finally {
          this.busy = false;
        }
      },
    });

    function field(c, v, kind) {
      var value = v == null ? '' : String(v);
      if (/json/i.test(c.type) && value) {
        try { value = JSON.stringify(JSON.parse(value), null, 2); } catch (e) { /* keep raw */ }
      }
      return {
        name: c.name, type: c.type, pk: c.pk, nullable: c.nullable, default: c.default || '',
        fkTable: c.fkTable || '', fkColumn: c.fkColumn || '',
        value: value, kind: kind,
        multiline: value.length > 80 || value.indexOf('\n') >= 0 || /json|text/i.test(c.type) && value.length > 40,
      };
    }
  });

  // ⌘/Ctrl+Enter saves the open row.
  document.addEventListener('keydown', function (e) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && window.Alpine) {
      var st = window.Alpine.store('row');
      if (st && st.isOpen) { e.preventDefault(); st.save(); }
    }
  });

  // Back/forward between grid states.
  // htmx restores its own entries (state.htmx); we handle the ones we pushed.
  window.addEventListener('popstate', function (e) {
    if (e.state && e.state.htmx) return;
    if (document.getElementById('grid')) loadGrid(currentURL(), false);
  });
})();
