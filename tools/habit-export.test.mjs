import test from 'node:test'
import assert from 'node:assert/strict'
import { exportCSV, exportData } from '../frontend/pages/habit-report/export-data.js'

const score={done:1,planned:2,rate:50,completion:75,settled:{done:1,instance:'private'}}
const entry={date:'2026-12-27',name:'饮水',action:'water',note:'=1+1',amount:250,unit:'mL',token:'private'}
const out={from:'2026-12-27',to:'2026-12-28',instance:'private',summary:score,previous:{summary:score},
  items:[{...score,name:' @阅读',id:2,category:'小说,"科幻"',body:'private'}],categories:[],weekdays:[score],days:[],
  export:{events:[{...entry,action:'add'}],measurements:[entry,{...entry,action:'mood'}]}}

test('导出只选指定明细，默认忽略备注和实例信息',()=>{
  const data=exportData(out,{})
  assert.doesNotMatch(JSON.stringify(data),/private|note|饮水|measurements|events/)
  const explicit=exportData(out,{events:true,metric:'water'})
  assert.doesNotMatch(JSON.stringify(explicit),/private|mood|note/)
  assert.equal(explicit.measurements[0].amount,250)
  assert.equal(explicit.events.length,1)
})

test('CSV 转义引号、防公式和控制字符，保留负数及 JSON 原文',()=>{
  const data=exportData(out,{metric:'water',notes:true})
  data.completionDelta=-10
  const csv=exportCSV(data)
  for (const fragment of ["' @阅读","'=1+1",'"小说,""科幻"""','"-10"']) assert.ok(csv.includes(fragment))
  for(const name of ['  +1','\t文字','  \r文字','-2','\n=1','＝1','\u0000 @值']) {
    assert.ok(exportCSV({...data,items:[{name}]}).includes("'"+name))
  }
  assert.equal(data.measurements[0].note,'=1+1')
  assert.doesNotMatch(csv,/private/)
})
