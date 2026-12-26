let isPaused = false;
let isAutoPlay = false;
let selectedRotID = 0;
let editingStepID = 0;
let currentSteps = [];
let editingEventID = 0;
let currentEvents = [];
let nextEventAtLabel = '';
let nextEventSeconds = -1;
let cachedEventLogs = [];

let allCategories = [];
let mgrPage = 1;
let mgrTotal = 0;
const mgrLimit = 100;
let browserTargetInput = '';
let browserDirsOnly = false;
let browserParent = '';
let initialAudioDevice = '';
let initialWebPort = 8080;

let cueLoopStopHandler = null;

let cartPages = [];
let selectedCartPageID = parseInt(localStorage.getItem('goradio_cw_page') || '0') || 0;
let cartActiveKeys = [];
let editingCartSlot = 0;
let cartEditMode = false;

let multiEventSteps = [];
let multiCachedRotations = [];
let multiCachedInputDevs = [];

let draggedQueueIdx = -1;
let draggedMultiStepIdx = -1;
let draggedRotStepIdx = -1;

const cueGainNodes = {};

const EQ_LABELS = ['31 Hz', '62 Hz', '125 Hz', '250 Hz', '500 Hz', '1 kHz', '2 kHz', '4 kHz', '8 kHz', '16 kHz'];
const EQ_PRESETS = {
  flat:      [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
  broadcast: [3.5, 2.5, 1.0, -1.5, -1.0, 1.0, 2.5, 3.5, 4.0, 3.0],
  vocal:     [-3.0, -2.0, -1.0, 1.5, 3.0, 3.5, 3.0, 1.5, 0, -1.0],
  bass:      [6.0, 5.0, 3.5, 1.5, 0, 0, 0, 0, 0, 0],
  treble:    [0, 0, 0, 0, 0, 1.0, 2.5, 4.0, 5.5, 6.0]
};

// Maps keyboard keys to Cartwall slots 1..24 (two rows of 12 keys)
const CARTWALL_HOTKEYS = [
  '1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '-', '=',
  'q', 'w', 'e', 'r', 't', 'y', 'u', 'i', 'o', 'p', '[', ']'
];

document.addEventListener('keydown', (e) => {
  // Ignore modifier combinations (Ctrl+R, Alt+Tab, etc.)
  if (e.ctrlKey || e.metaKey || e.altKey || e.repeat) return;

  // Never trigger while typing in any input, select, or textarea
  const tag = (e.target?.tagName || '').toUpperCase();
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || e.target?.isContentEditable) return;

  // Only fire when the Cartwall tab is visible and Edit Mode is OFF
  const cwTab = document.getElementById('tab-cartwall');
  if (!cwTab || !cwTab.classList.contains('active') || cartEditMode) return;

  // Do not fire if any modal is open
  const anyModalOpen = ['cw-modal', 'browser-modal', 'event-modal', 'step-modal', 'steps-list-modal', 'scan-modal', 'stream-modal', 'linein-modal', 'cat-modal']
    .some(id => {
      const el = document.getElementById(id);
      return el && el.style.display !== 'none' && el.style.display !== '';
    });
  if (anyModalOpen) return;

  const keyIdx = CARTWALL_HOTKEYS.indexOf(e.key.toLowerCase());
  if (keyIdx !== -1) {
    e.preventDefault();
    onCartPadClick(keyIdx + 1);
  }
});

const MULTI_ACTION_OPTIONS = [
  { val: 'say_time',             label: 'Say Current Time (Overlay)' },
  { val: 'play_file',            label: 'Play Audio File (Next)' },
  { val: 'play_audio_solo',      label: 'Play Audio File (Now / Interrupt)' },
  { val: 'play_category',        label: 'Play Track from Category' },
  { val: 'play_stream',          label: 'Play Streaming Media URL' },
  { val: 'play_linein',          label: 'Play Microphone / Line-In' },
  { val: 'switch_rotation',      label: 'Switch Active Rotation' },
  { val: 'toggle_announcements', label: 'Enable / Disable Announcements' },
  { val: 'toggle_event',         label: 'Enable / Disable Event' },
  { val: 'set_volume',           label: 'Set Volume (0-100)' },
  { val: 'set_output_gain',      label: 'Set Output Gain (0-24 dB)' },
  { val: 'scan_folder',          label: 'Scan Music Folder' },
  { val: 'clean_missing',        label: 'Clean Missing Tracks' },
  { val: 'skip_track',           label: 'Skip Current Track' },
  { val: 'script',               label: 'Run External Script' }
];

function getMultiStepPlaceholder(at) {
  switch (at) {
    case 'say_time':             return 'SayTime folder (blank = default)';
    case 'play_file':
    case 'play_audio_solo':      return 'Audio file path (C:/audio/promo.mp3)';
    case 'play_category':        return 'Category name (e.g. Jingles)';
    case 'play_stream':          return 'Stream URL (https://...)';
    case 'play_linein':          return 'Input device (or default)';
    case 'switch_rotation':      return 'Rotation name';
    case 'toggle_announcements': return 'true or false';
    case 'toggle_event':         return 'Event name (enables; or JSON {"event_name":"...","enabled":false})';
    case 'set_volume':           return 'Volume 0 - 100 (e.g. 60)';
    case 'set_output_gain':      return 'Output Gain 0 - 24 dB (e.g. 12)';
    case 'scan_folder':          return 'Folder path to scan';
    case 'clean_missing':
    case 'skip_track':           return '(No parameter needed)';
    default:                     return 'Script path (C:/scripts/task.ps1)';
  }
}

function onMultiStepDragStart(e, idx) {
  draggedMultiStepIdx = idx;
  e.dataTransfer.effectAllowed = 'move';
}

function onMultiStepDragOver(e) {
  e.preventDefault();
  e.dataTransfer.dropEffect = 'move';
  document.querySelectorAll('.multi-step-row').forEach(r => r.classList.remove('drag-over'));
  e.currentTarget.classList.add('drag-over');
}

function onMultiStepDragLeave(e) {
  e.currentTarget.classList.remove('drag-over');
}

function onMultiStepDrop(e, targetIdx) {
  e.preventDefault();
  document.querySelectorAll('.multi-step-row').forEach(r => r.classList.remove('drag-over'));
  const fromIdx = draggedMultiStepIdx;
  draggedMultiStepIdx = -1;
  if (fromIdx < 0 || fromIdx === targetIdx) return;

  const [moved] = multiEventSteps.splice(fromIdx, 1);
  multiEventSteps.splice(targetIdx, 0, moved);
  renderMultiEventSteps();
}

function onMultiStepDragEnd() {
  draggedMultiStepIdx = -1;
  document.querySelectorAll('.multi-step-row').forEach(r => r.classList.remove('drag-over'));
}

function onQueueDragStart(e, idx) {
  draggedQueueIdx = idx;
  e.dataTransfer.effectAllowed = 'move';
  e.dataTransfer.setData('text/plain', String(idx));
}

function onQueueDragOver(e) {
  e.preventDefault();
  e.dataTransfer.dropEffect = 'move';
  const tr = e.currentTarget;
  document.querySelectorAll('#queue-body tr').forEach(r => r.classList.remove('drag-over'));
  tr.classList.add('drag-over');
}

function onQueueDragLeave(e) {
  e.currentTarget.classList.remove('drag-over');
}

async function onQueueDrop(e, targetIdx) {
  e.preventDefault();
  document.querySelectorAll('#queue-body tr').forEach(r => r.classList.remove('drag-over'));
  const fromIdx = draggedQueueIdx;
  draggedQueueIdx = -1;
  if (fromIdx < 0 || fromIdx === targetIdx) return;

  const delta = targetIdx - fromIdx;
  await post(`/api/queue/move?index=${fromIdx}&delta=${delta}`);
}

function onQueueDragEnd() {
  draggedQueueIdx = -1;
  document.querySelectorAll('#queue-body tr').forEach(r => r.classList.remove('drag-over'));
}

async function ensureMultiBuilderData() {
  const [catRes, rotRes, devRes] = await Promise.all([
    fetch('/api/categories'),
    fetch('/api/rotations'),
    fetch('/api/input-devices')
  ]);
  allCategories = (await catRes.json()) || [];
  multiCachedRotations = (await rotRes.json()) || [];
  multiCachedInputDevs = devRes.ok ? ((await devRes.json()) || []) : [];
}

function browseMultiStepFile(idx, dirsOnly) {
  const hiddenId = `multi-browse-target-${idx}`;
  let inp = document.getElementById(hiddenId);
  if (!inp) {
    inp = document.createElement('input');
    inp.type = 'hidden';
    inp.id = hiddenId;
    document.body.appendChild(inp);
  }
  // Sync hidden input back to multiEventSteps when browser closes
  const origClose = window.closeBrowser;
  window.closeBrowser = function () {
    if (browserTargetInput === hiddenId && multiEventSteps[idx]) {
      multiEventSteps[idx].action_param = inp.value;
      renderMultiEventSteps();
    }
    window.closeBrowser = origClose;
    origClose();
  };
  openBrowser(hiddenId, dirsOnly);
}

function renderMultiEventSteps() {
  const wrap = document.getElementById('ev-multi-steps');
  if (!wrap) return;

  if (multiEventSteps.length === 0) {
    wrap.innerHTML = '<div style="font-size:0.84rem; color:#80868b;">No steps yet. Click "+ Add Step" to build a sequence.</div>';
    return;
  }

  wrap.innerHTML = multiEventSteps.map((st, idx) => {
    const opts = MULTI_ACTION_OPTIONS.map(o =>
      `<option value="${o.val}" ${o.val === st.action_type ? 'selected' : ''}>${o.label}</option>`
    ).join('');

    let paramControl = '';

    if (st.action_type === 'play_category') {
      const catOpts = allCategories.map(c =>
        `<option value="${escHtml(c.name)}" ${c.name === st.action_param ? 'selected' : ''}>${escHtml(c.name)}</option>`
      ).join('');
      if (!st.action_param && allCategories.length > 0) st.action_param = allCategories[0].name;
      paramControl = `<select onchange="updateMultiStepField(${idx}, 'action_param', this.value)" style="flex:1; min-width:160px; margin-right:0;">${catOpts}</select>`;

    } else if (st.action_type === 'switch_rotation') {
      const rotOpts = multiCachedRotations.map(r =>
        `<option value="${escHtml(r.name)}" ${r.name === st.action_param ? 'selected' : ''}>${escHtml(r.name)}</option>`
      ).join('');
      if (!st.action_param && multiCachedRotations.length > 0) st.action_param = multiCachedRotations[0].name;
      paramControl = `<select onchange="updateMultiStepField(${idx}, 'action_param', this.value)" style="flex:1; min-width:160px; margin-right:0;">${rotOpts}</select>`;

    } else if (st.action_type === 'toggle_announcements') {
      const curVal = (st.action_param === 'false') ? 'false' : 'true';
      st.action_param = curVal;
      paramControl = `
        <select onchange="updateMultiStepField(${idx}, 'action_param', this.value)" style="flex:1; min-width:160px; margin-right:0;">
          <option value="true" ${curVal === 'true' ? 'selected' : ''}>Enable Announcements</option>
          <option value="false" ${curVal === 'false' ? 'selected' : ''}>Disable Announcements</option>
        </select>`;

    } else if (st.action_type === 'toggle_event') {
      let curName = '';
      let curEnabled = false;
      if (st.action_param && st.action_param.startsWith('{')) {
        try {
          const parsed = JSON.parse(st.action_param);
          curName = parsed.event_name || '';
          curEnabled = !!parsed.enabled;
        } catch (_) {}
      } else {
        curName = st.action_param || '';
      }
      const otherEvs = currentEvents.filter(ev => ev.id !== editingEventID);
      if (!curName && otherEvs.length > 0) curName = otherEvs[0].name;
      st.action_param = JSON.stringify({ event_name: curName, enabled: curEnabled });

      const evOpts = otherEvs.map(ev =>
        `<option value="${escHtml(ev.name)}" ${ev.name === curName ? 'selected' : ''}>${escHtml(ev.name)}</option>`
      ).join('');
      paramControl = `
        <select onchange="updateMultiToggleEvent(${idx}, this.value, null)" style="flex:1; min-width:130px; margin-right:0;">${evOpts}</select>
        <select onchange="updateMultiToggleEvent(${idx}, null, this.value === 'true')" style="width:95px; margin-right:0;">
          <option value="true" ${curEnabled ? 'selected' : ''}>Enable</option>
          <option value="false" ${!curEnabled ? 'selected' : ''}>Disable</option>
        </select>`;
    } else if (st.action_type === 'play_linein') {
      const curDev = st.action_param || 'default';
      st.action_param = curDev;
      const devOpts = ['<option value="default">Default OS Microphone / Line-In</option>']
        .concat(multiCachedInputDevs.map(d =>
          `<option value="${escHtml(d)}" ${d === curDev ? 'selected' : ''}>${escHtml(d)}</option>`
        )).join('');
      paramControl = `<select onchange="updateMultiStepField(${idx}, 'action_param', this.value)" style="flex:1; min-width:160px; margin-right:0;">${devOpts}</select>`;

    } else {
      const noParam = (st.action_type === 'clean_missing' || st.action_type === 'skip_track');
      const canBrowse = ['play_file', 'play_audio_solo', 'scan_folder', 'script', 'say_time'].includes(st.action_type);
      const dirsOnly = (st.action_type === 'scan_folder' || st.action_type === 'say_time');
      let displayVal = st.action_param || '';
      if (displayVal.startsWith('{')) {
        try {
          const parsed = JSON.parse(displayVal);
          displayVal = parsed.file || parsed.path || parsed.dir || parsed.directory || parsed.url || '';
        } catch (_) {}
      }
      paramControl = `
        <input type="text" value="${escHtml(displayVal)}"
               placeholder="${getMultiStepPlaceholder(st.action_type)}"
               ${noParam ? 'disabled' : ''}
               oninput="updateMultiStepField(${idx}, 'action_param', this.value)"
               style="flex:1; min-width:140px; margin-right:0;">
        ${canBrowse ? `<button type="button" onclick="browseMultiStepFile(${idx}, ${dirsOnly})" style="padding:5px 8px;">...</button>` : ''}`;
    }

    return `
      <div class="multi-step-row" draggable="true"
           ondragstart="onMultiStepDragStart(event, ${idx})"
           ondragover="onMultiStepDragOver(event)"
           ondragleave="onMultiStepDragLeave(event)"
           ondrop="onMultiStepDrop(event, ${idx})"
           ondragend="onMultiStepDragEnd()"
           style="display:flex; gap:6px; align-items:center; flex-wrap:wrap; background:#1c1f24; padding:8px; border:1px solid #2d323b; border-radius:5px;">
        <span class="drag-handle" title="Drag to reorder">&#8942;&#8942;</span>
        <span class="badge" style="min-width:22px; text-align:center;">#${idx + 1}</span>
        <select onchange="updateMultiStepField(${idx}, 'action_type', this.value); updateMultiStepField(${idx}, 'action_param', ''); renderMultiEventSteps();" style="margin-right:0; max-width:205px;">
          ${opts}
        </select>
        ${paramControl}
        <input type="number" min="0" step="0.5" value="${st.delay_sec || ''}"
               placeholder="Delay (s)" title="Optional pause in seconds before this step runs"
               oninput="updateMultiStepField(${idx}, 'delay_sec', parseFloat(this.value) || 0)"
               style="width:82px; margin-right:0;">
        <div style="display:flex; gap:4px;">
          <button type="button" onclick="moveMultiStep(${idx}, -1)" ${idx === 0 ? 'disabled' : ''} style="padding:3px 7px;" title="Move Up">&uarr;</button>
          <button type="button" onclick="moveMultiStep(${idx}, 1)" ${idx === multiEventSteps.length - 1 ? 'disabled' : ''} style="padding:3px 7px;" title="Move Down">&darr;</button>
          <button type="button" class="danger" onclick="removeMultiStep(${idx})" style="padding:3px 7px;" title="Remove Step">&times;</button>
        </div>
      </div>`;
  }).join('');
}

