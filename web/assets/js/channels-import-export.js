/**
 * @brief 绑定渠道导入菜单的文件和粘贴入口。
 */
function setupImportExport() {
  setupChannelPaste();
  const importBtn = document.getElementById('importCsvBtn');
  const importInput = document.getElementById('importCsvInput');

  if (importBtn && importInput) {
    importBtn.addEventListener('click', () => {
      if (window.pauseBackgroundAnimation) window.pauseBackgroundAnimation();
      importInput.click();
    });

    importInput.addEventListener('change', (event) => {
      if (window.resumeBackgroundAnimation) window.resumeBackgroundAnimation();
      handleImportCSV(event, importBtn);
    });

    importInput.addEventListener('cancel', () => {
      if (window.resumeBackgroundAnimation) window.resumeBackgroundAnimation();
    });
  }
}

async function exportSelectedChannelsCSV() {
  const channelIDs = typeof getSelectedChannelIDs === 'function' ? getSelectedChannelIDs() : [];
  if (channelIDs.length === 0) {
    if (window.showWarning) window.showWarning(window.t('channels.batchNoSelection'));
    return;
  }

  const exportButton = document.getElementById('batchExportChannelsBtn');
  if (exportButton) exportButton.setAttribute('aria-busy', 'true');
  if (typeof setBatchChannelOperationBusy === 'function') setBatchChannelOperationBusy(true);
  try {
    const res = await fetchWithAuth(`/admin/channels/export?ids=${channelIDs.join(',')}`);
    if (!res.ok) {
      const errorText = await res.text();
      throw new Error(errorText || window.t('channels.import.exportHttpFailed', { status: res.status }));
    }

    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `channels-${formatTimestampForFilename()}.csv`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);

    if (window.showSuccess) window.showSuccess(window.t('channels.msg.exportSuccess'));
  } catch (err) {
    console.error('Export CSV failed', err);
    if (window.showError) window.showError(err.message || window.t('channels.msg.exportFailed'));
  } finally {
    if (exportButton) exportButton.removeAttribute('aria-busy');
    if (typeof setBatchChannelOperationBusy === 'function') setBatchChannelOperationBusy(false);
  }
}

function updateCSVImportProgress(state, fileName = '') {
  const container = document.getElementById('csvImportProgress');
  const progress = document.getElementById('csvImportProgressBar');
  const detail = document.getElementById('csvImportProgressDetail');
  if (!container || !progress || !detail) return;

  container.hidden = false;
  container.dataset.kind = state;
  progress.max = 1;
  if (state === 'pending') {
    progress.removeAttribute('value');
    detail.textContent = window.t('channels.import.progressPreparing', { file: fileName });
    return;
  }

  progress.value = 1;
  detail.textContent = window.t(
    state === 'success' ? 'channels.import.progressComplete' : 'channels.import.progressFailed'
  );
}

/**
 * @brief 将单 Key 行补齐为渠道 CSV；已是 CSV 的文本原样提交，交由服务端解析。
 * @param mode 粘贴格式
 * @param text 原始文本
 * @param fields 单 Key 模式共享的表单字段
 * @return 虚拟 CSV 文件，保留空行便于定位结果
 */
function pastedChannelsFile(mode, text, fields) {
  if (mode === 'keys') {
    const prefix = fields.prefix.value.trim();
    const urls = JSON.stringify([{ url: fields.url.value.trim() }]);
    const models = fields.models.value.trim();
    const rows = text.split(/\r?\n/).map((line, index) => {
      const key = line.trim();
      if (!key) return '';
      return [`${prefix}-${index + 1}`, key, urls, models]
        .map(value => `"${value.replaceAll('"', '""')}"`).join(',');
    });
    text = `name,api_key,urls,models\n${rows.join('\n')}`;
  }
  return new File([text], 'paste.csv', { type: 'text/csv' });
}

/**
 * @brief 切换粘贴格式时同步必填字段、示例和说明，关闭时清除凭证。
 */
