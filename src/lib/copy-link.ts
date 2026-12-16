// Safari 要求在点击事件中发起写入，不能等服务端返回链接后再申请剪贴板。
// 复制受限时把链接交给调用方手动复制，接口错误则照常抛出。
export async function copyLink(link: Promise<string>): Promise<string> {
  if (navigator.clipboard?.write && typeof ClipboardItem !== "undefined") {
    const data = link.then(text => new Blob([text], { type: "text/plain" }))
    try {
      await navigator.clipboard.write([new ClipboardItem({ "text/plain": data })])
      return ""
    } catch {
      await data
    }
  }
  const text = await link
  try {
    await navigator.clipboard.writeText(text)
    return ""
  } catch {
    return text
  }
}
