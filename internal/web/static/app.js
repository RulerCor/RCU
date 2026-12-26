import {
  S,
  $,
  esc,
  t,
  title,
  role,
  current,
  instances,
  pick,
  compact,
  address,
  btn,
  glyph,
  opName,
  changesHTML,
  previewHTML,
  draftKey,
  header,
  heading,
  listHTML,
  detailHTML,
  eventsHTML,
  deployHTML,
  availableRoles,
} from './ui.js'
import { icon } from './icons.js'

let token = sessionStorage.getItem('rcu-access') || ''
let serial = 0,
  pending = 0,
  timer,
  toastTimer,
  discardFocus = false
let snapshotSignature = '',
  attempt = 0
const modal = $('#modal')
const paths = { modules: 'modules', deploy: 'deploy', events: 'events' }
const form = () => $('#config')

async function json(path, body, headers = {}) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
    cache: 'no-store',
    redirect: 'error',
  })
  if (response.status === 401) {
    token = ''
    sessionStorage.removeItem('rcu-access')
    throw Error(t('登录已过期，请运行 rcu open。', 'Sign-in expired. Run rcu open.'))
  }
  if (response.status === 400)
    throw Error(
      t(
        '请求不符合 RCU 规范。请检查 JSON 字段与类型。',
        'Check the JSON fields and types against the RCU schema.',
      ),
    )
  if (!response.ok) throw Error('HTTP ' + response.status)
  return response.json()
}
async function send(data, target = S.target) {
  const r = await json('/api', { ...data, target }, { Authorization: 'Bearer ' + token })
  if (r.error) throw Error(r.error)
  return r
}
function auth() {
  clearTimeout(timer)
  $('#workspace').replaceChildren($('#auth').content.cloneNode(true))
  for (const id of ['nav', 'utilities', 'heading', 'foot', 'progress', 'toast']) $('#' + id).replaceChildren()
  $('#progress').hidden = $('#toast').hidden = true
  if (modal.open) modal.close()
}
function explain(message) {
  if (S.lang !== 'zh') return message
  const help = [
    ['port unavailable', '端口已被占用或当前账号无权使用。请选择其他端口。'],
    ['port conflict', '多个实例使用了相同端口。请调整端口后重试。'],
    ['install disabled first', '启动前请先安装实例，再把所需文件放进实例数据目录。'],
    ['required to start', '启动前请填写必填设置并应用。'],
    ['built-in node', '内置节点已初始化。请使用原有节点端口，或新建实例。'],
    ['requires ', '请检查依赖实例是否存在且已启用。'],
    ['invalid instance ID', '实例名称须以小写字母开头，限 1–40 个小写字母、数字或连字符。'],
    ['dependency cycle', '实例之间形成了循环依赖。'],
    ['preflight failed on', '主机预检失败，没有执行变更。'],
    ['unregistered host', '该主机尚未登记。请在 CORE 上登记普通节点或 SSH 主机。'],
    ['manage node modules from the central RCU CORE', '请从中央 RCU CORE 修改这个节点上的模块。'],
    ['RCU node is offline', '节点当前离线。请检查节点服务和到 CORE 的 HTTPS 连接。'],
    ['RCU node listener is disabled', 'CORE 尚未开启节点连接入口。'],
    ['RCU node result unknown', '未收到节点回执。请先刷新目标状态，再决定是否重试。'],
    ['RCU node did not receive', '节点未领取操作。恢复连接后可以重试。'],
    ['deployment stopped on', '部署中断，请核对各目标主机的状态。'],
    ['deployment changed', '其他操作已更改部署，请刷新后重新预览。'],
    ['CORE busy', '当前主机正在执行其他操作，请稍后重试。'],
    ['context canceled', '操作已取消。'],
    ['failed SHA-256', '安装包校验失败。请重新获取官方文件。'],
    ['offline:', '离线模式下需要先准备对应版本的安装包。'],
    ['SSH request', '请检查 SSH 别名、主机密钥和目标机上的 RCU。'],
    ['unknown module', '当前平台或目录中没有该模块。'],
    ['native command failed', '原生配置检查未通过。请在目标机上执行 rcu logs 并指定实例名。'],
    ['not committed', '本次部署未生效。请查看记录和实例状态。'],
  ]
  const item = help.find(([key]) => message.includes(key))
  return item ? item[1] + ' ' + message : message
}
function problem(error) {
  const el = $('#problem')
  el.hidden = !error
  el.innerHTML = !error
    ? ''
    : `${icon('info')}<span>${esc(explain(String(error.message || error)))}</span>${S.blocked ? btn('retry', t('重试', 'Retry'), 'refresh', 'quiet') : glyph('dismiss', t('关闭', 'Dismiss'), 'close')}`
  if (error && el.getBoundingClientRect().bottom < 0) el.scrollIntoView({ block: 'nearest' })
}
function toast(message) {
  clearTimeout(toastTimer)
  const el = $('#toast')
  el.innerHTML = icon('check') + `<span>${esc(message)}</span>`
  el.hidden = false
  toastTimer = setTimeout(() => {
    el.hidden = true
  }, 2600)
}
function progress() {
  const el = $('#progress'),
    p = S.data?.progress
  const lock = S.busy || S.blocked || !!p
  const nodeLocal = S.data?.mode === 'node' && !S.target
  document.body.classList.toggle('pending', lock)
  for (const b of document.querySelectorAll('[data-act]')) {
    if (
      [
        'install',
        'remove',
        'start',
        'stop',
        'restart',
        'repair',
        'configure',
        'refresh',
        'upgrade',
        'apply',
        'review',
        'rollback',
        'setup',
        'verify',
        'open',
        'folder',
        'import',
        'export',
        'system-apps',
        'loadHost',
        'desktop',
        'serverRole',
      ].includes(b.dataset.act)
    ) {
      if (!b.hasAttribute('data-locked')) b.dataset.locked = String(b.disabled)
      const diagnostics = ['verify', 'folder', 'export', 'review', 'serverRole'].includes(b.dataset.act)
      b.disabled = lock || (nodeLocal && !diagnostics) || b.dataset.locked === 'true'
    }
  }
  const node = $('#host')
  if (node) node.disabled = S.busy || !!p
  if (S.blocked || (!p && !S.busy)) {
    el.hidden = true
    return
  }
  const done = p?.total ? Math.min(100, Math.floor(((p.done || 0) / p.total) * 100)) : 0
  el.hidden = false
  const stop = p && ['download', 'unpack', 'start', 'refresh', 'verify'].includes(p.stage)
  const key = [p?.id, p?.stage, !!p?.total, stop, S.lang].join('/')
  if (el.dataset.progress === key && el.childElementCount) {
    const bar = el.querySelector('progress')
    if (bar) {
      bar.value = done
      bar.nextElementSibling.textContent = done + '%'
    }
    return
  }
  el.dataset.progress = key
  el.innerHTML = `<span class="spin">${icon('refresh')}</span><b>${esc(p?.id || 'RCU')}</b><span>${esc(p ? opName(p.stage) : t('正在处理', 'Working'))}</span>${p?.total ? `<progress max="100" value="${done}"></progress><span>${done}%</span>` : ''}${stop ? btn('cancel', t('取消', 'Cancel'), '', 'quiet') : ''}`
}
function preserve() {
  const f = form()
  if (!f || !f.dataset.dirty) return
  S.drafts.set(f.dataset.draft, {
    values: [...new FormData(f).entries()],
    open: !!f.querySelector('details[open]'),
  })
}
function updateMode() {
  const f = form()
  if (!f) return
  if (S.module === 'rcproxy' && !current()) {
    const id = f.elements.namedItem('id')?.value
    const field = f.elements.namedItem('setting.nodePort')
    const port = Object.hasOwn(S.data.proxyPorts || {}, id) ? S.data.proxyPorts[id] : ''
    if (field && port) {
      field.value = port
      field.readOnly = true
    } else if (field?.readOnly) {
      field.readOnly = false
      field.value = field.defaultValue
    }
  }
  const native =
    ['rcproxy', 'rcremote-hub'].includes(S.module) && f.elements.namedItem('setting.mode')?.value === 'native'
  for (const label of f.querySelectorAll('[data-key]')) label.hidden = native && label.dataset.key !== 'mode'
  const note = $('#mode-help')
  if (note) {
    note.textContent = native
      ? t(
          '启动时读取实例目录中的原生配置，不改写其内容。',
          'Startup reads the native configuration from this instance directory.',
        )
      : S.module === 'rcproxy'
        ? t(
            '首次启动后，内置节点端口固定。管理端口可随时调整。',
            'The built-in node port is fixed after initialization. The console port can be changed later.',
          )
        : S.module === 'rcremote-hub'
          ? t(
              '管理员数字 ID 在 GitHub 账号资料中获取。密钥在本机生成。',
              'Use the numeric GitHub account ID. Keys are generated locally.',
            )
          : ''
    note.hidden = !note.textContent
  }
  const change = f.querySelector('.changed')
  if (change) change.hidden = !f.dataset.dirty
}
function restoreDraft() {
  const f = form()
  if (!f) return
  f.dataset.draft = draftKey()
  const draft = S.drafts.get(f.dataset.draft)
  if (draft) {
    for (const input of f.elements) {
      if (!input.name) continue
      const values = draft.values.filter(([key]) => key === input.name).map((x) => x[1])
      if (input.type === 'checkbox') input.checked = values.includes(input.value)
      else if (values.length) input.value = values[0]
    }
    if (f.querySelector('details')) f.querySelector('details').open = draft.open
    f.dataset.dirty = '1'
  }
  updateMode()
}
function render(focus = false) {
  if (!S.data) return
  const old = document.activeElement,
    oldAct = old?.dataset?.act,
    oldID = old?.dataset?.id
  const scroll = $('.roles')?.scrollTop || 0
  const settingsWasOpen = form()?.querySelector('details')?.open
  const oldKey = form()?.dataset.draft
  const packOpen = $('.package')?.open
  if (!discardFocus) preserve()
  discardFocus = false
  header()
  heading()
  const w = $('#workspace')
  if (S.view === 'modules') {
    const show = S.filter === 'all' || instances(S.module).length
    if (!show) {
      const first = S.data.catalog.find((r) => instances(r.id).length)
      if (first) pick(first.id)
      else S.narrow = false
    }
    w.innerHTML = `<div class="split ${S.narrow ? 'inspecting' : ''}">${listHTML()}${detailHTML()}</div>`
    if ($('.roles')) $('.roles').scrollTop = scroll
    restoreDraft()
    if (oldKey === draftKey()) {
      if (form()?.querySelector('details') && settingsWasOpen !== undefined)
        form().querySelector('details').open = settingsWasOpen
      if ($('.package') && packOpen !== undefined) $('.package').open = packOpen
    }
  } else w.innerHTML = S.view === 'events' ? eventsHTML() : deployHTML()
  progress()
  if (!modal.open) {
    if (focus) {
      $('#work').focus({ preventScroll: true })
      window.scrollTo(0, 0)
    } else if (oldAct) {
      const buttons = [...document.querySelectorAll('[data-act]')]
      const prev = buttons.find((b) => b.dataset.act === oldAct && b.dataset.id === oldID && !b.disabled)
      const next = prev || $('.role[aria-pressed=true]')
      next?.focus({ preventScroll: true })
    }
  }
}
function route(focus = true) {
  if (!S.data) return
  const [page, roleID, instanceID] = location.hash.slice(1).split('/')
  S.view = Object.hasOwn(paths, page) ? page : 'modules'
  const exists = S.data.catalog.find((r) => r.id === roleID)
  if (S.view === 'modules' && exists) {
    pick(roleID)
    if (instanceID === '~new' && !exists.unlisted) S.id = ''
    else if (instances(roleID).some((i) => i.id === instanceID)) S.id = instanceID
    S.narrow = true
  } else S.narrow = false
  if (!role() && S.data.catalog.length) pick(S.data.catalog[0].id)
  render(focus)
}
function navigate(page) {
  if (location.hash === '#' + page) route()
  else location.hash = page
}
function schedule() {
  clearTimeout(timer)
  if (!token) return
  timer = setTimeout(
    () => poll(),
    document.hidden ? 8000 : S.busy || S.data?.progress ? 500 : S.target ? 6000 : 2300,
  )
}
async function poll(force = false) {
  const id = ++serial
  const first = !S.data
  if (pending && !force) {
    schedule()
    return
  }
  pending = id
  try {
    const { status: v } = await send({ action: 'status' })
    if (id !== pending) return
    attempt = 0
    if (S.blocked) {
      S.blocked = false
      problem(null)
      force = true
    }
    const signature = JSON.stringify([
      v.revision,
      v.catalog,
      v.instances,
      v.events?.[0],
      v.hosts,
      v.nodes,
      v.mode,
      v.desktopVersion,
    ])
    const changed = snapshotSignature !== signature
    S.data = v
    if (!S.module || !role()) {
      const chosen = v.catalog.find((r) => instances(r.id).length) || v.catalog[0]
      if (chosen) pick(chosen.id)
    }
    if (S.id && !current() && S.module) pick(S.module)
    if (!S.id && instances(S.module).length && !location.hash.endsWith('/~new') && !form()?.dataset.dirty)
      pick(S.module)
    if (first) {
      snapshotSignature = signature
      route(false)
    } else if (force || (changed && !form()?.contains(document.activeElement) && !modal.open)) {
      snapshotSignature = signature
      render()
    } else progress()
  } catch (e) {
    if (id !== pending) return
    if (!token) {
      auth()
      problem(e)
      return
    }
    if (++attempt >= 2 || first || force) {
      S.blocked = true
      progress()
      problem(new Error(t('主机暂时不可用，正在重新连接。', 'Host unavailable. Reconnecting. ') + e.message))
    }
  } finally {
    if (id === pending) {
      pending = 0
      schedule()
    }
  }
}
function confirmAction(title, copy, label, detail = '', danger = false) {
  return new Promise((resolve) => {
    modal.innerHTML = `<div class="dialog-top"><h2 id="dialog-title">${esc(title)}</h2>${glyph('dismissModal', t('关闭', 'Close'), 'close')}</div>
    <div class="dialog-main"><p>${esc(copy)}</p>${detail}</div>
    <div class="dialog-bar">${btn('dismissModal', t('取消', 'Cancel'), '', 'outline', 'autofocus')}${btn('accept', label, '', danger ? 'destructive' : 'primary')}</div>`
    modal.returnValue = ''
    modal.addEventListener('close', () => resolve(modal.returnValue === 'yes'), { once: true })
    modal.showModal()
  })
}
async function serverRole() {
  const get = (data) => json('/role', data, { Authorization: 'Bearer ' + token })
  const view = await get({})
  if (view.error) throw Error(view.error)
  if (S.target || modal.open) return
  const name = (mode) => mode === 'node' ? t('普通节点', 'Node') : 'CORE'
  const endpoint = view.core || {}
  const field = (key, label, hint) =>
    `<label class="field"><span>${label}</span><input name="${key}" value="${esc(endpoint[key] || '')}" placeholder="${esc(hint)}" autocomplete="off"></label>`
  modal.innerHTML = `
    <div class="dialog-top"><h2 id="dialog-title">${t('本机职务', 'Local server role')}</h2>${glyph('dismissModal', t('关闭', 'Close'), 'close')}</div>
    <form id="server-role">
      <div class="dialog-main role-fields">
        <label class="field"><span>${t('职务', 'Role')}</span><select name="mode">
          ${['core', 'node'].map((mode) => `<option value="${mode}" ${view.mode === mode ? 'selected' : ''}>${name(mode)}</option>`).join('')}
        </select></label>
        <div class="role-fields" data-role="core" hidden>
          <p>${t('接入其他节点时填写 HTTPS 监听和证书。三个字段均留空时，只使用本机管理。', 'Set a listener and TLS files to accept nodes over HTTPS. Leave all three blank for local operation.')}</p>
          ${field('listen', t('HTTPS 监听地址', 'HTTPS listen address'), '0.0.0.0:17881')}
          ${field('cert', t('证书路径', 'TLS certificate path'), '')}
          ${field('key', t('私钥路径', 'TLS key path'), '')}
        </div>
        <div class="role-fields" data-role="node" hidden>
          <p>${view.name
            ? esc(t('已保存 ' + view.name + ' · ' + view.coreURL, 'Saved ' + view.name + ' · ' + view.coreURL))
            : t('导入由目标 CORE 签发的登记文件。', 'Choose an enrollment file issued by the destination CORE.')}</p>
          <label class="field"><span>${view.name ? t('更换登记文件（可选）', 'Replace enrollment file (optional)') : t('登记文件', 'Enrollment file')}</span><input name="enrollment" type="file" accept=".json,application/json"></label>
          ${view.mode === 'core' ? `<p>${t('切换后，原来连接到本机的节点会失去中央管理连接。', 'Nodes connected to this CORE will lose their management connection.')}</p>` : ''}
        </div>
        <p class="role-error" role="alert" hidden></p>
      </div>
      <div class="dialog-bar">${btn('dismissModal', t('取消', 'Cancel'), '', 'outline')}<button type="submit" class="primary"><span>${t('应用职务', 'Apply role')}</span></button></div>
    </form>`
  const form = $('#server-role')
  const mode = form.elements.mode
  const enrollment = form.elements.enrollment
  const feedback = $('.role-error')
  let saving = false
  function showMode() {
    for (const panel of form.querySelectorAll('[data-role]')) panel.hidden = panel.dataset.role !== mode.value
    enrollment.required = mode.value === 'node' && !view.name
    feedback.hidden = true
  }
  showMode()
  mode.addEventListener('change', showMode)
  function preventClose(e) {
    if (saving) e.preventDefault()
  }
  modal.addEventListener('cancel', preventClose)
  modal.addEventListener('close', () => {
    modal.removeEventListener('cancel', preventClose)
    enrollment.value = ''
  }, { once: true })
  form.addEventListener('submit', async (e) => {
    e.preventDefault()
    if (saving) return
    saving = true
    const fields = [...modal.querySelectorAll('button, input, select')]
    for (const field of fields) field.disabled = true
    modal.setAttribute('aria-busy', 'true')
    feedback.hidden = true
    try {
      const change = { mode: mode.value }
      if (change.mode === 'core') {
        change.core = {}
        for (const key of ['listen', 'cert', 'key']) change.core[key] = form.elements[key].value.trim()
      } else if (enrollment.files[0]) {
        const file = enrollment.files[0]
        if (file.size > 128 * 1024) throw Error(t('登记文件不能超过 128 KB。', 'Enrollment files cannot exceed 128 KB.'))
        change.node = JSON.parse(await file.text())
        if (!change.node?.name || !change.node?.core || !change.node?.token) {
          throw Error(t('请选择有效的节点登记文件。', 'Choose a valid node enrollment file.'))
        }
      }
      const result = await get(change)
      if (result.error) throw Error(result.error)
      modal.close()
      S.targets.clear()
      S.selected.clear()
      S.plan = S.preview = null
      await poll(true)
      toast(t('本机职务已设为 ', 'Local role set to ') + name(result.mode))
    } catch (err) {
      feedback.textContent = explain(err.message)
      feedback.hidden = false
    } finally {
      saving = false
      modal.removeAttribute('aria-busy')
      for (const field of fields) field.disabled = false
    }
  })
  modal.showModal()
  mode.focus()
}
function formData() {
  const f = form()
  if (!f) return null
  if (!f.checkValidity()) {
    for (const bad of f.querySelectorAll(':invalid')) {
      const section = bad.closest('details')
      if (section) section.open = true
    }
    f.reportValidity()
    return null
  }
  const d = new FormData(f),
    settings = {}
  for (const [key, val] of d) if (key.startsWith('setting.')) settings[key.slice(8)] = val.trim()
  const request = { id: d.get('id') || S.id, module: S.module, settings, requires: d.getAll('depends') }
  if (d.has('restart')) request.restart = d.get('restart')
  return request
}