function setupChannelPaste() {
  const dialog = document.getElementById('pasteChannelsDialog');
  if (!dialog) return;
  const form = document.getElementById('pasteChannelsForm');
  const mode = document.getElementById('pasteChannelsMode');
  const defaults = document.getElementById('pasteChannelsDefaults');
  const input = document.getElementById('pasteChannelsText');
  const hint = document.getElementById('pasteChannelsHint');
  const results = document.getElementById('pasteChannelsResults');
  const submit = form.querySelector('button[type="submit"]');
  const update = () => {
    const keys = mode.value === 'keys';
    defaults.hidden = !keys;
    for (const field of defaults.querySelectorAll('input')) field.disabled = !keys;
    hint.dataset.i18n = `channels.import.${mode.value}Hint`;
    hint.textContent = window.t(hint.dataset.i18n);
    input.placeholder = keys ? `sk-${'0'.repeat(48)}\nsk-${'1'.repeat(48)}`
      : `name,api_key,urls,models,group_name\nOpenAI-01,sk-${'0'.repeat(48)},"[{""url"":""https://api.openai.com""}]","gpt-4o,gpt-4o-mini",OpenAI`;
    input.value = '';
    results.textContent = '';
  };
  document.getElementById('pasteChannelsBtn').addEventListener('click', () => {
    update();
    dialog.showModal();
  });
  mode.addEventListener('change', update);
  dialog.querySelector('.close-btn').addEventListener('click', () => dialog.close());
  dialog.addEventListener('close', () => { input.value = ''; });
  form.addEventListener('submit', async event => {
    event.preventDefault();
    if (submit.disabled || !input.value.trim()) return;
    const file = pastedChannelsFile(mode.value, input.value, form.elements);
    input.value = '';
    results.textContent = window.t('channels.import.progressPreparing', { file: file.name });
    mode.disabled = input.readOnly = true;
    try {
      await importChannelsCSV(file, submit, mode.value, results);
    } finally {
      mode.disabled = input.readOnly = false;
    }
  });
}

/**
 * @brief 读取所选文件并重置选择器，允许再次选择同一文件。
 * @param event 文件选择事件
 * @param importBtn 导入按钮
 * @return 导入完成的 Promise
 */
async function handleImportCSV(event, importBtn) {
  const file = event.target.files?.[0];
  event.target.value = '';
  if (file) await importChannelsCSV(file, importBtn);
}

/**
 * @brief 文件与粘贴共用上传、统计和列表刷新，粘贴时展示每行结果。
 * @param file 渠道 CSV 文件
 * @param importBtn 上传期间禁用的按钮
 * @param mode 粘贴格式，文件导入时为空
 * @param results 粘贴结果区域
 * @return 导入及列表刷新完成的 Promise
 */
async function importChannelsCSV(file, importBtn, mode = '', results = null) {
  const formData = new FormData();
  formData.append('file', file);

  if (importBtn) importBtn.disabled = true;
  const output = results || document.getElementById('csvImportResults');
  if (!results) {
    if (output) output.textContent = '';
    updateCSVImportProgress('pending', file.name);
  }

  try {
    const resp = await fetchAPIWithAuth('/admin/channels/import' + (mode ? `?paste=${mode}` : ''), {
      method: 'POST',
      body: formData
    });

    const summary = resp.data || {};
    const rows = summary.rows || [];
    const failed = rows.filter(row => row.status === 'failed' || row.status === 'invalidKey').length;
    const skipped = rows.length ? rows.filter(row => row.status === 'duplicate' || row.status === 'empty').length : summary.skipped || 0;
    const message = resp.success ? window.t('channels.import.summary', {
      created: summary.created || 0, updated: summary.updated || 0, skipped, failed
    }) : resp.error || window.t('channels.msg.importFailed');
    if (output) {
      const lines = rows.map(row => {
        const status = window.t(`channels.import.${row.status}`);
        const reason = row.reason ? window.t(`channels.import.${row.reason}`) : '';
        const expiry = row.expires_at && oauthExpiryLabel(row.expires_at);
        return [window.t('channels.import.line', { line: row.line, status }), reason, row.error, expiry?.text].filter(Boolean).join(' · ');
      });
      output.textContent = [message, ...lines].join('\n');
    }
    if (!results) updateCSVImportProgress(resp.success ? 'success' : 'error');
    if (!resp.success) {
      window.showError?.(message);
      return;
    }
    if (failed || summary.errors?.length) window.showWarning?.(message);
    else if (!results) window.showSuccess?.(message);
    if (typeof loadChannelGroups === 'function') await loadChannelGroups();
    await reloadChannelsList();
  } catch (err) {
    if (!results) updateCSVImportProgress('error');
    if (output) output.textContent = err.message || window.t('channels.msg.importFailed');
    if (window.showError) window.showError(err.message || window.t('channels.msg.importFailed'));
  } finally {
    if (importBtn) importBtn.disabled = false;
  }
}

if (typeof module !== 'undefined' && module.exports) {
  module.exports = { setupImportExport, setupChannelPaste, exportSelectedChannelsCSV, handleImportCSV };
}
