import { kinds, label, s } from '../../shared/state.js'
import { badge, btn, icon } from '../../shared/ui.js'
import { check, choose, dialog, field, textArea } from '../../shared/forms.js'
import { api } from '../../shared/api.js'

const priorities = ['普通', '重要', '中优先级', '低优先级']

export const chooser = () =>
  dialog(
    '新建记录',
    `${btn('capture', icon('plus',17)+'快速新增 · 日程、速记等', 'line')}<div class="chooser">${kinds.map((k) => btn('new:' + k, badge(k) + label(k))).join('')}</div>`,
  )
export function editor(k, r = {}) {
  const when = r.date ?? s.day,
    at = r.time ?? (['med', 'water', 'sport', 'weight'].includes(k) ? s.clock : '')
  let contents = ''
  if (!['weight', 'water'].includes(k)) {
    const prompts = {
      task: '要做什么？',
      habit: '习惯名称',
      med: '药品名称',
      sport: '运动项目',
      expense: '支出事项',
      income: '收入来源',
    }
    contents = field(
      'title',
      prompts[k],
      r.title,
      'text',
      `required maxlength="120" autofocus ${k === 'sport' ? 'list="sports"' : ''}`,
    )
    if (k === 'sport')
      contents +=
        '<datalist id="sports">' +
        ['跑步', '骑行', '游泳', '力量训练', '步行', '瑜伽', '羽毛球', '跳绳', '徒步']
          .map((x) => `<option>${x}</option>`)
          .join('') +
        '</datalist>'
  }
  if (k === 'task') contents += choose('tag', '优先级', r.tag, priorities)
  if (k === 'expense' || k === 'income') {
    const tags = k === 'expense'
      ? ['餐饮', '交通', '购物', '居住', '医疗', '学习', '娱乐', '其他']
      : ['工资', '奖金', '兼职', '理财', '其他']
    contents += field('amount', '金额（元）', r.amount, 'number', 'min="0.01" max="1000000000" step="0.01" inputmode="decimal" required')
    contents += field('tag', '分类', r.tag, 'text', 'list="ledger-tags" placeholder="选择或输入分类，默认其他" maxlength="50"')
    contents += '<datalist id="ledger-tags">' + tags.map((tag) => `<option>${tag}</option>`).join('') + '</datalist>'
  }
  if (k === 'med')
    contents +=
      field('tag', '剂量（按实际填写）', r.tag, 'text', 'maxlength="50"') +
      check('done', '已服用', r.done ?? true)
  if (['sport', 'water', 'weight'].includes(k))
    contents += field(
      'amount',
      { sport: '时长（分钟）', water: '饮水量（mL）', weight: '体重（kg）' }[k],
      r.amount ?? (k === 'water' ? 250 : ''),
      'number',
      'min="0.01" step="0.01" required',
    )
  if (k === 'sport')
    contents += `<div class="pair">${field('distance', '距离（km）', r.distance, 'number', 'min="0" step="0.01"')}${field('kcal', '消耗（kcal）', r.kcal, 'number', 'min="0" step="0.01"')}</div>`
  const dateAttrs = (k === 'task' ? '' : 'required ') + 'min="1900-01-01" max="9998-12-31"'
  contents += `<div class="pair">${field('date', k === 'habit' ? '开始日期 · 每日重复' : '日期', when, 'date', dateAttrs)}${field('time', '时间', at, 'time')}</div>`
  contents += textArea('body', '备注', r.body, 'rows="2" maxlength="18000"')
  if (['task', 'habit', 'med'].includes(k))
    contents +=
      check('remind', k === 'task' ? '到时发送通知' : '到时站内提醒', r.remind) +
      (k === 'task'
        ? '<small>需在设置中连接渠道。已完成的项目不再提醒。</small>'
        : '<small>请保持页面打开。仅站内提醒，不发送到外部渠道。</small>')
  return dialog(
    (r.id ? '编辑' : '新增') + label(k),
    contents,
    'editor',
    '保存',
    r.id ? btn('remove:' + r.id, icon('trash-2', 16) + '删除', 'danger') : '',
  )
}

export async function saveRecord(editing, v, update, active = () => true) {
  const k = editing.kind
  const rec = {
    title: label(k),
    ...editing,
    ...v,
    remind: !!v.remind,
    done: k === 'med' ? !!v.done : !!editing.done,
  }
  for (const key of ['amount', 'distance', 'kcal']) rec[key] = Number(rec[key] || 0)
  // 旧自定义标签不在优先级下拉框中。默认选项不能覆盖它。
  if (k === 'task' && rec.id && !priorities.includes(editing.tag) && rec.tag === '普通') delete rec.tag
  if (k === 'task' && !rec.date && (rec.time || rec.remind)) throw new Error('请先选择任务日期')
  if (rec.remind && !rec.time) throw new Error('请为提醒选择时间')
  if (rec.remind && rec.done && k === 'med') throw new Error('项目已完成，请取消提醒或取消完成状态')
  if (rec.remind && k === 'task' && s.local) {
    const { channels } = await api('settings')
    if (!active()) return
    if (!Object.keys(channels).length && !confirm('尚未连接通知渠道。先保存记录，稍后去设置中连接？')) return
  }
  return update('save', rec, '已保存' + label(k))
}