function addMultiEventStep(actionType = 'say_time', actionParam = '', delaySec = 0) {
  multiEventSteps.push({ action_type: actionType, action_param: actionParam, delay_sec: delaySec });
  renderMultiEventSteps();
}

function updateMultiStepField(idx, field, val) {
  if (multiEventSteps[idx]) multiEventSteps[idx][field] = val;
}

function updateMultiToggleEvent(idx, newName, newEnabled) {
  const st = multiEventSteps[idx];
  if (!st) return;
  let obj = { event_name: '', enabled: false };
  if (st.action_param && st.action_param.startsWith('{')) {
    try { obj = JSON.parse(st.action_param); } catch (_) {}
  }
  if (newName !== null) obj.event_name = newName;
  if (newEnabled !== null) obj.enabled = newEnabled;
  st.action_param = JSON.stringify(obj);
}

function moveMultiStep(idx, delta) {
  const target = idx + delta;
  if (target < 0 || target >= multiEventSteps.length) return;
  [multiEventSteps[idx], multiEventSteps[target]] = [multiEventSteps[target], multiEventSteps[idx]];
  renderMultiEventSteps();
}

function removeMultiStep(idx) {
  multiEventSteps.splice(idx, 1);
  renderMultiEventSteps();
}

function toggleCartEditMode() {
  cartEditMode = !cartEditMode;
  const btn = document.getElementById('btn-cw-edit');
  if (btn) {
    btn.textContent = cartEditMode ? 'Edit Mode: ON (Done)' : 'Edit Pads: OFF';
    btn.className = cartEditMode ? 'primary' : '';
  }
  renderCartwall();
}

function renderEQSliders(bands) {
  const wrap = document.getElementById('eq-sliders-wrap');
  if (!wrap) return;
  const vals = (Array.isArray(bands) && bands.length === 10) ? bands : EQ_PRESETS.flat;
  wrap.innerHTML = EQ_LABELS.map((lbl, i) => {
    const v = Number(vals[i] || 0);
    const fmt = (v > 0 ? `+${v.toFixed(1)}` : v.toFixed(1)) + ' dB';
    return `
      <div style="display:flex; flex-direction:column; align-items:center; gap:8px; width:58px; flex-shrink:0;">
        <span id="eq-val-${i}" style="font-size:0.78rem; font-variant-numeric:tabular-nums; color:#8ab4f8; font-weight:600; width:100%; text-align:center;">${fmt}</span>
        <div style="position:relative; height:150px; width:100%; display:flex; align-items:center; justify-content:center;">
          <div style="position:absolute; left:8px; right:8px; top:50%; height:1px; background:#3b424e; pointer-events:none;"></div>
          <input id="eq-band-${i}" type="range" min="-12" max="12" step="0.5" value="${v}" list="eq-ticks"
                 style="writing-mode:vertical-lr; direction:rtl; height:150px; width:24px; cursor:pointer; position:relative; z-index:1; margin:0;"
                 oninput="onEQSliderInput(${i}, this.value)"
                 ondblclick="this.value=0; onEQSliderInput(${i}, 0);">
        </div>
        <span style="font-size:0.78rem; color:#b0b3b8; font-weight:600; width:100%; text-align:center;">${lbl}</span>
      </div>`;
  }).join('');
}

function onEQSliderInput(idx, val) {
  const v = parseFloat(val) || 0;
  const el = document.getElementById(`eq-val-${idx}`);
  if (el) el.textContent = (v > 0 ? `+${v.toFixed(1)}` : v.toFixed(1)) + ' dB';
}

function applyEQPreset(name) {
  const curve = EQ_PRESETS[name] || EQ_PRESETS.flat;
  curve.forEach((v, i) => {
    const inp = document.getElementById(`eq-band-${i}`);
    if (inp) {
      inp.value = v;
      onEQSliderInput(i, v);
    }
  });
}

async function loadEqualizer() {
  const res = await fetch('/api/config');
  const cfg = await res.json();
  const en = document.getElementById('eq-enabled');
  if (en) en.checked = !!cfg.eq_enabled;
  renderEQSliders(cfg.eq_bands);
}

async function saveEqualizer() {
  const res = await fetch('/api/config');
  const cfg = await res.json();
  cfg.eq_enabled = !!document.getElementById('eq-enabled').checked;
  cfg.eq_bands = EQ_LABELS.map((_, i) => parseFloat(document.getElementById(`eq-band-${i}`).value) || 0);
  await post('/api/config', cfg);
  alert('Equalizer settings saved!');
}

async function updateStreamStatus() {
  try {
    const res = await fetch('/api/stream/status');
    if (!res.ok) return;
    const st = await res.json();
    const bar = document.getElementById('stream-bar');
    if (!bar) return;

    if (!st.stream_enabled && !st.icecast_enabled) {
      bar.style.display = 'none';
      return;
    }
    bar.style.display = 'flex';

    const listBadge = document.getElementById('stream-listener-badge');
    listBadge.style.display = st.stream_enabled ? 'inline-block' : 'none';
    listBadge.textContent = `Listeners: ${st.listener_count || 0}`;

    const icBadge = document.getElementById('icecast-status-badge');
    if (st.icecast_enabled) {
      icBadge.style.display = 'inline-block';
      icBadge.textContent = st.icecast_connected ? 'Icecast: Connected' : 'Icecast: Connecting...';
      icBadge.style.color = st.icecast_connected ? '#81c995' : '#f28b82';
    } else {
      icBadge.style.display = 'none';
    }

    const urlInput = document.getElementById('stream-public-url');
    if (st.stream_enabled) {
      urlInput.style.display = 'inline-block';
      if (!urlInput.value) urlInput.value = st.stream_url || `${window.location.origin}/stream.mp3`;
    } else {
      urlInput.style.display = 'none';
    }
  } catch (e) {}
}

function copyStreamURL() {
  const input = document.getElementById('stream-public-url');
  if (!input || !input.value) return;
  navigator.clipboard?.writeText(input.value);
  input.select();
}

function toggleMiniStreamPlayer() {
  const audio = document.getElementById('mini-stream-audio');
  const btn = document.getElementById('btn-mini-listen');
  if (!audio || !btn) return;

  if (!audio.paused) {
    audio.pause();
    audio.src = '';
    btn.innerHTML = '&#9654; Listen Live';
  } else {
    // Cache-buster query param forces browser to open a fresh live edge stream
    audio.src = `/stream.mp3?t=${Date.now()}`;
    audio.play().then(() => {
      btn.innerHTML = '&#9632; Stop Stream';
    }).catch(() => {});
  }
}

function ensureCueAudioBoost(prefix) {
  const audio = document.getElementById(prefix + '-cue-audio');
  if (!audio) return;
  if (!cueGainNodes[prefix]) {
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (AudioCtx) {
      const ctx = new AudioCtx();
      const src = ctx.createMediaElementSource(audio);
      const gain = ctx.createGain();
      src.connect(gain);
      gain.connect(ctx.destination);
      cueGainNodes[prefix] = { ctx, gain };
    }
  }
  if (cueGainNodes[prefix]) {
    if (cueGainNodes[prefix].ctx.state === 'suspended') {
      cueGainNodes[prefix].ctx.resume();
    }
    const mult = parseFloat(document.getElementById(prefix + '-cue-boost')?.value) || 2;
    cueGainNodes[prefix].gain.gain.value = mult;
  }
}

function setCueSpeed(prefix, rate) {
  const audio = document.getElementById(prefix + '-cue-audio');
  if (!audio) return;
  audio.preservesPitch = true;
  audio.playbackRate = parseFloat(rate) || 1.0;
}

function setCueBoost(prefix, mult) {
  ensureCueAudioBoost(prefix);
  if (cueGainNodes[prefix]) {
    cueGainNodes[prefix].gain.gain.value = parseFloat(mult) || 1.0;
  }
}

function loadCuePreview(prefix) {
  const path = document.getElementById(prefix === 'cw' ? 'cw-param-text' : 'ev-param-text').value.trim();
  const audio = document.getElementById(prefix + '-cue-audio');
  if (!path || !audio) return;
  ensureCueAudioBoost(prefix);
  setCueSpeed(prefix, document.getElementById(prefix + '-cue-speed')?.value || '1');
  audio.src = '/api/audio-preview?path=' + encodeURIComponent(path);
  audio.load();
  audio.play().catch(() => {});
}

function markCuePoint(prefix, which) {
  const audio = document.getElementById(prefix + '-cue-audio');
  if (!audio || isNaN(audio.currentTime)) return;
  const val = audio.currentTime.toFixed(2);
  document.getElementById(prefix + '-' + which + '-sec').value = val;
}

function testCueSlice(prefix) {
  const audio = document.getElementById(prefix + '-cue-audio');
  const path = document.getElementById(prefix === 'cw' ? 'cw-param-text' : 'ev-param-text').value.trim();
  if (!audio || !path) return;

  ensureCueAudioBoost(prefix);
  setCueSpeed(prefix, document.getElementById(prefix + '-cue-speed')?.value || '1');

  const expectedSrc = '/api/audio-preview?path=' + encodeURIComponent(path);
  if (!audio.src.endsWith(expectedSrc)) {
    audio.src = expectedSrc;
  }

  const startSec = parseFloat(document.getElementById(prefix + '-start-sec').value) || 0;
  const endSec = parseFloat(document.getElementById(prefix + '-end-sec').value) || 0;
  const loop = document.getElementById(prefix + '-loop')?.checked || false;

  if (cueLoopStopHandler) {
    audio.removeEventListener('timeupdate', cueLoopStopHandler);
  }
  cueLoopStopHandler = () => {
    if (endSec > startSec && audio.currentTime >= endSec) {
      if (loop) {
        audio.currentTime = startSec;
      } else {
        audio.pause();
        audio.src = '';
      }
    }
  };
  audio.addEventListener('timeupdate', cueLoopStopHandler);
  audio.currentTime = startSec;
  audio.play().catch(() => {});
}

function renderAutoPlayButton() {
  const btn = document.getElementById('btn-autoplay');
  if (btn) {
    btn.textContent = isAutoPlay ? 'Auto-Play: ON' : 'Auto-Play: OFF';
    btn.className = isAutoPlay ? 'primary' : 'danger';
  }

  const badge = document.getElementById('np-manual');
  if (badge) {
    badge.style.display = isAutoPlay ? 'none' : 'inline-block';
  }

  const chk = document.getElementById('cfg-autoplay');
  if (chk) chk.checked = isAutoPlay;
}

async function syncAutoPlayState() {
  try {
    const res = await fetch('/api/config');
    const cfg = await res.json();
    isAutoPlay = !!cfg.auto_play;
    renderAutoPlayButton();
  } catch (e) {}
}