async function mutate(action, extra = {}, revision = S.data.revision) {
  if (S.busy || S.blocked) return
  const key = draftKey(),
    id = extra.id,
    page = S.view,
    rev = revision
  S.busy = true
  problem(null)
  progress()
  schedule()
  try {
    const r = await send({ action, ...extra, revision: rev })
    if (['install', 'configure', 'remove'].includes(action)) {
      S.drafts.delete(key)
      if (draftKey() === key) {
        const f = form()
        if (f) delete f.dataset.dirty
        if (action === 'install') {
          S.id = id
          history.replaceState(null, '', '#modules/' + S.module + '/' + id)
        }
        if (action === 'remove') {
          S.id = ''
          S.filter = 'all'
          if (S.view === 'modules') history.replaceState(null, '', '#modules/' + S.module)
        }
      }
    }
    if (action === 'apply') {
      S.plan = null
      S.preview = null
      S.selected.clear()
      S.targets.clear()
      S.dependants = []
    }
    if (action === 'rollback' || action === 'apply') {
      S.drafts.clear()
      discardFocus = true
    }
    const success =
      action === 'refresh' && !r.changes?.length
        ? t('目录中的版本均为最新', 'The catalog is up to date')
        : action === 'setup'
          ? t('已请求打开系统安装包', 'Setup was requested')
          : action === 'verify'
            ? opName('verified')
            : action === 'open' || action === 'folder'
              ? t('已请求打开', 'Open requested')
              : t('已完成', 'Completed') + ' · ' + (id || 'RCU') + ' ' + opName(action)
    toast(success)
    if (action === 'apply' && S.view === page) navigate('modules')
  } catch (e) {
    problem(e)
    if (!token) auth()
  } finally {
    S.busy = false
    if (token) await poll(true)
  }
}
async function instanceAction(action) {
  const i = current(),
    name = i?.id || role()?.product
  const id = i?.id
  let data = { id }
  if (['install', 'configure'].includes(action)) {
    data = formData()
    if (!data) return
  }
  const revision = S.data.revision
  const caution = {
    remove: i?.setup
      ? t(
          '只移除 RCU 下载的安装包。系统中安装的客户端会保留。',
          'Only the package managed by RCU will be removed. The system client stays installed.',
        )
      : t(
          '将停止此实例并移除托管程序。配置和数据会保留在原目录。',
          'This stops the instance and removes managed program files. Configuration and data stay in place.',
        ),
    setup: t(
      '将打开官方系统安装程序。按 Windows 提示确认，升级可能中断现有连接。',
      'Opens the official machine installer. Confirm in Windows. An upgrade can interrupt active connections.',
    ),
    stop: t(
      '现有连接将中断，重启 RCU 后此实例保持停用。',
      'Active connections will close. This instance will stay disabled after CORE restarts.',
    ),
    restart: t(
      '此实例与依赖它的运行中实例将依次重启，现有连接会中断。',
      'This instance and its active dependants will restart. Current connections will close.',
    ),
    upgrade: t(
      '先校验新版发行包，然后替换此实例的程序。运行中的服务会重启。',
      'Verify the new release and replace this instance. Running services will restart.',
    ),
    repair: t(
      '将重新校验并还原发行包中的文件。不会清空数据目录。',
      'Verify and restore files from the release. Data will be kept.',
    ),
    configure: i?.pid
      ? t(
          '运行配置变更可能重启此实例和依赖它的服务。',
          'Runtime changes may restart this instance and its dependants.',
        )
      : null,
    start:
      i?.module === 'rcremote-relay'
        ? t(
            '中继会对外监听 UDP。请先确认端口和访问范围。',
            'The relay will listen on UDP. Verify the port and network access first.',
          )
        : i?.settings?.mode === 'native' || i?.files?.length
          ? t(
              '将按原生配置启动服务，可能开放外部端口。',
              'The service will use its native configuration and may listen on external ports.',
            )
          : null,
  }[action]
  if (
    caution &&
    !(await confirmAction(opName(action) + ' ' + name, caution, opName(action), '', action === 'remove'))
  )
    return
  await mutate(action, data, revision)
}
async function preview(plan) {
  if (S.busy) return
  const revision = S.data.revision
  S.busy = true
  progress()
  try {
    if (plan.hosts && S.target)
      throw Error(t('请切换至本机后导入多主机方案。', 'Select Local before importing a multi-host plan.'))
    const result = await send({ action: 'plan', plan, revision })
    S.hostPlans = result.hosts || []
    S.preview = result.hosts ? result.hosts.flatMap((h) => h.changes || []) : result.changes || []
    S.plan = result.preview || plan
    S.dependants = result.dependants || []
    S.selected = new Set(
      (S.plan.modules || S.plan.hosts?.find((h) => h.host === 'local')?.modules || []).map((s) => s.module),
    )
    S.lastRevision = revision
    problem(null)
    render()
    if (compact()) $('.review')?.scrollIntoView({ block: 'start' })
  } finally {
    S.busy = false
    progress()
  }
}
async function action(b) {
  const a = b.dataset.act
  if (a === 'dismissModal' || a === 'accept') {
    modal.close(a === 'accept' ? 'yes' : '')
    return
  }
  if (a === 'retry') {
    attempt = 0
    await poll(true)
    return
  }
  if (a === 'serverRole') {
    if (!S.busy && !S.blocked) await serverRole()
    return
  }
  if (a === 'dismiss') {
    problem(null)
    return
  }
  if (a === 'theme') {
    S.dark = !S.dark
    localStorage.setItem('rcu-theme', S.dark ? 'dark' : 'light')
    header()
    progress()
    $('[data-act=theme]').focus({ preventScroll: true })
    return
  }
  if (a === 'lang') {
    S.lang = S.lang === 'zh' ? 'en' : 'zh'
    localStorage.setItem('rcu-lang', S.lang)
    render()
    return
  }
  if (a === 'back') {
    history.pushState(null, '', '#modules')
    S.narrow = false
    render()
    $('.role[aria-pressed=true]')?.focus()
    return
  }
  if (a === 'deployPage') {
    navigate('deploy')
    return
  }
  if (a === 'pick' || a === 'instance' || a === 'add') {
    const id = a === 'pick' ? b.dataset.id : S.module
    const which = a === 'instance' ? b.dataset.id : a === 'add' ? '~new' : ''
    navigate('modules/' + id + (which ? '/' + which : ''))
    return
  }
  if (a === 'filter' || a === 'all') {
    S.filter = b.dataset.value || 'all'
    S.narrow = false
    render()
    return
  }
  if (a === 'reset') {
    S.drafts.delete(draftKey())
    discardFocus = true
    render()
    return
  }
  if (a === 'copy') {
    await navigator.clipboard.writeText(current().data)
    toast(t('已复制路径', 'Path copied'))
    return
  }
  if (a === 'cancel') {
    b.disabled = true
    try {
      await send({ action: 'cancel' })
      toast(t('正在取消操作', 'Cancelling'))
    } finally {
      b.disabled = false
    }
    return
  }
  if (a === 'desktop' || a === 'system-apps') {
    await send({ action: a })
    toast(t('已请求打开', 'Open requested'))
    return
  }
  if (a === 'refresh') {
    await mutate('refresh')
    return
  }
  if (a === 'import') {
    $('#import').click()
    return
  }
  if (a === 'export') {
    const { plan } = await send({ action: 'export' })
    const href = URL.createObjectURL(
      new Blob([JSON.stringify(plan, null, 2) + '\n'], { type: 'application/json' }),
    )
    const el = document.createElement('a')
    el.href = href
    el.download = 'rcu-plan.json'
    el.click()
    setTimeout(() => URL.revokeObjectURL(href), 10000)
    toast(t('已请求下载方案', 'Plan download requested'))
    return
  }
  if (a === 'loadHost') {
    const host = b.dataset.id
    if (S.busy || S.target || !S.data.hosts?.includes(host)) return
    S.busy = true
    progress()
    try {
      const { status: v } = await send({ action: 'status' }, host)
      const roles = availableRoles(v)
      const old = S.targets.get(host)
      const selected = new Set(roles.filter((r) => old?.selected.has(r.id)).map((r) => r.id))
      S.targets.set(host, { roles, selected, revision: v.revision, platform: v.platform })
      S.preview = null
      S.plan = null
      problem(null)
      render()
    } finally {
      S.busy = false
      progress()
    }
    return
  }
  if (a === 'review') {
    const groups = new Map()
    for (const input of document.querySelectorAll('[name=include]:checked')) {
      const host = input.dataset.host || 'local'
      if (!groups.has(host)) groups.set(host, [])
      groups
        .get(host)
        .push({ module: input.value, id: input.value, version: input.dataset.version, enabled: false })
    }
    if (!groups.size) throw Error(t('请至少选择一个模块。', 'Select at least one module.'))
    if (groups.size === 1 && groups.has('local')) {
      await preview({ apiVersion: 'rcu/v1', modules: groups.get('local') })
    } else {
      const hosts = Array.from(groups, ([host, modules]) => ({
        host,
        modules,
        revision: host === 'local' ? S.data.revision : S.targets.get(host)?.revision,
      }))
      await preview({ apiVersion: 'rcu/v1', hosts })
    }
    return
  }
  if (a === 'discardPlan') {
    S.plan = null
    S.preview = null
    S.selected.clear()
    S.targets.clear()
    S.dependants = []
    render()
    return
  }
  if (a === 'apply') {
    if (!S.plan || !S.preview?.length) return
    const copy = t(
      '只更改列出的实例。已启用的模块可能启动服务、开放端口或中断现有连接。',
      'Only listed instances change. Enabled modules may start services, expose ports or interrupt current sessions.',
    )
    const label = S.plan.hosts
      ? t('部署到 ' + S.plan.hosts.length + ' 台主机', 'Deploy to ' + S.plan.hosts.length + ' hosts')
      : t('应用到', 'Deploy to') + ' ' + address()
    const policy = S.plan.hosts
      ? t(
          '将先检查所有主机，再按所列顺序逐台应用。中途失败会停止，已完成的主机保留变更。',
          'All hosts are checked first, then updated in order. If a host fails, completed hosts keep their changes.',
        ) +
        ' ' +
        copy
      : copy
    if (await confirmAction(label, policy, opName('apply'), previewHTML()))
      await mutate('apply', { plan: S.plan }, S.lastRevision)
    return
  }
  if (a === 'rollback') {
    const revision = S.data.revision
    const copy = t(
      '恢复上次部署前的版本和配置。相关进程会重启，应用数据和系统安装不受回滚控制。',
      'Restore the previous versions and settings. Affected processes restart. This excludes application data and system installations.',
    )
    if (
      await confirmAction(
        t('回滚部署', 'Roll back deployment'),
        copy,
        opName(a),
        changesHTML(S.data.rollback),
      )
    )
      await mutate(a, {}, revision)
    return
  }
  await instanceAction(a)
}

