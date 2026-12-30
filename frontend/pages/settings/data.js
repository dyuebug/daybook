import { api } from '../../shared/api.js'
import { displayDate, displayTime } from '../../shared/preferences.js'
import { s } from '../../shared/state.js'
import { esc, icon } from '../../shared/ui.js'

const jobNames = new Map([
  ['reminders', '普通提醒'],
  ['calendar', '日历提醒'],
  ['finance', '财务计划'],
  ['knowledgeBackup', '知识库自动备份'],
  ['wechatConnection', '微信连接'],
  ['wechatMessages', '微信消息'],
  ['automation', '自动化规则'],
])
const states = new Map([
  ['ok', '最近成功'], ['idle', '等待执行'], ['running', '执行中'], ['stopped', '已停止'], ['failed', '失败'],
])
const counts = (...values) => values.every((x) => Number.isSafeInteger(x) && x >= 0)
const stamp = (value) => {
  if (!value) return '暂无记录'
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return '时间未知'
  const two = (value) => String(value).padStart(2, '0')
  const day = [date.getFullYear(), two(date.getMonth() + 1), two(date.getDate())].join('-')
  return displayDate(day) + ' ' + displayTime(date.toTimeString().slice(0, 5)) + ':' + two(date.getSeconds())
}
const size = (bytes) => {
  const i = bytes ? Math.min(4, Math.floor(Math.log2(bytes) / 10)) : 0
  return (bytes / 1024 ** i).toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][i]
}
const facts = (rows) => `<dl class="sys-facts">${rows.map(([name, value]) =>
  `<div><dt>${esc(name)}</dt><dd>${esc(value)}</dd></div>`).join('')}</dl>`
const warning = (message) => `<p class="sys-warning">${esc(message)}</p>`

function storage(v, system) {
  const { taskVersion, calendarVersion, knowledgeVersion, financeVersion, databaseBytes, receiptBytes,
    receiptCount, attachmentCount, attachmentBytes } = v
  if (!counts(taskVersion, calendarVersion, knowledgeVersion, financeVersion, databaseBytes, receiptBytes,
    receiptCount, attachmentCount, attachmentBytes) || !v.sqlite || !databaseBytes) throw Error()
  if (system) return facts([
    ['SQLite', v.sqlite],
    ...(Number.isInteger(v.agentVersion) ? [['智能中枢', 'v' + v.agentVersion]] : []),
    ...(Number.isInteger(v.linksVersion) ? [['跨模块关联', 'v' + v.linksVersion]] : []),
    ...(Number.isInteger(v.notificationVersion) ? [['通知中心', 'v' + v.notificationVersion]] : []),
    ['任务 · 日历', `v${taskVersion} · v${calendarVersion}`],
    ['知识库 · 财务', `v${knowledgeVersion} · ${financeVersion ? 'v' + financeVersion : '旧账待迁移'}`],
  ]) + '<p>各模块独立记录迁移版本。查看版本不会触发升级。</p>'
  return facts([
    ['数据库', size(databaseBytes)],
    ['知识库附件', `${attachmentCount} 个 · ${size(attachmentBytes)}`],
    ['账本凭证', financeVersion ? `${receiptCount} 个 · ${size(receiptBytes)}` : '旧账待迁移'],
  ]) + '<p>数据库按 SQLite 页数统计，含编码后的账本凭证，不含日志和备份。知识库附件单独按登记大小统计，含回收站。实际占用可能不同。</p>'
}

// 上次自动成功不代表该文件仍在。概览和数据页只按当前可识别归档报告最近时间。
function archiveState({ policy, items }) {
  if (!Array.isArray(items) || typeof policy?.enabled !== 'boolean' ||
      !counts(policy.hours, policy.keep, policy.last) || !policy.hours || !policy.keep) throw Error()
  let invalid = 0, bytes = 0, latest = 0
  for (const item of items) {
    if (!counts(item.createdAt, item.size ?? 0) || (item.invalid !== undefined && typeof item.invalid !== 'boolean') ||
        !Number.isFinite(new Date(item.createdAt).getTime())) throw Error()
    bytes += item.size ?? 0
    if (item.invalid) invalid++
    else latest = Math.max(latest, item.createdAt)
  }
  return { invalid, bytes, latest }
}

