import { esc, icon } from '../../shared/ui.js'
import { message } from './store.js'

const icons = {list:'清单','list-checks':'任务','clipboard-list':'工作','book-open':'阅读',
  house:'家庭',target:'目标',leaf:'生活','shopping-bag':'采购',coffee:'休息',bike:'运动',
  'calendar-days':'日程',flag:'重点',wallet:'财务',gift:'纪念',music:'音乐'}
const option = (value,text,selected) => `<option value="${esc(value)}" ${value===selected?'selected':''}>${esc(text)}</option>`
export const catalogColor = item => /^#[a-f0-9]{6}$/i.test(item?.color) ? item.color : '#12654e'
export function catalogIcon(kind,item) {
  if (kind==='filter') return icon('list-ordered',16)
  const glyph = kind==='tag' ? 'tag' : Object.hasOwn(icons,item.icon) ? item.icon : 'list'
  return `<i class="tk-cat-symbol" style="--symbol:${catalogColor(item)}">${icon(glyph,16)}</i>`
}
const action = (key,text,extra='') => `<button type="button" data-catalog-action="${key}" ${extra}>${text}</button>`

function deleteList(m,item) {
  const choices = m.lists.filter(l => l.id!==item.id && l.id!==1 && !l.archivedAt)
  return `<div class="tk-cat-delete" hidden>
    <label>清单内的任务<select name="mode">
      ${option('inbox','移动至收集箱')}
      ${choices.length ? option('move','移动至其他清单') : ''}
      ${option('trash','移入回收站')}
    </select></label>
    <label hidden>目标清单<select name="targetId">${choices.map(l=>option(l.id,l.name)).join('')}</select></label>
    <small>清单及其分组将被删除。任务不会被永久删除。</small>
  </div>`
}
function fields(m,kind,item) {
  const appearance = ['tag','list'].includes(kind)
  const folderOptions = option(0,'不放入文件夹',item.folderId) + m.folders.map(f=>option(f.id,f.name,item.folderId)).join('')
  return `<label>名称<input name="name" autocomplete="off" maxlength="120" value="${esc(item.name)}" required></label>
    ${kind==='list' ? `<label>文件夹<select name="folderId">${folderOptions}</select></label>` : ''}
    ${appearance ? `<div class="tk-cat-style">
        <label>颜色<input type="color" name="color" value="${catalogColor(item)}"></label>
        ${kind==='list'? `<label>图标<select name="icon">${Object.entries(icons).map(([id,label])=>option(id,label,item.icon)).join('')}</select></label>` : ''}
        <span class="tk-cat-preview">${catalogIcon(kind,item)}</span>
      </div>` : ''}
    ${kind==='list' && item.id ? deleteList(m,item) : ''}`
}

