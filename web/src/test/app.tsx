import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from '../app/App'

/** Открывает приложение целиком по адресу и возвращает действия пользователя. */
export function openApp(path = '/') {
  history.replaceState(null, '', path)
  render(<App />)
  return userEvent.setup()
}

export const button = (name: string | RegExp) => screen.findByRole('button', { name })
export const region = (name: string) => screen.findByRole('region', { name })

/** Плашка «Сейчас» с нужным занятием. */
export const nowCard = async (title: string) => {
  const name = await screen.findByText(title, { selector: '.now strong' })
  return within(name.closest('section')!)
}

/** Плашка после паузы, завершения или галочки. */
export const bannerCard = async (title: string) => {
  const name = await screen.findByText(title, { selector: '.banner strong' })
  return within(name.closest('section')!)
}
