// Renders EXPLAIN output as a tree, highlighting the most expensive step.
(function () {
  'use strict';

  function h(tag, cls, text) {
    var el = document.createElement(tag);
    if (cls) el.className = cls;
    if (text != null) el.textContent = text;
    return el;
  }

  function fmt(n, digits) {
    if (n == null || isNaN(n)) return '—';
    return Number(n).toLocaleString(undefined, { maximumFractionDigits: digits == null ? 1 : digits });
  }

  // Exclusive cost/time of a node: its total minus its children's totals.
  function selfMetric(node, key) {
    var total = node[key] || 0;
    (node.Plans || []).forEach(function (c) { total -= c[key] || 0; });
    return Math.max(total, 0);
  }

  function walk(node, fn, depth) {
    fn(node, depth || 0);
    (node.Plans || []).forEach(function (c) { walk(c, fn, (depth || 0) + 1); });
  }

  function renderPG(root, container) {
    var plan = root[0] && root[0].Plan;
    if (!plan) { container.textContent = 'No plan returned.'; return; }
    var analyzed = plan['Actual Total Time'] != null;
    var key = analyzed ? 'Actual Total Time' : 'Total Cost';
    var max = 0, hot = null;
    walk(plan, function (n) {
      var v = selfMetric(n, key);
      if (v > max) { max = v; hot = n; }
    });

    var summary = h('div', 'flex flex-wrap gap-2 mb-4 text-xs');
    function pill(label, value) {
      var p = h('span', 'badge badge-ghost gap-1');
      p.appendChild(h('span', 'opacity-60', label));
      p.appendChild(h('span', 'font-mono', value));
      summary.appendChild(p);
    }
    pill('total cost', fmt(plan['Total Cost']));
    pill('est. rows', fmt(plan['Plan Rows'], 0));
    if (analyzed) {
      pill('execution', fmt(root[0]['Execution Time'], 2) + ' ms');
      pill('planning', fmt(root[0]['Planning Time'], 2) + ' ms');
      pill('actual rows', fmt(plan['Actual Rows'], 0));
    }
    if (hot) pill('slowest step', hot['Node Type'] + (hot['Relation Name'] ? ' on ' + hot['Relation Name'] : ''));
    container.appendChild(summary);
    container.appendChild(nodeEl(plan, key, max, hot, analyzed));
  }

  function nodeEl(n, key, max, hot, analyzed) {
    var wrap = h('div', '');
    var box = h('div', 'plan-node' + (n === hot ? ' plan-node-hot' : ''));
    var head = h('div', 'flex flex-wrap items-baseline gap-x-2 gap-y-0.5');
    head.appendChild(h('span', 'font-semibold text-[13px]', n['Node Type']));
    if (n['Relation Name']) head.appendChild(h('span', 'font-mono text-secondary', n['Relation Name'] + (n.Alias && n.Alias !== n['Relation Name'] ? ' ' + n.Alias : '')));
    if (n['Index Name']) head.appendChild(h('span', 'font-mono text-info', 'using ' + n['Index Name']));
    if (n['Join Type']) head.appendChild(h('span', 'badge badge-xs badge-ghost', n['Join Type'] + ' join'));
    if (n === hot) head.appendChild(h('span', 'badge badge-xs badge-error', 'hot spot'));
    box.appendChild(head);

    var meta = h('div', 'flex flex-wrap gap-x-4 gap-y-0.5 mt-1 text-[11px] text-base-content/60 font-mono');
    meta.appendChild(h('span', '', 'cost ' + fmt(n['Startup Cost']) + '…' + fmt(n['Total Cost'])));
    meta.appendChild(h('span', '', 'est ' + fmt(n['Plan Rows'], 0) + ' rows'));
    if (analyzed) {
      meta.appendChild(h('span', '', 'actual ' + fmt(n['Actual Rows'], 0) + ' rows × ' + fmt(n['Actual Loops'], 0)));
      meta.appendChild(h('span', '', fmt(n['Actual Total Time'], 2) + ' ms'));
      var est = n['Plan Rows'] || 1, act = (n['Actual Rows'] || 0);
      var ratio = act > est ? act / est : est / Math.max(act, 1);
      if (ratio >= 10) meta.appendChild(h('span', 'text-warning', 'row estimate off ×' + fmt(ratio, 0)));
    }
    box.appendChild(meta);

    var details = ['Filter', 'Index Cond', 'Hash Cond', 'Merge Cond', 'Join Filter', 'Recheck Cond', 'Sort Key', 'Group Key'];
    details.forEach(function (k) {
      if (!n[k]) return;
      var v = Array.isArray(n[k]) ? n[k].join(', ') : n[k];
      var line = h('div', 'mt-1 text-[11px] font-mono break-all');
      line.appendChild(h('span', 'text-base-content/45', k + ': '));
      line.appendChild(h('span', '', v));
      box.appendChild(line);
    });
    if (n['Rows Removed by Filter']) {
      box.appendChild(h('div', 'mt-1 text-[11px] text-warning', fmt(n['Rows Removed by Filter'], 0) + ' rows removed by filter'));
    }
    if (n['Node Type'] === 'Seq Scan' && (n['Plan Rows'] || 0) > 10000 && n.Filter) {
      box.appendChild(h('div', 'mt-1 text-[11px] text-warning', 'Tip: a sequential scan with a filter on a large table may benefit from an index on the filtered column.'));
    }

    var share = max > 0 ? selfMetric(n, key) / max : 0;
    var bar = h('span', 'plan-bar');
    bar.style.width = Math.max(share * 100, share > 0 ? 2 : 0) + '%';
    box.appendChild(bar);
    wrap.appendChild(box);

    if (n.Plans && n.Plans.length) {
      var kids = h('div', 'plan-children');
      n.Plans.forEach(function (c) { kids.appendChild(nodeEl(c, key, max, hot, analyzed)); });
      wrap.appendChild(kids);
    }
    return wrap;
  }

  function renderSQLite(steps, container) {
    var byParent = {};
    steps.forEach(function (s) { (byParent[s.parent] = byParent[s.parent] || []).push(s); });
    function build(parent) {
      var list = h('div', parent === 0 ? 'space-y-2' : 'plan-children');
      (byParent[parent] || []).forEach(function (s) {
        var wrap = h('div', '');
        var hot = /^SCAN /.test(s.detail) && !/USING (COVERING )?INDEX/.test(s.detail);
        var box = h('div', 'plan-node' + (hot ? ' plan-node-hot' : ''));
        box.appendChild(h('span', 'font-mono text-[12px]', s.detail));
        if (hot) box.appendChild(h('div', 'mt-1 text-[11px] text-warning', 'Full table scan'));
        wrap.appendChild(box);
        if (byParent[s.id]) wrap.appendChild(build(s.id));
        list.appendChild(wrap);
      });
      return list;
    }
    container.appendChild(build(0));
  }

  window.VisionPlan = {
    render: function (el) {
      el.textContent = '';
      var data;
      try { data = JSON.parse(el.dataset.plan); } catch (e) { el.textContent = el.dataset.plan; return; }
      if (el.dataset.dialect === 'sqlite') renderSQLite(data || [], el);
      else renderPG(data, el);
      var raw = h('details', 'mt-5');
      raw.appendChild(h('summary', 'text-xs text-base-content/50 cursor-pointer', 'Raw plan JSON'));
      raw.appendChild(h('pre', 'code-block mt-2 text-[11px] max-h-96', JSON.stringify(data, null, 2)));
      el.appendChild(raw);
    },
  };
})();
