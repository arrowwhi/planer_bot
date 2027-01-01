import { QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { ApiError } from '../api/client'
import { BacklogScreen } from '../screens/BacklogScreen'
import { JournalScreen } from '../screens/JournalScreen'
import { NewSegmentScreen } from '../screens/NewSegmentScreen'
import { RecurringScreen } from '../screens/RecurringScreen'
import { SegmentScreen } from '../screens/SegmentScreen'
import { SettingsScreen } from '../screens/SettingsScreen'
import { StartScreen } from '../screens/StartScreen'
import { TaskScreen } from '../screens/TaskScreen'
import { TodayScreen } from '../screens/TodayScreen'
import { useLaunchParams } from './launch'
import { useTelegramBack } from './navigation'
import { SessionProvider } from './session'
import { UiProvider, useUi } from './ui'

const isClientError = (error: unknown) => error instanceof ApiError && error.status < 500

function DataProvider({ children }: { children: ReactNode }) {
  const { showNotice } = useUi()
  const [client] = useState(
    () =>
      new QueryClient({
        queryCache: new QueryCache({
          // Первую загрузку с ошибкой показывает сам экран, неудачное обновление — тост.
          onError: (_error, query) => {
            if (query.state.data !== undefined) showNotice('Не получилось обновить данные, показаны прежние')
          },
        }),
        defaultOptions: {
          queries: { retry: (count, error) => !isClientError(error) && count < 2 },
        },
      }),
  )
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

function Screens() {
  useTelegramBack()
  if (useLaunchParams()) return <div className="app" aria-busy="true" />
  return (
    <Routes>
      <Route path="/" element={<TodayScreen />} />
      <Route path="/start" element={<StartScreen />} />
      <Route path="/backlog" element={<BacklogScreen />} />
      <Route path="/journal" element={<JournalScreen />} />
      <Route path="/segment/new" element={<NewSegmentScreen />} />
      <Route path="/segment/:activityId/:segmentId" element={<SegmentScreen />} />
      <Route path="/settings" element={<SettingsScreen />} />
      <Route path="/recurring/:id" element={<RecurringScreen />} />
      <Route path="/task/:id" element={<TaskScreen />} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

export function App() {
  return (
    <UiProvider>
      <DataProvider>
        <SessionProvider>
          <BrowserRouter>
            <Screens />
          </BrowserRouter>
        </SessionProvider>
      </DataProvider>
    </UiProvider>
  )
}