export function backupOverview(data) {
  const { invalid, latest } = archiveState(data)
  const status = []
  if (data.policy.failure) status.push('自动备份或清理失败')
  if (invalid) status.push(`${invalid} 份归档无法识别`)
  if (latest) status.push('上次归档 ' + stamp(latest))
  else if (!invalid) status.push('暂无归档')
  return status.join(' · ')
}

function backups({ policy, items }) {
  const { invalid, bytes, latest } = archiveState({ policy, items })
  return facts([
    ['自动备份', policy.enabled ? `每 ${policy.hours} 小时 · 保留 ${policy.keep} 份` : '未开启'],
    ['上次自动成功', stamp(policy.last)],
    ['最近归档', stamp(latest)],
    ['归档总量', `${items.length} 份 · ${size(bytes)}`],
  ]) + (policy.failure ? warning('上次自动备份或清理失败，请检查磁盘空间、附件和权限。') : '') +
    (invalid ? warning(`${invalid} 份归档无法识别。请在恢复前预览并核验。`) : '')
}

function versions(v) {
  if (!v.version || !v.buildId) throw Error()
  const label = (value) => !value || value === 'unknown' ? '未标记' : value
  const values = [
    ['应用版本', v.version],
    ['Git 提交', label(v.commit)],
    ['构建标识', label(v.buildId)],
    ['构建时间', label(v.builtAt)],
    ['资源版本', label(v.resourceVersion)],
  ]
  if (typeof v.dirty === 'boolean') values.push(['构建时工作区', v.dirty ? '含未提交修改' : '干净'])
  if (v.frontend) values.push(['分离前端', `${label(v.frontend.version)} · ${label(v.frontend.buildId)}`])
  let result = facts(values)
  if (v.frontend && v.compatibility !== 'matched') {
    result += warning(v.compatibility === 'mismatch' ? '前后端构建信息不一致，请核对同批发布文件。' : '构建信息不足，无法确认前后端批次。')
  } else if (v.frontend) result += '<p>前后端构建信息匹配。</p>'
  return result
}

function health({ failedJobs, database: db }) {
  if (!counts(failedJobs, db.maxOpen, db.inUse, db.waitCount, db.waitMs)) throw Error()
  return (failedJobs ? warning(`${failedJobs} 个作业存在未恢复的失败，请查看下方记录。`) : '<p>当前没有连续失败的后台作业。</p>') +
    facts([['数据库连接', `${db.inUse} 使用中 · 上限 ${db.maxOpen}`],
      ['累计等待', `${db.waitCount} 次 · ${db.waitMs} 毫秒`]]) +
    '<p>统计自服务启动以来的状态，不主动探测外部服务。时间按本设备时区显示。</p>'
}

function jobs({ jobs }) {
  if (!Array.isArray(jobs) || !jobs.length) throw Error()
  return jobs.map((job) => {
    if (!counts(job.consecutiveFailures)) throw Error()
    const label = jobNames.get(job.name) || '其他作业'
    const code = /^[A-Z_]{2,30}$/.test(job.errorCode) ? job.errorCode : '未知类别'
    const summary = job.stopped ? '已停止' : states.get(job.state) || '状态未知'
    return `<details class="sys-job" ${job.consecutiveFailures ? 'open' : ''}>
      <summary>${label}<span class="${job.consecutiveFailures ? 'sys-warning' : ''}">${summary}</span></summary>
      ${facts([['最近执行', stamp(job.lastRun)], ['最近成功', stamp(job.lastSuccess)], ['最近失败', stamp(job.lastFailure)],
          ['连续失败', job.consecutiveFailures ? `${job.consecutiveFailures} 次 · ${code}` : '0 次']])}</details>`
  }).join('')
}

