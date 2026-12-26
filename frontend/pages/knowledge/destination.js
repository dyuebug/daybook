// 从根目录逐级读取，切换目标时只接收最近一次请求的结果。
export function bindDestination(form, books, request, problem) {
  const { bookId, parentId } = form.elements
  const save = form.querySelector('[type=submit]')
  const hint = form.querySelector('output')
  let generation = 0,
    path = [{ id: '', title: '根目录' }]
  async function folders() {
    const seq = ++generation
    parentId.disabled = save.disabled = true
    hint.textContent = '正在读取目录…'
    const last = path.at(-1)
    parentId.replaceChildren(...path.map((f, i) => new Option('　'.repeat(i) + f.title, f.id)))
    parentId.value = last.id
    try {
      const tree = await request('tree?' + new URLSearchParams({ bookId: bookId.value, parentId: last.id }))
      if (seq !== generation || !form.isConnected) return
      const children = tree.nodes.filter((n) => n.kind === 'folder')
      for (const child of children) parentId.add(new Option('　'.repeat(path.length) + child.title, child.id))
      hint.textContent = ''
      parentId.disabled = save.disabled = false
      parentId.onchange = () => {
        const index = path.findIndex((f) => f.id === parentId.value)
        if (index < 0) path.push(children.find((f) => f.id === parentId.value))
        else path = path.slice(0, index + 1)
        folders()
      }
    } catch (e) {
      if (seq !== generation || !form.isConnected) return
      problem(e)
      const retry = document.createElement('button')
      retry.type = 'button'
      retry.textContent = '重试'
      retry.onclick = folders
      hint.append(retry)
    }
  }
  bookId.onchange = () => {
    path.length = 1
    folders()
  }
  if (books.length) folders()
  else {
    save.disabled = true
    hint.textContent = '请先在首页创建知识库。'
  }
  return () => path.at(-1).title
}
