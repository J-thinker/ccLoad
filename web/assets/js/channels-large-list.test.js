const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const { buildChannelModelListHtml, buildChannelModelPopoverHtml } = require('./channels-render.js');

/**
 * @brief 在独立页面上下文运行真实 combobox 和筛选绑定，记录实际挂载的候选行。
 * @return 两个输入框和下拉面板的 DOM 桩。
 */
function channelFilters() {
  const element = (id = '') => ({
    id, style: {}, dataset: {}, children: [], events: {}, value: '', scrollTop: 0,
    classList: { add() {}, toggle() {}, contains: () => false },
    addEventListener(type, handler) { this.events[type] = handler; },
    setAttribute(key, value) { this[key] = value; },
    removeAttribute(key) { delete this[key]; },
    set innerHTML(value) { this.children = []; },
    append(...nodes) { this.children.push(...nodes); },
    appendChild(node) { this.children.push(node); },
    closest: () => null, querySelector: () => null,
    querySelectorAll(selector) {
      assert.notEqual(selector, '.filter-dropdown-item__label', 'must not measure individual labels');
      return [];
    },
    getBoundingClientRect: () => ({ width: 160, left: 0, bottom: 40 })
  });
  const ids = ['modelFilter', 'modelFilterDropdown', 'searchInput', 'searchInputDropdown', 'statusFilter'];
  const nodes = Object.fromEntries(ids.map(id => [id, element(id)]));
  const context = vm.createContext({
    CustomEvent: class {}, window: { dispatchEvent() {}, location: { pathname: '/' }, innerWidth: 1024, addEventListener() {}, removeEventListener() {},
      matchMedia: () => ({ matches: false, addEventListener() {} }), t: key => key },
    document: { body: element(), documentElement: element(), getElementById: id => nodes[id], createElement: element,
      addEventListener() {}, removeEventListener() {}, querySelectorAll: () => [], querySelector: () => null },
    localStorage: { getItem: () => null }, filters: { model: 'all', search: '' }, loadChannels() {},
    allAvailableModels: Array.from({ length: 5000 }, (_, i) => `model-${i}`),
    allAvailableChannelNames: Array.from({ length: 500 }, (_, i) => `channel-${i}`)
  });
  vm.runInContext(fs.readFileSync(require.resolve('./ui.js'), 'utf8'), context);
  context.createSearchableCombobox = context.window.createSearchableCombobox;
  vm.runInContext(fs.readFileSync(require.resolve('./channels-filters.js'), 'utf8'), context);
  context.setupFilterListeners();
  return { nodes, filters: context.filters };
}

test('大渠道筛选只挂载窗口内的行，滚动、输入与键盘仍可选到末项', () => {
  const { nodes, filters } = channelFilters();
  for (const [id, tail, key] of [['modelFilter', 'model-4999', 'model'], ['searchInput', 'channel-499', 'search']]) {
    const input = nodes[id];
    const menu = nodes[id + 'Dropdown'];
    input.events.mousedown();
    assert.equal(menu.children.length, 40);
    menu.scrollTop = (Number(menu.children[0]['aria-setsize']) - 10) * 40;
    menu.events.scroll();
    assert.equal(menu.children.at(-1).dataset.value, tail);
    input.value = tail.slice(0, 3);
    input.events.input();
    assert.equal(menu.scrollTop, 0);
    assert.equal(menu.children.length, 40);
    input.events.keydown({ key: 'ArrowUp', preventDefault() {} });
    assert.equal(input['aria-activedescendant'], menu.children.at(-1).id);
    input.events.keydown({ key: 'Enter', preventDefault() {} });
    assert.equal(filters[key], tail);
    input.events.mousedown();
    input.value = tail;
    input.events.input();
    assert.equal(menu.children.length, 1);
    assert.equal(menu.children[0].dataset.value, tail);
    input.events.keydown({ key: 'Escape', preventDefault() {} });
  }
});

test('摘要行保留模型总数，分页遍历 2000 个模型不遗漏、不重复', () => {
  const names = Array.from({ length: 2000 }, (_, i) => `model-${i}`);
  const row = buildChannelModelListHtml(1, names.slice(0, 12), names.length);
  assert.match(row, /data-model-count="2000"/);
  assert.equal(row.match(/class="ch-model-chip"/g).length, 12);
  global.window = { t: key => key };
  try {
    const seen = [];
    for (let page = 0; page < Math.ceil(names.length / 48); page++) {
      const html = buildChannelModelPopoverHtml(names, page);
      const chips = Array.from(html.matchAll(/data-model="([^"]+)"/g), m => m[1]);
      assert.ok(chips.length <= 48);
      seen.push(...chips);
    }
    assert.deepEqual(seen, names);
  } finally {
    delete global.window;
  }
});

test('完整请求名按列表快照复用，加载失败可重试', async () => {
  const { loadChannelModelNames } = require('./channels-data.js');
  const row = { id: 7 };
  let requests = 0;
  global.fetchDataWithAuth = async url => {
    assert.equal(url, '/admin/channels/7?models=names');
    if (++requests === 1) throw new Error('offline');
    return ['a', 'b'];
  };
  try {
    await assert.rejects(loadChannelModelNames(row), /offline/);
    const first = loadChannelModelNames(row);
    assert.equal(first, loadChannelModelNames(row));
    assert.deepEqual(await first, ['a', 'b']);
    await loadChannelModelNames(row);
    await loadChannelModelNames({ ...row });
    assert.equal(requests, 3);
  } finally {
    delete global.fetchDataWithAuth;
  }
});