async function toggleAutoPlay() {
  const btn = document.getElementById('btn-autoplay');
  if (btn) btn.disabled = true;
  try {
    const res = await fetch('/api/config');
    const cfg = await res.json();
    cfg.auto_play = !cfg.auto_play;
    await post('/api/config', cfg);
    isAutoPlay = !!cfg.auto_play;
    renderAutoPlayButton();
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function importBackup(input) {
  const file = input.files[0];
  if (!file) return;
  if (!confirm('Import settings from "' + file.name + '"? This will overwrite your current settings, rotations, and scheduled events.')) {
    input.value = '';
    return;
  }

  const text = await file.text();
  const res = await fetch('/api/backup/import', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: text
  });
  input.value = '';

  if (!res.ok) {
    alert('Import failed: ' + await res.text());
    return;
  }

  await loadSettings();
  await loadAnnouncements();
  await loadCartwall();
  alert('All settings, categories, rotations, events, and cartwalls imported successfully!');
}

function escHtml(str) {
  return str.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

async function shutdownServer() {
  if (!confirm('Stop playback and shut down GoRadio?')) return;
  try {
    await fetch('/api/shutdown', { method: 'POST' });
  } catch (e) {}
  document.body.innerHTML = '<div style="text-align:center; margin-top:80px; color:#e4e6eb;"><h2>GoRadio has shut down cleanly.</h2><p>You can close this browser tab.</p></div>';
}

async function restartServer() {
  if (!confirm('Stop playback and restart GoRadio now?')) return;
  const newPort = parseInt(document.getElementById('cfg-port').value) || 8080;
  try {
    await fetch('/api/restart', { method: 'POST' });
  } catch (e) {}

  document.body.innerHTML = '<div style="text-align:center; margin-top:80px; color:#e4e6eb;"><h2>Restarting GoRadio...</h2><p>Reconnecting automatically as soon as the server is back online.</p></div>';

  setTimeout(() => {
    const targetOrigin = `${window.location.protocol}//${window.location.hostname}:${newPort}`;
    const poll = setInterval(async () => {
      try {
        const res = await fetch(`${targetOrigin}/api/config`, { cache: 'no-store' });
        if (res.ok) {
          clearInterval(poll);
          window.location.href = targetOrigin;
        }
      } catch (e) {}
    }, 800);
  }, 1500);
}

async function downloadConsoleLogs() {
  const res = await fetch('/api/logs');
  const lines = (await res.json()) || [];
  const blob = new Blob([lines.join('\n') + '\n'], { type: 'text/plain' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = `goradio-console-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.txt`;
  a.click();
  URL.revokeObjectURL(a.href);
}


function checkRestartNeeded() {
  const curDev = document.getElementById('cfg-device').value.trim();
  const curPort = parseInt(document.getElementById('cfg-port').value) || 8080;
  const needsRestart = (curDev !== initialAudioDevice) || (curPort !== initialWebPort);

  const badge = document.getElementById('cfg-restart-badge');
  const btn = document.getElementById('btn-restart');
  if (badge) badge.style.display = needsRestart ? 'inline-block' : 'none';
  if (btn) {
    if (needsRestart) {
      btn.classList.add('primary');
    } else {
      btn.classList.remove('primary');
    }
  }
}

async function loadConsoleLogs() {
  const box = document.getElementById('console-log-box');
  if (!box) return;

  // Do not wipe out the user's text selection while they are highlighting or copying logs
  const sel = window.getSelection();
  if (sel && sel.toString().length > 0 && box.contains(sel.anchorNode)) {
    return;
  }

  const res = await fetch('/api/logs');
  const lines = (await res.json()) || [];

  box.innerHTML = lines.map(line => {
    const safe = escHtml(line);
    if (/error|failed|missing/i.test(line)) {
      return `<div style="color:#f28b82;">${safe}</div>`;
    }
    if (/Now Playing:/i.test(line)) {
      return `<div style="color:#8ab4f8;">${safe}</div>`;
    }
    if (/Executing Event:|Triggering Event:|Event '/i.test(line)) {
      return `<div style="color:#81c995;">${safe}</div>`;
    }
    return `<div>${safe}</div>`;
  }).join('');

  if (document.getElementById('log-autoscroll')?.checked) {
    box.scrollTop = box.scrollHeight;
  }
}

async function clearConsoleLogs() {
  await fetch('/api/logs', { method: 'DELETE' });
  loadConsoleLogs();
}

function showTab(name) {
  document.querySelectorAll('.tab').forEach(el => el.classList.remove('active'));
  document.querySelectorAll('.nav button').forEach(el => el.classList.remove('active'));
  document.getElementById('tab-' + name).classList.add('active');
  document.getElementById('btn-' + name).classList.add('active');

  if (name === 'rotations') { loadCategories(); loadRotations(); }
  if (name === 'events') { loadEvents(); }
  if (name === 'stats') { loadStats(); }
  if (name === 'tracks') { loadTrackManager(); pollScanStatus(); }
  if (name === 'cartwall') { loadCartwall(); }
  if (name === 'logs') { refreshActiveLogView(); }
  if (name === 'equalizer') { loadEqualizer(); }
  if (name === 'settings') { loadSettings(); loadAnnouncements(); }
}

function fmt(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  return `${Math.floor(sec / 60)}:${(sec % 60).toString().padStart(2, '0')}`;
}

function toggleCustomSQLBox() {
  const mode = document.getElementById('step-mode').value;
  document.getElementById('custom-sql-box').style.display = (mode === 'custom_sql') ? 'block' : 'none';
}

function insertSQLExample() {
  document.getElementById('step-custom-sql').value =
    "SELECT t.id, t.file_path, t.artist, t.title, t.duration_sec\n" +
    "FROM tracks t JOIN categories c ON t.category_id = c.id\n" +
    "WHERE t.enabled = 1 AND c.name = 'Normal' AND t.duration_sec BETWEEN 120 AND 240\n" +
    "ORDER BY t.last_played ASC NULLS FIRST, RANDOM() LIMIT 30";
}

async function testCustomSQL() {
  const sql = document.getElementById('step-custom-sql').value.trim();
  const res = await fetch('/api/rotation-steps/test-sql', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ sql })
  });
  if (!res.ok) {
    alert('SQL Error: ' + await res.text());
    return;
  }
  const matches = (await res.json()) || [];
  alert(matches.length > 0
    ? 'Valid SQL! Top matches:\n• ' + matches.join('\n• ')
    : 'Valid SQL, but 0 tracks matched.');
}

async function post(url, body) {
  await fetch(url, {
    method: 'POST',
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : null
  });
  refreshStatus();
}

async function togglePause() {
  await post(isPaused ? '/api/resume' : '/api/pause');
}

let volTimer = null;
let volDragging = false;

function onVolumeInput(val) {
  volDragging = true;
  document.getElementById('vol-label').textContent = val + '%';
  clearTimeout(volTimer);
  volTimer = setTimeout(() => commitVolume(val), 180);
}

async function commitVolume(val) {
  clearTimeout(volTimer);
  document.getElementById('vol-label').textContent = val + '%';
  await post('/api/volume?val=' + encodeURIComponent(val));
  volDragging = false;
}

async function setVolume(val) {
  document.getElementById('vol-label').textContent = val + '%';
  await post('/api/volume?val=' + encodeURIComponent(val));
}

async function refreshStatus() {
  const res = await fetch('/api/status');
  const data = await res.json();
  const np = data.now_playing;
    
  updateStreamStatus()
  
  isPaused = !!np.is_paused;
  document.getElementById('btn-pause').textContent = isPaused ? 'Resume' : 'Pause';
  document.getElementById('np-paused').style.display = isPaused ? 'inline-block' : 'none';

  document.getElementById('np-title').textContent = np.is_playing ? np.title : 'Waiting...';
  document.getElementById('np-artist').textContent = np.is_playing ? np.artist : '-';
  document.getElementById('np-cat').textContent = np.category || '-';

  const dur = np.duration_sec || 0;
  const el = np.elapsed_sec || 0;
  const pct = dur > 0 ? Math.min(100, Math.max(0, (el / dur) * 100)) : 0;
  const fill = document.getElementById('np-bar-fill');
  fill.style.width = pct.toFixed(1) + '%';
  fill.style.backgroundColor = (pct >= 90) ? '#ea4335' : '#8ab4f8';

  document.getElementById('np-elapsed').textContent = fmt(el);
  document.getElementById('np-duration').textContent = fmt(dur);

  const remEl = document.getElementById('np-remaining');
  remEl.textContent = '-' + fmt(np.remaining_sec);
  const isEnding = np.is_playing && !isPaused && ((pct >= 90) || (np.remaining_sec > 0 && np.remaining_sec <= 15));
  remEl.classList.toggle('time-ending', isEnding);

  const slider = document.getElementById('vol-slider');
  if (!volDragging && document.activeElement !== slider && typeof np.volume === 'number') {
    slider.value = np.volume;
    document.getElementById('vol-label').textContent = np.volume + '%';
  }

  const qBody = document.getElementById('queue-body');
  if (draggedQueueIdx === -1) {
    if (!data.queue || data.queue.length === 0) {
      const emptyMsg = isAutoPlay
        ? 'Queue empty (playing from rotation)'
        : 'Queue empty (Manual Queue Mode — Auto-Play is OFF)';
      qBody.innerHTML = `<tr><td colspan="5">${emptyMsg}</td></tr>`;
    } else {
      const total = data.queue.length;
      qBody.innerHTML = data.queue.map((item, i) => `
        <tr draggable="true"
            ondragstart="onQueueDragStart(event, ${i})"
            ondragover="onQueueDragOver(event)"
            ondragleave="onQueueDragLeave(event)"
            ondrop="onQueueDrop(event, ${i})"
            ondragend="onQueueDragEnd()">
          <td style="white-space:nowrap;"><span class="drag-handle" title="Drag to reorder">&#8942;&#8942;</span>${i + 1}</td>
          <td><span class="badge">${escHtml(item.category || '-')}</span></td>
          <td>${escHtml(item.artist)}</td>
          <td>${escHtml(item.title)}</td>
          <td style="text-align:right; white-space:nowrap;">
            <button type="button" onclick="moveQueueItem(${i}, -1)" ${i === 0 ? 'disabled' : ''} title="Move Up" style="padding:2px 7px;">&uarr;</button>
            <button type="button" onclick="moveQueueItem(${i}, 1)" ${i === total - 1 ? 'disabled' : ''} title="Move Down" style="padding:2px 7px;">&darr;</button>
            <button type="button" class="danger" onclick="removeQueueItem(${i})" title="Remove from Queue" style="padding:2px 7px;">&times;</button>
          </td>
        </tr>`
      ).join('');
    }
  }
  
  if (nextEventSeconds > 0) {
    nextEventSeconds--;
    renderNextEventCountdown();
    if (nextEventSeconds === 0 && document.getElementById('tab-events').classList.contains('active')) {
      setTimeout(loadEvents, 1200);
    }
  }
  
  if (data.version) {
    const el = document.getElementById('app-version');
    if (el) el.textContent = `GoRadio ${data.version}`;
  }
}

async function loadCategories() {
  const res = await fetch('/api/categories');
  allCategories = (await res.json()) || [];
  document.getElementById('step-cat').innerHTML = allCategories.map(c =>
    `<option value="${c.id}">${c.name}</option>`
  ).join('');
}

let allRotations = [];

async function loadRotations() {
  const res = await fetch('/api/rotations');
  allRotations = (await res.json()) || [];

  // Populate top toolbar dropdown
  const sel = document.getElementById('rot-manage-select');
  if (sel) {
    const prev = sel.value;
    sel.innerHTML = allRotations.map(r =>
      `<option value="${r.id}">${escHtml(r.name)}${r.active ? ' (Active)' : ''}</option>`
    ).join('');
    if (prev && allRotations.some(r => String(r.id) === String(prev))) {
      sel.value = prev;
    }
    onManageRotSelect();
  }

  // Render clean, low-clutter table rows
  document.getElementById('rotations-body').innerHTML = allRotations.map(r => {
    const safe = r.name.replace(/'/g, "\\'");
    const rowBg = r.active ? 'background:rgba(26, 115, 232, 0.08);' : '';
    return `<tr style="${rowBg}">
      <td style="font-weight:${r.active ? '600' : '400'};">${escHtml(r.name)}</td>
      <td>${r.active ? '<span class="badge" style="color:#81c995;">ACTIVE</span>' : '<span style="color:#80868b; font-size:0.82rem;">Inactive</span>'}</td>
      <td style="text-align:right;">
        <button style="padding:4px 10px;" onclick="selectRotation(${r.id}, '${safe}')">Edit Steps</button>
      </td>
    </tr>`;
  }).join('');
}

function onManageRotSelect() {
  const sel = document.getElementById('rot-manage-select');
  if (!sel) return;
  const rot = allRotations.find(r => String(r.id) === String(sel.value));
  const actBtn = document.getElementById('btn-rot-activate');
  const delBtn = document.getElementById('btn-rot-delete');
  if (actBtn) actBtn.disabled = !rot || !!rot.active;
  if (delBtn) delBtn.disabled = !rot || !!rot.active || allRotations.length <= 1;
}

async function activateSelectedRotation() {
  const id = parseInt(document.getElementById('rot-manage-select')?.value);
  if (id) await activateRotation(id);
}

async function renameSelectedRotation() {
  const id = parseInt(document.getElementById('rot-manage-select')?.value);
  const rot = allRotations.find(r => r.id === id);
  if (rot) await renameRotation(rot.id, rot.name);
}

async function deleteSelectedRotation() {
  const id = parseInt(document.getElementById('rot-manage-select')?.value);
  const rot = allRotations.find(r => r.id === id);
  if (!rot) return;
  if (!confirm(`Delete rotation "${rot.name}" and all of its steps?`)) return;
  await deleteRotation(rot.id);
}

async function createRotation() {
  const name = document.getElementById('new-rot-name').value.trim();
  if (!name) return;
  await post('/api/rotations', { name });
  document.getElementById('new-rot-name').value = '';
  loadRotations();
}

async function renameRotation(id, currentName) {
  const newName = prompt('Enter new rotation name:', currentName);
  if (!newName || !newName.trim() || newName.trim() === currentName) return;
  await fetch('/api/rotations', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id: id, name: newName.trim() })
  });
  if (selectedRotID === id) document.getElementById('selected-rot-name').textContent = newName.trim();
  loadRotations();
}

async function activateRotation(id) {
  await post('/api/rotations/activate?id=' + id);
  loadRotations();
}

async function deleteRotation(id) {
  await fetch('/api/rotations?id=' + id, { method: 'DELETE' });
  if (selectedRotID === id) {
    selectedRotID = 0;
    closeStepsListModal();
  }
  loadRotations();
}

function selectRotation(id, name) {
  selectedRotID = id;
  cancelEditStep();
  document.getElementById('selected-rot-name').textContent = name;
  document.getElementById('steps-list-modal').style.display = 'flex';
  loadSteps();
}

function closeStepsListModal() {
  closeStepModal();
  selectedRotID = 0;
  document.getElementById('steps-list-modal').style.display = 'none';
}

function fmtDurationMin(mins) {
  if (!mins || mins <= 0) return '0m';
  if (mins % 10080 === 0) return (mins / 10080) + 'w';
  if (mins % 1440 === 0) return (mins / 1440) + 'd';
  if (mins % 60 === 0) return (mins / 60) + 'h';
  return mins + 'm';
}

function splitMinutesToUnit(mins) {
  if (!mins || mins <= 0) return { val: 0, unit: '1' };
  if (mins % 10080 === 0) return { val: mins / 10080, unit: '10080' };
  if (mins % 1440 === 0) return { val: mins / 1440, unit: '1440' };
  if (mins % 60 === 0) return { val: mins / 60, unit: '60' };
  return { val: mins, unit: '1' };
}

async function loadSteps() {
  const res = await fetch('/api/rotation-steps?rotation_id=' + selectedRotID);
  currentSteps = (await res.json()) || [];
  renderStepsTable();
}

function renderStepsTable() {
  document.getElementById('steps-body').innerHTML = currentSteps.map((s, idx) =>
    `<tr draggable="true"
         ondragstart="onRotStepDragStart(event, ${idx})"
         ondragover="onRotStepDragOver(event)"
         ondragleave="onRotStepDragLeave(event)"
         ondrop="onRotStepDrop(event, ${idx})"
         ondragend="onRotStepDragEnd()">
      <td style="white-space:nowrap;"><span class="drag-handle" title="Drag to reorder">&#8942;&#8942;</span>${s.step_order}</td>
      <td>${escHtml(s.category)}</td>
      <td>${escHtml(s.selection_mode)}</td>
      <td>${fmtDurationMin(s.artist_repeat_min)}</td>
      <td>${fmtDurationMin(s.title_repeat_min)}</td>
      <td>${fmtDurationMin(s.track_repeat_min)}</td>
      <td>
        <button onclick="editStep(${idx})">Edit</button>
        <button class="danger" onclick="deleteStep(${s.id})">Delete</button>
      </td>
    </tr>`
  ).join('');
}

function onRotStepDragStart(e, idx) {
  draggedRotStepIdx = idx;
  e.dataTransfer.effectAllowed = 'move';
}

function onRotStepDragOver(e) {
  e.preventDefault();
  e.dataTransfer.dropEffect = 'move';
  document.querySelectorAll('#steps-body tr').forEach(r => r.classList.remove('drag-over'));
  e.currentTarget.classList.add('drag-over');
}

function onRotStepDragLeave(e) {
  e.currentTarget.classList.remove('drag-over');
}

async function onRotStepDrop(e, targetIdx) {
  e.preventDefault();
  document.querySelectorAll('#steps-body tr').forEach(r => r.classList.remove('drag-over'));
  const fromIdx = draggedRotStepIdx;
  draggedRotStepIdx = -1;
  if (fromIdx < 0 || fromIdx === targetIdx) return;

  const [moved] = currentSteps.splice(fromIdx, 1);
  currentSteps.splice(targetIdx, 0, moved);
  currentSteps.forEach((step, i) => {
    step.step_order = i + 1;
  });

  renderStepsTable();

  await fetch('/api/rotation-steps/reorder', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids: currentSteps.map(s => s.id) })
  });
  loadSteps();
}

function onRotStepDragEnd() {
  draggedRotStepIdx = -1;
  document.querySelectorAll('#steps-body tr').forEach(r => r.classList.remove('drag-over'));
}

