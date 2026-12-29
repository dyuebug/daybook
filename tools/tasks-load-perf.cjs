// node tools/tasks-load-perf.cjs artifacts/<独立构建目录>/daybook.exe
const assert = require('node:assert/strict')
const { spawn } = require('node:child_process')
const { once } = require('node:events')
const fs = require('node:fs')
const path = require('node:path')
const { DatabaseSync } = require('node:sqlite')
const { chromium } = require('playwright')

const root = path.resolve(__dirname, '..')
const artifacts = fs.realpathSync(path.join(root, 'artifacts'))
const exe = fs.realpathSync(process.argv[2])
assert.ok(exe.startsWith(artifacts + path.sep) && path.dirname(exe) !== artifacts, '仅使用独立 artifacts 子目录内的构建')

async function withServer(run) {
  const dir = fs.mkdtempSync(path.join(artifacts, 'tasks-perf-'))
  const child = spawn(exe, ['-data', dir, '-port', '0'], { windowsHide: true, cwd: dir })
  let timer
  try {
    const url = await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('启动超时')), 15000)
      child.once('error', reject)
      child.once('close', (code) => reject(new Error('服务退出 ' + code)))
      let log = ''
      child.stderr.on('data', (chunk) => {
        log += chunk
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
    await run(url, dir)
  } finally {
    clearTimeout(timer)
    if (child.pid && child.exitCode === null && child.signalCode === null) {
      const closed = once(child, 'close')
      child.kill()
      await closed
    }
  }
}

// 只在测量前对新建的空库造数，关闭临时连接后再打开页面。
function seed(dir, size) {
  const db = new DatabaseSync(path.join(dir, 'daybook.db'))
  try {
    db.exec('PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON')
    assert.equal(db.prepare('SELECT count(*) AS n FROM records').get().n, 0)
    db.prepare(
      `WITH RECURSIVE x(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM x WHERE i<?)
       INSERT INTO records SELECT i,'task','任务'||i,'','','','',0,0,0,0,0,123 FROM x`,
    ).run(size)
    assert.equal(db.prepare('SELECT count(*) AS n FROM task_meta').get().n, size)
  } finally {
    db.close()
  }
}

async function measure(browser, url, size) {
  const page = await browser.newPage({ viewport: { width: 1366, height: 900 }, reducedMotion: 'reduce' })
  try {
    const errors = []
    page.on('pageerror', (e) => errors.push(e.name))
    page.on('response', (r) => {
      if (r.status() >= 400 && new URL(r.url()).pathname.startsWith('/api/')) errors.push(r.status())
    })
    await page.addInitScript(() => performance.setResourceTimingBufferSize(2000))
    const cdp = await page.context().newCDPSession(page)
    await page.goto(url + '/#task', { waitUntil: 'domcontentloaded' })
    await page.locator('#task-rows .tk-row').first().waitFor()
    const data = await page.evaluate(async () => {
      await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
      const api = performance.getEntriesByType('resource').filter((r) => new URL(r.name).pathname.startsWith('/api/'))
      const tasks = api.filter((r) => {
        const u = new URL(r.name)
        return u.pathname === '/api/tasks' && u.searchParams.get('scope') === 'active'
      })
      return {
        readyMs: Math.round(performance.now()),
        api: api.length,
        pages: tasks.length,
        bytes: tasks.reduce((sum, r) => sum + r.decodedBodySize, 0),
        rows: document.querySelectorAll('#task-rows .tk-row').length,
      }
    })
    await cdp.send('HeapProfiler.collectGarbage')
    data.heapKiB = Math.round((await cdp.send('Runtime.getHeapUsage')).usedSize / 1024)
    assert.deepEqual(errors, [])
    assert.equal(data.pages, Math.ceil(size / 200))
    assert.ok(data.bytes > 0)
    return data
  } finally {
    await page.close()
  }
}

async function main() {
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  try {
    console.log('Edge', browser.version(), 'Node', process.version)
    for (const size of [200, 2000, 10000]) {
      await withServer(async (url, dir) => {
        seed(dir, size)
        for (let round = 1; round <= 3; round++) {
          console.log(JSON.stringify({ size, round, ...(await measure(browser, url, size)) }))
        }
      })
    }
  } finally {
    await browser.close()
  }
}

main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
