const KEYBOARD_MIN_HEIGHT = 120

const isEditable = (el: Element | null) => !!el?.matches('input, textarea, select, [contenteditable]')

/** Держит высоту приложения равной видимой области, чтобы поле ввода не уходило под клавиатуру. */
export function initViewport(): void {
  const viewport = window.visualViewport
  if (!viewport) return
  const root = document.documentElement
  // Часть клиентов уменьшает само окно вместе с клавиатурой, поэтому помним высоту без неё.
  let fullHeight = window.innerHeight
  const update = () => {
    const editing = isEditable(document.activeElement)
    fullHeight = editing ? Math.max(fullHeight, window.innerHeight) : window.innerHeight
    root.style.setProperty('--app-h', `${viewport.height}px`)
    root.style.setProperty('--app-top', `${viewport.offsetTop}px`)
    root.classList.toggle('keyboard', editing && fullHeight - viewport.height > KEYBOARD_MIN_HEIGHT)
  }
  update()
  viewport.addEventListener('resize', update)
  viewport.addEventListener('scroll', update)
  document.addEventListener('focusout', () => setTimeout(update))
}