function openAddStepModal() {
  editingStepID = 0;
  const nextOrder = currentSteps.length > 0
    ? Math.max(...currentSteps.map(s => s.step_order || 0)) + 1
    : 1;
  document.getElementById('step-modal-title').textContent = 'Add Rotation Step';
  document.getElementById('step-order').value = nextOrder;
  document.getElementById('step-mode').value = 'least_recently_played';
  document.getElementById('step-art-val').value = 60;
  document.getElementById('step-art-unit').value = '1';
  document.getElementById('step-title-val').value = 2;
  document.getElementById('step-title-unit').value = '60';
  document.getElementById('step-trk-val').value = 4;
  document.getElementById('step-trk-unit').value = '60';
  document.getElementById('step-custom-sql').value = '';
  toggleCustomSQLBox();

  document.getElementById('btn-save-step').textContent = 'Add Step';
  document.getElementById('step-modal').style.display = 'flex';
}

function editStep(idx) {
  const s = currentSteps[idx];
  if (!s) return;
  editingStepID = s.id;
  document.getElementById('step-modal-title').textContent = 'Edit Rotation Step #' + s.step_order;
  document.getElementById('step-order').value = s.step_order;
  document.getElementById('step-cat').value = s.category_id;
  document.getElementById('step-mode').value = s.selection_mode;

  const art = splitMinutesToUnit(s.artist_repeat_min);
  document.getElementById('step-art-val').value = art.val;
  document.getElementById('step-art-unit').value = art.unit;

  const tit = splitMinutesToUnit(s.title_repeat_min);
  document.getElementById('step-title-val').value = tit.val;
  document.getElementById('step-title-unit').value = tit.unit;

  const trk = splitMinutesToUnit(s.track_repeat_min);
  document.getElementById('step-trk-val').value = trk.val;
  document.getElementById('step-trk-unit').value = trk.unit;

  document.getElementById('step-custom-sql').value = s.custom_sql || '';
  toggleCustomSQLBox();

  document.getElementById('btn-save-step').textContent = 'Save Changes';
  document.getElementById('step-modal').style.display = 'flex';
}

function closeStepModal() {
  editingStepID = 0;
  document.getElementById('step-modal').style.display = 'none';
}

function cancelEditStep() {
  closeStepModal();
}

async function saveStep() {
  const artMin = (parseInt(document.getElementById('step-art-val').value) || 0) * parseInt(document.getElementById('step-art-unit').value);
  const titleMin = (parseInt(document.getElementById('step-title-val').value) || 0) * parseInt(document.getElementById('step-title-unit').value);
  const trkMin = (parseInt(document.getElementById('step-trk-val').value) || 0) * parseInt(document.getElementById('step-trk-unit').value);

  const payload = {
    id: editingStepID,
    rotation_id: selectedRotID,
    step_order: parseInt(document.getElementById('step-order').value) || 1,
    category_id: parseInt(document.getElementById('step-cat').value),
    selection_mode: document.getElementById('step-mode').value,
    artist_repeat_min: artMin,
    title_repeat_min: titleMin,
    track_repeat_min: trkMin,
    custom_sql: document.getElementById('step-custom-sql').value.trim()
  };

  await fetch('/api/rotation-steps', {
    method: editingStepID > 0 ? 'PUT' : 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  });

  closeStepModal();
  loadSteps();
}

async function deleteStep(id) {
  await fetch('/api/rotation-steps?id=' + id, { method: 'DELETE' });
  loadSteps();
}

async function updateEventFormUI() {
  const at = document.getElementById('ev-action-type').value;

  // Always show/hide the Multi-Action builder first before any early returns
  const multiBox = document.getElementById('ev-multi-box');
  if (multiBox) {
    multiBox.style.display = (at === 'multi') ? 'block' : 'none';
  }

  const st = document.getElementById('ev-sched-type').value;
  const valInput = document.getElementById('ev-sched-val');
  const daysWrap = document.getElementById('sched-days-wrap');
  const dateInput = document.getElementById('ev-sched-date');

  daysWrap.style.display = (st === 'weekly') ? 'inline-block' : 'none';
  dateInput.style.display = (st === 'yearly') ? 'inline-block' : 'none';

  if (st === 'interval') valInput.placeholder = 'Minutes (e.g. 15)';
  else if (st === 'hourly') valInput.placeholder = 'Minute (:00)';
  else if (st === 'even_hours') valInput.placeholder = 'Minute (:00)';
  else if (st === 'odd_hours') valInput.placeholder = 'Minute (:00)';
  else valInput.placeholder = 'Time (14:30)';

  const pText = document.getElementById('ev-param-text');
  const pBtn = document.getElementById('btn-ev-browse');
  const pSel = document.getElementById('ev-param-select');
  const pScanCat = document.getElementById('ev-scan-cat');
  const pSayMode = document.getElementById('ev-saytime-mode');
  const pToggleState = document.getElementById('ev-toggle-state');
  const pSepBox = document.getElementById('ev-sep-box');
  
  document.getElementById('sched-nth-wrap').style.display = (st === 'nth_weekday') ? 'inline-block' : 'none';
  document.getElementById('ev-silence-box').style.display = (at === 'set_silence') ? 'inline-flex' : 'none';
  document.getElementById('ev-playfile-mode').style.display = (at === 'play_file') ? 'inline-block' : 'none';

  const durEl = document.getElementById('ev-stream-dur');
  if (durEl) {
    durEl.style.display = (at === 'play_stream' || at === 'play_linein') ? 'inline-block' : 'none';
    durEl.placeholder = (at === 'play_linein') ? 'Duration (sec, e.g. 300)' : 'Duration (sec, e.g. 1800)';
  }

  pText.style.display = 'none';
  pBtn.style.display = 'none';
  pSel.style.display = 'none';
  pScanCat.style.display = 'none';
  pSayMode.style.display = (at === 'say_time') ? 'inline-block' : 'none';
  pToggleState.style.display = (at === 'toggle_event' || at === 'toggle_announcements') ? 'inline-block' : 'none';
  pSepBox.style.display = (at === 'set_separation') ? 'inline-flex' : 'none';

  if (at === 'script' || at === 'play_file') {
    pText.style.display = 'inline-block';
    pText.placeholder = (at === 'play_file')
      ? 'Audio file path (C:/audio/promo.mp3)'
      : 'Script path (C:/scripts/hourly.ps1)';
    pBtn.style.display = 'inline-block';
  } else if (at === 'say_time') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'SayTime folder (blank = default)';
    pBtn.style.display = 'inline-block';
  } else if (at === 'scan_folder') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Folder path to scan';
    pBtn.style.display = 'inline-block';
    pScanCat.style.display = 'inline-block';
  } else if (at === 'set_volume') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Volume 0 - 100 (e.g. 50)';
  } else if (at === 'set_output_gain') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Output Gain 0 - 24 dB (e.g. 12)';
  } else if (at === 'play_category') {
    pSel.style.display = 'inline-block';
    const res = await fetch('/api/categories');
    const cats = (await res.json()) || [];
    pSel.innerHTML = cats.map(c => `<option value="${c.name}">${c.name}</option>`).join('');
  } else if (at === 'switch_rotation') {
    pSel.style.display = 'inline-block';
    const res = await fetch('/api/rotations');
    const rots = (await res.json()) || [];
    pSel.innerHTML = rots.map(r => `<option value="${r.name}">${r.name}</option>`).join('');
  } else if (at === 'toggle_event') {
    pSel.style.display = 'inline-block';
    const res = await fetch('/api/events');
    const evs = (await res.json()) || [];
    pSel.innerHTML = evs
      .filter(ev => ev.id !== editingEventID)
      .map(ev => {
        const safeVal = ev.name.replace(/"/g, '&quot;');
        return `<option value="${safeVal}">${ev.name}</option>`;
      })
      .join('');
  } else if (at === 'set_separation') {
    const [rotRes, catRes] = await Promise.all([fetch('/api/rotations'), fetch('/api/categories')]);
    const rots = (await rotRes.json()) || [];
    const cats = (await catRes.json()) || [];
    document.getElementById('ev-sep-rot').innerHTML =
      '<option value="">Active Rotation</option>' +
      rots.map(r => `<option value="${r.name}">${r.name}</option>`).join('');
    document.getElementById('ev-sep-cat').innerHTML =
      '<option value="">All Categories</option>' +
      cats.map(c => `<option value="${c.name}">${c.name}</option>`).join('');
  } else if (at === 'play_stream') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Stream URL (https://...)';
  } else if (at === 'play_linein') {
    pSel.style.display = 'inline-block';
    await populateInputDevices(pSel);
  } else if (at === 'multi') {
    await ensureMultiBuilderData();
    renderMultiEventSteps();
    return;
  }
}