// 复用原业务的下载、检查、预览与确认流程，设置页自身不触发写入。
const dataSections = [
  ['容量概览', 'system/storage', (v) => storage(v, false)],
  ['知识库', 'knowledge/backups', backups,
    `<p>已配对设备也能调整备份策略、下载、恢复和删除知识库备份。仅向可信设备配对。整项目快照和完整性检查仅限本机。</p>
    <p>备份包含全部知识库、历史版本、快速笔记、附件和回收站。恢复会替换全部知识库。ZIP 未加密，请妥善保管。</p>
    <div class="sys-links"><a href="#knowledge/backups">备份与恢复</a><a href="#knowledge/export">导出 Markdown</a></div>`],
  ['个人账本', null, null,
    `<p>完整 ZIP 包含账本设置、账户、流水和凭证。恢复会覆盖当前账本。CSV 和 Excel 仅用于导出账单，服务不保留最近下载成功时间。</p>
    <div class="sys-links"><a href="#ledger/data">账本备份与导出</a></div>`],
  ['整目录备份', null, null,
    `<p>先保存编辑、核对待同步内容并停止日序服务，再用 daybook-backup 备份整个数据目录。备份含私人资料和本机凭据，不含浏览器偏好与离线草稿。</p>
    <details class="sys-guide"><summary>停服操作与恢复范围</summary>
      <ol><li>停服后指定原目录和新备份目录。<br><code>daybook-backup create -data 原目录 -backup 新备份目录</code></li>
      <li>核验备份。<br><code>daybook-backup verify -backup 新备份目录</code></li>
      <li>保持停服，恢复到新的独立目录。<br><code>daybook-backup restore -backup 新备份目录 -data 新恢复目录</code></li>
      <li>用匹配的程序打开副本，核对各模块和附件后再切换。切勿用恢复覆盖原目录。</li></ol>
      <p>知识库中的本机整项目快照只含数据库和知识库附件。网页不提供整目录在线恢复，也无法确认离线备份的最近成功时间。</p>
    </details>`],
]
const systemSections = [
  ['运行状态', 'system/status', health],
  ['版本信息', 'system/version', versions],
  ['数据库结构', 'system/storage', (v) => storage(v, true)],
  ['后台作业', 'system/jobs', jobs],
]

export function mountData(panel, section) {
  const { local, instance } = s
  if (!local && section !== 'data') {
    panel.textContent = '请在电脑本机查看数据维护与诊断信息。'
    return { close() {} }
  }
  const sections = !local ? dataSections.filter(([, path]) => path === 'knowledge/backups') :
    section === 'data' ? dataSections : systemSections
  const owner = new AbortController()
  const active = () => !owner.signal.aborted && panel.isConnected && s.local === local && s.instance === instance
  panel.innerHTML = sections.map(([name, path, , footer = ''], i) => `<div class="sys-section">
    <div class="sys-heading"><h2>${name}</h2>${path ? `<button type="button" class="line" data-diagnostic="${i}" aria-label="刷新${name}">${icon('refresh-cw', 16)}<span>刷新</span></button>` : ''}</div>
    ${path ? '<div class="sys-value" aria-live="polite"></div>' : ''}${footer}</div>`).join('')

  async function refresh(button) {
    if (button.disabled || !active()) return
    const [name, path, render] = sections[Number(button.dataset.diagnostic)]
    const slot = button.closest('.sys-section').querySelector('.sys-value')
    const controller = new AbortController()
    const cancel = () => controller.abort()
    owner.signal.addEventListener('abort', cancel, { once: true })
    const timer = setTimeout(cancel, 12000)
    button.disabled = true
    slot.textContent = '正在读取…'
    try {
      const result = await api(path, null, undefined, controller.signal)
      if (active()) slot.innerHTML = render(result)
    } catch (error) {
      if (!active()) return
      const reason = error.status === 409 ? '实例已变化，请保留草稿并重新加载页面。'
        : error.status === 403 ? '仅电脑本机可查看。'
        : error.status === 404 ? '当前后端未提供此功能，请核对版本。'
        : controller.signal.aborted || error.status === 504 ? '读取超时，请稍后刷新。' : '暂时无法读取，请检查连接并刷新。'
      slot.innerHTML = warning(name + reason)
    } finally {
      clearTimeout(timer)
      owner.signal.removeEventListener('abort', cancel)
      if (active()) button.disabled = false
    }
  }
  if (local && section === 'data') panel.querySelector('[href="#knowledge/backups"]').textContent = '备份、恢复与数据检查'
  for (const button of panel.querySelectorAll('[data-diagnostic]')) {
    button.addEventListener('click', () => refresh(button), { signal: owner.signal })
    refresh(button)
  }
  return { close: () => owner.abort() }
}