export function catalogDialog(root,{signal,model:m,names,commit,siblings,toast}) {
  const dialog = document.createElement('dialog')
  dialog.id = 'task-catalog-dialog'
  dialog.setAttribute('aria-labelledby','task-cat-title')
  root.append(dialog)
  const viewport = window.visualViewport
  let kind, item, family, index, revision, form, pending, owner, original
  const find = selector => dialog.querySelector(selector)
  const get = key => form.elements.namedItem(key)?.value
  const inputs = () => ['name','color','icon','folderId'].map(get)
  function fit() {
    if (!dialog.open || !viewport) return
    dialog.style.setProperty('--dialog-height',viewport.height+'px')
    dialog.style.setProperty('--dialog-top',viewport.offsetTop+'px')
    if (dialog.contains(document.activeElement)) document.activeElement.scrollIntoView({block:'nearest'})
  }
  viewport?.addEventListener('resize',fit,{signal})
  viewport?.addEventListener('scroll',fit,{signal})
  function close(back=true) {
    if (!dialog.open) return
    dialog.close()
    if (back && history.state?.taskCatalog) history.back()
    const edit = owner?.dataset.edit
    const fallback = edit && root.querySelector(`#task-nav [data-edit="${edit}"]`)
    const next = owner?.isConnected ? owner : fallback || root.querySelector('#task-new-list')
    next?.focus({preventScroll:true})
  }
  function open(type,record) {
    if (dialog.open) return
    owner = document.activeElement
    kind = type
    item = record
    revision = m.catalogRevision
    family = item.id && !item.archivedAt ? siblings(kind,item) : []
    index = family.findIndex(i=>i.id===item.id)
    const noun = names[kind]
    const arrows = family.length>1 ? action('up',icon('chevron-up',16)+'上移',index<=0?'disabled':'') +
      action('down',icon('chevron-down',16)+'下移',index>=family.length-1?'disabled':'') : ''
    const archive = item.archivedAt ? action('restore','恢复清单') : action('archive','归档清单')
    dialog.innerHTML = `<form><fieldset class="tk-fields">
      <div class="tk-cat-head"><h2 id="task-cat-title">${item.id?'编辑':'新建'}${noun}</h2>
        ${action('close',icon('x',18),'aria-label="关闭分类编辑"')}</div>
      ${fields(m,kind,item)}
      ${item.id ? `<div class="tk-cat-tools">${arrows}${kind==='list'?archive:''}${action('delete','删除'+noun)}</div>` : ''}
      <output role="alert"></output>
      <div class="tk-cat-foot">${action('cancel','取消')}
        <button type="submit" class="primary" data-catalog-action="save">保存</button>
      </div></fieldset></form>`
    form = find('form')
    original = inputs()
    if (matchMedia('(max-width:980px)').matches) {
      history.pushState({...history.state,taskCatalog:true},'',location.href)
    }
    dialog.showModal()
    fit()
    find('[name=name]').focus()
    find('[name=name]').select()
  }
  function changes() {
    const name = get('name').trim()
    if (!name) { find('output').textContent = '请填写名称'; return }
    const data = {name}
    if (kind==='section' && !item.id) data.listId = item.listId
    if (kind==='list') Object.assign(data,{folderId:+get('folderId'),icon:get('icon')})
    if (kind==='list' || kind==='tag') data.color = get('color')
    return {action:item.id?'update':'create',...data}
  }
  function order(direction) {
    const ids = family.map(s=>s.id)
    ids.splice(index,1)
    ids.splice(index+direction,0,item.id)
    const data = {action:'reorder',ids}
    if (kind==='list') data.folderId = item.folderId
    if (kind==='section') data.listId = item.listId
    return data
  }
  function deletion() {
    const notes = {folder:'其中的清单会移至顶层，任务保留。',section:'任务将回到当前清单的未分组区域。',tag:'仅移除标签及其关联，任务保留。'}
    const data = {action:'delete'}
    let note = notes[kind]
    if (kind==='list') {
      const panel = find('.tk-cat-delete')
      if (panel.hidden) {
        panel.hidden = false
        find('[data-catalog-action=delete]').textContent = '确认删除'
        find('[data-catalog-action=save]').hidden = true
        for (const field of form.elements) {
          if (field.name && !['mode','targetId'].includes(field.name)) field.disabled = true
        }
        for (const b of find('.tk-cat-tools').querySelectorAll('button:not([data-catalog-action=delete])')) b.hidden = true
        find('[name=mode]').focus()
        return
      }
      data.mode = get('mode')
      if (data.mode==='move') data.targetId = +get('targetId')
      note = data.mode==='trash' ? '同时将任务移入回收站。' : '任务移至“'+m.names.get(data.targetId || 1)+'”。'
    }
    if (confirm('删除'+names[kind]+'“'+item.name+'”？'+note)) return data
  }
  async function submit(key) {
    if (pending) return
    if (key==='close' || key==='cancel') return close()
    if (key!=='save' && inputs().some((value,i)=>value!==original[i])) {
      find('output').textContent = '请先保存当前修改，再执行其他操作。'
      return
    }
    const remove = find('.tk-cat-delete')
    if (key==='save' && remove && !remove.hidden) return
    const data = key==='save' ? changes() : key==='delete' ? deletion() :
      key==='up' || key==='down' ? order(key==='up'?-1:1) : {action:key}
    if (!data) return
    if (data.action==='archive' && !confirm('归档“'+item.name+'”？清单会从导航收起，任务仍可在全部任务中查看和编辑。')) return
    if (item.id && data.action!=='reorder') data.id = item.id
    pending = true
    find('fieldset').disabled = true
    find('output').textContent = '正在保存…'
    try {
      const result = await commit({kind,revision,...data})
      if (!result) return
      close()
      toast('已'+({delete:'删除',update:'更新',create:'新建',reorder:'调整',archive:'归档',restore:'恢复'})[data.action]+names[kind])
    } catch (error) {
      const text = error.status===409 ? '分类已变化，请核对输入后重新打开。' : message(error)
      if (dialog.open) find('output').textContent = text
      else toast(text)
    } finally {
      pending = false
      find('fieldset').disabled = false
    }
  }
  dialog.addEventListener('input',e => {
    if (e.target.name==='mode') find('[name=targetId]').parentElement.hidden = get('mode')!=='move'
    if (e.target.name==='color' || e.target.name==='icon') {
      find('.tk-cat-preview').innerHTML = catalogIcon(kind,{color:get('color'),icon:get('icon')})
    }
  })
  dialog.addEventListener('click',e => {
    e.stopPropagation()
    const key = e.target.closest('button')?.dataset.catalogAction
    if (key && key!=='save') submit(key)
  })
  dialog.addEventListener('submit',e => { e.preventDefault(); e.stopPropagation(); submit('save') })
  dialog.addEventListener('keydown',e => {
    e.stopPropagation()
    if (e.key==='Enter' && (e.repeat || e.isComposing || e.keyCode===229)) e.preventDefault()
  })
  dialog.addEventListener('cancel',e => { e.preventDefault(); if (!pending) close() })
  window.addEventListener('popstate',() => {
    if (!dialog.open || history.state?.taskCatalog) return
    // 与取消按钮一致，保存中保留表单，以便请求失败后原地重试。
    if (pending && location.hash === '#task') {
      history.pushState({...history.state,taskCatalog:true},'',location.href)
    } else close(false)
  },{signal})
  signal.addEventListener('abort',() => dialog.remove(),{once:true})
  return {open}
}