async function populateInputDevices(selectEl) {
  if (!selectEl) return;
  selectEl.innerHTML = '<option value="default">Default OS Microphone / Line-In</option>';
  try {
    const res = await fetch('/api/input-devices');
    if (!res.ok) return;
    const devs = (await res.json()) || [];
    selectEl.innerHTML += devs.map(d => {
      const safe = d.replace(/"/g, '&quot;');
      return `<option value="${safe}">${escHtml(d)}</option>`;
    }).join('');
  } catch (err) {
    console.warn('Could not load /api/input-devices:', err);
  }
}

function browseEventParam() {
  const at = document.getElementById('ev-action-type').value;
  openBrowser('ev-param-text', at === 'scan_folder' || at === 'say_time');
}

function renderNextEventCountdown() {
  const nextTimeEl = document.getElementById('next-ev-time');
  if (!nextTimeEl || nextEventSeconds < 0 || !nextEventAtLabel) return;
  const mins = Math.floor(nextEventSeconds / 60);
  const secs = nextEventSeconds % 60;
  const rel = mins >= 60
    ? `in ${Math.floor(mins / 60)}h ${mins % 60}m`
    : (mins > 0 ? `in ${mins}m ${secs}s` : `in ${secs}s`);
  nextTimeEl.textContent = `${nextEventAtLabel} (${rel})`;
}

function switchLogView(view) {
  const isConsole = (view === 'console');
  document.getElementById('log-panel-console').style.display = isConsole ? 'block' : 'none';
  document.getElementById('log-panel-events').style.display = isConsole ? 'none' : 'block';

  const dlBtn = document.getElementById('btn-log-download');
  if (dlBtn) dlBtn.textContent = isConsole ? 'Download (.txt)' : 'Download (.csv)';

  refreshActiveLogView();
}

function refreshActiveLogView() {
  const view = document.getElementById('log-view-select')?.value || 'console';
  if (view === 'events') {
    loadEventLogs();
  } else {
    loadConsoleLogs();
  }
}

async function loadEventLogs() {
  const res = await fetch('/api/event-logs');
  const logs = (await res.json()) || [];
  const tbody = document.getElementById('event-logs-body');
  const box = document.getElementById('event-log-box');
  if (!tbody) return;

  // Store chronologically (oldest at top, newest at bottom)
  cachedEventLogs = logs.slice().reverse();

  if (cachedEventLogs.length === 0) {
    tbody.innerHTML = '<tr><td colspan="4" style="color:#80868b;">No event executions logged yet.</td></tr>';
    return;
  }

  tbody.innerHTML = cachedEventLogs.map(l => {
    const color = l.status === 'ERROR' ? '#f28b82' : (l.status === 'OK' ? '#81c995' : '#b0b3b8');
    return `<tr>
      <td>${escHtml(l.ran_at)}</td>
      <td>${escHtml(l.event_name)}</td>
      <td><span class="badge" style="color:${color};">${escHtml(l.status)}</span></td>
      <td>${escHtml(l.details || '-')}</td>
    </tr>`;
  }).join('');

  if (box && document.getElementById('log-autoscroll')?.checked) {
    box.scrollTop = box.scrollHeight;
  }
}

function downloadActiveLogs() {
  const view = document.getElementById('log-view-select')?.value || 'console';
  if (view === 'console') {
    downloadConsoleLogs();
    return;
  }

  // Export Event Logs as CSV
  const escCSV = (v) => `"${String(v ?? '').replace(/"/g, '""')}"`;
  const lines = ['Time,Event,Status,Details'];
  cachedEventLogs.forEach(l => {
    lines.push([escCSV(l.ran_at), escCSV(l.event_name), escCSV(l.status), escCSV(l.details || '')].join(','));
  });

  const blob = new Blob([lines.join('\n')], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `goradio-event-logs-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

async function clearActiveLogs() {
  const view = document.getElementById('log-view-select')?.value || 'console';
  if (view === 'console') {
    await clearConsoleLogs();
    return;
  }

  if (!confirm('Clear all scheduled event execution logs?')) return;
  await post('/api/event-logs/clear');
  await loadEventLogs();
}

async function loadEvents() {
  const [evRes, nextRes] = await Promise.all([
    fetch('/api/events'),
    fetch('/api/events/next')
  ]);
  currentEvents = (await evRes.json()) || [];
  const nextEv = await nextRes.json();

  // Populate top toolbar event selector
  const sel = document.getElementById('ev-manage-select');
  if (sel) {
    const prev = sel.value;
    sel.innerHTML = currentEvents.length > 0
      ? currentEvents.map((e, idx) => `<option value="${idx}">${escHtml(e.name)}${e.enabled ? '' : ' (OFF)'}</option>`).join('')
      : '<option value="">No events</option>';
    if (prev !== '' && currentEvents[Number(prev)]) {
      sel.value = prev;
    }
  }

  const nextNameEl = document.getElementById('next-ev-name');
  const nextTimeEl = document.getElementById('next-ev-time');
  if (nextEv && nextEv.names && nextEv.names.length > 0) {
    nextNameEl.textContent = nextEv.names.join(', ');
    nextEventAtLabel = nextEv.next_run_at;
    nextEventSeconds = nextEv.seconds_in || 0;
    renderNextEventCountdown();
  } else {
    nextEventAtLabel = '';
    nextEventSeconds = -1;
    nextNameEl.textContent = 'No enabled events';
    nextTimeEl.textContent = '-';
  }

  document.getElementById('events-body').innerHTML = currentEvents.map((e, idx) => {
    let paramDisplay = e.action_param || '-';
    if (e.action_type === 'set_output_gain' && e.action_param !== '') {
      paramDisplay = `${e.action_param} dB`;
    } else if (e.action_type === 'multi' && e.action_param.startsWith('[')) {
      try {
        const steps = JSON.parse(e.action_param);
        paramDisplay = `${steps.length} step${steps.length === 1 ? '' : 's'}: ` + steps.map(s => s.action_type).join(' ? ');
      } catch (_) {}
    }
    const rowStyle = e.enabled ? 'cursor:pointer;' : 'cursor:pointer; opacity:0.55;';
    return `<tr style="${rowStyle}" onclick="selectEventRow(${idx})" ondblclick="editEvent(${idx})" title="Click to select, double-click to edit">
      <td>${e.enabled ? '<span class="badge" style="color:#81c995;">ON</span>' : '<span class="badge">OFF</span>'}</td>
      <td><span class="badge">${escHtml(e.schedule_type)}</span> ${escHtml(e.schedule_value)}</td>
      <td style="font-weight:600;">${escHtml(e.name)}</td>
      <td>${escHtml(e.action_type)}</td>
      <td style="max-width:240px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap;">${escHtml(paramDisplay)}</td>
    </tr>`;
  }).join('');
}

function selectEventRow(idx) {
  const sel = document.getElementById('ev-manage-select');
  if (sel) sel.value = String(idx);
}

function editSelectedEvent() {
  const val = document.getElementById('ev-manage-select')?.value;
  if (val !== '' && val !== undefined) editEvent(Number(val));
}

async function runSelectedEvent() {
  const val = document.getElementById('ev-manage-select')?.value;
  const ev = currentEvents[Number(val)];
  if (!ev) return;
  await post('/api/events/run?id=' + ev.id);
  setTimeout(loadEvents, 800);
}

async function deleteSelectedEvent() {
  const val = document.getElementById('ev-manage-select')?.value;
  const ev = currentEvents[Number(val)];
  if (!ev) return;
  if (!confirm(`Delete scheduled event "${ev.name}"?`)) return;
  await deleteEvent(ev.id);
}

async function openAddEventModal() {
  editingEventID = 0;
  document.getElementById('event-modal-title').textContent = 'Add Scheduled Event';
  document.getElementById('ev-name').value = '';
  document.getElementById('ev-sched-type').value = 'daily';
  document.getElementById('ev-sched-val').value = '';
  document.getElementById('ev-sched-date').value = '';
  document.querySelectorAll('.ev-day').forEach(cb => cb.checked = false);
  document.getElementById('ev-action-type').value = 'script';
  document.getElementById('ev-param-text').value = '';
  document.getElementById('ev-scan-cat').value = '';
  document.getElementById('ev-enabled').checked = true;
  document.getElementById('btn-save-ev').textContent = 'Add Event';
  
  multiEventSteps = [];

  await updateEventFormUI();
  document.getElementById('event-modal').style.display = 'flex';
}

function closeEventModal() {
  stopCuePreview('ev');
  editingEventID = 0;
  multiEventSteps = [];
  const multiBox = document.getElementById('ev-multi-box');
  if (multiBox) multiBox.style.display = 'none';
  setCueSpeed('ev', '1');
  const modal = document.getElementById('event-modal');
  if (modal) {
    modal.style.display = 'none';
  }
}
    
function cancelEditEvent() {
  closeEventModal();
}

async function editEvent(idx) {
  const e = currentEvents[idx];
  if (!e) return;
  editingEventID = e.id;
  multiEventSteps = []; // <-- Always clear leftover steps from any previously opened event

  document.getElementById('event-modal-title').textContent = 'Edit Scheduled Event';
  document.getElementById('ev-name').value = e.name;
  document.getElementById('ev-sched-type').value = e.schedule_type || 'daily';
  document.getElementById('ev-action-type').value = e.action_type || 'script';
  document.getElementById('ev-enabled').checked = !!e.enabled;
  document.getElementById('btn-save-ev').textContent = 'Save Changes';
  document.getElementById('event-modal').style.display = 'flex';

  await updateEventFormUI();

  document.querySelectorAll('.ev-day').forEach(cb => cb.checked = false);
  if (e.schedule_type === 'weekly' && e.schedule_value.includes('@')) {
    const [days, tm] = e.schedule_value.split('@');
    days.split(',').forEach(d => {
      const box = document.querySelector(`.ev-day[value="${d.trim()}"]`);
      if (box) box.checked = true;
    });
    document.getElementById('ev-sched-val').value = tm;
  } else if (e.schedule_type === 'yearly' && e.schedule_value.includes('@')) {
    const [dt, tm] = e.schedule_value.split('@');
    document.getElementById('ev-sched-date').value = dt;
    document.getElementById('ev-sched-val').value = tm;
  } else if (e.schedule_type === 'nth_weekday' && e.schedule_value.includes('@')) {
    const [spec, tm] = e.schedule_value.split('@');
    const [m, n, d] = spec.split(':');
    document.getElementById('ev-nth-month').value = m;
    document.getElementById('ev-nth-num').value = n;
    document.getElementById('ev-nth-day').value = d;
    document.getElementById('ev-sched-val').value = tm;
  } else if (e.action_type === 'set_silence' && e.action_param.startsWith('{')) {
    const parsed = JSON.parse(e.action_param);
    document.getElementById('ev-sil-start').checked = !!parsed.trim_start;
    document.getElementById('ev-sil-end').checked = !!parsed.trim_end;
    document.getElementById('ev-sil-db').value = parsed.threshold_db ?? -50;
  } else {
    document.getElementById('ev-sched-val').value = e.schedule_value;
  }

  if (e.action_type === 'play_category' || e.action_type === 'switch_rotation') {
    document.getElementById('ev-param-select').value = e.action_param;
  } else if (e.action_type === 'toggle_announcements') {
    document.getElementById('ev-toggle-state').value = (e.action_param === 'true') ? 'true' : 'false';
  } else if (e.action_type === 'set_separation' && e.action_param.startsWith('{')) {
    const parsed = JSON.parse(e.action_param);
    document.getElementById('ev-sep-rot').value = parsed.rotation_name || '';
    document.getElementById('ev-sep-cat').value = parsed.category_name || '';
    document.getElementById('ev-sep-art').value = parsed.artist_repeat_min ?? '';
    document.getElementById('ev-sep-tit').value = parsed.title_repeat_min ?? '';
    document.getElementById('ev-sep-trk').value = parsed.track_repeat_min ?? '';
  } else if (e.action_type === 'scan_folder' && e.action_param.startsWith('{')) {
    const parsed = JSON.parse(e.action_param);
    document.getElementById('ev-param-text').value = parsed.directory || '';
    document.getElementById('ev-scan-cat').value = parsed.category || '';
  } else if (e.action_type === 'say_time' && e.action_param.startsWith('{')) {
    const parsed = JSON.parse(e.action_param);
    document.getElementById('ev-saytime-mode').value = parsed.mode || 'overlay';
    document.getElementById('ev-param-text').value = parsed.dir || '';
  } else if (e.action_type === 'toggle_event' && e.action_param.startsWith('{')) {
    const parsed = JSON.parse(e.action_param);
    let targetName = parsed.event_name || '';
    if (!targetName && parsed.event_id) {
      const found = currentEvents.find(ev => ev.id === parsed.event_id);
      if (found) targetName = found.name;
    }
    document.getElementById('ev-param-select').value = targetName;
    document.getElementById('ev-toggle-state').value = parsed.enabled ? 'true' : 'false';
  } else if (e.action_type === 'play_file') {
    if (e.action_param.startsWith('{')) {
      const parsed = JSON.parse(e.action_param);
      document.getElementById('ev-param-text').value = parsed.file || parsed.path || '';
      if (document.getElementById('ev-playfile-mode')) {
        document.getElementById('ev-playfile-mode').value = parsed.mode || 'next';
      }
    } else {
      document.getElementById('ev-param-text').value = e.action_param;
      if (document.getElementById('ev-playfile-mode')) {
        document.getElementById('ev-playfile-mode').value = 'next';
      }
    }
  } else if (e.action_type === 'play_stream') {
    if (e.action_param.startsWith('{')) {
      const parsed = JSON.parse(e.action_param);
      document.getElementById('ev-param-text').value = parsed.url || '';
      document.getElementById('ev-stream-dur').value = parsed.duration_sec || '';
    } else {
      document.getElementById('ev-param-text').value = e.action_param;
      document.getElementById('ev-stream-dur').value = '';
    }
  } else if (e.action_type === 'play_linein') {
    if (e.action_param.startsWith('{')) {
      const parsed = JSON.parse(e.action_param);
      document.getElementById('ev-param-select').value = parsed.device || 'default';
      document.getElementById('ev-stream-dur').value = parsed.duration_sec || '';
    } else {
      document.getElementById('ev-param-select').value = e.action_param || 'default';
      document.getElementById('ev-stream-dur').value = '';
    }
  } else if (e.action_type === 'multi' && e.action_param.startsWith('[')) {
    try {
      multiEventSteps = JSON.parse(e.action_param) || [];
    } catch (_) {
      multiEventSteps = [];
    }
    renderMultiEventSteps();
  } else {
    document.getElementById('ev-param-text').value = e.action_param;
  }

  document.getElementById('btn-save-ev').textContent = 'Save Changes';
}

function cancelEditEvent() {
  editingEventID = 0;
  document.getElementById('ev-name').value = '';
  document.getElementById('ev-sched-val').value = '';
  document.getElementById('ev-sched-date').value = '';
  document.getElementById('ev-param-text').value = '';
  document.getElementById('ev-scan-cat').value = '';
  document.getElementById('ev-enabled').checked = true;
  document.getElementById('btn-save-ev').textContent = 'Add Event';
  document.getElementById('btn-cancel-ev').style.display = 'none';
}

async function saveEvent() {
  const st = document.getElementById('ev-sched-type').value;
  let schedVal = document.getElementById('ev-sched-val').value.trim();

  if (st === 'weekly') {
    const days = Array.from(document.querySelectorAll('.ev-day:checked')).map(cb => cb.value).join(',');
    schedVal = `${days}@${schedVal}`;
  } else if (st === 'yearly') {
    const dt = document.getElementById('ev-sched-date').value.trim();
    schedVal = `${dt}@${schedVal}`;
  } else if (st === 'nth_weekday') {
    const m = document.getElementById('ev-nth-month').value;
    const n = document.getElementById('ev-nth-num').value;
    const d = document.getElementById('ev-nth-day').value;
    schedVal = `${m}:${n}:${d}@${schedVal}`;
  }

  const at = document.getElementById('ev-action-type').value;
  let actionParam = '';
  if (at === 'play_category' || at === 'switch_rotation') {
    actionParam = document.getElementById('ev-param-select').value;
  } else if (at === 'toggle_announcements') {
    actionParam = document.getElementById('ev-toggle-state').value;
  } else if (at === 'set_separation') {
    const sepObj = {
      rotation_name: document.getElementById('ev-sep-rot').value,
      category_name: document.getElementById('ev-sep-cat').value
    };
    const artVal = document.getElementById('ev-sep-art').value.trim();
    const titVal = document.getElementById('ev-sep-tit').value.trim();
    const trkVal = document.getElementById('ev-sep-trk').value.trim();
    if (artVal !== '') sepObj.artist_repeat_min = parseInt(artVal);
    if (titVal !== '') sepObj.title_repeat_min = parseInt(titVal);
    if (trkVal !== '') sepObj.track_repeat_min = parseInt(trkVal);
    actionParam = JSON.stringify(sepObj);
  } else if (at === 'scan_folder') {
    actionParam = JSON.stringify({
      directory: document.getElementById('ev-param-text').value.trim(),
      category: document.getElementById('ev-scan-cat').value.trim(),
      clean: true
    });
  } else if (at === 'say_time') {
    actionParam = JSON.stringify({
      mode: document.getElementById('ev-saytime-mode').value,
      dir: document.getElementById('ev-param-text').value.trim(),
      duck_vol: 25
    });
  } else if (at === 'set_silence') {
    actionParam = JSON.stringify({
      trim_start: document.getElementById('ev-sil-start').checked,
      trim_end: document.getElementById('ev-sil-end').checked,
    threshold_db: parseInt(document.getElementById('ev-sil-db').value) || -50
  });
  } else if (at === 'toggle_event') {
    actionParam = JSON.stringify({
      event_name: document.getElementById('ev-param-select').value,
      enabled: document.getElementById('ev-toggle-state').value === 'true'
    });
  } else if (at === 'play_file') {
    const modeSel = document.getElementById('ev-playfile-mode');
    actionParam = modeSel
      ? JSON.stringify({ file: document.getElementById('ev-param-text').value.trim(), mode: modeSel.value })
      : document.getElementById('ev-param-text').value.trim();
  } else if (at === 'play_stream') {
    const dur = parseInt(document.getElementById('ev-stream-dur').value) || 0;
    actionParam = JSON.stringify({
      url: document.getElementById('ev-param-text').value.trim(),
      title: document.getElementById('ev-name').value.trim(),
      duration_sec: dur,
      mode: 'now'
    });
  } else if (at === 'play_linein') {
    const dur = parseInt(document.getElementById('ev-stream-dur').value) || 0;
    actionParam = JSON.stringify({
      device: document.getElementById('ev-param-select').value || 'default',
      title: document.getElementById('ev-name').value.trim(),
      duration_sec: dur,
      mode: 'now'
    });
  } else if (at === 'multi') {
    const formatted = multiEventSteps.map(st => {
      let p = (st.action_param || '').trim();
      if (st.action_type === 'say_time') {
        p = JSON.stringify({ mode: 'overlay', dir: p, duck_vol: 25 });
      } else if (st.action_type === 'play_audio_solo' && p && !p.startsWith('{')) {
        p = JSON.stringify({ file: p, mode: 'now' });
      } else if (st.action_type === 'toggle_event' && p && !p.startsWith('{')) {
        p = JSON.stringify({ event_name: p, enabled: true });
      }
      const out = { action_type: st.action_type, action_param: p };
      if (st.delay_sec > 0) out.delay_sec = st.delay_sec;
      return out;
    });
    actionParam = JSON.stringify(formatted);
  } else {
    actionParam = document.getElementById('ev-param-text').value.trim();
  }

  const payload = {
    id: editingEventID,
    name: document.getElementById('ev-name').value.trim(),
    schedule_type: st,
    schedule_value: schedVal,
    action_type: at,
    action_param: actionParam,
    enabled: document.getElementById('ev-enabled').checked
  };
  if (!payload.name) return;

  await fetch('/api/events', {
    method: editingEventID > 0 ? 'PUT' : 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  });
  closeEventModal();
  loadEvents();
}

async function deleteEvent(id) {
  await fetch('/api/events?id=' + id, { method: 'DELETE' });
  if (editingEventID === id) cancelEditEvent();
  loadEvents();
}

function formatLocalYMD(dateObj) {
  const y = dateObj.getFullYear();
  const m = String(dateObj.getMonth() + 1).padStart(2, '0');
  const d = String(dateObj.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

function switchStatsView(view) {
  const isHist = (view === 'history');
  document.getElementById('stats-panel-history').style.display = isHist ? 'block' : 'none';
  document.getElementById('stats-panel-top').style.display = isHist ? 'none' : 'block';
  document.getElementById('stats-hist-filters').style.display = isHist ? 'flex' : 'none';
  document.getElementById('stats-top-filters').style.display = isHist ? 'none' : 'flex';
}

function exportActiveStatsCSV() {
  const view = document.getElementById('stats-view-select')?.value || 'history';
  exportStatsCSV(view === 'top' ? 'top' : 'history');
}

function applyHistoryPreset(preset) {
  const startEl = document.getElementById('hist-start');
  const endEl = document.getElementById('hist-end');
  if (!startEl || !endEl) return;

  const now = new Date();
  if (preset === 'all') {
    startEl.value = '';
    endEl.value = '';
  } else if (preset === 'today') {
    const today = formatLocalYMD(now);
    startEl.value = today;
    endEl.value = today;
  } else if (preset === '7d') {
    const past = new Date(now);
    past.setDate(now.getDate() - 6);
    startEl.value = formatLocalYMD(past);
    endEl.value = formatLocalYMD(now);
  } else if (preset === '30d') {
    const past = new Date(now);
    past.setDate(now.getDate() - 29);
    startEl.value = formatLocalYMD(past);
    endEl.value = formatLocalYMD(now);
  }
  loadStats();
}

function onHistoryDateChange() {
  const rangeEl = document.getElementById('hist-range');
  if (rangeEl) rangeEl.value = 'custom';
  loadStats();
}

let currentHistory = [];
let currentTopTracks = [];

function csvEscape(val) {
  const s = String(val ?? '');
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

function sanitizeFilenamePart(str) {
  return String(str || '')
    .trim()
    .replace(/[^a-zA-Z0-9_-]+/g, '_')
    .replace(/^_+|_+$/g, '');
}

function getSelectedCategoryTag(selectId) {
  const sel = document.getElementById(selectId);
  if (!sel || sel.value === '0') return '';
  const label = sel.options[sel.selectedIndex]?.text || '';
  const clean = sanitizeFilenamePart(label);
  return clean ? `-${clean}` : '';
}

function exportStatsCSV(type) {
  const stamp = new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-');
  let lines = [];
  let filename = '';

  if (type === 'history') {
    const catTag = getSelectedCategoryTag('hist-cat');
    const startVal = document.getElementById('hist-start')?.value || '';
    const endVal = document.getElementById('hist-end')?.value || '';
    let rangeTag = stamp;
    if (startVal && endVal) {
      rangeTag = (startVal === endVal) ? startVal : `${startVal}_to_${endVal}`;
    } else if (startVal) {
      rangeTag = `from_${startVal}`;
    } else if (endVal) {
      rangeTag = `through_${endVal}`;
    }

    lines = ['Time,Category,Artist,Title'].concat(
      currentHistory.map(h =>
        [h.played_at, h.category, h.artist, h.title].map(csvEscape).join(',')
      )
    );
    filename = `goradio-history${catTag}-${rangeTag}.csv`;
  } else {
    const catTag = getSelectedCategoryTag('top-cat');
    lines = ['Plays,Category,Artist,Title'].concat(
      currentTopTracks.map(t =>
        [t.play_count, t.category, t.artist, t.title].map(csvEscape).join(',')
      )
    );
    filename = `goradio-top-tracks${catTag}-${stamp}.csv`;
  }

  const blob = new Blob([lines.join('\r\n') + '\r\n'], { type: 'text/csv;charset=utf-8;' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  a.click();
  URL.revokeObjectURL(a.href);
}

async function loadStats() {
  const catRes = await fetch('/api/categories');
  allCategories = (await catRes.json()) || [];

  for (const id of ['hist-cat', 'top-cat']) {
    const sel = document.getElementById(id);
    if (!sel) continue;
    const prev = sel.value || '0';
    sel.innerHTML = '<option value="0">All Categories</option>' +
      allCategories.map(c => `<option value="${c.id}">${escHtml(c.name)}</option>`).join('');
    sel.value = prev;
  }

  const histCat = document.getElementById('hist-cat')?.value || '0';
  const histLimit = document.getElementById('hist-limit')?.value || '50';
  const histStart = document.getElementById('hist-start')?.value || '';
  const histEnd = document.getElementById('hist-end')?.value || '';

  const topCat = document.getElementById('top-cat')?.value || '0';
  const topLimit = document.getElementById('top-limit')?.value || '50';

  const histParams = new URLSearchParams({
    category_id: histCat,
    limit: histLimit
  });
  if (histStart) histParams.set('start', histStart);
  if (histEnd) histParams.set('end', histEnd);

  const [histRes, topRes] = await Promise.all([
    fetch(`/api/history?${histParams.toString()}`),
    fetch(`/api/top-tracks?category_id=${encodeURIComponent(topCat)}&limit=${encodeURIComponent(topLimit)}`)
  ]);
  currentHistory = (await histRes.json()) || [];
  currentTopTracks = (await topRes.json()) || [];

  document.getElementById('history-body').innerHTML = currentHistory.map(h =>
    `<tr><td>${escHtml(h.played_at)}</td><td><span class="badge">${escHtml(h.category || '-')}</span></td><td>${escHtml(h.artist)}</td><td>${escHtml(h.title)}</td></tr>`
  ).join('');

  document.getElementById('top-body').innerHTML = currentTopTracks.map(t =>
    `<tr><td>${t.play_count}</td><td><span class="badge">${escHtml(t.category || '-')}</span></td><td>${escHtml(t.artist)}</td><td>${escHtml(t.title)}</td></tr>`
  ).join('');
}

function openCategoryModal() {
  populateManageCatSelect();
  document.getElementById('cat-modal').style.display = 'flex';
}

function populateManageCatSelect() {
  const sel = document.getElementById('cat-manage-select');
  if (!sel) return;
  const prev = sel.value;
  sel.innerHTML = allCategories.map(c => `<option value="${c.id}">${escHtml(c.name)}</option>`).join('');
  if (prev && allCategories.some(c => String(c.id) === String(prev))) {
    sel.value = prev;
  }
  onManageCatSelect();
}

function onManageCatSelect() {
  const sel = document.getElementById('cat-manage-select');
  const delBtn = document.getElementById('btn-del-cat');
  if (!sel || !delBtn) return;
  // Prevent deleting default category #1 (Normal)
  delBtn.disabled = (parseInt(sel.value) <= 1);
}

async function renameSelectedCategory() {
  const sel = document.getElementById('cat-manage-select');
  if (!sel || !sel.value) return;
  const id = parseInt(sel.value);
  const currentName = sel.options[sel.selectedIndex]?.text || '';
  await renameCategory(id, currentName);
}

async function deleteSelectedCategory() {
  const sel = document.getElementById('cat-manage-select');
  if (!sel || !sel.value) return;
  const id = parseInt(sel.value);
  const currentName = sel.options[sel.selectedIndex]?.text || '';
  await deleteCategory(id, currentName);
}

async function loadTrackManager() {
  const res = await fetch('/api/categories');
  allCategories = (await res.json()) || [];

  populateManageCatSelect();

  const filter = document.getElementById('mgr-cat-filter');
  const currentVal = filter.value;
  filter.innerHTML = '<option value="0">All Categories</option>' +
    allCategories.map(c => `<option value="${c.id}">${c.name}</option>`).join('');
  filter.value = currentVal || '0';

  document.getElementById('bulk-cat-target').innerHTML =
    allCategories.map(c => `<option value="${c.id}">${c.name}</option>`).join('');

  const scanSel = document.getElementById('scan-cat-select');
  const prevScanVal = scanSel.value;
  scanSel.innerHTML =
    '<option value="">Auto-detect from subfolder</option>' +
    allCategories.map(c => `<option value="${c.name}">${c.name}</option>`).join('') +
    '<option value="__new__">+ New Category...</option>';
  scanSel.value = prevScanVal || '';
  toggleScanNewCat();

  const catOptionsWithNew =
    allCategories.map(c => `<option value="${c.id}">${escHtml(c.name)}</option>`).join('') +
      '<option value="__new__">+ New Category...</option>';

  const streamCatSel = document.getElementById('stream-cat-select');
  if (streamCatSel) {
    const prev = streamCatSel.value;
    streamCatSel.innerHTML = catOptionsWithNew;
    if (prev) streamCatSel.value = prev;
    toggleStreamNewCat();
  }

  const lineInCatSel = document.getElementById('linein-cat-select');
  if (lineInCatSel) {
    const prev = lineInCatSel.value;
    lineInCatSel.innerHTML = catOptionsWithNew;
    if (prev) lineInCatSel.value = prev;
    toggleLineInNewCat();
  }
  await populateInputDevices(document.getElementById('linein-dev-select'));

  loadManagedTracks(1);
}

function toggleStreamNewCat() {
  const sel = document.getElementById('stream-cat-select')?.value;
  const inp = document.getElementById('stream-cat-new');
  if (!inp) return;
  inp.style.display = (sel === '__new__') ? 'inline-block' : 'none';
  if (sel === '__new__') inp.focus();
}

function toggleLineInNewCat() {
  const sel = document.getElementById('linein-cat-select')?.value;
  const inp = document.getElementById('linein-cat-new');
  if (!inp) return;
  inp.style.display = (sel === '__new__') ? 'inline-block' : 'none';
  if (sel === '__new__') inp.focus();
}

async function addLineInToCategory() {
  const device = document.getElementById('linein-dev-select').value || 'default';
  const title = document.getElementById('linein-title').value.trim();
  const category_id = parseInt(document.getElementById('linein-cat-select').value) || 1;
  const duration_sec = parseInt(document.getElementById('linein-dur').value) || 300;

  const res = await fetch('/api/manage/linein', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ device, title, category_id, duration_sec })
  });
  if (!res.ok) {
    alert('Failed to add Line-In source: ' + await res.text());
    return;
  }
  document.getElementById('linein-title').value = '';
  if (selVal === '__new__' && !category) { alert('Please enter a name for the new category.'); return; }

  loadManagedTracks(1);
}

async function addStreamToCategory() {
  const url = document.getElementById('stream-url').value.trim();
  const title = document.getElementById('stream-title').value.trim();
  const selVal = document.getElementById('stream-cat-select').value;
  const category = (selVal === '__new__') ? document.getElementById('stream-cat-new').value.trim() : '';
  const category_id = (selVal === '__new__') ? 0 : (parseInt(selVal) || 1);
  const duration_sec = parseInt(document.getElementById('stream-dur').value) || 1800;

  if (!url) return;
  if (selVal === '__new__' && !category) {
    alert('Please enter a name for the new category.');
    return;
  }

  const res = await fetch('/api/manage/streams', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, title, category_id, category, duration_sec })
  });
  if (!res.ok) {
    alert('Failed to add stream: ' + await res.text());
    return;
  }

  document.getElementById('stream-url').value = '';
  document.getElementById('stream-title').value = '';
  document.getElementById('stream-cat-new').value = '';
  loadTrackManager();
}

async function addLineInToCategory() {
  const device = document.getElementById('linein-dev-select').value || 'default';
  const title = document.getElementById('linein-title').value.trim();
  const selVal = document.getElementById('linein-cat-select').value;
  const category = (selVal === '__new__') ? document.getElementById('linein-cat-new').value.trim() : '';
  const category_id = (selVal === '__new__') ? 0 : (parseInt(selVal) || 1);
  const duration_sec = parseInt(document.getElementById('linein-dur').value) || 300;

  if (selVal === '__new__' && !category) {
    alert('Please enter a name for the new category.');
    return;
  }

  const res = await fetch('/api/manage/linein', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ device, title, category_id, category, duration_sec })
  });
  if (!res.ok) {
    alert('Failed to add Line-In source: ' + await res.text());
    return;
  }

  document.getElementById('linein-title').value = '';
  document.getElementById('linein-cat-new').value = '';
  loadTrackManager();
}

function toggleScanNewCat() {
  const sel = document.getElementById('scan-cat-select').value;
  const newInput = document.getElementById('scan-cat-new');
  newInput.style.display = (sel === '__new__') ? 'inline-block' : 'none';
  if (sel === '__new__') newInput.focus();
}

async function createCategory() {
  const name = document.getElementById('new-cat-name').value.trim();
  if (!name) return;
  await post('/api/categories/create', { name });
  document.getElementById('new-cat-name').value = '';
  loadTrackManager();
}

async function renameCategory(id, currentName) {
  const newName = prompt('Enter new category name:', currentName);
  if (!newName || !newName.trim() || newName.trim() === currentName) return;
  await fetch('/api/categories', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id: id, name: newName.trim() })
  });
  loadTrackManager();
}

async function deleteCategory(id, name) {
  if (!confirm(`Delete category "${name}" and remove its tracks from the database? (Audio files on disk will NOT be deleted.)`)) return;
  await fetch('/api/categories?id=' + id, { method: 'DELETE' });
  loadTrackManager();
}

function changePage(delta) {
  const maxPage = Math.max(1, Math.ceil(mgrTotal / mgrLimit));
  const next = mgrPage + delta;
  if (next >= 1 && next <= maxPage) {
    loadManagedTracks(next);
    const tbl = document.getElementById('mgr-body')?.closest('table');
    if (tbl) tbl.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }
}

async function queueTrackFromManager(id, btn) {
  await post('/api/queue/add?id=' + id);
  if (btn) {
    const orig = btn.textContent;
    btn.textContent = 'Queued!';
    btn.disabled = true;
    setTimeout(() => {
      btn.textContent = orig;
      btn.disabled = false;
    }, 1000);
  }
}

async function loadManagedTracks(page) {
  if (page) mgrPage = page;
  document.getElementById('select-all-tracks').checked = false;

  const q = document.getElementById('mgr-search').value;
  const cat = document.getElementById('mgr-cat-filter').value;
  const res = await fetch(`/api/manage/tracks?q=${encodeURIComponent(q)}&category_id=${cat}&page=${mgrPage}`);
  const data = await res.json();

  const tracks = data.tracks || [];
  mgrTotal = data.total || 0;
  mgrPage = data.page || 1;

  const start = mgrTotal === 0 ? 0 : (mgrPage - 1) * mgrLimit + 1;
  const end = Math.min(mgrPage * mgrLimit, mgrTotal);
  const statusText = `${start} - ${end} / ${mgrTotal}`;
  const isFirstPage = (mgrPage <= 1);
  const isLastPage = (end >= mgrTotal);

  document.getElementById('mgr-status').textContent = statusText;
  document.getElementById('btn-prev-page').disabled = isFirstPage;
  document.getElementById('btn-next-page').disabled = isLastPage;

  const botStatus = document.getElementById('mgr-status-bottom');
  if (botStatus) {
    botStatus.textContent = statusText;
    document.getElementById('btn-prev-page-bottom').disabled = isFirstPage;
    document.getElementById('btn-next-page-bottom').disabled = isLastPage;
  }

  document.getElementById('mgr-body').innerHTML = tracks.map(t => {
    const opts = allCategories.map(c =>
      `<option value="${c.id}" ${c.id === t.category_id ? 'selected' : ''}>${c.name}</option>`
    ).join('');
    return `<tr>
      <td><input type="checkbox" class="track-chk" value="${t.id}"></td>
      <td>${t.artist}</td>
      <td>${t.title}</td>
      <td><select onchange="updateTrack(${t.id}, this.value, ${t.enabled})">${opts}</select></td>
      <td><input type="checkbox" ${t.enabled ? 'checked' : ''} onchange="updateTrack(${t.id}, ${t.category_id}, this.checked)"></td>
      <td>${t.play_count}</td>
      <td><button onclick="queueTrackFromManager(${t.id}, this)">Play Next</button></td>
    </tr>`;
  }).join('');
}

function toggleSelectAll(master) {
  document.querySelectorAll('.track-chk').forEach(cb => cb.checked = master.checked);
}

async function bulkMoveTracks() {
  const ids = Array.from(document.querySelectorAll('.track-chk:checked')).map(cb => parseInt(cb.value));
  const targetCat = parseInt(document.getElementById('bulk-cat-target').value);
  if (ids.length === 0 || !targetCat) return;
  await post('/api/manage/tracks/bulk', { ids: ids, category_id: targetCat });
  loadManagedTracks(mgrPage);
}

async function updateTrack(id, categoryId, enabled) {
  await post('/api/manage/tracks/update', { id: id, category_id: parseInt(categoryId), enabled: !!enabled });
}

async function startWebScan() {
  const directory = document.getElementById('scan-dir').value.trim();
  const sel = document.getElementById('scan-cat-select').value;
  const category = (sel === '__new__') ? document.getElementById('scan-cat-new').value.trim() : sel;
  const clean = document.getElementById('scan-clean').checked;

  if (!directory) return;
  if (sel === '__new__' && !category) { alert('Please enter a name for the new category.'); return; }

  const res = await fetch('/api/scan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ directory, category, clean })
  });
  if (res.status === 409) { alert('A scan is already running.'); return; }
  document.getElementById('scan-cat-new').value = '';
  pollScanStatus();
}

async function pollScanStatus() {
  const res = await fetch('/api/scan');
  const data = await res.json();
  const badge = document.getElementById('scan-badge');
  const btn = document.getElementById('btn-scan');

  if (data.scanning) {
    badge.style.display = 'inline-block';
    btn.disabled = true;
    setTimeout(pollScanStatus, 1500);
  } else {
    badge.style.display = 'none';
    btn.disabled = false;
    loadTrackManager();
  }
}

function openBrowser(targetInputId, dirsOnly) {
  browserTargetInput = targetInputId;
  browserDirsOnly = dirsOnly;
  document.getElementById('browser-title').textContent = dirsOnly ? 'Select Folder' : 'Select File';
  document.getElementById('btn-select-folder').style.display = dirsOnly ? 'inline-block' : 'none';
  document.getElementById('browser-modal').style.display = 'flex';
  const existing = document.getElementById(targetInputId).value.trim();
  browseDir(existing || '');
}

function closeBrowser() {
  document.getElementById('browser-modal').style.display = 'none';
}

function selectCurrentFolder() {
  const cur = document.getElementById('browser-current').value;
  if (!cur) return;
  document.getElementById(browserTargetInput).value = cur;
  if (browserTargetInput === 'cfg-saytime') markSettingsDirty();
  closeBrowser();
}

async function browseDir(path) {
  const res = await fetch(`/api/browse?path=${encodeURIComponent(path)}&dirs_only=${browserDirsOnly}`);
  if (!res.ok) {
    if (path !== '') return browseDir('');
    return;
  }
  const data = await res.json();
  browserParent = data.parent || '';
  document.getElementById('browser-current').value = data.current || 'Drives';
  document.getElementById('btn-browser-up').disabled = (!data.current && !data.parent);

  document.getElementById('browser-list').innerHTML = (data.entries || []).map(item => {
    const safeAttr = item.path.replace(/"/g, '&quot;');
    if (item.is_dir) {
      return `<tr style="cursor:pointer;" data-path="${safeAttr}" onclick="browseDir(this.dataset.path)"><td><strong>[DIR]</strong> ${item.name}</td></tr>`;
    }
    return `<tr style="cursor:pointer;" data-path="${safeAttr}" onclick="pickFile(this.dataset.path)"><td>${item.name}</td></tr>`;
  }).join('');
}

function pickFile(path) {
  document.getElementById(browserTargetInput).value = path;
  if (browserTargetInput === 'cfg-tts-bin') { refreshTTSVoices(); markSettingsDirty(); }
  closeBrowser();
}

async function refreshTTSVoices(selectedVoice) {
  const bin = document.getElementById('cfg-tts-bin').value.trim();
  const res = await fetch('/api/tts/voices?bin=' + encodeURIComponent(bin));
  const voices = (await res.json()) || [];

  const sel = document.getElementById('cfg-tts-voice');
  const current = selectedVoice !== undefined ? selectedVoice : sel.value;
  sel.innerHTML = '<option value="">OS Default Voice</option>' +
    voices.map(v => `<option value="${v}">${v}</option>`).join('');

  if (current && !voices.includes(current)) {
    sel.innerHTML += `<option value="${current}">${current}</option>`;
  }
  sel.value = current || '';
}

function applyBalconPreset() {
  const binInput = document.getElementById('cfg-tts-bin');
  if (!binInput.value.trim()) binInput.value = 'bin\\balcon.exe';
  document.getElementById('cfg-tts-args').value = '-n "%voice%" -t "%text%" -w "%out%"';
  markSettingsDirty();
  refreshTTSVoices();
}

function setSettingsLoading(isLoading) {
  const badge = document.getElementById('cfg-loading-badge');
  const saveBtn = document.getElementById('btn-save-settings');
  if (badge) badge.style.display = isLoading ? 'inline-block' : 'none';
  if (saveBtn) saveBtn.disabled = isLoading;

  document.querySelectorAll('#tab-settings .card').forEach(card => {
    card.style.opacity = isLoading ? '0.55' : '1';
    card.style.pointerEvents = isLoading ? 'none' : 'auto';
  });
}

async function loadSettings() {
  setSettingsLoading(true);
  const prioSel = document.getElementById('cfg-priority');
  if (prioSel) prioSel.value = '';
  try {
    const [cfgRes, devRes] = await Promise.all([fetch('/api/config'), fetch('/api/devices')]);
    const cfg = await cfgRes.json();
    const devs = (await devRes.json()) || [];

    const sel = document.getElementById('cfg-device');
    sel.innerHTML = '<option value="">Default OS Output</option>' +
      '<option value="none">None / Headless (Stream Only)</option>' +
      devs.map(d => `<option value="${d}">${d}</option>`).join('');
    if (cfg.audio_device && cfg.audio_device !== 'none' && !devs.includes(cfg.audio_device)) {
      sel.innerHTML += `<option value="${cfg.audio_device}">${cfg.audio_device} (Offline)</option>`;
    }
  
    isAutoPlay = !!cfg.auto_play;
    renderAutoPlayButton();

    sel.value = cfg.audio_device || '';
    document.getElementById('cfg-port').value = cfg.web_port || 8080;
  
    initialAudioDevice = cfg.audio_device || '';
    initialWebPort = cfg.web_port || 8080;
    checkRestartNeeded();
  
    loadEqualizer();

    document.getElementById('cfg-autoplay').checked = !!cfg.auto_play;
    document.getElementById('cfg-split-artists').checked = cfg.split_multi_artists !== false;
    document.getElementById('cfg-saytime').value = cfg.say_time_dir || './SayTime';
    document.getElementById('cfg-tts-bin').value = cfg.tts_bin || '';
    document.getElementById('cfg-tts-args').value = cfg.tts_args || '';
    document.getElementById('cfg-trim-start').checked = !!cfg.trim_start_silence;
    document.getElementById('cfg-trim-end').checked = !!cfg.trim_end_silence;
    document.getElementById('cfg-trim-db').value = cfg.silence_threshold_db || -50;
    document.getElementById('cfg-crossfade').value = cfg.crossfade_sec ?? 4;
    document.getElementById('cfg-gain-db').value = cfg.output_gain_db ?? 0;
    document.getElementById('cfg-backend').value = cfg.player_backend || 'ffmpeg';

    // Live Streaming & Icecast / Shoutcast fields
    document.getElementById('cfg-stream-enabled').checked = !!cfg.stream_enabled;
    document.getElementById('cfg-stream-bitrate').value = String(cfg.stream_bitrate || 128);
    document.getElementById('cfg-station-name').value = cfg.stream_name || '';
    document.getElementById('cfg-station-genre').value = cfg.stream_genre || '';
    document.getElementById('cfg-icecast-enabled').checked = !!cfg.icecast_enabled;
    document.getElementById('cfg-icecast-host').value = cfg.icecast_host || '';
    document.getElementById('cfg-icecast-port').value = cfg.icecast_port || 8000;
    document.getElementById('cfg-icecast-mount').value = cfg.icecast_mount || '/stream.mp3';
    document.getElementById('cfg-icecast-user').value = cfg.icecast_user || 'source';
    document.getElementById('cfg-icecast-pass').value = cfg.icecast_password || '';
  
    document.getElementById('cfg-priority').value = cfg.process_priority || 'normal';

    await refreshTTSVoices(cfg.tts_voice || '');
  } finally {
    setSettingsLoading(false);
    const dirty = document.getElementById('cfg-dirty-badge');
    if (dirty) dirty.style.display = 'none';
  }
}

async function testTTS() {
  const res = await fetch('/api/tts/test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      text: 'Now playing: Queen, Bohemian Rhapsody.',
      tts_bin: document.getElementById('cfg-tts-bin').value.trim(),
      tts_args: document.getElementById('cfg-tts-args').value.trim(),
      tts_voice: document.getElementById('cfg-tts-voice').value
    })
  });
  if (!res.ok) alert('TTS Error: ' + await res.text());
}

function getCurrentCartPage() {
  if (!cartPages.length) return null;
  let found = cartPages.find(p => p.id === selectedCartPageID);
  if (!found) {
    found = cartPages[0];
    selectedCartPageID = found.id;
    localStorage.setItem('goradio_cw_page', String(selectedCartPageID));
  }
  return found;
}

function renderCartwallSelector() {
  const sel = document.getElementById('cw-page-select');
  if (!sel) return;
  const cur = getCurrentCartPage();
  sel.innerHTML = cartPages.map(p =>
    `<option value="${p.id}" ${cur && p.id === cur.id ? 'selected' : ''}>${escHtml(p.name)}</option>`
  ).join('');
}

function selectCartwallPage(id) {
  selectedCartPageID = parseInt(id) || 0;
  localStorage.setItem('goradio_cw_page', String(selectedCartPageID));
  renderCartwall();
}

async function createCartwallPage() {
  const name = prompt('Enter new cartwall name (e.g. Mary\'s Cartwall):');
  if (!name || !name.trim()) return;
  const res = await fetch('/api/cartwall/pages', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: name.trim() })
  });
  const data = await res.json();
  cartPages = data.pages || [];
  selectedCartPageID = data.selected_id || (cartPages[0]?.id || 0);
  localStorage.setItem('goradio_cw_page', String(selectedCartPageID));
  renderCartwallSelector();
  renderCartwall();
}

async function renameCartwallPage() {
  const cur = getCurrentCartPage();
  if (!cur) return;
  const newName = prompt('Rename cartwall:', cur.name);
  if (!newName || !newName.trim() || newName.trim() === cur.name) return;
  const res = await fetch('/api/cartwall/pages', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id: cur.id, name: newName.trim() })
  });
  const data = await res.json();
  cartPages = data.pages || [];
  renderCartwallSelector();
}

async function deleteCartwallPage() {
  const cur = getCurrentCartPage();
  if (!cur) return;
  if (cartPages.length <= 1) {
    alert('You must keep at least one cartwall.');
    return;
  }
  if (!confirm(`Delete "${cur.name}" and all of its pads?`)) return;
  const res = await fetch('/api/cartwall/pages?id=' + cur.id, { method: 'DELETE' });
  const data = await res.json();
  cartPages = data.pages || [];
  selectedCartPageID = data.selected_id || (cartPages[0]?.id || 0);
  localStorage.setItem('goradio_cw_page', String(selectedCartPageID));
  renderCartwallSelector();
  renderCartwall();
}

async function loadCartwall() {
  const res = await fetch('/api/cartwall');
  const data = await res.json();
  cartPages = data.pages || [];
  cartActiveKeys = data.active || [];
  renderCartwallSelector();
  renderCartwall();
}

function renderCartwall() {
  const grid = document.getElementById('cartwall-grid');
  const cur = getCurrentCartPage();
  if (!grid || !cur) return;
  const editMode = cartEditMode;

  grid.innerHTML = (cur.pads || []).map(p => {
    const isEmpty = !p.label && !p.action_param && !p.action_type;
    const isActive = cartActiveKeys.includes(`${cur.id}:${p.slot}`);
    const bg = isEmpty ? '#1b1f26' : (p.color || '#262b33');
    const border = isActive ? '2px solid #81c995' : '1px solid #383e4a';

    let badge = p.action_type || 'EMPTY';
    if (isActive) {
      badge = 'PLAYING';
    } else if (p.loop && (p.action_type === 'play_audio' || p.action_type === 'play_audio_solo')) {
      badge = 'LOOP';
    } else if (p.action_type === 'set_volume' && p.action_param !== '') {
      badge = `VOL ${p.action_param}%`;
    } else if (p.action_type === 'set_output_gain' && p.action_param !== '') {
      badge = `${p.action_param} dB`;
    } else if (p.action_type === 'play_audio_solo') {
      badge = 'SOLO';
    } else if (p.action_type === 'play_linein') {
      badge = 'LINE-IN';
    }

    const hasCue = (p.action_type === 'play_audio' || p.action_type === 'play_audio_solo') && (p.start_sec > 0 || p.end_sec > 0);
    let cueBadge = '';
    if (hasCue) {
      const s = p.start_sec > 0 ? `${Number(p.start_sec).toFixed(1)}s` : '0s';
      const e = p.end_sec > 0 ? `${Number(p.end_sec).toFixed(1)}s` : 'end';
      cueBadge = `<span style="background:rgba(0,0,0,0.42); padding:2px 5px; border-radius:4px; font-size:0.68rem; color:#fde293; font-variant-numeric:tabular-nums;">&#9986; ${s}&ndash;${e}</span>`;
    }

    const hotkey = CARTWALL_HOTKEYS[p.slot - 1];
    const keyHint = hotkey
      ? `<span style="background:rgba(255,255,255,0.12); padding:1px 5px; border-radius:3px; font-family:monospace; font-size:0.68rem; margin-left:4px;">${hotkey.toUpperCase()}</span>`
      : '';

    return `<button type="button" onclick="onCartPadClick(${p.slot})"
      style="background:${bg}; border:${border}; border-radius:8px; padding:14px 12px; min-height:86px; text-align:left; display:flex; flex-direction:column; justify-content:space-between; cursor:pointer; color:#fff; box-shadow:${isActive ? '0 0 12px rgba(129,201,149,0.45)' : 'none'};">
      <div style="display:flex; justify-content:space-between; align-items:center; gap:4px; font-size:0.72rem; opacity:0.9;">
        <span>#${p.slot}${keyHint}</span>
        <div style="display:flex; align-items:center; gap:4px;">
          ${cueBadge}
          <span style="background:rgba(0,0,0,0.35); padding:2px 6px; border-radius:4px; text-transform:uppercase;">${editMode ? 'EDIT' : badge}</span>
        </div>
      </div>
      <div style="font-size:1rem; font-weight:700; margin-top:8px; word-break:break-word;">
        ${escHtml(p.label || (editMode ? '+ Configure Pad' : 'Empty'))}
      </div>
    </button>`;
  }).join('');
}


