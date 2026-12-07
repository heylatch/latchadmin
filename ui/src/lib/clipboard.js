// copyText puts text on the clipboard. The panel is often opened over plain HTTP on the machine's address, where the
// browser has no clipboard API, so an old-style copy from a hidden text field is the fallback.
export async function copyText(text) {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // fall through
    }
  }
  const area = document.createElement("textarea")
  area.value = text
  area.setAttribute("readonly", "")
  area.style.position = "fixed"
  area.style.opacity = "0"
  document.body.appendChild(area)
  area.select()
  try {
    if (!document.execCommand("copy")) throw new Error("copy refused")
  } finally {
    document.body.removeChild(area)
  }
}
