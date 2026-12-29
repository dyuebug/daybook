import test from 'node:test'
import assert from 'node:assert/strict'
import { badge, btn, empty, icon, pager } from '../frontend/shared/ui.js'
import { s, pageSize } from '../frontend/shared/state.js'
import {
  drawer,
  dropdown,
  errorState,
  progress,
  radio,
  skeleton,
  switchField,
  tabs,
  tooltip,
} from '../frontend/shared/controls.js'
import { createWorkspace } from '../frontend/shared/workspace.js'

test('公共模板只在指定的内容槽接受 HTML，属性与纯文本单独转义', () => {
  const input = '"><img src=x onerror="throw 1">'
  const markup = '<strong>可信片段</strong>'
  for (const value of [
    icon(input, input),
    badge(input, input),
    btn(input, markup, input, input),
    empty('water', input, markup),
    switchField(input, input, true),
    radio(input, input, input, input),
    progress(input, 5, 10, { inline: true }),
    errorState(input, input, input),
    progress(input),
    skeleton(input),
    tooltip(input, input),
    tabs(input, input, [{ label: input, html: markup }]),
    drawer(input, input, markup),
    dropdown(input, markup),
  ]) {
    assert.doesNotMatch(value, /<img|onerror="/)
    assert.match(value, /&quot;&gt;&lt;img/)
  }
  assert.match(btn('edit:12', markup, 'rowbody'), /class="rowbody"><strong>可信片段<\/strong>/)
  assert.match(empty('water', '尚无记录', markup), /role="status">尚无记录<\/span><strong>/)
})

test('反馈、开关与进度条保留原生状态，边界值不会导致无限列表或非法进度', () => {
  assert.match(errorState('读取错误', 'retry-book'), /role="alert".+data-act="retry-book".+重试/)
  assert.doesNotMatch(errorState('权限不足'), /button/)
  assert.match(switchField('quiet', '减少动画', true), /role="switch" name="quiet" checked/)
  assert.doesNotMatch(switchField('quiet', '减少动画'), / checked/)
  assert.match(progress('正在导入', 99, 5), /max="5" value="5"/)
  assert.match(progress('正在导入', -2, -1), /max="100" value="0"/)
  assert.doesNotMatch(progress('正在导入'), /value=/)
  assert.equal(skeleton('等候中', 999).match(/<i /g).length, 6)
})

test('记录分页不生成不存在的总页数，首页和末页保留原动作', (t) => {
  const offset = s.offset
  t.after(() => {
    s.offset = offset
  })
  s.offset = 0
  assert.doesNotMatch(pager(false), /navigation|button/)
  assert.match(pager(true), /第 1 页.+data-act="more"/s)
  assert.doesNotMatch(pager(true), /data-act="back"/)
  s.offset = pageSize
  assert.match(pager(false), /data-act="back".+第 2 页/s)
  assert.doesNotMatch(pager(false), /data-act="more"/)
})

test('标签页一组一项入焦，面板与按钮按 id 双向关联', () => {
  const items = [
    { label: '今日', html: '内容一' },
    { label: '计划', html: '内容二' },
  ]
  const html = tabs('example', '视图', items, 1)
  assert.match(html, /id="example-tab-1" aria-controls="example-pane-1" aria-selected="true" tabindex="0"/)
  assert.match(html, /aria-labelledby="example-tab-0" tabindex="0" hidden>内容一/)
  assert.equal(tabs('example', '视图', []), '')
  assert.match(tabs('example', '视图', items, -1), /aria-selected="true" tabindex="0">今日/)
  items[0].disabled = true
  assert.match(tabs('example', '视图', items), /tabindex="-1" disabled>今日[\s\S]*aria-selected="true" tabindex="0">计划/)
})

test('工作区以挂载为边界，在途刷新被导航取消，销毁后停止事件和旧响应', async () => {
  const root = new EventTarget()
  const pending = Promise.withResolvers()
  let reads = 0,
    refreshTicket,
    lifetime,
    destroyed = 0
  const page = createWorkspace({
    mount({ root, signal }) {
      lifetime = signal
      root.addEventListener('change', () => reads++, { signal })
    },
    refresh(ticket) {
      refreshTicket = ticket
      return pending.promise
    },
    navigate({ current }, target) {
      assert.equal(current(), true)
      return target
    },
    destroy({ signal }) {
      assert.equal(signal.aborted, true)
      destroyed++
    },
  })
  page.mount(root)
  page.mount(root)
  root.dispatchEvent(new Event('change'))
  assert.equal(reads, 1)
  const stale = page.refresh()
  assert.equal(await page.navigate('目标'), '目标')
  assert.equal(refreshTicket.signal.aborted, true)
  pending.reject(new Error('旧读取失败'))
  assert.equal(await stale, undefined)
  assert.equal(lifetime.aborted, false)
  assert.equal(page.canLeave(), true)
  page.destroy()
  page.destroy()
  assert.equal(destroyed, 1)
  assert.equal(lifetime.aborted, true)
  root.dispatchEvent(new Event('change'))
  assert.equal(reads, 1)
  assert.equal(page.refresh(), undefined)
})

test('显式 flush 合并在途保存，保留业务失败并允许重试，销毁不触发保存', async () => {
  const pending = Promise.withResolvers()
  let writes = 0
  const page = createWorkspace({ flush: () => (++writes === 1 ? pending.promise : '完成') })
  page.mount({})
  const first = page.flush()
  assert.equal(page.canLeave(), false)
  assert.equal(page.flush(), first)
  pending.reject(new Error('保存失败'))
  await assert.rejects(first, /保存失败/)
  assert.equal(await page.flush(), '完成')
  assert.equal(page.canLeave(), true)
  page.destroy()
  assert.equal(writes, 2)
})

test('保存回调同步通知再次 flush 时只发出一次写入', async () => {
  let writes = 0, repeated
  const page = createWorkspace({
    flush() {
      if (++writes === 1) repeated = page.flush()
      return '确认'
    },
  })
  page.mount({})
  const receipt = page.flush()
  assert.equal(writes, 1)
  assert.equal(repeated, receipt)
  assert.equal(await receipt, '确认')
  assert.equal(page.canLeave(), true)
})

test('保存回调同步切换挂载时旧回执不锁定新页面', async () => {
  const old = Promise.withResolvers()
  const page = createWorkspace({
    flush({ root }) {
      if (root === '新') return '新回执'
      page.destroy()
      page.mount('新')
      return old.promise
    },
  })
  page.mount('旧')
  const receipt = page.flush()
  old.resolve('旧回执')
  assert.equal(await receipt, '旧回执')
  assert.equal(page.canLeave(), true)
  assert.equal(await page.flush(), '新回执')
})

test('挂载失败时回收作用域，旧挂载晚到的异常不销毁新页面', async () => {
  const pending = Promise.withResolvers()
  const root = {}
  let active
  const page = createWorkspace({
    mount({ root: node, signal }) {
      if (node === root) return pending.promise
      active = signal
    },
    canLeave: () => false,
  })
  const starting = page.mount(root)
  page.destroy()
  page.mount({})
  pending.reject(new Error('旧挂载失败'))
  await assert.rejects(starting, /旧挂载失败/)
  assert.equal(active.aborted, false)
  assert.equal(page.canLeave(), false)
  page.destroy()
})

// 另跑 node tools/controls.test.mjs --browser。仅在浏览器中提供本地静态模块，无业务接口。
if (process.argv.includes('--browser'))
  test('窄屏键盘导航、浮层关闭、焦点归还及销毁清理', async (t) => {
    const { chromium } = await import('playwright')
    const { readFile } = await import('node:fs/promises')
    const browser = await chromium.launch({ channel: 'msedge' })
    t.after(() => browser.close())
    const page = await browser.newPage({ viewport: { width: 375, height: 812 } })
    page.setDefaultTimeout(3000)
    const errors = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.route('**/*', async (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/')
        return route.fulfill({
          contentType: 'text/html',
          body: `<!doctype html>
      <meta charset="utf-8"><link rel="stylesheet" href="/app/tokens.css">
      <link rel="stylesheet" href="/app/base.css"><link rel="stylesheet" href="/shared/controls.css">
      <div id="panel"></div>`,
        })
      if (!/^\/(?:icons\.svg|(?:app|shared)\/[\w-]+\.(?:css|js))$/.test(path)) return route.abort()
      const contentType = path.endsWith('.css')
        ? 'text/css'
        : path.endsWith('.js')
          ? 'text/javascript'
          : 'image/svg+xml'
      return route.fulfill({ contentType, body: await readFile(new URL('../frontend' + path, import.meta.url)) })
    })
    await page.goto('http://127.0.0.1/')
    await page.evaluate(async () => {
      const { drawer, dropdown, tabs, tooltip, switchField, mountControls } = await import('/shared/controls.js')
      const panel = document.getElementById('panel')
      panel.innerHTML =
        switchField('motion', '减少动画') +
        tabs('scope', '选择范围', [
          { label: '月', html: '月概览' },
          { label: '年', html: '年概览' },
        ]) +
        dropdown('更多', '<button type="button" data-drawer="details">查看完整记录与说明</button>') +
        drawer('details', '记录说明', '<p>抽屉内容</p>') +
        tooltip('演示', '帮助文案不应超出窄屏的两侧')
      window.owner = new AbortController()
      mountControls(panel, owner.signal)
    })
    const option = page.getByRole('switch')
    const tab = page.getByRole('tab', { name: '月' })
    const menu = page.locator('summary')
    const drawer = page.getByRole('dialog')
    const hint = page.getByRole('tooltip')
    const inBounds = async (el) => {
      const box = await el.boundingBox()
      assert.ok(box && box.x >= 0 && box.x + box.width <= 375, JSON.stringify(box))
    }
    await option.press('Space')
    assert.ok(await option.isChecked())
    assert.ok(await option.evaluate((input) => parseFloat(getComputedStyle(input).outlineWidth) >= 2))
    await page.emulateMedia({ forcedColors: 'active', reducedMotion: 'reduce' })
    assert.equal(await option.evaluate((input) => getComputedStyle(input).appearance), 'auto')
    assert.equal(await option.evaluate((input) => getComputedStyle(input, '::before').transitionDuration), '0s')
    await option.evaluate((input) => {
      input.disabled = true
    })
    const caption = await page.locator('.ds-switch span').boundingBox()
    await page.mouse.click(caption.x + caption.width / 2, caption.y + caption.height / 2)
    assert.ok(await option.isChecked())
    await page.emulateMedia({ forcedColors: 'none', reducedMotion: 'no-preference' })
    await tab.press('ArrowLeft')
    assert.equal(await page.getByRole('tabpanel').innerText(), '年概览')
    await page.keyboard.press('Home')
    assert.equal(await page.getByRole('tabpanel').innerText(), '月概览')
    await t.test('方向键与 End 跳过禁用标签页', async () => {
      const year = page.getByRole('tab', { name: '年' })
      await year.evaluate((el) => (el.disabled = true))
      await tab.press('ArrowRight')
      await tab.press('End')
      assert.equal(await page.getByRole('tabpanel').innerText(), '月概览')
      assert.equal(await tab.evaluate((el) => document.activeElement === el && el.tabIndex === 0), true)
      await year.evaluate((el) => (el.disabled = false))
    })
    await tab.press('Home')
    await t.test('面板外拥有焦点时按 Esc 可收起悬停提示', async () => {
      await page.evaluate(() => {
        const outside = document.createElement('button')
        document.body.append(outside)
        outside.focus()
      })
      await page.getByRole('button', { name: '演示' }).hover()
      await hint.waitFor()
      await page.keyboard.press('Escape')
      assert.equal(await hint.isVisible(), false)
    })
    await page.mouse.move(1, 1)
    await menu.press('Enter')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Escape')
    assert.equal(await page.evaluate(() => document.activeElement.tagName), 'SUMMARY')
    await menu.press('Enter')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await drawer.waitFor()
    await inBounds(drawer)
    await page.keyboard.press('Escape')
    await drawer.waitFor({ state: 'hidden' })
    assert.equal(await page.evaluate(() => document.activeElement.tagName), 'SUMMARY')
    await page.getByRole('button', { name: '演示' }).focus()
    await hint.waitFor()
    await inBounds(hint)
    await page.keyboard.press('Escape')
    await hint.waitFor({ state: 'hidden' })
    await t.test('Esc 后焦点仍在提示按钮，Enter 可再次打开', async () => {
      await page.keyboard.press('Enter')
      assert.equal(await hint.isVisible(), true)
      await page.keyboard.press('Escape')
    })
    await menu.press('Enter')
    await inBounds(page.locator('.ds-dropdown > div'))
    await menu.press('Escape')
    await page.evaluate(() => {
      document.getElementById('panel').style.textAlign = 'right'
      document.body.style.marginTop = '500px'
    })
    await page.getByRole('button', { name: '演示' }).focus()
    await inBounds(hint)
    await menu.press('Enter')
    await page.waitForFunction(
      () => document.querySelector('.ds-dropdown > div').getBoundingClientRect().right <= innerWidth,
    )
    await inBounds(page.locator('.ds-dropdown > div'))
    await page.evaluate(() => owner.abort())
    assert.equal(await page.locator('details').getAttribute('open'), null)
    await page.getByRole('button', { name: '演示' }).focus()
    assert.equal(await hint.isVisible(), false)
    await tab.press('ArrowRight')
    assert.equal(await page.getByRole('tabpanel').innerText(), '月概览')
    assert.deepEqual(errors, [])
  })
