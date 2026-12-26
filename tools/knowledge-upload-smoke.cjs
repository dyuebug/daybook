// 由 knowledge-smoke.cjs 提供真实服务和隔离数据库。触摸与事件模拟不等于 Android 真机。
const assert = require('node:assert/strict')

async function uploadSmoke(page, { origin, bookId, mobile }) {
  const url = origin + '/api/knowledge/'
  const upload = url + 'attachments/upload'
  const headers = { 'X-Daybook': '1' }
  async function create(title) {
    const response = await page.request.post(url + 'documents/create', {
      headers,
      data: { bookId, title, body: '前后' },
    })
    assert.equal(response.status(), 200)
    return response.json()
  }
  const doc = await create('附件验证' + (mobile ? '触摸' : '桌面'))
  const visit = (id) => page.goto(origin + '/#knowledge/' + bookId + '/' + id)
  await visit(doc.id)
  await page.locator('[data-editor=edit]').click()
  const source = page.locator('.kb-source')
  const rows = page.locator('.kb-upload')
  const input = (kind) => page.locator('[data-picker=' + kind + ']')
  const picker = async (kind) => {
    const button = page.locator('[data-upload=' + kind + ']')
    const [selected] = await Promise.all([page.waitForEvent('filechooser'), mobile ? button.tap() : button.click()])
    return selected
  }
  const image = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 2
    return canvas.toDataURL().split(',')[1]
  })
  const png = { name: '图一.png', mimeType: 'image/png', buffer: Buffer.from(image, 'base64') }
  const text = { name: '资料[甲].txt', mimeType: 'text/plain', buffer: Buffer.from('文档') }
  const complete = () => rows.first().waitFor({ state: 'detached' })
  await source.focus()
  await source.evaluate((el) => el.setSelectionRange(1, 1))
  const photos = await picker('image')
  assert.ok(photos.isMultiple())
  await page.route(
    upload,
    async (route) => {
      await source.focus()
      await page.keyboard.insertText('继续输入')
      await route.continue()
    },
    { times: 1 },
  )
  const webp = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 2
    return canvas.toDataURL('image/webp').split(',')[1]
  })
  await photos.setFiles([png, { name: '图二.webp', mimeType: 'image/webp', buffer: Buffer.from(webp, 'base64') }])
  await complete()
  assert.match(
    await source.inputValue(),
    /^前\n!\[图一\.png\]\(assets\/\w+\.png\)\n!\[图二\.webp\]\(assets\/\w+\.webp\)\n继续输入后$/,
  )
  if (mobile) {
    const camera = await picker('camera')
    assert.equal(await input('camera').getAttribute('capture'), 'environment')
    assert.equal(camera.isMultiple(), false)
    await camera.setFiles([{ ...png, name: '拍照.png' }])
  } else {
    await source.evaluate((el, imageData) => {
      const clipboardData = new DataTransfer()
      const bytes = Uint8Array.from(atob(imageData), (ch) => ch.charCodeAt(0))
      clipboardData.items.add(new File([bytes], '粘贴.png', { type: 'image/png' }))
      el.dispatchEvent(new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }))
      const dataTransfer = new DataTransfer()
      dataTransfer.items.add(new File(['内容'], '拖放.md', { type: 'text/markdown' }))
      el.dispatchEvent(new DragEvent('drop', { dataTransfer, bubbles: true, cancelable: true }))
    }, image)
    await complete()
    assert.match(await source.inputValue(), /粘贴\.png[\s\S]+拖放\.md/)
    await page.route(upload, (route) => route.abort(), { times: 1 })
    await (await picker('file')).setFiles(text)
    await rows.filter({ hasText: '上传失败' }).waitFor()
    await rows.getByRole('button', { name: '重试', exact: true }).click()
  }
  await complete()
  const body = await source.inputValue()
  assert.equal(body.includes('base64'), false)
  await page.locator('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
  const response = await page.request.get(url + 'document?id=' + doc.id, { headers })
  assert.equal((await response.json()).body, body)
  await page.reload()
  await page.waitForFunction(() => {
    const photos = Array.from(document.querySelectorAll('.kb-photo img'))
    return photos.length === 3 && photos.every((img) => img.naturalWidth === 2)
  })
  if (mobile) return
  await page.locator('.kb-asset').filter({ hasText: '资料[甲].txt' }).waitFor()
  const next = await create('切换目标')
  await page.locator('[data-editor=edit]').click()
  for (const leave of [false, true]) {
    let release
    const paused = new Promise((resolve) => {
      release = resolve
    })
    await page.route(
      upload,
      async (route) => {
        await paused
        await route.abort().catch(() => {})
      },
      { times: 1 },
    )
    try {
      await Promise.all([page.waitForRequest(upload), input('file').setInputFiles(text)])
      await rows.filter({ hasText: '上传中' }).waitFor()
      if (leave) {
        page.once('dialog', (dialog) => dialog.accept())
        await visit(next.id)
        await page.locator('.kb-title h2').filter({ hasText: next.title }).waitFor()
      } else await rows.getByText('取消').click()
      await complete()
      assert.equal(await source.inputValue(), leave ? next.body : body)
    } finally {
      release()
    }
  }
}

module.exports = { uploadSmoke }
