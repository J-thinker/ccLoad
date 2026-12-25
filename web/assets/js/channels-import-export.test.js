const test = require('node:test');
const assert = require('node:assert/strict');

function withGlobals(overrides, run) {
  const previous = new Map();
  for (const [name, value] of Object.entries(overrides)) {
    previous.set(name, Object.getOwnPropertyDescriptor(global, name));
    Object.defineProperty(global, name, { configurable: true, writable: true, value });
  }
  return (async () => {
    try {
      delete require.cache[require.resolve('./channels-import-export.js')];
      return await run(require('./channels-import-export.js'));
    } finally {
      delete require.cache[require.resolve('./channels-import-export.js')];
      for (const [name, descriptor] of previous) {
        if (descriptor) Object.defineProperty(global, name, descriptor);
        else delete global[name];
      }
    }
  })();
}

test('CSV export requests only the selected channel ids', async () => {
  const NativeURL = global.URL;
  let requestedURL = '';
  let clicked = false;

  await withGlobals({
    window: { t: key => key, showSuccess() {} },
    getSelectedChannelIDs: () => [12, 7, 5],
    fetchWithAuth: async (url) => {
      requestedURL = url;
      return { ok: true, blob: async () => ({}) };
    },
    formatTimestampForFilename: () => '20260808-162810',
    document: {
      body: { appendChild() {}, removeChild() {} },
      createElement: () => ({ click() { clicked = true; } }),
      getElementById: () => null
    },
    URL: class extends NativeURL {
      static createObjectURL() { return 'blob:test'; }
      static revokeObjectURL() {}
    }
  }, async ({ exportSelectedChannelsCSV }) => {
    await exportSelectedChannelsCSV();

    const parsed = new NativeURL(requestedURL, 'http://localhost');
    assert.equal(parsed.pathname, '/admin/channels/export');
    assert.deepEqual(Object.fromEntries(parsed.searchParams), { ids: '12,7,5' });
    assert.equal(clicked, true);
  });
});

test('CSV export aborts without hitting the API when nothing is selected', async () => {
  let requested = false;
  let warned = '';

  await withGlobals({
    window: { t: key => key, showWarning(msg) { warned = msg; } },
    getSelectedChannelIDs: () => [],
    fetchWithAuth: async () => {
      requested = true;
      return { ok: true, blob: async () => ({}) };
    },
    document: { getElementById: () => null }
  }, async ({ exportSelectedChannelsCSV }) => {
    await exportSelectedChannelsCSV();

    assert.equal(requested, false);
    assert.equal(warned, 'channels.batchNoSelection');
  });
});

test('paste switches examples, submits one virtual CSV and renders every row including failures', async () => {
  const nodes = {};
  const node = id => nodes[id] ??= {
    dataset: {}, removeAttribute() {}, addEventListener(type, handler) { this[type] = handler; },
    querySelector: node, querySelectorAll: () => [node('prefix')], showModal() {}
  };
  const mode = node('pasteChannelsMode');
  mode.value = 'keys';
  const form = node('pasteChannelsForm');
  form.elements = { prefix: { value: 'A,"B"' }, url: { value: 'https://api.example.com' }, models: { value: 'a,b' } };
  const input = node('pasteChannelsText');
  const uploads = [];
  await withGlobals({
    document: { getElementById: node }, window: { t: (key, args) => args?.status || key },
    reloadChannelsList: async () => {},
    fetchAPIWithAuth: async (url, { body }) => {
      uploads.push([url, await body.get('file').text()]);
      return { success: true, data: { created: 2, skipped: 1, rows: [
        { line: 1, status: 'created' }, { line: 2, status: 'invalidKey', reason: 'singleKey' }, { line: 3, status: 'created' }
      ] } };
    }
  }, async ({ setupChannelPaste }) => {
    setupChannelPaste();
    node('pasteChannelsBtn').click();
    assert.equal(node('pasteChannelsHint').textContent, 'channels.import.keysHint');
    assert.match(input.placeholder, /^sk-0{48}\nsk-1{48}$/);
    input.value = 'sk-one\r\nbad key\r\nsk-two';
    await form.submit({ preventDefault() {} });
    assert.deepEqual(uploads[0], ['/admin/channels/import?paste=keys', 'name,api_key,urls,models\n' +
      ['sk-one', 'bad key', 'sk-two'].map((key, i) => `"A,""B""-${i + 1}","${key}","[{""url"":""https://api.example.com""}]","a,b"`).join('\n')]);
    assert.equal(node('pasteChannelsResults').textContent, 'channels.import.summary\nchannels.import.created\nchannels.import.invalidKey · channels.import.singleKey\nchannels.import.created');
    mode.value = 'csv';
    mode.change();
    assert.equal(node('prefix').disabled, true);
    assert.equal(node('pasteChannelsHint').textContent, 'channels.import.csvHint');
    assert.equal(input.value, '');
    assert.equal(input.placeholder, 'name,api_key,urls,models,group_name\n' +
      `OpenAI-01,sk-${'0'.repeat(48)},"[{""url"":""https://api.openai.com""}]","gpt-4o,gpt-4o-mini",OpenAI`);
    input.value = input.placeholder;
    await form.submit({ preventDefault() {} });
    assert.deepEqual(uploads[1], ['/admin/channels/import?paste=csv', input.placeholder]);
  });
});


test('CSV file keeps individual errors and uncommitted rows on batch failure', async () => {
  const output = {};
  await withGlobals({
    document: { getElementById: id => id === 'csvImportResults' ? output : null },
    window: { t: (key, args) => args ? `${args.line}:${args.status}` : key },
    fetchAPIWithAuth: async () => ({ success: false, error: 'validation failed', data: { rows: [
      { line: 2, status: 'failed', reason: 'notCommitted' }, { line: 4, status: 'failed', error: 'missing models' }
    ] } })
  }, async ({ handleImportCSV }) => {
    await handleImportCSV({ target: { files: [new File([''], 'test.csv')] } });
    assert.equal(output.textContent, 'validation failed\n2:channels.import.failed · channels.import.notCommitted\n4:channels.import.failed · missing models');
  });
});
