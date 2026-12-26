// 只在受限 Worker 中解析图表。禁止改变配置、加载图片和使用链接。
importScripts('./vendor/mermaid.js')

self.mermaid.initialize({
  startOnLoad: false,
  securityLevel: 'strict',
  linkSchemes: [],
  maxTextSize: 32768,
  maxEdges: 300,
  suppressErrorRendering: true,
})

self.onmessage = async ({ data: { source, dark } }) => {
  try {
    const { svg } = await self.mermaid.render('kb-diagram', source, {
      config: { theme: dark ? 'dark' : 'default' },
    })
    // 不接受外部资源、事件属性或可执行元素，主页面也只会以图片形式使用结果。
    if (
      /<(?:script|foreignObject|image|iframe|object|embed|a)\b|\son\w+\s*=|(?:href\s*=\s*['"]|url\(\s*['"]?)(?!#)|@import/i.test(
        svg,
      )
    ) {
      throw new Error()
    }
    self.postMessage(svg)
  } catch {
    self.postMessage(null)
  }
}
