// 使用隔离服务的真实上传与自动保存接口。仅首次读图时主动中断网络，检查重试。
const assert = require('node:assert/strict')

async function gestures(page) {
  const session = await page.context().newCDPSession(page)
  const touch = (type, touchPoints) => session.send('Input.dispatchTouchEvent', { type, touchPoints })
  const points = (x, second) => [{ x, y: 320, id: 1 }, ...(second ? [{ x: second, y: 320, id: 2 }] : [])]
  try {
    await touch('touchStart', points(110, 230))
    await touch('touchMove', points(65, 275))
    await touch('touchEnd', [])
    await page.waitForFunction(() => parseInt(document.querySelector('[data-gallery=reset]').textContent) > 100)
    await page.locator('[data-gallery=reset]').tap()
    await touch('touchStart', points(260))
    await touch('touchMove', points(120))
    await touch('touchEnd', [])
  } finally {
    await session.detach()
  }
}

async function viewerSmoke(page, origin, snapshot) {
  const mobile = page.viewportSize().width === 360
  const label = mobile ? 'mobile' : 'desktop'
  const api = origin + '/api/knowledge/'
  const post = async (path, options) => {
    const res = await page.request.post(api + path, { headers: { 'X-Daybook': '1' }, ...options })
    assert.equal(res.status(), 200, path)
    return res.json()
  }
  const upload = (name, mimeType, buffer) =>
    post('attachments/upload', { multipart: { file: { name, mimeType, buffer } } })
  const book = await post('books/save', { data: { name: '附件阅读 · ' + label } })
  const png = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = 800
    canvas.height = 120
    const ctx = canvas.getContext('2d')
    ctx.fillStyle = '#397264'
    ctx.fillRect(0, 0, 800, 120)
    return canvas.toDataURL().split(',')[1]
  })
  const first = await upload('原图.png', 'image/png', Buffer.from(png, 'base64'))
  const second = await upload('原图.png', 'image/png', Buffer.from(png, 'base64'))
  const file = await upload('说明 [一].txt', 'text/plain', Buffer.from('测试'))
  const pdf = await upload('手册.pdf', 'application/pdf', await page.pdf())
  assert.notEqual(first.path, second.path)
  const link = '[附件](' + file.path + ')'
  const body = [
    '![第一张](' + first.path + ')',
    '![第二张](' + second.path + ')',
    '[手册](' + pdf.path + ')',
    link,
    link,
  ].join('\n\n')
  const doc = await post('documents/create', { data: { bookId: book.id, title: '附件浏览', body } })
  const url = origin + '/#knowledge/' + book.id + '/' + doc.id
  await page.route(api + 'attachments/file?id=' + first.id, (route) => route.abort(), { times: 1 })
  // 编辑器用例可能安装了不可重定义的剪贴板替身，先卸载上一个页面。
  await page.goto('about:blank')
  await page.goto(url)
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (text) => (document.body.dataset.copied = text) },
    })
  })
  await page.locator('.kb-photo button').filter({ hasText: '重试' }).first().click()
  const image = page.locator('.kb-photo img').first()
  await image.waitFor()
  assert.match(await image.getAttribute('src'), /^blob:/)
  assert.equal(await image.evaluate((el) => el.naturalWidth), 800)
  await page.locator('.kb-asset small').filter({ hasText: 'TXT · 6 B' }).last().waitFor()
  await snapshot(page, 'attachments-' + label)
  await image.click()
  const panel = page.locator('.kb-gallery')
  await panel.locator('img:visible').waitFor()
  assert.equal(await panel.locator('a').getAttribute('href'), await image.getAttribute('src'))
  await panel.locator('[data-gallery=copy]').click()
  assert.equal(await page.locator('body').getAttribute('data-copied'), first.path)
  await snapshot(page, 'gallery-' + label)
  if (mobile) await gestures(page)
  else {
    await panel.locator('[data-gallery=in]').click()
    assert.equal(await panel.locator('[data-gallery=reset]').innerText(), '125%')
    await panel.locator('[data-gallery=next]').click()
  }
  await panel.locator('bdi').filter({ hasText: '第二张' }).waitFor()
  await panel.locator('img:visible').waitFor()
  await page.goBack()
  await panel.waitFor({ state: 'detached' })
  assert.equal(page.url(), url)
  const handbook = page.locator('.kb-asset').first()
  const preview = handbook.locator('[data-file=pdf]')
  if (await page.evaluate(() => navigator.pdfViewerEnabled)) {
    const [popup] = await Promise.all([page.waitForEvent('popup'), preview.click()])
    await popup.waitForURL(/^blob:/, { waitUntil: 'commit' })
    await popup.close()
  } else {
    assert.equal(await preview.isVisible(), false)
    assert.equal(await handbook.locator('[data-file=download]').isVisible(), true)
  }
  const card = page.locator('.kb-asset').last()
  await card.locator('[data-file=copy]').click()
  assert.equal(await page.locator('body').getAttribute('data-copied'), link)
  const [download] = await Promise.all([page.waitForEvent('download'), card.locator('[data-file=download]').click()])
  assert.equal(download.suggestedFilename(), file.name)
  page.once('dialog', (dialog) => dialog.accept())
  const [saved] = await Promise.all([
    page.waitForResponse((res) => res.url() === api + 'documents/save'),
    card.locator('[data-file=remove]').click(),
  ])
  assert.equal((await saved.json()).body, body.slice(0, -link.length))
  await page.waitForFunction(() => document.querySelectorAll('.kb-asset').length === 2)
  await image.click()
  page.once('dialog', (dialog) => dialog.accept())
  const [withoutImage] = await Promise.all([
    page.waitForResponse((res) => res.url() === api + 'documents/save'),
    panel.locator('[data-gallery=remove]').click(),
  ])
  assert.equal((await withoutImage.json()).body, body.slice(body.indexOf('\n'), -link.length))
  await page.waitForFunction(() => document.querySelectorAll('.kb-photo').length === 1)
  return body.split('\n').indexOf(link) + 1
}

module.exports = { viewerSmoke }
