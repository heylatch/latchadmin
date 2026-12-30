import * as React from "react"

// Most dialogs here are opened by state, not by a Radix trigger, so Radix has nowhere to send the focus when they
// close and it lands on the page body. ReturnFocus remembers what had the focus when a controlled dialog opened;
// useReturnFocus makes the handler that gives it back.
const OpenerContext = React.createContext(null)

// opener is the element to come back to, with the dialog it sits in (none on the page itself). A menu item is gone
// once its menu closes: the button that opened the menu stands in for it. When nothing has the focus (a click on
// the backdrop took it away) and a dialog is open, that dialog is where to come back to.
function opener() {
  let el = document.activeElement
  if (!el || el === document.body) {
    const open = document.querySelectorAll('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]')
    return open.length ? { el: null, within: open[open.length - 1] } : null
  }
  const menu = el.closest('[role="menu"]')
  if (menu) el = document.getElementById(menu.getAttribute("aria-labelledby")) ?? el
  return { el, within: el.closest('[role="dialog"], [role="alertdialog"]') }
}

export function ReturnFocus({ open, children }) {
  const from = React.useRef(null)
  const wasOpen = React.useRef(false)
  // Read while rendering: the dialog moves the focus right after this.
  if (open && !wasOpen.current) from.current = opener()
  wasOpen.current = Boolean(open)
  return <OpenerContext.Provider value={from}>{children}</OpenerContext.Provider>
}

// useReturnFocus wraps a content's onCloseAutoFocus. When the opener is gone (a deleted row, a form that closed) but
// the dialog it was in is still open, that dialog gets the focus, so it stays inside. With nothing to return to (an
// uncontrolled dialog, or an opener on the page that is gone) Radix does what it always did.
export function useReturnFocus(onCloseAutoFocus) {
  const from = React.useContext(OpenerContext)
  return (event) => {
    onCloseAutoFocus?.(event)
    if (event.defaultPrevented) return
    const { el, within } = from?.current ?? {}
    const target = el?.isConnected ? el : within?.isConnected ? within : null
    if (target) {
      event.preventDefault()
      target.focus()
    }
  }
}