async function onCartPadClick(slot) {
  const cur = getCurrentCartPage();
  if (!cur) return;
  const editMode = cartEditMode;
  const pad = (cur.pads || []).find(p => p.slot === slot);
  if (editMode || (!pad.label && !pad.action_param && !pad.action_type)) {
    openCartPadModal(slot);
    return;
  }
  const res = await fetch('/api/cartwall/fire', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ page_id: cur.id, slot })
  });
  if (res.ok) {
    const data = await res.json();
    cartActiveKeys = data.active || [];
    renderCartwall();
  }
}

async function stopAllCartwall() {
  await fetch('/api/cartwall/stop-all', { method: 'POST' });
  cartActiveKeys = [];
  renderCartwall();
}

async function openCartPadModal(slot) {
  const cur = getCurrentCartPage();
  if (!cur) return;
  editingCartSlot = slot;
  const pad = (cur.pads || []).find(p => p.slot === slot) || { slot, color: '#1a73e8' };
  document.getElementById('cw-modal-title').textContent = `${cur.name} — Pad #${slot}`;
  document.getElementById('cw-label').value = pad.label || '';
  document.getElementById('cw-color').value = (pad.color && pad.color !== '#262b33') ? pad.color : '#1a73e8';
  document.getElementById('cw-action-type').value = pad.action_type || 'play_audio';
  document.getElementById('cw-loop').checked = !!pad.loop;

  // Populate top-level cue points directly from pad.start_sec / pad.end_sec
  document.getElementById('cw-start-sec').value = pad.start_sec > 0 ? pad.start_sec : '';
  document.getElementById('cw-end-sec').value = pad.end_sec > 0 ? pad.end_sec : '';
  const speedSel = document.getElementById('cw-cue-speed');
  if (speedSel) speedSel.value = '1';
  setCueSpeed('cw', '1');

  await updateCartPadFormUI();

  const at = document.getElementById('cw-action-type').value;
  if (at === 'trigger_event' || at === 'play_category' || at === 'switch_rotation') {
    document.getElementById('cw-param-select').value = pad.action_param || '';
  } else if (at === 'toggle_announcements') {
    document.getElementById('cw-toggle-state').value = pad.action_param || 'true';
  } else if (at === 'play_stream') {
    if (pad.action_param && pad.action_param.startsWith('{')) {
      const parsed = JSON.parse(pad.action_param);
      document.getElementById('cw-param-text').value = parsed.url || '';
      document.getElementById('cw-stream-dur').value = parsed.duration_sec || '';
    } else {
      document.getElementById('cw-param-text').value = pad.action_param || '';
      document.getElementById('cw-stream-dur').value = '';
    }
  } else if (at === 'play_linein') {
    if (pad.action_param && pad.action_param.startsWith('{')) {
      const parsed = JSON.parse(pad.action_param);
      document.getElementById('cw-param-select').value = parsed.device || 'default';
      document.getElementById('cw-stream-dur').value = parsed.duration_sec || '';
    } else {
      document.getElementById('cw-param-select').value = pad.action_param || 'default';
      document.getElementById('cw-stream-dur').value = '';
    }
  } else {
    document.getElementById('cw-param-text').value = pad.action_param || '';
  }

  document.getElementById('cw-modal').style.display = 'flex';
}

