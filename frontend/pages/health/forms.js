import { esc } from '../../shared/ui.js'
import { measurementFields, measurementBody } from '../tasks/habit-measurements.js'

const options = (values,selected) => Object.entries(values).map(([v,label])=>
  `<option value="${v}" ${v===selected?'selected':''}>${label}</option>`).join('')

export function goalForm(m) {
  const create=!m, water=m?.code==='water'
  const modes = water?{higher:'每日饮水目标'}:{observe:'只记录',higher:'不低于',lower:'不高于',range:'参考范围'}
  const hint = m?.aggregation==='pair'?'参考范围用于收缩压，舒张压同时保留。':water?'同步更新原有每日饮水目标。':'目标用于个人观察，不改变习惯达标规则。'
  return `${create?`<label>指标名称<input name="name" required maxlength="60" autofocus></label>
    <div class="hp-two"><label>单位<input name="unit" required maxlength="16" placeholder="如 分钟"></label>
    <label>统计方式<select name="aggregation">${options({measurement:'逐次测量',sum:'按日累计'},'measurement')}</select></label></div>
    <small>创建后单位与统计方式保持不变。</small>`:''}
    <label>个人目标${m?'（'+esc(m.unit)+'）':''}<select name="trend">${options(modes,m?.trend)}</select></label>
    <div class="hp-two">
    <label>${water?'饮水量':'下限'}<input type="number" inputmode="${water?'numeric':'decimal'}" step="${water?'1':'any'}" name="minimum" value="${esc(m?.minimum)}" ${water?'min="1" max="50000"':''}></label>
    <label>上限<input type="number" inputmode="decimal" step="any" name="maximum" value="${esc(m?.maximum)}"></label></div>
    <small>${hint}</small>
    ${create?'':`<label class="hp-check"><input type="checkbox" name="hide" ${m.hidden?'checked':''}>隐藏这张卡片，保留记录与关联</label>`}`
}

export function syncGoal(form) {
  const f=form.elements
  for (const key of ['minimum','maximum']) {
    const visible = f.trend.value==='range' || f.trend.value===(key==='minimum'?'higher':'lower')
    f[key].closest('label').hidden=!visible
    f[key].disabled=!visible
    f[key].required=visible
  }
}

export function goalBody(form,m,token) {
  const f=form.elements
  const min=f.minimum.disabled?null:+f.minimum.value
  const max=f.maximum.disabled?null:+f.maximum.value
  if (min!=null && max!=null && min>max) throw Error('下限不能高于上限')
  const definition = m?{...m,hidden:f.hide.checked}:{
    code:'user_'+token,name:f.name.value.trim(),unit:f.unit.value.trim(),aggregation:f.aggregation.value,
  }
  if (!definition.name || !definition.unit) throw Error('请填写名称和单位')
  return {action:'metric',version:m?.version||0,definition:{...definition,minimum:min,maximum:max,trend:f.trend.value}}
}

export function recordForm(data,r) {
  if (data.metric!=='med') return measurementFields(data,r)
  return `<label>药品名称<input required maxlength="120" name="title" value="${esc(r?.title)}" autofocus></label>
    <label>剂量（按实际填写）<input name="tag" maxlength="50" value="${esc(r?.tag)}"></label>
    <div class="hp-two"><label>日期<input type="date" name="date" value="${r?.date||data.today}" required></label>
    <label>时间<input type="time" name="time" value="${r?r.time:data.clock}" ${!r||r.time?'required':''}></label></div>
    <label class="hp-check"><input name="done" type="checkbox" ${!r||r.done?'checked':''}>已服用</label>
    <label class="hp-check"><input name="remind" type="checkbox" ${r?.remind?'checked':''}>开启站内提醒</label>
    <small>只在个人服务内提醒，请保持页面打开。</small>
    <label>备注<textarea name="body" maxlength="18000">\n${esc(r?.body)}</textarea></label>`
}

export function recordBody(form,data,r) {
  if (data.metric!=='med') return measurementBody(form)
  const f=form.elements
  const body={action:r?'update':'create',metric:'med',title:f.title.value.trim(),tag:f.tag.value,
    done:f.done.checked,remind:f.remind.checked,body:r && f.body.value===f.body.defaultValue?r.body:f.body.value}
  if (r) Object.assign(body,{id:r.id,version:r.version})
  if (!r || f.date.value!==r.date || f.time.value!==r.time) Object.assign(body,{date:f.date.value,time:f.time.value})
  return body
}
