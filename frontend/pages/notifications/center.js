import { mountPreferences } from './preferences.js'
import { mountInbox } from './inbox.js'
import { mountRules } from './rules.js'
import { mountLinkFeed } from '../links/entries.js'

const sections = {
  inbox: ['通知', mountInbox], rules: ['自动化规则', mountRules], preferences: ['个人偏好', mountPreferences],
  links: ['项目动态', (root,instance) => mountLinkFeed(root,instance)],
}

export function mountNotifications(root, instance, position = {}) {
  root.innerHTML = `<div class="nc">
    <div class="nc-head"><nav aria-label="通知中心分区">${Object.entries(sections).map(([key,[label]]) =>
      '<button type="button" data-section="'+key+'">'+label+'</button>').join('')}</nav>
      <div class="nc-actions"><button class="line" data-act="alerts">今日提醒</button><a href="#settings/notifications">渠道设置</a></div>
    </div><div class="nc-body"></div></div>`
  const panel = root.firstElementChild, slot = panel.querySelector('.nc-body')
  let active, current
  const changed = () => !!active?.changed?.()
  const leave = () => !changed() || confirm('还有未保存的输入或未核对的操作，确定离开？')
  function select(key) {
    if (key === current || !leave()) return
    active?.close()
    current = key
    position.section = key
    panel.querySelectorAll('[data-section]').forEach(b => b.setAttribute('aria-pressed', b.dataset.section === key))
    const pane = document.createElement('div')
    slot.replaceChildren(pane)
    active = sections[key][1](pane, instance, select, position)
  }
  panel.querySelector('nav').onclick = event => {
    const button = event.target.closest('button')
    if (button) select(button.dataset.section)
  }
  select(position.section || 'inbox')
  return { instance, ready:active.ready, changed, leave, refresh: () => active?.refresh?.(), close() { active?.close(); panel.remove() } }
}
