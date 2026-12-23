// 分批转换，避免大图片展开成过多函数参数。
export function base64(bytes) {
  let raw = ''
  for (let i = 0; i < bytes.length; i += 8192)
    raw += String.fromCharCode(...bytes.subarray(i, i + 8192))
  return btoa(raw)
}

export async function paintQR(canvas, qr) {
  const bytes = Uint8Array.from(atob(qr), (c) => c.charCodeAt(0))
  const image = await createImageBitmap(new Blob([bytes], { type: 'image/png' }))
  try {
    canvas.width = image.width
    canvas.height = image.height
    canvas.getContext('2d').drawImage(image, 0, 0)
  } finally {
    image.close()
  }
}
