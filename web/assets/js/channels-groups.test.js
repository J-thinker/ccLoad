const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const test = require('node:test');
const vm = require('node:vm');

function page() {
  const saved = new Map();
  const context = vm.createContext({
    URLSearchParams, filters: {}, channelsSort: { key: 'name', order: 'asc' },
    channelsCurrentPage: 2, channelsPageSize: 20, filteredChannels: [],
    localStorage: { setItem: (key, value) => saved.set(key, value) },
    window: { t: key => key, escapeHtml: value => String(value).replaceAll('<', '&lt;') },
    document: { createElement: () => ({}) }, isTokenChannelsReadOnly: () => false,
    renderChannels() {}, saved
  });
  for (const file of ['channels-groups.js', 'channels-data.js']) {
    vm.runInContext(readFileSync(require.resolve(`./${file}`), 'utf8'), context);
  }
  return context;
}

test('channel group filtering distinguishes all from ungrouped before pagination', () => {
  const ctx = page();
  for (const group of ['all', '0', '12']) {
    ctx.filters.group = group;
    const params = ctx.buildChannelsListParams();
    assert.equal(params.get('group_id'), group === 'all' ? null : group);
    assert.equal(params.get('offset'), '20');
  }
});

test('group sections preserve member order, escape names and remember collapse by ID', () => {
  const ctx = page();
  const grouped = { group_id: 8, group_name: '<untrusted>', group_color: 'red;display:none' };
  const channels = [{ id: 1 }, { ...grouped, id: 3 }, { ...grouped, id: 2 }];
  const rows = [];
  const render = () => ctx.appendGroupedChannels({ appendChild: row => rows.push(row.innerHTML) }, channels, item => rows.push(item.id));
  render();
  assert.deepEqual(rows.filter(Number.isInteger), [3, 2, 1]);
  assert.match(rows[0], /&lt;untrusted>/);
  assert.doesNotMatch(ctx.buildChannelGroupBadge(grouped), /<untrusted>|display:none/);
  ctx.toggleChannelGroupCollapsed('8');
  assert.equal(ctx.saved.get('channels.collapsedGroups'), '["8"]');
  rows.length = 0;
  render();
  assert.deepEqual(rows.filter(Number.isInteger), [1]);
  assert.match(rows[0], /aria-expanded="false"/);
});