async function saveCartPad() {
  const cur = getCurrentCartPage();
  if (!cur) return;
  const at = document.getElementById('cw-action-type').value;
  let param = '';
  if (at === 'trigger_event' || at === 'play_category' || at === 'switch_rotation') {
    param = document.getElementById('cw-param-select').value;
  } else if (at === 'toggle_announcements') {
    param = document.getElementById('cw-toggle-state').value;
  } else if (at === 'say_time') {
    param = JSON.stringify({ mode: 'overlay', duck_vol: 25 });
  } else if (at === 'play_stream') {
    const dur = parseInt(document.getElementById('cw-stream-dur').value) || 0;
    param = JSON.stringify({
      url: document.getElementById('cw-param-text').value.trim(),
      title: document.getElementById('cw-label').value.trim(),
      duration_sec: dur,
      mode: 'now'
    });
  } else if (at === 'play_linein') {
    const dur = parseInt(document.getElementById('cw-stream-dur').value) || 0;
    param = JSON.stringify({
      device: document.getElementById('cw-param-select').value || 'default',
      title: document.getElementById('cw-label').value.trim(),
      duration_sec: dur,
      mode: 'now'
    });
  } else {
    param = document.getElementById('cw-param-text').value.trim();
  }

  const isCueAction = (at === 'play_audio' || at === 'play_audio_solo');
  const startSec = isCueAction ? (parseFloat(document.getElementById('cw-start-sec').value) || 0) : 0;
  const endSec = isCueAction ? (parseFloat(document.getElementById('cw-end-sec').value) || 0) : 0;

  const res = await fetch('/api/cartwall', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      page_id: cur.id,
      pad: {
        slot: editingCartSlot,
        label: document.getElementById('cw-label').value.trim(),
        color: document.getElementById('cw-color').value,
        action_type: at,
        action_param: param,
        loop: document.getElementById('cw-loop').checked,
        start_sec: startSec,
        end_sec: endSec
      }
    })
  });
  const data = await res.json();
  cartPages = data.pages || [];
  closeCartPadModal();
  renderCartwall();
}

