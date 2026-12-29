import { mountControls, radio, switchField, tooltip } from '../../shared/controls.js'
import { createWorkspace } from '../../shared/workspace.js'

const modes = [['system', '跟随系统', 'cloud-sun'], ['light', '浅色', 'sun'], ['dark', '深色', 'moon']]
const colors = [['pine', '松绿'], ['blue', '湖蓝'], ['iris', '鸢尾'], ['rose', '蔷薇']]
const densities = [['comfortable', '舒适'], ['compact', '紧凑']]

// 选项和图标均来自上面的静态表。原生同名 radio 自带方向键与选中语义。
function choices(name, title, options) {
  return `<div class="pref-line"><span id="pref-${name}">${title}</span>
    <div class="pref-options ${name}" role="radiogroup" aria-labelledby="pref-${name}">
    ${options.map(([value, text, symbol]) =>
      name === 'accent' ? radio(name, value, text, 'check', 15) : radio(name, value, text, symbol)
    ).join('')}</div></div>`
}

export function appearancePanel() {
  return `<section id="appearance" aria-labelledby="appearance-title">
    <div class="section-title"><h2 id="appearance-title">外观与显示</h2>
      <small role="status"></small>
      ${tooltip('外观设置说明', '仅保存在当前浏览器。单独设置过主题的工作区会保留自己的选择。')}</div>
    <div class="pref-grid">
    ${choices('mode', '主题', modes)}
    ${choices('accent', '强调色', colors)}
    ${choices('density', '布局密度', densities)}
    <div class="pref-line"><label for="pref-font">文字大小</label>
      <select name="font" id="pref-font"><option value="small">较小</option><option value="normal">标准</option><option value="large">较大</option></select>
    </div>
    <div class="pref-line">${switchField('reduce', '减少动画')}<small class="motion-note"></small></div></div>
  </section>`
}

export const appearance = createWorkspace({
  mount({ root, signal }) {
    const theme = window.daybookAppearance
    mountControls(root, signal)
    function sync() {
      for (const field of root.querySelectorAll('input, select')) {
        const value = theme.value[field.name]
        if (field.type === 'radio') field.checked = field.value === value
        else if (field.type === 'checkbox') field.checked = value
        else field.value = value
      }
      root.querySelector('[role=status]').textContent = theme.persisted ? '仅此浏览器' : '无法保存，仅本次有效'
      root.querySelector('.motion-note').textContent =
        !theme.value.reduce && document.documentElement.dataset.motion === 'reduce' ? '系统已启用' : ''
    }
    root.addEventListener('change', ({ target }) => {
      if (target.matches('input, select')) {
        theme.set({ [target.name]: target.type === 'checkbox' ? target.checked : target.value })
      }
    }, { signal })
    window.addEventListener('daybook:appearance', sync, { signal })
    sync()
  },
})
