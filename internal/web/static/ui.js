import { icon } from './icons.js'
import { assembly } from './assembly.js'

export const $ = (s) => document.querySelector(s)
export const esc = (value) =>
  String(value ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
export const S = {
  lang: localStorage.getItem('rcu-lang') || 'zh',
  dark: (localStorage.getItem('rcu-theme') || 'light') === 'dark',
  view: 'modules',
  filter: 'all',
  target: '',
  data: null,
  module: '',
  id: '',
  narrow: false,
  plan: null,
  preview: null,
  drafts: new Map(),
  selected: new Set(),
  targets: new Map(),
  hostPlans: [],
  dependants: [],
  lastRevision: null,
  busy: false,
  blocked: false,
}
export const t = (zh, en) => (S.lang === 'zh' ? zh : en)
export const title = (r) => esc(t(r.title, r.titleEn))
export const role = () => S.data.catalog.find((r) => r.id === S.module)
export const current = () => S.data.instances.find((i) => i.id === S.id && i.module === S.module)
export const instances = (id) => S.data.instances.filter((i) => i.module === id)
export const pick = (id) => {
  S.module = id
  S.id = instances(id)[0]?.id || ''
}
export const compact = () => matchMedia('(max-width: 800px)').matches
export const name = (r) => r.product.toLowerCase()
export const address = () => S.target || t('本机', 'Local')
export const link = (url, label, extra = '') =>
  `<a class="link ${extra}" href="${esc(url)}" target="_blank" rel="noopener noreferrer">${label}${icon('upRight', 16)}</a>`
export const btn = (act, label, symbol = '', cls = '', attrs = '') =>
  `<button type="button" data-act="${act}" class="${cls}" ${attrs}>${symbol ? icon(symbol) : ''}<span>${esc(label)}</span></button>`
export const glyph = (act, label, symbol) =>
  `<button type="button" class="glyph" data-act="${act}" aria-label="${esc(label)}" title="${esc(label)}">${icon(symbol, 22)}</button>`
export const stateName = (key) =>
  ({
    running: t('运行中', 'Running'),
    stopped: t('已停止', 'Stopped'),
    starting: t('启动中', 'Starting'),
    failed: t('启动失败', 'Failed'),
    ready: t('安装包就绪', 'Setup ready'),
    exited: t('已退出', 'Exited'),
    waiting: t('等待依赖', 'Waiting'),
    retrying: t('重试中', 'Retrying'),
    unhealthy: t('检测异常', 'Unhealthy'),
    setupMissing: t('未获取安装包', 'Setup not downloaded'),
    new: t('未安装', 'Not installed'),
    offline: t('离线', 'Offline'),
  })[key] || key
export const stateLabel = (k = 'new') => `<span class="signal ${esc(k)}"><i></i>${esc(stateName(k))}</span>`
export const opName = (a) =>
  ({
    install: t('安装', 'Install'),
    deploy: t('安装并启动', 'Install and start'),
    configure: t('调整配置', 'Configure'),
    start: t('启动', 'Start'),
    stop: t('停止', 'Stop'),
    restart: t('重启', 'Restart'),
    remove: t('卸载', 'Remove'),
    repair: t('修复', 'Repair'),
    upgrade: t('更新', 'Update'),
    rollback: t('回滚', 'Rollback'),
    catalog: t('更新目录', 'Catalog updated'),
    online: t('CORE 已启动', 'CORE started'),
    offline: t('CORE 已退出', 'CORE stopped'),
    error: t('操作失败', 'Operation failed'),
    recovered: t('已恢复', 'Recovered'),
    reload: t('已重载目录', 'Catalog reloaded'),
    verify: t('校验文件', 'Verify files'),
    verified: t('校验通过', 'Verified'),
    cancel: t('取消', 'Cancel'),
    apply: t('应用方案', 'Apply plan'),
    refresh: t('检查更新', 'Check updates'),
    setup: t('运行安装包', 'Launch Setup'),
    open: t('打开客户端', 'Open client'),
    folder: t('打开目录', 'Open folder'),
    preflight: t('检查部署条件', 'Checking requirements'),
    download: t('下载中', 'Downloading'),
    unpack: t('解压中', 'Extracting'),
    plan: t('预览变更', 'Review changes'),
    cleanup: t('清理文件', 'Remove files'),
  })[a] || stateName(a)
export const changesHTML = (changes) =>
  changes.length
    ? `<ul class="changes">${changes.map((x) => `<li><strong>${esc(x.id)}</strong><span>${esc(opName(x.action))}</span><code>${esc(x.version)}</code></li>`).join('')}</ul>`
    : `<p>${t('当前配置与方案一致。', 'This plan matches the current deployment.')}</p>`
export function previewHTML() {
  if (S.plan?.hosts) {
    return S.hostPlans
      .map((h, n) => {
        const target = S.plan.hosts[n]
        return `<section class="plan-host"><h3>${esc(h.host === 'local' ? t('本机', 'Local') : h.host)} <small>${esc(h.platform)}</small></h3>${previewFor(h.changes || [], target.modules, h.dependants || [], h.platform)}</section>`
      })
      .join('')
  }
  return previewFor(S.preview || [], S.plan.modules, S.dependants, S.data.platform)
}
function previewFor(changes, modules, dependants, platform) {
  if (!changes.length) return changesHTML([])
  const rows = changes.map((x) => {
    const s = modules.find((m) => m.id === x.id)
    if (!s) return ''
    const r = S.data.catalog.find((m) => m.id === s.module)
    const labels = Object.entries(s.settings || {})
      .filter(
        ([key, value]) =>
          value &&
          !(s.settings.mode === 'native' && ['rcproxy', 'rcremote-hub'].includes(s.module) && key !== 'mode'),
      )
      .map(([key, value]) => {
        const f = r?.fields?.find((item) => item.key === key)
        return esc(f ? t(f.label, f.labelEn) : key) + ' ' + esc(optionName(value))
      })
    const setup = s.module === 'rcremote' && platform === 'windows-amd64'
    if (s.requires?.length) labels.push(t('依赖 ', 'Requires ') + s.requires.map(esc).join(', '))
    if (!setup) labels.push(esc(optionName(s.restart)))
    const mode = setup
      ? t('仅获取安装包', 'Get Setup only')
      : s.enabled
        ? t('启用', 'Enabled')
        : t('停用', 'Disabled')
    return `<li><strong>${esc(s.id)}</strong><span>${esc(opName(x.action))}</span><code>${esc(x.version)}</code><div class="plan-spec"><b>${esc(s.module)} · ${mode}</b>${labels.length ? '<span>' + labels.join(' · ') + '</span>' : ''}</div></li>`
  })
  const deps = dependants.length
    ? `<p class="note">${t('将连带重启', 'Also restarting')} ${dependants.map(esc).join(', ')}</p>`
    : ''
  return `<ul class="changes">${rows.join('')}</ul>${deps}`
}
const numberOf = (n, zh, en) => t(n + ' ' + zh, n + ' ' + en + (n === 1 ? '' : 's'))
const info = (key, value) => `<div><dt>${key}</dt><dd>${value}</dd></div>`
const extension = (name) => (name.endsWith('.tar.gz') ? 'TAR.GZ' : esc(name.split('.').at(-1).toUpperCase()))
const platform = () =>
  S.data.platform
    .replace('windows', 'Windows')
    .replace('linux', 'Linux')
    .replace('darwin', 'macOS')
    .replace('-amd64', ' x64')
    .replace('-arm64', ' ARM64')
    .replace('-arm', ' ARMv7')
const formatTime = (time) => new Date(time).toLocaleString(t('zh-CN', 'en-GB'), { hour12: false })
const desc = (r) => esc(t(r.description, r.descriptionEn))
export function header() {
  const v = S.data
  document.documentElement.lang = t('zh-CN', 'en')
  document.documentElement.dataset.theme = S.dark ? 'dark' : 'light'
  const pages = [
    ['modules', t('模块', 'Modules')],
    ['deploy', t('部署', 'Deploy')],
    ['events', t('记录', 'Activity')],
  ]
  $('#nav').innerHTML = pages
    .map(
      ([id, text]) => `<a href="#${id}" ${S.view === id ? 'aria-current="page"' : ''}>${icon(id)}${text}</a>`,
    )
    .join('')
  const hosts = [...new Set(['', ...(v.hosts || []), S.target])]
  const local = v.mode === 'core' || (S.target && v.nodes) ? t('CORE 本机', 'CORE host') : t('本机', 'Local')
  const hostLabel = (h) => !h ? local : v.nodes?.[h] === false ? h + ' · ' + t('离线', 'Offline') : h
  $('#utilities').innerHTML =
    `<label class="host">${icon('pc')}<select id="host" aria-label="${t('管理主机', 'Host')}">${hosts.map((h) => `<option value="${esc(h)}" ${S.target === h ? 'selected' : ''}>${esc(hostLabel(h))}</option>`).join('')}</select>${icon('down', 16)}</label>
   ${S.target ? '' : btn('serverRole', t('职务', 'Role'), '', 'quiet')}
   <span class="divider"></span>${btn('lang', t('EN', '中文'), '', 'lang')}${glyph('theme', S.dark ? t('浅色模式', 'Light mode') : t('深色模式', 'Dark mode'), S.dark ? 'sun' : 'moon')}`
  $('#foot').innerHTML =
    `<span>${v.mode === 'node' ? t('RCU 节点', 'RCU node') : 'RCU CORE'} v${esc(v.version)}<i></i>${esc(platform())}</span>${link('https://github.com/RulerCor/RCU', icon('github') + ' GitHub')}`
}
export function heading() {
  const v = S.data
  const active = v.instances.filter((i) => i.pid).length
  const text = {
    modules: t('模块管理', 'Modules'),
    deploy: t('统一部署', 'Deployment'),
    events: t('操作记录', 'Activity'),
  }
  const actions = {
    modules:
      btn('refresh', opName('refresh'), 'refresh', 'quiet', v.offline ? 'disabled' : '') +
      btn('deployPage', t('批量部署', 'Deploy plan'), 'deploy', 'ink'),
    deploy:
      btn('import', t('导入方案', 'Import plan'), 'upload', 'quiet') +
      btn(
        'export',
        t('导出当前配置', 'Export current'),
        'install',
        'ink',
        v.instances.length ? '' : 'disabled',
      ),
    events: btn(
      'rollback',
      t('回滚上次部署', 'Roll back deployment'),
      'revert',
      'ink',
      v.rollback?.length ? '' : 'disabled',
    ),
  }
  const summary =
    S.view === 'modules'
      ? `<span class="summary"><b>${active}</b>${t('运行中', 'running')}<i></i><b>${v.instances.length}</b>${t('已安装', 'installed')}</span>`
      : ''
  $('#heading').innerHTML =
    `<div class="heading"><div><h1>${text[S.view]}</h1>${summary}${v.offline ? `<span class="offline">${t('离线模式', 'Offline mode')}</span>` : ''}</div><div class="actions">${actions[S.view]}</div></div>`
  document.title = text[S.view] + ' · RCU'
}

export function listHTML() {
  const v = S.data
  const list = v.catalog.filter((r) => S.filter === 'all' || instances(r.id).length)
  const products = [...new Set(list.map((r) => r.product))]
  return `<div class="sidebar"><div class="filter">${[
    ['all', t('全部模块', 'All modules')],
    ['installed', t('已安装', 'Installed')],
  ]
    .map(
      ([key, text]) =>
        `<button data-act="filter" data-value="${key}" aria-pressed="${S.filter === key}">${text}</button>`,
    )
    .join('')}</div>
 <div class="roles">${
   products
     .map(
       (p) => `<section><h2>${icon(p.toLowerCase(), 24)}${esc(p)}</h2>
 ${list
   .filter((r) => r.product === p)
   .map((r) => {
     const group = instances(r.id)
     const phase =
       group.find((i) => ['failed', 'unhealthy', 'retrying', 'waiting'].includes(i.state))?.state ||
       group.find((i) => i.pid)?.state ||
       group[0]?.state
     return `<button class="role" data-act="pick" data-id="${esc(r.id)}" aria-pressed="${r.id === S.module}">
      <span>${title(r)}${group.length > 1 ? ' × ' + group.length : ''}</span>${phase ? stateLabel(phase) : icon('right', 18)}</button>`
   })
   .join('')}</section>`,
     )
     .join('') ||
   `<div class="blank"><p>${t('此主机还没有安装模块。', 'No modules installed on this host.')}</p>${btn('all', t('查看全部模块', 'View all modules'), 'arrow', 'outline')}</div>`
 }
 </div></div>`
}
function art(r) {
  const group = S.data.catalog.filter((a) => a.product === r.product)
  return `<figure>${assembly(group, r.id, S.data.instances)}</figure>`
}
function hero(r, i) {
  const status = i?.state || (r.asset.setup ? 'setupMissing' : 'new')
  const repo = 'https://github.com/' + r.repository
  return `<section class="hero">
 <div class="identity">
   <div class="line">${stateLabel(status)}<span class="ver">${esc(i?.version || r.version)}</span></div>
   <h2>${esc(r.product)}</h2><h3>${title(r)}</h3><p>${desc(r)}</p>
   ${link(repo, icon('github') + t('项目说明', 'Project guide'))}
 </div>${art(r)}</section>`
}
const val = (r, f, i) => i?.settings?.[f.key] ?? f.default ?? ''
const optionName = (x) =>
  ({
    local: t('本机模式', 'Local'),
    native: t('原生配置', 'Native config'),
    managed: t('组织托管', 'Managed'),
    personal: t('独立中继', 'Personal'),
    'on-failure': t('异常退出后重试', 'Retry on failure'),
    never: t('手动恢复', 'Manual recovery'),
  })[x] || x
const optionsHTML = (list, value) =>
  list
    .map((x) => `<option value="${esc(x)}" ${value === x ? 'selected' : ''}>${esc(optionName(x))}</option>`)
    .join('')
function input(f, value, locked) {
  const attrs = `name="setting.${esc(f.key)}" ${locked ? 'readonly' : ''}`
  if (f.kind === 'choice') return `<select ${attrs}>${optionsHTML(f.options, value)}</select>`
  const num = ['port', 'number'].includes(f.kind)
  return `<input ${attrs} ${num ? `type="number" min="${f.kind === 'port' ? 1024 : (f.min ?? 0)}" max="${f.kind === 'port' ? 65535 : (f.max ?? 0)}" required` : 'type="text" maxlength="253"'} value="${esc(value)}" autocomplete="off" spellcheck="false">`
}
export const draftKey = () => [S.target, S.module, S.id].join('/')
export function config(r, i) {
  const list = S.data.instances.filter((x) => x.id !== i?.id && !x.setup)
  const showMore = r.asset.setup
    ? ''
    : `<div class="fields">
  ${(r.fields || []).map((f) => `<label class="field" data-key="${esc(f.key)}">${esc(t(f.label, f.labelEn))}${input(f, val(r, f, i), !!(i?.nodePortLocked && f.key === 'nodePort'))}</label>`).join('')}
  <label class="field">${t('故障恢复', 'Recovery')}<select name="restart">${optionsHTML(['on-failure', 'never'], i?.restart || 'on-failure')}</select></label>
  ${list.length ? `<fieldset><legend>${t('依赖实例', 'Dependencies')}</legend>${list.map((x) => `<label class="choice"><input type="checkbox" name="depends" value="${esc(x.id)}" ${i?.requires?.includes(x.id) ? 'checked' : ''}>${esc(x.id)}</label>`).join('')}</fieldset>` : ''}
  </div>`
  const reserved = new Set(S.data.instances.map((x) => x.id))
  let id = r.id,
    n = 1
  while (reserved.has(id)) {
    const suffix = '-' + ++n
    id = r.id.slice(0, 40 - suffix.length) + suffix
  }
  return `<form id="config">
   ${
     !i
       ? `<div class="newID"><label class="field">${t('实例名称', 'Instance name')}<input name="id" value="${esc(id)}" required maxlength="40" pattern="[a-z][a-z0-9\\-]{0,39}" autocomplete="off" autocapitalize="none" spellcheck="false"></label>
     <div class="filemeta"><span>${extension(r.asset.file)}</span><strong>${(r.asset.size / 1048576).toFixed(1)} MB</strong></div></div>`
       : ''
   }
   ${showMore ? `<details class="settings" ${i ? 'open' : ''}><summary>${icon('settings')}${t('运行配置', 'Runtime settings')}${icon('down')}</summary><div class="settings-body">${showMore}<p class="note" id="mode-help"></p></div></details>` : ''}
   ${!i ? `<div class="bar"><span class="under">${icon('shield')}${t('校验 SHA-256 后安装', 'SHA-256 verified before install')}</span>${btn('install', r.asset.setup ? t('获取安装包', 'Get Setup') : t('安装模块', 'Install module'), 'install', 'primary')}</div>` : !i.setup ? `<div class="bar changed" hidden><span>${i.pid ? t('应用后将重启此实例。', 'Applying restarts this instance.') : t('有未保存的修改。', 'Unsaved changes.')}</span><div>${btn('reset', t('放弃', 'Discard'), '', 'quiet')}${btn('configure', t('应用配置', 'Apply settings'), 'check', 'primary')}</div></div>` : ''}
 </form>`
}
function tabs(r, i) {
  const group = instances(r.id)
  if (!group.length) return ''
  return `<div class="instances">${group.map((x) => `<button data-act="instance" data-id="${esc(x.id)}" aria-pressed="${x.id === i?.id}">${esc(x.id)}</button>`).join('')}
 ${r.unlisted || r.asset.setup || r.id === 'rcfrp' ? '' : btn('add', t('新建实例', 'New instance'), 'add', 'quiet', `aria-pressed="${!i}"`)}</div>`
}
function actions(i) {
  if (!i) return ''
  const remote = !!S.target
  const live = i.pid || i.state === 'waiting' || i.state === 'retrying'
  const c = i.console && /^http:\/\/127\.0\.0\.1:\d+\//.test(i.console) ? i.console : ''
  const open = remote
    ? ''
    : c
      ? link(c, t('打开管理台', 'Open console'), 'outline')
      : i.module === 'rcfrp' && i.pid && S.data.platform.startsWith('windows')
        ? btn('open', t('打开客户端', 'Open client'), 'upRight', 'outline')
        : ''
  const main = i.setup
    ? remote
      ? ''
      : btn('setup', opName('setup'), 'upRight', 'primary')
    : live
      ? btn('restart', opName('restart'), 'refresh', 'quiet') + btn('stop', opName('stop'), 'stop', 'outline')
      : (i.enabled ? btn('stop', t('停用', 'Disable'), 'stop', 'outline') : '') +
        btn('start', opName('start'), 'start', 'primary')
  return `<div class="control">
  <div>${i.pid ? `<code>PID ${esc(i.pid)}</code><span>${i.health === 'http' ? (i.state === 'unhealthy' ? t('健康检查异常', 'Probe failed') : t('健康检查通过', 'HTTP ready')) : t('进程运行中', 'Process alive')}</span>` : i.setup ? t('由系统安装程序完成安装', 'Installation requires Setup') : i.enabled ? t('已启用', 'Enabled') : t('已停用', 'Disabled')}</div>
  <div class="actions">${open}${main}</div></div>
  ${i.problem ? `<p class="warning">${esc(i.problem)}</p>` : ''}
  ${i.files?.length ? `<p class="note">${t('启动前在数据目录准备', 'Required in the data directory') + ' '}${i.files.map((f) => `<code>${esc(f)}</code>`).join(' · ')}</p>` : ''}
  ${i.available ? `<div class="bar notice"><b>${t('发现新版本', 'Update available')} ${esc(i.available)}</b>${btn('upgrade', opName('upgrade'), 'install', 'primary')}</div>` : ''}`
}
function desktop(r) {
  if (!r.asset.setup || !S.data.desktopVersion) return ''
  return `<div class="system"><div>${icon('pc')}<b>${t('系统已安装', 'System installation')} RCRemote ${esc(S.data.desktopVersion)}</b></div>
 ${S.target ? '' : `<div class="actions">${btn('system-apps', t('系统应用管理', 'Windows apps'), '', 'quiet')}${btn('desktop', t('打开客户端', 'Open client'), 'upRight', 'outline')}</div>`}</div>`
}
function files(r, i) {
  const home = i?.data
  const repo = 'https://github.com/' + r.repository
  const meta = `<details class="package"><summary>${t('发行包信息', 'Package details')}${icon('down')}</summary>
  <dl>${info(t('可用版本', 'Available'), link(repo + '/releases/tag/' + r.version, esc(r.version)))}${info(t('文件', 'File'), esc(r.asset.file))}${info('SHA-256', `<code>${esc(r.asset.sha256)}</code>`)}</dl></details>`
  if (!i) return meta
  return `<div class="path"><strong>${t('数据目录', 'Data directory')}</strong><div class="path-row"><code>${esc(home)}</code>${glyph('copy', t('复制路径', 'Copy path'), 'copy')}${S.target ? '' : glyph('folder', t('打开目录', 'Open directory'), 'folder')}</div>
 ${i.module === 'rcproxy' && i.settings.mode === 'local' && i.pid ? `<p class="note">${t('登录时从此目录选择', 'Sign in using')} <code>local/admin.key</code></p>` : ''}
 ${i.module === 'rcremote-hub' && i.settings.mode === 'local' && i.pid ? `<p class="note">${t('管理密钥保存在', 'Admin key in')} <code>keys/admin.key</code></p>` : ''}
 </div>${meta}
 <div class="bar tools"><div>${btn('verify', opName('verify'), 'shield', 'quiet')}${btn('repair', opName('repair'), 'refresh', 'quiet')}</div>${btn('remove', i.setup ? t('移除安装包', 'Remove Setup') : opName('remove'), 'remove', 'danger')}</div>`
}
export function detailHTML() {
  const r = role(),
    i = current()
  if (!r || (S.filter === 'installed' && !instances(r.id).length))
    return `<div class="blank"><h2>${t('选择模块', 'Select a module')}</h2></div>`
  return `<article class="detail" aria-label="${esc(r.product)} ${title(r)}">
  ${btn('back', t('模块列表', 'Modules'), 'back', 'back quiet')}
  ${hero(r, i)}
  <div class="body">${r.unlisted ? '<p class="note">' + t('模块已从目录撤下。已装实例仍可管理。', 'Unlisted. Installed instances can still be managed.') + '</p>' : ''}${desktop(r)}${tabs(r, i)}${actions(i)}${r.unlisted && !i ? '' : config(r, i)}${files(r, i)}</div>
 </article>`
}
export function eventsHTML() {
  const events = S.data.events || []
  return `<section class="sheet"><div class="sheet-head"><h2>${esc(address())}</h2><span>${t('最近', 'Latest')} ${numberOf(events.length, '条记录', 'event')}</span></div>
 <ol class="events">${events.map((e) => `<li class="${e.action === 'error' ? 'bad' : ''}"><time>${esc(formatTime(e.time))}</time><b>${esc(e.id || 'RCU')}</b><span>${esc(opName(e.action))}</span><span>${esc(e.message)}</span></li>`).join('')}</ol>
 </section>`
}
function batchRows(available, selected, host = '') {
  return `<div class="batch">${available.map((r) => `<label class="batch-row"><input type="checkbox" name="include" data-host="${esc(host)}" data-version="${esc(r.version)}" value="${esc(r.id)}" ${selected.has(r.id) ? 'checked' : ''}><b>${esc(r.product)}</b><span>${title(r)}</span><code>${esc(r.version)}</code></label>`).join('') || `<p>${t('此主机可用的模块都已安装。', 'All available modules are installed on this host.')}</p>`}</div>`
}
export const availableRoles = (v) =>
  v.catalog.filter((r) => !r.unlisted && !v.instances.some((i) => i.id === r.id || i.module === r.id))
function hostRows(host) {
  const data = S.targets.get(host)
  const label = data ? t('刷新模块', 'Reload roles') : t('选择模块', 'Select roles')
  const online = S.data.nodes?.[host]
  const state = online === undefined ? '' : ' · ' + (online ? t('在线', 'Online') : t('离线', 'Offline'))
  return `<section class="batch-host"><div><h3>${icon('pc')}${esc(host + state)}</h3>${btn('loadHost', label, data ? 'refresh' : 'add', 'quiet', `data-id="${esc(host)}" ${online === false ? 'disabled' : ''}`)}</div>
 ${data ? `<p class="note">${esc(data.platform)}</p>${batchRows(data.roles, data.selected, host)}` : ''}</section>`
}
export function deployHTML() {
  const v = S.data
  const available = availableRoles(v)
  const others = S.target ? [] : v.hosts || []
  return `<input type="file" id="import" accept=".json,application/json" hidden>
 <div class="deploy-grid">
 <section class="sheet"><div class="sheet-head"><h2>${t('选择模块', 'Choose modules')}</h2><span>${esc(platform())}</span></div>
 ${v.mode === 'node' && !S.target ? `<p role="status">${t('从中央 RCU CORE 安装和调整这个节点的模块。', 'Install and manage modules for this node from the central RCU CORE.')}</p>` : ''}
 <p>${t('批量安装后，逐个配置和启动实例。已安装的实例保持原状。', 'Install modules together, then configure and start each instance. Existing instances stay unchanged.')}</p>
 ${others.length ? `<h3 class="local-host">${icon('pc')}${v.mode === 'core' ? t('CORE 本机', 'CORE host') : t('本机', 'Local')}</h3>` : ''}
 ${batchRows(available, S.selected)}
 ${others.map(hostRows).join('')}
 <div class="bar"><span>${others.length ? t('仅部署勾选的角色', 'Selected roles only') : esc(address())}</span>${btn('review', t('预览部署', 'Review plan'), 'arrow', S.preview?.length ? 'outline' : 'primary', available.length || others.length ? '' : 'disabled')}</div>
 </section>
 <section class="sheet review"><div class="sheet-head"><h2>${t('变更预览', 'Changes')}</h2></div>
 ${S.preview ? previewHTML() : `<p>${t('勾选模块或导入 JSON 方案，预览将要更改的实例。未列入方案的实例不会被移除。', 'Select modules or import a JSON plan to preview changes. Omitted instances are kept.')}</p>`}
 ${S.preview && S.lastRevision !== S.data.revision ? `<p class="warning">${t('部署已变化，请重新预览。', 'Deployment changed. Review again.')}</p>` : ''}
 ${S.preview?.length ? `<div class="bar">${btn('discardPlan', t('取消', 'Cancel'), '', 'quiet')}${btn('apply', opName('apply'), 'check', 'primary', S.lastRevision === S.data.revision ? '' : 'disabled')}</div>` : ''}
 <div class="undo"><h3>${t('上次部署', 'Last deployment')}</h3><p>${t('回滚恢复版本和运行配置，保留当前业务数据。', 'Rollback restores versions and settings. Application data stays in place.')}</p>${btn('rollback', t('查看回滚内容', 'Review rollback'), 'revert', 'outline', v.rollback?.length ? '' : 'disabled')}</div>
 </section></div>`
}
