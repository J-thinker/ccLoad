const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const { buildChannelModelListHtml, mountChannelModelSearch } = require('./channels-render.js');

/**
 * @brief 在独立页面上下文运行真实 combobox 和筛选绑定，记录实际挂载的候选行。
 * @param longName 可选的超长模型名。
 * @return 两个输入框和下拉面板的 DOM 桩。
 */
function channelFilters(longName) {
  const element = (id = '') => ({
    id, style: {}, dataset: {}, children: [], events: {}, value: '', scrollTop: 0,
    classList: { add() {}, toggle() {}, contains: () => false },
    addEventListener(type, handler) { this.events[type] = handler; },
    setAttribute(key, value) { this[key] = value; },
    removeAttribute(key) { delete this[key]; },
    set innerHTML(value) { this.children = []; },
    append(...nodes) {
      for (const node of nodes) node.parentElement = this;
      this.children.push(...nodes);
    },
    appendChild(node) {
      node.offsetTop = Number(node.dataset.index || 0) * 40;
      node.offsetHeight = 40;
      this.children.push(node);
    },
    offsetWidth: 160, clientWidth: 158,
    closest(selector) { return selector === '.filter-dropdown-item' ? this.parentElement : null; },
    querySelector: () => null,
    querySelectorAll(selector) {
      if (selector === '.filter-dropdown-item__label') return this.children.map(row => row.children[0]);
      return [];
    },
    getBoundingClientRect: () => ({ width: 160, left: 0, bottom: 40 })
  });
  const ids = ['modelFilter', 'modelFilterDropdown', 'searchInput', 'searchInputDropdown', 'statusFilter'];
  const nodes = Object.fromEntries(ids.map(id => [id, element(id)]));
  const context = vm.createContext({
    CustomEvent: class {}, window: { dispatchEvent() {}, location: { pathname: '/' }, innerWidth: 1024, addEventListener() {}, removeEventListener() {},
      matchMedia: () => ({ matches: false, addEventListener() {} }), t: key => key },
    document: { createRange: () => ({
      selectNodeContents(label) { this.label = label; },
      getBoundingClientRect() { return { width: this.label.textContent.length * 8 }; }
    }), body: element(), documentElement: element(), getElementById: id => nodes[id], createElement: element,
      addEventListener() {}, removeEventListener() {}, querySelectorAll: () => [], querySelector: () => null },
    localStorage: { getItem: () => null }, filters: { model: 'all', search: '' }, loadChannels() {},
    allAvailableModels: Array.from({ length: 5000 }, (_, i) => `model-${i}`),
    allAvailableChannelNames: Array.from({ length: 500 }, (_, i) => `channel-${i}`)
  });
  if (longName) context.allAvailableModels.push(longName);
  vm.runInContext(fs.readFileSync(require.resolve('./ui.js'), 'utf8'), context);
  context.createSearchableCombobox = context.window.createSearchableCombobox;
  vm.runInContext(fs.readFileSync(require.resolve('./channels-filters.js'), 'utf8'), context);
  context.setupFilterListeners();
  return { nodes, filters: context.filters, virtualRowAnchor: context.window.virtualRowAnchor };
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

test('滚动遇到长名不重新量宽或移动菜单，筛选按标题重新量宽', () => {
  const name = 'provider/' + 'long-'.repeat(50) + 'unique-suffix';
  const { nodes, filters } = channelFilters(name);
  const input = nodes.modelFilter;
  const menu = nodes.modelFilterDropdown;
  let reads = 0;
  input.getBoundingClientRect = () => {
    reads++;
    return { width: 160, left: 800, bottom: 40 };
  };
  input.events.mousedown();
  assert.equal(menu.style.width, '160px');
  assert.equal(menu.style.left, '800px');
  menu.scrollTop = 4990 * 40;
  menu.events.scroll();
  assert.equal(menu.children.at(-1).dataset.value, name);
  assert.equal(reads, 1);
  assert.equal(menu.style.width, '160px');
  assert.equal(menu.style.left, '800px');
  input.value = 'UNIQUE-SUFFIX';
  input.events.input();
  assert.equal(reads, 2);
  assert.equal(menu.style.width, '1012px');
  assert.equal(menu.style.left, '6px');
  assert.equal(menu.children.length, 1);
  assert.equal(menu.children[0].children[0].title, name);
  menu.children[0].events.click({ preventDefault() {}, stopPropagation() {} });
  assert.equal(filters.model, name);
  assert.equal(filters.modelExact, true);
});

test('折行时按实际行顶定位，跨过窗口后才按单行留白计算', () => {
  const { virtualRowAnchor } = channelFilters();
  const rows = [400, 440, 600].map((offsetTop, i) => ({ offsetTop, offsetHeight: i === 1 ? 160 : 40 }));
  for (const [top, first, inset] of [[85, 2, 5], [585, 11, 145], [601, 12, 1], [725, 15, 5]]) {
    assert.deepEqual({ ...virtualRowAnchor(rows, 10, top, 40) }, { first, inset });
  }
});

test('摘要只挂载预览；弹层滚动覆盖全部模型，搜索含行内项及末项', t => {
  const names = Array.from({ length: 5000 }, (_, i) => `model-${i}`);
  names[0] = 'Model-1';
  const row = buildChannelModelListHtml(1, names.slice(0, 12), names.length);
  assert.match(row, /data-model-count="5000"/);
  assert.equal(row.match(/class="ch-model-chip"/g).length, 12);
  const copied = [];
  const saved = global.window;
  t.after(() => { global.window = saved; });
  global.window = { virtualRowAnchor: channelFilters().virtualRowAnchor, innerWidth: 1024, t: key => key, copyToClipboard: async name => copied.push(name) };
  const input = { value: '', focus() {}, addEventListener(type, handler) { this[type] = handler; } };
  const count = {};
  const list = {
    classList: { toggle() {} }, style: {},
    get children() {
      return Array.from({ length: 40 }, (_, i) => ({ offsetTop: parseFloat(this.style.paddingTop) + i * 32, offsetHeight: 28 }));
    }
  };
  const results = {
    style: { setProperty(key, value) { this[key] = value; } },
    querySelector: () => list, addEventListener(type, handler) { this[type] = handler; }
  };
  const nodes = { input, '[role="status"]': count, '.ch-model-results': results };
  const popover = {
    querySelector: selector => nodes[selector], style: {}, getBoundingClientRect: () => ({ right: 1100 })
  };
  mountChannelModelSearch(popover, names);
  assert.equal(popover.style.left, '-100px');
  const height = parseFloat(results.style['--model-row-height']);
  const chips = () => Array.from(list.innerHTML.matchAll(/data-model="([^"]+)"/g), m => m[1]);
  const seen = new Set();
  for (let i = 0; i < names.length; i += 7) {
    results.scrollTop = i * height;
    results.scroll();
    const visible = chips();
    assert.ok(visible.length <= 40);
    assert.equal(visible[i - parseFloat(list.style.paddingTop) / height], names[i]);
    assert.equal(parseFloat(list.style.paddingTop) + visible.length * height + parseFloat(list.style.paddingBottom), names.length * height);
    visible.forEach(name => seen.add(name));
  }
  assert.deepEqual([...seen], names);
  const search = value => {
    input.value = value;
    input.input();
    assert.equal(results.scrollTop, 0);
  };
  const enter = { key: 'Enter', preventDefault() {} };
  search('MODEL-4999');
  assert.deepEqual(chips(), ['model-4999']);
  assert.equal(count.textContent, '1 / 5000');
  input.keydown(enter);
  search('MODEL-1');
  input.keydown(enter);
  search('model-1');
  assert.equal(chips()[0], 'model-1');
  input.keydown({ ...enter, isComposing: true });
  input.keydown(enter);
  search('model-');
  input.keydown(enter);
  search('missing');
  assert.equal(list.textContent, 'channels.noMatchingModels');
  input.keydown(enter);
  search('');
  assert.equal(chips()[0], names[0]);
  assert.deepEqual(copied, ['model-4999', 'model-1']);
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
