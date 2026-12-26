const fs = require('node:fs')
const root = __dirname + '/node_modules/lucide-static/'
const names =
  'house list-checks circle-check-big calendar-days chart-no-axes-combined pill glass-water droplet scale bike timer notebook-pen settings bell search plus chevron-left chevron-right chevron-down chevron-up arrow-right x check menu clock-3 calendar check-check square-pen trash-2 refresh-cw copy link-2 book-open dumbbell moon sun sunrise sunset coffee heart-pulse footprints person-standing brain music headset leaf target alarm-clock flag ellipsis send mail shield-check smartphone calendar-plus flame clipboard-check clipboard-list pencil-line sticky-note repeat-2 calendar-check-2 circle-help minus activity waves flower-2 cloud-sun panels-top-left layout-dashboard circle-check circle circle-plus sparkle sprout glass-water apple mountain tree-pine watch calendar-clock panel-left arrow-left maximize-2 minimize-2'.split(
    ' ',
  )
names.push('wallet', 'arrow-up-right', 'arrow-down-left')
names.push('eye','eye-off','download','upload','tag','shopping-bag','car','utensils','gamepad-2','gift','banknote','credit-card','landmark')
const symbols = []
names.push('undo-2', 'redo-2', 'bold', 'italic', 'strikethrough', 'quote', 'list-ordered', 'list-todo',
  'indent-decrease', 'indent-increase', 'table', 'code', 'columns-2', 'save', 'list-tree')
names.push('pin', 'pin-off', 'folder', 'folder-open', 'folder-plus', 'file-text', 'file-plus', 'panel-right', 'locate-fixed', 'folder-input', 'list', 'library')
for (const name of new Set(names)) {
  const path = root + 'icons/' + name + '.svg'
  if (!fs.existsSync(path)) {
    console.log('missing', name)
    continue
  }
  const body = fs
    .readFileSync(path, 'utf8')
    .split(/<svg[^>]*>/)[1]
    .split('</svg>')[0]
  symbols.push(`<symbol id="${name}" viewBox="0 0 24 24">${body}</symbol>`)
}
fs.writeFileSync(
  __dirname + '/../frontend/icons.svg',
  '<svg xmlns="http://www.w3.org/2000/svg">' + symbols.join('\n') + '</svg>',
)
fs.copyFileSync(root + 'LICENSE', __dirname + '/../frontend/lucide-LICENSE.txt')