document.addEventListener('click', (e) => {
  $('#toast').hidden = true
  const b = e.target.closest('[data-act]')
  if (!b || b.disabled) return
  action(b).catch(problem)
})
document.addEventListener('input', (e) => {
  $('#toast').hidden = true
  if (e.target.closest('#config')) {
    form().dataset.dirty = '1'
    updateMode()
    preserve()
  }
})
document.addEventListener('submit', (e) => e.preventDefault())
document.addEventListener('change', async (e) => {
  const x = e.target
  try {
    if (x.id === 'host') {
      const to = x.value
      if (to === S.target) return
      preserve()
      S.target = to
      S.plan = null
      S.preview = null
      S.id = ''
      S.module = ''
      S.filter = 'all'
      S.selected.clear()
      S.targets.clear()
      S.dependants = []
      S.blocked = true
      snapshotSignature = ''
      discardFocus = true
      $('#workspace').replaceChildren()
      $('#heading').replaceChildren()
      $('#foot').replaceChildren()
      history.replaceState(null, '', '#' + S.view)
      S.narrow = false
      await poll(true)
      return
    }
    if (x.name === 'include') {
      const selected = x.dataset.host ? S.targets.get(x.dataset.host)?.selected : S.selected
      if (x.checked) selected?.add(x.value)
      else selected?.delete(x.value)
    }
    if (x.name === 'include' && S.preview) {
      S.plan = null
      S.preview = null
      const panel = $('.review')
      panel.innerHTML = '<h2>' + t('选项已更改，请重新预览。', 'Selection changed. Review again.') + '</h2>'
    }
    if (x.id === 'import' && x.files[0]) {
      const file = x.files[0]
      x.value = ''
      S.plan = null
      S.preview = null
      S.selected.clear()
      S.targets.clear()
      S.dependants = []
      render()
      if (file.size > 1000000) throw Error(t('方案不能超过 1 MB。', 'Plans cannot exceed 1 MB.'))
      await preview(JSON.parse(await file.text()))
    }
  } catch (error) {
    problem(error)
  }
})
window.addEventListener('hashchange', () => route(compact()))
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && token) poll(true)
})
async function boot() {
  const hash = location.hash.slice(1)
  if (hash.startsWith('ticket=')) {
    history.replaceState(null, '', location.pathname + '#modules')
    const { token: newToken } = await json('/auth', { ticket: hash.slice(7) })
    token = newToken
    sessionStorage.setItem('rcu-access', token)
  }
  if (!token) {
    auth()
    return
  }
  await poll(true)
}
boot().catch((e) => {
  auth()
  problem(e)
})
