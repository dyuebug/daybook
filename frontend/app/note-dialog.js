import { writer, writingSession } from '../pages/notebook/writer.js'
import { modal, show, toast, error } from './dialog.js'

// 保留主入口的快捷键、切页保护及失焦保存。只将确认保存的原件交给调用方。
export let writing
export function openNote(record, finish) {
  if (writing) return
  show(writer(record))
  const form = modal.querySelector('#writer')
  let saved
  writing = writingSession(form, record, (message, result) => {
    if (!form.isConnected) return
    writing = null
    form.remove()
    modal.close()
    if (message) toast(message)
    Promise.resolve(finish(result?.deleted ? null : saved, message)).catch(error)
  }, note => { saved = note })
}