async function clearCartPad() {
  const cur = getCurrentCartPage();
  if (!cur) return;
  const res = await fetch('/api/cartwall', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      page_id: cur.id,
      pad: { slot: editingCartSlot, label: '', color: '#262b33', action_type: '', action_param: '', loop: false, start_sec: 0, end_sec: 0 }
    })
  });
  const data = await res.json();
  cartPages = data.pages || [];
  closeCartPadModal();
  renderCartwall();
}

async function updateCartPadFormUI() {
  const at = document.getElementById('cw-action-type').value;
  const pText = document.getElementById('cw-param-text');
  const pBtn = document.getElementById('btn-cw-browse');
  const pSel = document.getElementById('cw-param-select');
  const pTog = document.getElementById('cw-toggle-state');
  const pLoop = document.getElementById('cw-loop-wrap');
  const cwCue = document.getElementById('cw-cue-box');

  pText.style.display = 'none';
  pBtn.style.display = 'none';
  pSel.style.display = 'none';
  pTog.style.display = 'none';
  pLoop.style.display = (at === 'play_audio' || at === 'play_audio_solo') ? 'inline-flex' : 'none';
  if (cwCue) {
    cwCue.style.display = (at === 'play_audio' || at === 'play_audio_solo') ? 'block' : 'none';
  }

  const cwDur = document.getElementById('cw-stream-dur');
  if (cwDur) {
    cwDur.style.display = (at === 'play_stream' || at === 'play_linein') ? 'inline-block' : 'none';
    cwDur.placeholder = (at === 'play_linein') ? 'Max duration (sec, default 300)' : 'Max duration (sec, blank = 1h)';
  }

  if (at === 'play_audio' || at === 'play_audio_solo' || at === 'queue_audio' || at === 'script') {
    pText.style.display = 'inline-block';
    pText.placeholder = (at === 'script') ? 'Script path (C:/.../script.ps1)' : 'Audio file path (C:/.../sfx.mp3)';
    pBtn.style.display = 'inline-block';
  } else if (at === 'set_volume') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Volume 0 - 100 (e.g. 50)';
  } else if (at === 'set_output_gain') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Output Gain 0 - 24 dB (e.g. 12)';
  } else if (at === 'trigger_event') {
    pSel.style.display = 'inline-block';
    const evs = await (await fetch('/api/events')).json() || [];
    pSel.innerHTML = evs.map(e => `<option value="${escHtml(e.name)}">${escHtml(e.name)}</option>`).join('');
  } else if (at === 'play_category') {
    pSel.style.display = 'inline-block';
    const cats = await (await fetch('/api/categories')).json() || [];
    pSel.innerHTML = cats.map(c => `<option value="${escHtml(c.name)}">${escHtml(c.name)}</option>`).join('');
  } else if (at === 'switch_rotation') {
    pSel.style.display = 'inline-block';
    const rots = await (await fetch('/api/rotations')).json() || [];
    pSel.innerHTML = rots.map(r => `<option value="${escHtml(r.name)}">${escHtml(r.name)}</option>`).join('');
  } else if (at === 'toggle_announcements') {
    pTog.style.display = 'inline-block';
  } else if (at === 'play_stream') {
    pText.style.display = 'inline-block';
    pText.placeholder = 'Stream URL (https://...)';
  } else if (at === 'play_linein') {
    pSel.style.display = 'inline-block';
    await populateInputDevices(pSel);
  }
}

function stopCuePreview(prefix) {
  const audio = document.getElementById(prefix + '-cue-audio');
  if (!audio) return;
  if (cueLoopStopHandler) {
    audio.removeEventListener('timeupdate', cueLoopStopHandler);
    cueLoopStopHandler = null;
  }
  audio.pause();
  audio.src = '';
  audio.removeAttribute('src');
  audio.load();
}

function closeCartPadModal() {
  stopCuePreview('cw');
  editingCartSlot = 0;
  const modal = document.getElementById('cw-modal');
  if (modal) {
    modal.style.display = 'none';
  }
}

function markSettingsDirty() {
  const badge = document.getElementById('cfg-dirty-badge');
  if (badge) badge.style.display = 'inline-block';
}

async function saveAllSettings() {
  await saveSettings(true);
  await saveAnnouncements(true);
  document.getElementById('cfg-dirty-badge').style.display = 'none';
  alert('All station, streaming, and announcement settings saved!');
}

async function saveSettings(silent = false) {
  const res = await fetch('/api/config');
  const cfg = await res.json();

  const gainVal = parseFloat(document.getElementById('cfg-gain-db').value);
  cfg.output_gain_db = isNaN(gainVal) ? 0 : Math.max(0, Math.min(24, gainVal));

  cfg.audio_device = document.getElementById('cfg-device').value.trim();
  cfg.web_port = parseInt(document.getElementById('cfg-port').value) || 8080;
  cfg.auto_play = document.getElementById('cfg-autoplay').checked;
  cfg.split_multi_artists = document.getElementById('cfg-split-artists').checked;
  cfg.say_time_dir = document.getElementById('cfg-saytime').value.trim() || './SayTime';
  cfg.tts_bin = document.getElementById('cfg-tts-bin').value.trim();
  cfg.tts_args = document.getElementById('cfg-tts-args').value.trim();
  cfg.tts_voice = document.getElementById('cfg-tts-voice').value;
  cfg.trim_start_silence = document.getElementById('cfg-trim-start').checked;
  cfg.trim_end_silence = document.getElementById('cfg-trim-end').checked;
  cfg.silence_threshold_db = parseInt(document.getElementById('cfg-trim-db').value) || -50;
  cfg.player_backend = document.getElementById('cfg-backend').value || 'ffmpeg';
  const cfVal = parseFloat(document.getElementById('cfg-crossfade').value);
  cfg.crossfade_sec = isNaN(cfVal) ? 4 : Math.max(0, Math.min(15, cfVal));

  // Live Streaming & Icecast / Shoutcast fields
  cfg.stream_enabled = document.getElementById('cfg-stream-enabled').checked;
  cfg.stream_bitrate = parseInt(document.getElementById('cfg-stream-bitrate').value) || 128;
  cfg.stream_name = document.getElementById('cfg-station-name').value.trim();
  cfg.stream_genre = document.getElementById('cfg-station-genre').value.trim();
  cfg.icecast_enabled = document.getElementById('cfg-icecast-enabled').checked;
  cfg.icecast_host = document.getElementById('cfg-icecast-host').value.trim();
  cfg.icecast_port = parseInt(document.getElementById('cfg-icecast-port').value) || 8000;
  cfg.icecast_mount = document.getElementById('cfg-icecast-mount').value.trim() || '/stream.mp3';
  cfg.icecast_user = document.getElementById('cfg-icecast-user').value.trim() || 'source';
  cfg.icecast_password = document.getElementById('cfg-icecast-pass').value;

  cfg.process_priority = document.getElementById('cfg-priority').value || 'normal';

  isAutoPlay = !!cfg.auto_play;
  renderAutoPlayButton();

  await post('/api/config', cfg);
  document.getElementById('cfg-dirty-badge').style.display = 'none';
  checkRestartNeeded();
  if (!silent) alert('Station settings saved to config.json');
}

async function loadAnnouncements() {
  const res = await fetch('/api/announcements');
  const a = await res.json();
  document.getElementById('ann-enabled').checked = !!a.enabled;
  document.getElementById('ann-sel-mode').value = a.selection_mode || 'random';
  document.getElementById('ann-play-mode').value = a.playback_mode || 'overlay';
  document.getElementById('ann-duck').value = a.duck_volume || 25;
  document.getElementById('ann-pre-n').value = a.pre_every_n ?? 3;
  document.getElementById('ann-post-n').value = a.post_every_n ?? 5;
  document.getElementById('ann-post-all').checked = a.post_list_all !== false;
  document.getElementById('ann-cats').value = (a.categories || []).join(', ');
  document.getElementById('ann-pre-list').value = (a.pre || []).join('\n');
  document.getElementById('ann-post-list').value = (a.post || []).join('\n');
  document.getElementById('cfg-dirty-badge').style.display = 'none';
}

async function saveAnnouncements(silent = false) {
  const cats = document.getElementById('ann-cats').value.split(',').map(s => s.trim()).filter(Boolean);
  const pre = document.getElementById('ann-pre-list').value.split('\n').map(s => s.trim()).filter(Boolean);
  const postLines = document.getElementById('ann-post-list').value.split('\n').map(s => s.trim()).filter(Boolean);

  await post('/api/announcements', {
    enabled: document.getElementById('ann-enabled').checked,
    selection_mode: document.getElementById('ann-sel-mode').value,
    playback_mode: document.getElementById('ann-play-mode').value,
    duck_volume: parseInt(document.getElementById('ann-duck').value) || 25,
    categories: cats,
    pre_every_n: parseInt(document.getElementById('ann-pre-n').value) || 0,
    post_every_n: parseInt(document.getElementById('ann-post-n').value) || 0,
    post_list_all: document.getElementById('ann-post-all').checked,
    pre: pre,
    post: postLines
  });
  document.getElementById('cfg-dirty-badge').style.display = 'none';
  if (!silent) alert('Announcements saved to announcements.json');
}

async function moveQueueItem(index, delta) {
  await post(`/api/queue/move?index=${index}&delta=${delta}`);
}

async function removeQueueItem(index) {
  await post(`/api/queue/remove?index=${index}`);
}

async function clearPriorityQueue() {
  if (!confirm('Clear all tracks from the Priority Queue?')) return;
  await post('/api/queue/clear');
}

document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape') return;

  const isVisible = (id) => {
    const el = document.getElementById(id);
    return el && el.style.display !== 'none' && el.style.display !== '';
  };

  // 1. Top-most nested modals first (File/Folder Browser & Step Editor)
  if (isVisible('browser-modal')) {
    closeBrowser();
  } else if (isVisible('step-modal')) {
    closeStepModal();
  } else if (isVisible('steps-list-modal')) {
    closeStepsListModal();
  } else if (isVisible('event-modal')) {
    closeEventModal();
  } else if (isVisible('cw-modal')) {
    closeCartPadModal();
  } else if (isVisible('scan-modal')) {
    document.getElementById('scan-modal').style.display = 'none';
  } else if (isVisible('stream-modal')) {
    document.getElementById('stream-modal').style.display = 'none';
  } else if (isVisible('linein-modal')) {
    document.getElementById('linein-modal').style.display = 'none';
  } else if (isVisible('cat-modal')) {
    document.getElementById('cat-modal').style.display = 'none';
  }
});

setInterval(refreshStatus, 1000);
setInterval(() => {
  if (document.getElementById('tab-logs')?.classList.contains('active')) {
    refreshActiveLogView();
  }
}, 2000);
loadCartwall();
refreshStatus();
syncAutoPlayState();
updateEventFormUI();
