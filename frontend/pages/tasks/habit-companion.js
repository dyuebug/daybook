// 芽芽只回应已确认的首页摘要，待同步的记录不提前庆祝。
function pose({ home, date, today, award }) {
  if (award) return 'award'
  if (date !== today) return 'history'
  if (!home?.planned) return 'rest'
  if (home.remaining === 0) return 'complete'
  return home.done ? 'cheer' : 'welcome'
}

function eyes(state) {
  if (state === 'rest') return '<path d="M31 53q5 5 10 0m18 0q5 5 10 0" />'
  if (state === 'complete' || state === 'award') return '<path d="M31 54q5-9 10 0m18 0q5-9 10 0"/>'
  const right = state === 'cheer'
    ? '<path d="M69 49l-8 4 8 2"/>'
    : '<ellipse cx="64" cy="52" rx="3.2" ry="4.3" fill="currentColor" stroke="none"/>'
  return '<ellipse cx="36" cy="52" rx="3.2" ry="4.3" fill="currentColor" stroke="none"/>' + right
}

function wings(state) {
  const folded = 'M23 63c-14 10-8 29 2 18l5-9'
  const raised = 'M19 68C2 66 1 40 12 48l8 9'
  const left = ['complete','cheer'].includes(state) ? raised : folded
  const right = ['complete','welcome'].includes(state) ? raised : folded
  return `<path d="${left}"/><path transform="translate(100 0) scale(-1 1)" d="${right}"/>`
}

function extra(state) {
  if (state === 'award') return `<path d="M34 65l16 20 16-20" fill="none" stroke="#d55b3b" stroke-width="6"/>
    <circle cx="50" cy="81" r="12" fill="#ffcd61"/>
    <path d="M50 73l2.4 5 5.6 1-4 4 1 5-5-3-5 3 1-5-4-4 5.6-1z" fill="#fff5bf" stroke="none"/>`
  if (state === 'history') return `<path fill="#f9e7c6" d="M30 71q10-3 20 2 10-5 20-2v17q-10-3-20 2-10-5-20-2zm20 2v17"/>`
  if (state === 'complete' || state === 'cheer') return `<path fill="#ffc664" stroke="none"
    d="M15 16q1 10 9 11-8 1-9 11-1-10-9-11 8-1 9-11M86 10q1 8 8 9-7 1-8 9-1-8-8-9 7-1 8-9"/>`
  return ''
}

export function habitCompanion(data) {
  const state = pose(data)
  return `<svg class="hh-companion" data-pose="${state}" viewBox="0 0 100 104" aria-hidden="true" focusable="false">
    <ellipse cx="50" cy="96" rx="35" ry="5" fill="#17372e" opacity=".18"/>
    <g class="hh-bird" stroke="currentColor" stroke-width="2.6" fill="#fff8de">
      <path fill="#f6ae52" d="M33 86q-14 13 4 11l10-2v-7m20-2q14 13-4 11l-10-2v-7"/>
      <path fill="#85c779" d="M50 28Q26 26 29 12q16-2 21 11Q53 7 70 8q0 15-20 17z"/>
      <path d="M50 22c-19 0-32 14-32 34 0 11 3 13 5 19 3 12 11 17 27 17s24-5 27-17c2-6 5-8 5-19 0-20-13-34-32-34z"/>
      <path fill="var(--green)" d="M65 67q13 4 14 17l-12-1-7-12M21 61q28 14 58 0l-2 9q-27 12-54 0z"/>
      ${wings(state)}
      <path d="M26 59h5m38 0h5" stroke="#f4a184" stroke-width="5"/>
      <g fill="none" stroke-width="3.6">${eyes(state)}</g>
      <path fill="#ffba56" stroke-width="2" d="M43 56q7-8 14 0-7 10-14 0z"/>
      ${extra(state)}
    </g>
  </svg>`
}
